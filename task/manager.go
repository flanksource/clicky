package task

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/flanksource/clicky/shutdown"
	"github.com/flanksource/commons/collections"
	flanksourceContext "github.com/flanksource/commons/context"
	"github.com/flanksource/commons/logger"
	"github.com/google/uuid"
	"golang.org/x/sync/semaphore"
	"golang.org/x/term"
)

// Manager manages and displays multiple tasks with progress bars
type Manager struct {
	tasks         []*Task
	groups        []*Group
	mu            sync.RWMutex
	width         int
	verbose       atomic.Bool
	maxConcurrent int
	slotsUsed     int
	supervisors   sync.Map // *Task -> *worker outside the ordinary worker pool
	// workerLimit is how many workers may take tasks (SetMaxConcurrent): a
	// worker whose id is at or above it idles. Zero lets every worker run.
	workerLimit   atomic.Int32
	retryConfig   RetryConfig
	isInteractive atomic.Bool
	renderer      *lipgloss.Renderer
	styles        styleSet

	gracefulTimeout  time.Duration
	onInterrupt      func()      // optional cleanup callback
	noColor          atomic.Bool // Disable colored output
	noProgress       atomic.Bool // Disable progress display
	noRender         atomic.Bool // Disable all task rendering
	forceInteractive atomic.Bool // Force the interactive renderer on regardless of test/CI env

	// savedLogOutput holds the flanksource/commons/logger writer that was
	// active before the render loop installed its serializer. Restored on
	// stopRender so logger output goes back to its original destination
	// once the renderer releases the terminal.
	savedLogOutput io.Writer

	// logSerializer is the writer installed while the renderer owns the
	// terminal. In interactive mode it buffers log lines between ticks;
	// each tick clears the old frame, flushes the pending lines above it,
	// then repaints, so log output persists in scrollback.
	logSerializer *logSerializingWriter

	// liveRenderer, when set, replaces the default task-tree content for live
	// ticks and the final summary. Installed via SetLiveRenderer; guarded by
	// mu (see get/setLiveRenderer).
	liveRenderer LiveRenderer

	// outputAbove holds stream output for the next tick to print above the
	// frame, when the logger's queue goes elsewhere. Guarded by bufferMutex.
	outputAbove bytes.Buffer
	// frameSize is the terminal size of the last frame. Render loop only.
	frameSize viewport

	// Priority queue for task scheduling
	taskQueue     *collections.Queue[*Task]
	workers       []*worker
	shutdown      chan struct{}
	workersActive atomic.Int32

	// Task identity tracking for deduplication
	tasksByIdentity sync.Map // map[string]*Task

	// groupsByIdentity holds the last group started under each
	// WithGroupIdentity; guarded by mu.
	groupsByIdentity map[string]*Group

	// Render loop control. renderState re-arms the lifecycle so a batch of
	// tasks enqueued after Wait()/stopRender renders again; all fields below
	// are guarded by mu.
	stopRenderCh   chan struct{}
	renderDone     chan struct{}
	flushFrame     chan chan struct{} // asks the loop for a frame now
	renderStopDone chan struct{}
	renderState    renderLifecycleState
	renderOwnsTTY  bool

	// finalRendered marks that renderFinal already emitted the closing output
	// for the current batch; reset on enqueue so a new batch renders again.
	// Guarded by mu.
	finalRendered bool

	// Terminal state
	originalTermState *term.State

	// Output buffering. outputBuffer is bounded: once it reaches
	// captureLimit (default defaultCaptureBufferLimit) the oldest entries
	// are dropped and outputDropped counts them so the stop flush can
	// report the truncation explicitly. Both guarded by bufferMutex.
	outputBuffer    []OutputEntry
	outputDropped   int
	captureLimit    int
	bufferMutex     sync.Mutex
	originalStdout  *os.File
	originalStderr  *os.File
	capturingOutput bool
	stdoutReader    *os.File
	stdoutWriter    *os.File
	stderrReader    *os.File
	stderrWriter    *os.File
	stdoutDone      chan struct{}
	stderrDone      chan struct{}
}

