package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	clickyprocess "github.com/flanksource/clicky/process"
	"github.com/flanksource/clicky/task"
	gops "github.com/shirou/gopsutil/v4/process"
)

// Resource-monitor defaults applied when a ResourceLimits field is left zero.
const (
	defaultSampleInterval = 2 * time.Second
	defaultCPUSampleCount = 18 // ~36s over-limit at the 2s default before a CPU kill
	// defaultCaptureLimit matches task.SnapshotStreamLimit: the snapshot tail
	// discards everything older anyway, so retaining more only costs memory.
	defaultCaptureLimit = task.SnapshotStreamLimit
)

// ResourceSnapshot is a point-in-time measurement of a supervised process and
// its descendant tree. OpenFiles is -1 on platforms that cannot report it.
type ResourceSnapshot struct {
	CPUPercent float64   `json:"cpuPercent"`
	RSSBytes   uint64    `json:"rssBytes"`
	VMSBytes   uint64    `json:"vmsBytes"`
	OpenFiles  int       `json:"openFiles"`
	SampledAt  time.Time `json:"sampledAt"`
}

// ProcessSample is the resource usage of one process in the supervised group,
// the per-process breakdown behind the aggregate ResourceSnapshot. OpenFiles is
// -1 where the platform, or this user, cannot read it.
type ProcessSample struct {
	PID        int32   `json:"pid"`
	PPID       int32   `json:"ppid"`
	Command    string  `json:"command"`
	Status     string  `json:"status,omitempty"`
	IsRoot     bool    `json:"isRoot,omitempty"`
	CPUPercent float64 `json:"cpuPercent"`
	RSSBytes   uint64  `json:"rssBytes"`
	VMSBytes   uint64  `json:"vmsBytes"`
	OpenFiles  int     `json:"openFiles"`
	// UsageError is why its CPU and memory could not be read, such as it
	// belonging to another user: they are then unknown, not zero.
	UsageError string `json:"usageError,omitempty"`
}

// ResourceLimits optionally bounds a supervised process. A zero value in any
// limit field disables that limit. When a limit is exceeded the whole process
// tree is killed (KillTree) and SupervisedProcess.Killed reports true.
type ResourceLimits struct {
	StopGrace time.Duration `json:"stopGrace,omitempty"`
	// MaxRSSBytes kills the process the first sample its tree RSS exceeds this.
	MaxRSSBytes uint64 `json:"maxRssBytes,omitempty"`
	// MaxCPUPercent kills the process after CPUSampleCount consecutive samples
	// above this aggregate CPU percentage (transient spikes are tolerated).
	MaxCPUPercent float64 `json:"maxCpuPercent,omitempty"`
	// CPUSampleCount is the consecutive over-limit CPU samples tolerated before
	// a kill. Defaults to defaultCPUSampleCount.
	CPUSampleCount int `json:"cpuSampleCount,omitempty"`
	// Interval is the sampling cadence. Defaults to defaultSampleInterval.
	Interval time.Duration `json:"-"`
}

// MarshalJSON emits Interval as a duration string ("2s") rather than the raw
// nanosecond count a time.Duration would otherwise produce, so the limits block
// reads the same way in a dashboard as it does in configuration.
func (l ResourceLimits) MarshalJSON() ([]byte, error) {
	type limits ResourceLimits
	payload := struct {
		limits
		Interval string `json:"interval,omitempty"`
	}{limits: limits(l)}
	if l.Interval > 0 {
		payload.Interval = l.Interval.String()
	}
	return json.Marshal(payload)
}

// enabled reports whether any runaway limit is configured.
func (l ResourceLimits) enabled() bool {
	return l.MaxRSSBytes > 0 || l.MaxCPUPercent > 0
}

// RestartPolicy controls whether a supervised process is restarted after it exits.
type RestartPolicy string

const (
	RestartNo        RestartPolicy = "no"         // never restart
	RestartOnFailure RestartPolicy = "on-failure" // restart only on a non-zero exit
	RestartAlways    RestartPolicy = "always"     // restart on any exit
)

// Status is the lifecycle state of a supervised process.
type Status string

const (
	StatusStopped    Status = "stopped"
	StatusStarting   Status = "starting"
	StatusCompiling  Status = "compiling"
	StatusRunning    Status = "running"
	StatusRestarting Status = "restarting"
	StatusCrashed    Status = "crashed"
	StatusExited     Status = "exited"
)

