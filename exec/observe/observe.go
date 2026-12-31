// Package observe reports the processes a program runs to whoever watches
// them, such as a telltale agent. It depends only on the standard library, so
// a package that calls os/exec itself can report its commands without
// importing clicky's exec.
package observe

import (
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Phase string

const (
	Start Phase = "start"
	Exit  Phase = "exit"
	// TailBytes bounds the output an exit event carries.
	TailBytes = 64 << 10
)

// Event describes one process start or exit. PPID is this process; PGID is
// the child's own pid when it leads a new process group and 0 when it shares
// ours. CreatedAt is the OS create time of PID (what ps reports), so it keys
// the child the same way a process sampler does; it is zero when the child
// exited before it could be read, or when its publisher does not read it.
// StartedAt is taken just before fork.
type Event struct {
	Phase          Phase
	Name, Command  string
	Args, EnvKeys  []string
	Dir            string
	PID, PPID      int
	PGID           int
	CreatedAt      time.Time
	StartedAt      time.Time
	Duration       time.Duration
	ExitCode       int
	Err            error
	Stdout, Stderr string
}

type observer struct {
	deliver  func(Event)
	inflight sync.WaitGroup
}

var observers = struct {
	mu    sync.RWMutex
	next  uint64
	count atomic.Int64
	byID  map[uint64]*observer
}{byID: map[uint64]*observer{}}

// Exec registers a process-wide observer. Delivery is synchronous on the
// publishing goroutine, so deliver must not block. Release waits for in-flight
// deliveries and must not be called from a delivery callback.
func Exec(deliver func(Event)) (release func()) {
	if deliver == nil {
		panic("exec observer must not be nil")
	}
	added := &observer{deliver: deliver}
	observers.mu.Lock()
	observers.next++
	id := observers.next
	observers.byID[id] = added
	observers.count.Add(1)
	observers.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			observers.mu.Lock()
			delete(observers.byID, id)
			observers.count.Add(-1)
			observers.mu.Unlock()
			added.inflight.Wait()
		})
	}
}

// Active reports whether anyone observes, so a publisher can skip building an
// event nobody reads.
func Active() bool { return observers.count.Load() > 0 }

// Publish delivers event to every observer, surviving one that panics.
func Publish(event Event) {
	if !Active() {
		return
	}
	observers.mu.RLock()
	watching := make([]*observer, 0, len(observers.byID))
	for _, o := range observers.byID {
		o.inflight.Add(1)
		watching = append(watching, o)
	}
	observers.mu.RUnlock()
	for _, o := range watching {
		o.publish(event)
	}
}

func (o *observer) publish(event Event) {
	defer o.inflight.Done()
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("exec observer panicked", "panic", recovered)
		}
	}()
	o.deliver(event)
}

// Command reports one run of an *exec.Cmd its caller starts itself.
type Command struct {
	cmd       *exec.Cmd
	envKeys   []string
	startedAt time.Time
}

// Cmd begins reporting cmd; call it just before cmd starts.
func Cmd(cmd *exec.Cmd) Command {
	return Command{cmd: cmd, envKeys: EnvKeys(cmd.Environ()), startedAt: time.Now()}
}

// Exited reports the end of the command, or its failure to start, with err
// from Run, Start or Wait and the error output it wrote. It is reported even
// when the observer arrived after the command started. User info is removed
// from the URLs in its arguments and error output.
func (c Command) Exited(err error, stderr string) {
	if !Active() {
		return
	}
	event := Event{Phase: Exit, Name: c.cmd.Path, Dir: c.cmd.Dir, PPID: os.Getpid(), StartedAt: c.startedAt,
		Duration: time.Since(c.startedAt), Err: err, ExitCode: -1, EnvKeys: c.envKeys}
	for i, arg := range c.cmd.Args {
		if i == 0 {
			event.Command = arg
			continue
		}
		event.Args = append(event.Args, withoutUserInfo(arg))
	}
	if c.cmd.Process != nil {
		event.PID = c.cmd.Process.Pid
		if createsProcessGroup(c.cmd.SysProcAttr) {
			event.PGID = event.PID
		}
	}
	if c.cmd.ProcessState != nil {
		event.ExitCode = c.cmd.ProcessState.ExitCode()
	}
	stderr = withoutUserInfo(stderr)
	if len(stderr) > TailBytes {
		stderr = strings.ToValidUTF8(stderr[len(stderr)-TailBytes:], "")
	}
	event.Stderr = stderr
	Publish(event)
}

var urlUserInfo = regexp.MustCompile(`(://)[^/?#\s]+@`)

func withoutUserInfo(text string) string { return urlUserInfo.ReplaceAllString(text, "$1") }

// EnvKeys are the sorted names set in env, never their values.
func EnvKeys(env []string) []string {
	var keys []string
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}