var global *Manager

type styleSet struct {
	success  lipgloss.Style
	failed   lipgloss.Style
	warning  lipgloss.Style
	running  lipgloss.Style
	bar      lipgloss.Style
	info     lipgloss.Style
	error    lipgloss.Style
	canceled lipgloss.Style
	pending  lipgloss.Style
}

func init() {
	global = newManager()

	if os.Getenv("CLICKY_FORCE_INTERACTIVE") != "" {
		SetForceInteractive(true)
	}

	if isTestEnvironment() && !IsForceInteractive() {
		SetNoProgress(true)
		SetNoColor(true)
	}

	if !IsForceInteractive() && defaultNoColor(global.isInteractive.Load()) {
		SetNoColor(true)
	}
}

// defaultNoColor mirrors formatters.IsNoColor conventions: color is disabled
// when output is not a terminal, NO_COLOR is set (https://no-color.org/),
// COLOR=no|false, or TERM=dumb.
func defaultNoColor(isInteractive bool) bool {
	if !isInteractive {
		return true
	}
	if os.Getenv("NO_COLOR") != "" {
		return true
	}
	if v := strings.ToLower(os.Getenv("COLOR")); v == "no" || v == "false" {
		return true
	}
	return os.Getenv("TERM") == "dumb"
}

func isTestEnvironment() bool {
	if os.Getenv("GO_TEST") != "" {
		return true
	}
	for _, arg := range os.Args {
		if strings.HasPrefix(arg, "-test.") {
			return true
		}
	}
	testEnvVars := []string{
		"CI", "GITHUB_ACTIONS", "GITLAB_CI", "JENKINS_URL", "TRAVIS", "CIRCLECI",
		"DEPS_TEST", "NO_PROGRESS", "TEST_ENV",
	}
	for _, envVar := range testEnvVars {
		if os.Getenv(envVar) != "" {
			return true
		}
	}
	return false
}

func newManager() *Manager {
	return newManagerWithConcurrency(0)
}