// SupervisedProcess supervises a single process: it (re)runs a template command
// per its RestartPolicy, detects listening ports, samples CPU/memory/open-files
// of the whole process group, and enforces resource limits. It is created from a
// configured Process via (*Process).Supervise and driven with Start/Stop/Restart.
type SupervisedProcess struct {
	template *Process
	opts     SuperviseOptions

	mu          sync.RWMutex
	current     *Process // the running clone; nil between runs
	loopActive  bool
	desired     bool
	stopping    bool
	status      Status
	started     *time.Time
	restarts    int
	exitCode    *int
	ports       []int
	expectsPort bool // sticky: has bound a port before, so a (re)start gates on it
	gen         int
	done        chan struct{} // closed when the current supervise loop ends
	wake        chan struct{} // wakes the loop out of restart backoff

	// resource-monitor state (guarded by the same mu)
	latest     ResourceSnapshot
	peak       ResourceSnapshot
	tree       []ProcessSample
	highCPU    int
	killed     bool
	limitError *ResourceLimitError
	// cpuSamples is each process's CPU time at the previous sample, by pid, so
	// CPU% is the rate since then rather than the lifetime average.
	cpuSamples map[int32]clickyprocess.CPUSample
	taskRun    *task.ManagedRun
	boundTask  *task.Task
	result     *ExecResult
	// history is the output the task snapshot reads. Every generation tees into
	// it, so the stream a viewer follows survives a restart that replaces the
	// child (and its own, freshly-empty, capture). It has its own mutex.
	history *ExecLogger
}

// Supervise turns a configured Process into a SupervisedProcess using it as the
// template re-run on each (re)start. Call Start to begin supervising.
func (p *Process) Supervise(opts SuperviseOptions) *SupervisedProcess {
	if opts.Limits.Interval <= 0 {
		opts.Limits.Interval = defaultSampleInterval
	}
	if opts.Limits.CPUSampleCount <= 0 {
		opts.Limits.CPUSampleCount = defaultCPUSampleCount
	}
	if opts.StopGrace <= 0 {
		opts.StopGrace = defaultStopGrace
	}
	if opts.RestartPolicy == "" {
		opts.RestartPolicy = RestartNo
	}
	// A long-lived supervised process accumulates output for as long as it runs,
	// and the whole buffer is re-read on every snapshot. Bound it at the same
	// size the snapshot tail keeps, so capping costs no information the API
	// would have served anyway. Callers opt out with a negative CaptureLimit,
	// and an explicit WithCaptureLimit on the template always wins.
	if opts.CaptureLimit == 0 && (p.captureOutput == nil || p.captureOutput.captureLimit() == 0) {
		opts.CaptureLimit = defaultCaptureLimit
	}
	history := NewExecLogger()
	if opts.CaptureLimit > 0 {
		p = p.WithCaptureLimit(opts.CaptureLimit)
		history.setCaptureLimit(opts.CaptureLimit)
	}
	// Each generation runs a fresh clone whose own capture starts empty, so a
	// task reading the child directly would blank its output on every restart.
	// Tee into a supervisor-owned ring instead: ExecLogger.clone carries tee
	// destinations forward, so every future generation writes into this same
	// continuous stream while Run's Reset only clears the clone's own copy.
	if p.captureOutput == nil {
		p.captureOutput = NewExecLogger()
	}
	p.captureOutput.teeAlso(history.GetStdoutWriter(), history.GetStderrWriter())
	return &SupervisedProcess{
		template:   p,
		opts:       opts,
		status:     StatusStopped,
		cpuSamples: map[int32]clickyprocess.CPUSample{},
		history:    history,
	}
}

// Supervise builds a supervised process from a command, mirroring NewExec.
func Supervise(opts SuperviseOptions, cmd string, args ...string) *SupervisedProcess {
	return NewExec(cmd, args...).Supervise(opts)
}

// --- state accessors -------------------------------------------------------

// Resources returns the most recent aggregate resource sample.
func (s *SupervisedProcess) Resources() ResourceSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest
}

// Peak returns the high-water mark across all samples.
func (s *SupervisedProcess) Peak() ResourceSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.peak
}