func newManagerWithConcurrency(maxConcurrent int) *Manager {
	width, _, err := term.GetSize(int(os.Stderr.Fd()))
	if err != nil || width == 0 {
		width = 120
	}

	isInteractive := term.IsTerminal(int(os.Stderr.Fd()))

	// Save original terminal state for restoration on exit
	var originalTermState *term.State
	if isInteractive {
		if state, err := term.GetState(int(os.Stderr.Fd())); err == nil {
			originalTermState = state
		}
	}

	renderer := lipgloss.NewRenderer(os.Stderr)

	if maxConcurrent <= 0 {
		maxConcurrent = 4
	}

	taskQueue, err := collections.NewQueue(collections.QueueOpts[*Task]{
		Comparator: func(a, b *Task) int {
			if a.priority != b.priority {
				if a.priority < b.priority {
					return -1
				} else if a.priority > b.priority {
					return 1
				}
				return 0
			}
			if !a.enqueuedAt.Equal(b.enqueuedAt) {
				if a.enqueuedAt.Before(b.enqueuedAt) {
					return -1
				}
				return 1
			}
			return 0
		},
		Equals: func(a, b *Task) bool {
			if a.identity != "" && b.identity != "" {
				return a.identity == b.identity
			}
			return a == b
		},
		Dedupe: true,
	})
	if err != nil {
		panic(fmt.Sprintf("failed to create task queue: %v", err))
	}

	taskLogger := logger.GetLogger("task")
	verbose := taskLogger.IsLevelEnabled(3) || os.Getenv("VERBOSE") != "" || os.Getenv("DEBUG") != ""

	tm := &Manager{
		tasks:             make([]*Task, 0),
		groups:            make([]*Group, 0),
		width:             width,
		maxConcurrent:     maxConcurrent,
		retryConfig:       DefaultRetryConfig(),
		renderer:          renderer,
		originalTermState: originalTermState,
		gracefulTimeout:   10 * time.Second,
		taskQueue:         taskQueue,
		workers:           make([]*worker, 0, maxConcurrent),
		shutdown:          make(chan struct{}),
	}
	tm.isInteractive.Store(isInteractive)
	tm.verbose.Store(verbose)

	tm.styles.success = renderer.NewStyle().Foreground(lipgloss.Color("10"))
	tm.styles.failed = renderer.NewStyle().Foreground(lipgloss.Color("9"))
	tm.styles.warning = renderer.NewStyle().Foreground(lipgloss.Color("11"))
	tm.styles.running = renderer.NewStyle().Foreground(lipgloss.Color("14"))
	tm.styles.bar = renderer.NewStyle().Foreground(lipgloss.Color("12"))
	tm.styles.info = renderer.NewStyle().Foreground(lipgloss.Color("8"))
	tm.styles.error = renderer.NewStyle().Foreground(lipgloss.Color("9"))
	tm.styles.canceled = renderer.NewStyle().Foreground(lipgloss.Color("13"))
	tm.styles.pending = renderer.NewStyle().Foreground(lipgloss.Color("7"))

	shutdown.SetTerminalRestoreFunc(tm.cleanupTerminal)

	tm.workerLimit.Store(int32(maxConcurrent))
	for range maxConcurrent {
		tm.startWorker()
	}

	shutdown.AddHookWithPriority("TaskManager", shutdown.PriorityWorkers, func() {
		close(tm.shutdown)
		CancelAll()

		done := make(chan bool, 1)
		go func() {
			timeout := time.After(tm.gracefulTimeout)
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()

			for {
				select {
				case <-timeout:
					done <- false
					return
				case <-ticker.C:
					if tm.taskQueue.Empty() && tm.workersActive.Load() == 0 {
						done <- true
						return
					}
				}
			}
		}()

		select {
		case success := <-done:
			if success {
				logger.Debugf("All tasks completed gracefully")
			} else {
				logger.Warnf("Task shutdown timeout reached")
			}
		case <-time.After(tm.gracefulTimeout + time.Second):
			logger.Warnf("Task shutdown timeout exceeded")
		}

		tm.stopRender()
		tm.StopCapturingOutput()
	})

	return tm
}

// SetVerbose enables or disables verbose logging
func SetVerbose(verbose bool) {
	global.verbose.Store(verbose)
}

// SetNoColor enables or disables colored output
func SetNoColor(noColor bool) {
	global.noColor.Store(noColor)
}

// SetNoProgress enables or disables progress display
func SetNoProgress(noProgress bool) {
	global.noProgress.Store(noProgress)
}

// SetNoRender enables or disables all task rendering, including final summaries.
func SetNoRender(noRender bool) {
	global.noRender.Store(noRender)
}

// IsNoRender reports whether task rendering is currently disabled.
func IsNoRender() bool {
	return global.noRender.Load()
}

// SetForceInteractive forces the interactive renderer on even when the process is
// running under `go test` or CI (GO_TEST, CI, GITHUB_ACTIONS, …). It also marks
// the manager as interactive when the underlying FD is not a TTY, so that a
// PTY-wrapping caller sees the full cursor/clear/redraw ANSI stream. Intended
// for harnesses that need to audit interactive output — normal applications
// should rely on the automatic TTY detection.
func SetForceInteractive(force bool) {
	global.forceInteractive.Store(force)
	if force {
		global.isInteractive.Store(true)
	}
}

// IsForceInteractive reports whether the interactive renderer has been forced
// on via SetForceInteractive or the CLICKY_FORCE_INTERACTIVE env var.
func IsForceInteractive() bool {
	return global.forceInteractive.Load()
}

// SetMaxConcurrent sets the maximum number of tasks the workers run at once:
// it starts workers up to max, and a worker numbered max or above takes no
// task, so a lowered maximum holds too. Zero lets every started worker run.
func SetMaxConcurrent(max int) {
	global.mu.Lock()
	defer global.mu.Unlock()

	global.maxConcurrent = max
	global.workerLimit.Store(int32(max))
	for len(global.workers) < max {
		global.startWorker()
	}
}

// startWorker starts one more worker; the caller holds mu.
func (tm *Manager) startWorker() {
	w := &worker{id: len(tm.workers), manager: tm}
	tm.workers = append(tm.workers, w)
	go w.run()
}

// SetRetryConfig sets the default retry configuration for new tasks
func SetRetryConfig(config RetryConfig) {
	global.retryConfig = config
}

// SetGracefulTimeout sets the timeout for graceful shutdown
func SetGracefulTimeout(timeout time.Duration) {
	global.gracefulTimeout = timeout
}

// SetInterruptHandler sets a custom callback to be called on interrupt
func SetInterruptHandler(fn func()) {
	global.onInterrupt = fn
}

func (tm *Manager) newTask(name string, opts ...Option) *Task {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	flanksourceCtx := flanksourceContext.NewContext(ctx)

	task := &Task{
		name:           name,
		id:             uuid.NewString(),
		status:         StatusPending,
		activityStatus: StatusPending,
		manager:        tm,
		cancel:         cancel,
		ctx:            flanksourceCtx,
		flanksourceCtx: flanksourceCtx,
		retryConfig:    tm.retryConfig,
		retryCount:     0,
		slots:          1,
		doneChan:       make(chan struct{}),
		drainedChan:    make(chan struct{}),
	}

	for _, opt := range opts {
		opt(task)
	}

	task.flanksourceCtx.Context = context.WithValue(task.flanksourceCtx.Context, taskContextKey{}, task)
	task.ctx = task.flanksourceCtx

	// Route ctx.Logger into the task's buffered logger so context-logged
	// lines render under the task's line (and stream in plain mode) instead
	// of interleaving with global logger output. Set on both context copies;
	// the timeout clone armed when the task starts inherits it.
	taskLog := task.contextLogger()
	task.ctx.Logger = taskLog
	task.flanksourceCtx.Logger = taskLog

	if len(task.dependencies) == 0 {
		task.priority = 0
	} else {
		task.priority = 1
	}

	task.enqueuedAt = time.Now()
	return task
}

func (tm *Manager) enqueue(task *Task) *Task {
	if existing := tm.claimIdentity(task); existing != task {
		discardDuplicate(task)
		return existing
	}
	tm.enqueueClaimed(task)
	return task
}

// enqueueClaimed queues a task whose identity, if any, it already holds.
func (tm *Manager) enqueueClaimed(task *Task) {
	if !tm.noRender.Load() && !tm.noProgress.Load() && task.rendered() {
		tm.mu.RLock()
		idle := tm.renderState == renderIdle
		tm.mu.RUnlock()
		if idle {
			tm.startRenderLoop()
		}
	}

	task.enqueuedAt = time.Now()

	tm.mu.Lock()
	tm.tasks = append(tm.tasks, task)
	tm.finalRendered = false
	tm.mu.Unlock()
	if tm.isInteractive.Load() {
		tm.takeStreams()
	}

	if task.groupSem() != nil {
		task.parent.admission.enlist(task)
	}
	if task.slots == 0 {
		go tm.runSupervisor(task)
		return
	}
	tm.taskQueue.Enqueue(task)
}

// Start creates and starts tracking a new task
func (tm *Manager) Start(name string, opts ...Option) *Task {
	return tm.enqueue(tm.newTask(name, opts...))
}

func StartTask[T any](name string, taskFunc func(flanksourceContext.Context, *Task) (T, error), opts ...Option) TypedTask[T] {
	return startTask(global, name, taskFunc, opts...)
}