// Tree returns the most recent per-process breakdown of the supervised group.
func (s *SupervisedProcess) Tree() []ProcessSample {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]ProcessSample(nil), s.tree...)
}

// Killed reports whether the process was killed for breaching a resource limit.
func (s *SupervisedProcess) Killed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.killed
}

// Status returns the current lifecycle state.
func (s *SupervisedProcess) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// Ports returns the listening ports detected for the current run (empty if none
// or port detection is disabled).
func (s *SupervisedProcess) Ports() []int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]int(nil), s.ports...)
}

// Restarts returns the number of automatic restarts in the current run streak.
func (s *SupervisedProcess) Restarts() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.restarts
}

// ExitCode returns the last run's exit code, or nil if it hasn't exited yet.
func (s *SupervisedProcess) ExitCode() *int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return ptrCopy(s.exitCode)
}

// Started returns when the current run started, or nil if not running.
func (s *SupervisedProcess) Started() *time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return ptrCopy(s.started)
}

// Pid returns the current run's pid, or 0 between runs.
func (s *SupervisedProcess) Pid() int {
	s.mu.RLock()
	c := s.current
	s.mu.RUnlock()
	if c == nil {
		return 0
	}
	return c.Pid()
}

// TaskRunID returns the latest generation's immutable task run id.
func (s *SupervisedProcess) TaskRunID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.boundTask != nil {
		return s.boundTask.ID()
	}
	if s.taskRun == nil {
		return ""
	}
	return s.taskRun.ID()
}

func (s *SupervisedProcess) Result() ExecResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.result == nil {
		return ExecResult{Status: "pending", ExitCode: -1}
	}
	return *s.result
}

// IsRunning reports whether a run is currently executing.
func (s *SupervisedProcess) IsRunning() bool {
	s.mu.RLock()
	c := s.current
	s.mu.RUnlock()
	return c != nil && c.IsRunning()
}

// KillTree force-kills the current run's process tree (no-op between runs).
func (s *SupervisedProcess) KillTree() error {
	s.mu.RLock()
	c := s.current
	s.mu.RUnlock()
	if c == nil {
		return nil
	}
	return c.KillTree()
}

// Name returns the template command's display name.
func (s *SupervisedProcess) Name() string {
	return s.template.Name()
}

func ptrCopy[T any](v *T) *T {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}

// --- resource monitor ------------------------------------------------------

// sample measures the process group once and records + enforces the result.
func (s *SupervisedProcess) sample() {
	pid := s.Pid()
	if pid <= 0 {
		return
	}
	processes, err := collectProcesses(int32(pid))
	if err != nil {
		log.Warnf("sample %s: %v", s.Name(), err)
		return
	}
	fds := openFilesByPid(processPids(processes)) // nil when the platform can't report fds

	var cpu float64
	var rss, vms uint64
	openTotal := 0
	tree := make([]ProcessSample, 0, len(processes))
	measured := make(map[int32]clickyprocess.CPUSample, len(processes))
	for _, item := range processes {
		p := int32(item.PID)
		node := ProcessSample{PID: p, PPID: int32(item.PPID), Command: item.Name, OpenFiles: -1, IsRoot: item.PID == pid}
		usage, err := clickyprocess.ReadUsage(context.Background(), item.PID)
		switch {
		case item.Status == "zombie":
			node.Status = gops.Zombie
		case err == nil:
			node.Status = usage.State
			node.RSSBytes, node.VMSBytes = usage.RSSBytes, usage.VMSBytes
			rss += usage.RSSBytes
			vms += usage.VMSBytes
			item.CPUTime = usage.CPUTime
			measured[p] = clickyprocess.CPUSample{Process: item, At: time.Now()}
			node.CPUPercent, err = s.cpuPercent(measured[p])
			if err != nil {
				node.UsageError = err.Error()
			}
			cpu += node.CPUPercent
		case !processRunning(p):
			continue // exited since it was listed
		default:
			node.UsageError = err.Error()
		}
		if item.Status == "stopped" {
			node.Status = gops.Stop
		}
		if command, err := (&gops.Process{Pid: p}).Cmdline(); err == nil && command != "" {
			node.Command = command
		}
		if count, ok := fds[p]; ok {
			node.OpenFiles = count
			openTotal += count
		}
		tree = append(tree, node)
	}
	s.mu.Lock()
	s.cpuSamples = measured
	s.mu.Unlock()

	openAgg := -1 // sentinel: platform can't report open files
	if fds != nil {
		openAgg = openTotal
	}
	snap := ResourceSnapshot{
		CPUPercent: cpu,
		RSSBytes:   rss,
		VMSBytes:   vms,
		OpenFiles:  openAgg,
		SampledAt:  time.Now(),
	}
	s.store(snap, tree)
	s.recordTaskMetrics(snap)
	s.enforce(snap)
}