// startTask enqueues a typed task. When another task already holds the same
// identity, the caller gets that task — its result is shared — and the
// duplicate is discarded before it is attached to any group, so a group never
// waits on work that will not run.
func startTask[T any](manager *Manager, name string, taskFunc func(flanksourceContext.Context, *Task) (T, error), opts ...Option) TypedTask[T] {
	t := manager.newTask(name, opts...)
	if existing := manager.claimIdentity(t); existing != t {
		discardDuplicate(t)
		return TypedTask[T]{existing}
	}
	typed := TypedTask[T]{t}
	attachTaskableToGroup(t, typed)
	t.runFunc = func(ctx flanksourceContext.Context, task *Task) error {
		result, err := taskFunc(ctx, task)
		task.mu.Lock()
		task.result = result
		if any(result) != nil {
			task.resultType = reflect.TypeOf(result)
		}
		task.err = err
		task.mu.Unlock()
		return err
	}
	manager.enqueueClaimed(t)
	return typed
}

// StartWithResult creates and starts tracking a new task with typed result handling
func (tm *Manager) StartWithResult(name string, taskFunc func(flanksourceContext.Context, *Task) (interface{}, error), opts ...Option) *Task {
	task := tm.newTask(name, opts...)
	if existing := tm.claimIdentity(task); existing != task {
		discardDuplicate(task)
		return existing
	}
	attachTaskableToGroup(task, task)

	task.runFunc = func(ctx flanksourceContext.Context, t *Task) error {
		result, err := taskFunc(ctx, t)

		t.mu.Lock()
		t.result = result
		if result != nil {
			t.resultType = reflect.TypeOf(result)
		}
		t.err = err
		t.mu.Unlock()

		if err != nil {
			return err
		}
		return nil
	}

	tm.enqueueClaimed(task)
	return task
}

func attachTaskableToGroup(t *Task, item Taskable) {
	if t.parent == nil {
		return
	}
	t.parent.mu.Lock()
	for _, item := range t.parent.Items {
		if item.GetTask() == t {
			t.parent.mu.Unlock()
			return
		}
	}
	t.parent.Items = append(t.parent.Items, item)
	if !t.startTime.IsZero() && (t.parent.startTime.IsZero() || t.startTime.Before(t.parent.startTime)) {
		t.parent.startTime = t.startTime
	}
	t.parent.mu.Unlock()
	t.parent.reopenAncestors()
}

// StartGroup creates and starts tracking a new task group
func StartGroup[T any](name string, opts ...TaskGroupOption) TypedGroup[T] {
	group := &Group{
		name:      name,
		Items:     make([]Taskable, 0),
		startTime: time.Now(),
		manager:   global,
	}

	for _, opt := range opts {
		opt(group)
	}
	group.bindContext()

	// Assign a stable id unless the caller supplied one via WithGroupID. The id
	// is what the registry drill-down (SnapshotByID) and SSE id filter key on,
	// independent of the human-facing name.
	if group.id == "" {
		group.id = uuid.NewString()
	}

	if group.concurrency > 0 {
		group.sem = semaphore.NewWeighted(int64(group.concurrency))
	}

	// Publish only after the group is fully constructed so concurrent
	// SnapshotAll/RunsRaw readers never observe a half-initialized group. The
	// identity is checked under the same lock, so of two concurrent starts
	// exactly one publishes and the other joins it.
	global.mu.Lock()
	defer global.mu.Unlock()
	if existing := global.joinLiveGroup(group); existing != nil {
		group.cancel()
		if existing.parent != group.parent {
			panic("task: group identity is already owned by a different parent")
		}
		return TypedGroup[T]{Group: existing, joined: true}
	}
	global.groups = append(global.groups, group)
	if group.parent != nil {
		group.parent.mu.Lock()
		group.parent.children = append(group.parent.children, group)
		group.parent.mu.Unlock()
		group.parent.reopenAncestors()
	}

	return TypedGroup[T]{Group: group}
}