// cpuPercent is the CPU% a process used since its previous sample, 0 at its
// first.
func (s *SupervisedProcess) cpuPercent(current clickyprocess.CPUSample) (float64, error) {
	s.mu.RLock()
	previous, ok := s.cpuSamples[int32(current.Process.PID)]
	s.mu.RUnlock()
	if !ok {
		return 0, nil
	}
	percent, err := clickyprocess.IntervalCPUPercent(&previous, current)
	if err != nil || percent == nil {
		return 0, err
	}
	return *percent, nil
}

func processRunning(pid int32) bool {
	running, err := gops.PidExists(pid)
	return err != nil || running
}

// collectProcesses returns the processes whose resource usage is attributed to
// root: root and all its descendants, plus, when root leads its own group
// (started WithProcessGroup, pgid == root), every member of that group. The
// group holds children that reparent away from root (double-fork) and the
// descent those that left the group. A root that does not lead a group shares
// its caller's, whose other members are unrelated. One read of the process
// table serves both; a root that is gone has no processes.
func collectProcesses(root int32) ([]clickyprocess.Process, error) {
	table, err := clickyprocess.Table(context.Background())
	if err != nil {
		return nil, err
	}
	processes := table.Subtree(int(root))
	if len(processes) == 0 || processes[0].PGID != int(root) {
		return processes, nil
	}
	seen := make(map[int]bool, len(processes))
	for _, item := range processes {
		seen[item.PID] = true
	}
	for _, leader := range table.Group(int(root)) {
		for _, item := range table.Subtree(leader.PID) {
			if !seen[item.PID] {
				seen[item.PID] = true
				processes = append(processes, item)
			}
		}
	}
	return processes, nil
}

func processPids(processes []clickyprocess.Process) []int32 {
	pids := make([]int32, 0, len(processes))
	for _, item := range processes {
		pids = append(pids, int32(item.PID))
	}
	return pids
}

// SuperviseOptions configures the supervision loop.
type SuperviseOptions struct {
	// ForceStop kills the owned process tree immediately instead of waiting for StopGrace.
	ForceStop bool
	// Limits bounds resource usage; zero values disable individual limits.
	Limits ResourceLimits
	// RestartPolicy controls restart-on-exit; defaults to RestartNo.
	RestartPolicy RestartPolicy
	// MaxRestarts caps automatic restarts (0 = unlimited).
	MaxRestarts int
	// StopGrace is the SIGTERM→SIGKILL window on Stop; defaults to 5s.
	StopGrace time.Duration
	// DetectPorts runs the port-watch loop after each start.
	DetectPorts bool
	// CaptureLimit bounds the in-memory stdout/stderr each generation retains.
	// Zero applies defaultCaptureLimit; negative keeps the capture unbounded.
	// Only the snapshot buffer is bounded — Stream and WithStdioPipe
	// destinations still receive every byte, so a tee'd log file stays complete.
	CaptureLimit int
	// OnStart, if set, is called before each (re)start (e.g. to write a log header).
	OnStart func()
	// OnStarted, if set, is called after each (re)start once the child is running
	// and is the current process — i.e. its Stdin()/StdoutReader() are available.
	// Used by JSON-RPC providers to (re)bind their client to the fresh child's
	// stdio and re-send the initialize handshake. It is invoked synchronously on
	// the supervise loop, so blocking work (e.g. awaiting a handshake response)
	// MUST be done in a goroutine, otherwise resource monitoring stalls.
	OnStarted func(*Process)
	// OnExit, if set, is called once when the supervise loop ends permanently
	// (the process exited and will not be restarted, or it was stopped).
	OnExit func()
	// Task customizes the automatic task run created for every process
	// generation. Zero values use the supervised-process defaults.
	Task SupervisedTaskOptions
}

func (s *SupervisedProcess) store(snap ResourceSnapshot, tree []ProcessSample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest = snap
	s.tree = tree
	if snap.CPUPercent > s.peak.CPUPercent {
		s.peak.CPUPercent = snap.CPUPercent
	}
	if snap.RSSBytes > s.peak.RSSBytes {
		s.peak.RSSBytes = snap.RSSBytes
	}
	if snap.VMSBytes > s.peak.VMSBytes {
		s.peak.VMSBytes = snap.VMSBytes
	}
	if s.peak.SampledAt.IsZero() || snap.OpenFiles > s.peak.OpenFiles {
		s.peak.OpenFiles = snap.OpenFiles
	}
	s.peak.SampledAt = snap.SampledAt
}

// enforce kills the process tree when a configured limit is breached. RSS is
// enforced immediately; CPU only after CPUSampleCount consecutive over-limit
// samples so a brief startup spike doesn't trip it.
func (s *SupervisedProcess) enforce(snap ResourceSnapshot) {
	limits := s.opts.Limits
	if !limits.enabled() {
		return
	}
	if limits.MaxRSSBytes > 0 && snap.RSSBytes > limits.MaxRSSBytes {
		s.killForLimit("RSS %d bytes exceeds limit %d", snap.RSSBytes, limits.MaxRSSBytes)
		return
	}
	if limits.MaxCPUPercent <= 0 {
		return
	}
	s.mu.Lock()
	if snap.CPUPercent > limits.MaxCPUPercent {
		s.highCPU++
	} else {
		s.highCPU = 0
	}
	over := s.highCPU >= limits.CPUSampleCount
	s.mu.Unlock()
	if over {
		s.killForLimit("CPU %.1f%% exceeded limit %.1f%% for %d samples",
			snap.CPUPercent, limits.MaxCPUPercent, limits.CPUSampleCount)
	}
}

func (s *SupervisedProcess) killForLimit(format string, args ...any) {
	s.mu.Lock()
	if s.killed {
		s.mu.Unlock()
		return
	}
	s.killed = true
	s.limitError = &ResourceLimitError{Reason: fmt.Sprintf(format, args...)}
	s.mu.Unlock()
	log.Warnf("supervised process %s killed: "+format, append([]any{s.Name()}, args...)...)
	if s.opts.Limits.StopGrace > 0 {
		s.mu.RLock()
		p := s.current
		s.mu.RUnlock()
		if p != nil {
			p.mu.RLock()
			proc, done, group := p.cmd.Process, p.done, p.newProcessGroup
			p.mu.RUnlock()
			descendants := snapshotDescendants(int32(proc.Pid))
			_ = proc.Signal(os.Interrupt)
			go func() {
				select {
				case <-done:
					// The direct child exiting on the interrupt does not stop the
					// descendants it leaves behind, which still breach the limit.
					if group {
						_ = p.KillTree()
					}
					killSurvivors(descendants)
				case <-time.After(s.opts.Limits.StopGrace):
					_ = p.KillTree()
				}
			}()
		}
		return
	}
	_ = s.KillTree()
}

// processIdentity pins a pid to its start time, so a later kill never signals
// an unrelated process that reused the pid.
type processIdentity struct {
	pid     int32
	created int64
}

func snapshotDescendants(root int32) []processIdentity {
	processes, err := collectProcesses(root)
	if err != nil {
		log.Warnf("list descendants of %d: %v", root, err)
		return nil
	}
	var out []processIdentity
	for _, pid := range processPids(processes) {
		if pid == root {
			continue
		}
		proc, err := gops.NewProcess(pid)
		if err != nil {
			continue
		}
		if created, err := proc.CreateTime(); err == nil {
			out = append(out, processIdentity{pid: pid, created: created})
		}
	}
	return out
}

func killSurvivors(survivors []processIdentity) {
	for _, survivor := range survivors {
		proc, err := gops.NewProcess(survivor.pid)
		if err != nil {
			continue
		}
		if created, err := proc.CreateTime(); err != nil || created != survivor.created {
			continue
		}
		if err := proc.Kill(); err != nil {
			log.Warnf("kill surviving descendant %d: %v", survivor.pid, err)
		}
	}
}
