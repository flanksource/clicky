package jsonrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// defaultGrace is how long a program has to exit once its stdin closes.
const defaultGrace = 5 * time.Second

// Call issues one request to a running program and decodes its answer into
// result, which may be nil.
type Call func(ctx context.Context, method string, params, result any) error

// ProcessOptions are a program that serves JSON-RPC on its stdin and stdout.
type ProcessOptions struct {
	// Command is the program and its arguments.
	Command []string
	// Env is the program's whole environment: nothing else is inherited, since
	// this process's own may hold credentials.
	Env []string
	// Initialize is the handshake, run each time the program starts. Its error
	// stops the program.
	Initialize func(ctx context.Context, call Call) error
	// Idle is how long the program may sit unused before it is stopped; 0 never
	// stops it.
	Idle time.Duration
	// Grace is how long the program has to exit once its stdin closes before it
	// is killed; 0 is five seconds.
	Grace    time.Duration
	Handlers Handlers
}

// Process starts its program when first asked and again after it exits, and is
// safe for concurrent use. What the program writes to stdout is read as frames
// and kept nowhere else, so an answer may carry a secret.
type Process struct {
	options ProcessOptions

	mu      sync.Mutex
	running *run
	users   int
	idle    *time.Timer
	closed  bool
}

func NewProcess(options ProcessOptions) (*Process, error) {
	if len(options.Command) == 0 || options.Command[0] == "" {
		return nil, errors.New("a JSON-RPC process needs a program to run")
	}
	if options.Grace == 0 {
		options.Grace = defaultGrace
	}
	return &Process{options: options}, nil
}

// Call issues a request, starting the program when it is not running. A program
// that exits before answering is an error with the end of its stderr.
func (p *Process) Call(ctx context.Context, method string, params, result any) error {
	running, err := p.acquire(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", p.options.Command[0], err)
	}
	defer p.release()
	if err := running.call(ctx, method, params, result); err != nil {
		return fmt.Errorf("%s: %w", p.options.Command[0], err)
	}
	return nil
}

// Start runs the program, and its handshake, when it is not running already.
func (p *Process) Start(ctx context.Context) error {
	if _, err := p.acquire(ctx); err != nil {
		return fmt.Errorf("%s: %w", p.options.Command[0], err)
	}
	p.release()
	return nil
}

// Close stops the program for good and waits for it to exit.
func (p *Process) Close() error {
	p.mu.Lock()
	p.closed = true
	running := p.detach()
	p.mu.Unlock()
	if running != nil {
		running.stop()
		<-running.done
	}
	return nil
}

func (p *Process) acquire(ctx context.Context) (*run, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errors.New("closed")
	}
	if p.idle != nil {
		p.idle.Stop()
	}
	if p.running == nil || p.running.exited() {
		started, err := start(ctx, p.options)
		if err != nil {
			return nil, err
		}
		p.running = started
	}
	p.users++
	return p.running, nil
}

func (p *Process) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.users--; p.users != 0 || p.options.Idle <= 0 {
		return
	}
	p.idle = time.AfterFunc(p.options.Idle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.users != 0 {
			return
		}
		if running := p.detach(); running != nil {
			running.stop()
		}
	})
}

// detach takes the running program out of p, whose lock the caller holds.
func (p *Process) detach() *run {
	running := p.running
	p.running = nil
	return running
}

// run is one run of the program.
type run struct {
	client *Client
	stop   context.CancelFunc
	done   chan struct{}
	stderr *tail
	err    error // why it ended, once done is closed
}

func start(ctx context.Context, options ProcessOptions) (*run, error) {
	life, stop := context.WithCancel(context.Background())
	cmd := exec.CommandContext(life, options.Command[0], options.Command[1:]...)
	cmd.Env = append([]string{}, options.Env...)
	running := &run{stop: stop, done: make(chan struct{}), stderr: &tail{}}
	cmd.Stderr = running.stderr
	stdin, stdout, err := pipes(cmd)
	if err != nil {
		stop()
		return nil, err
	}
	// Stopping closes stdin, which a server exits on; WaitDelay then kills it.
	cmd.Cancel = stdin.Close
	cmd.WaitDelay = options.Grace
	if err := cmd.Start(); err != nil {
		stop()
		return nil, err
	}
	running.client = New(Options{Out: stdin, In: stdout, CancelRequests: true, StrictFrames: true, Handlers: options.Handlers})
	go func() {
		defer close(running.done)
		read := running.client.Run(life)
		stop()
		running.err = errors.Join(notCanceled(cmd.Wait()), notCanceled(read))
	}()
	if options.Initialize == nil {
		return running, nil
	}
	if err := options.Initialize(ctx, running.call); err != nil {
		stop()
		return nil, err
	}
	return running, nil
}

// notCanceled drops the cancellation stop itself causes, which would read as
// the caller's own.
func notCanceled(err error) error {
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func pipes(cmd *exec.Cmd) (io.WriteCloser, io.ReadCloser, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	return stdin, stdout, err
}

func (r *run) exited() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (r *run) call(ctx context.Context, method string, params, result any) error {
	raw, err := r.client.Call(ctx, method, params)
	if errors.Is(err, ErrClosed) {
		// The program is ending: wait for it, to say why.
		select {
		case <-r.done:
			if r.err == nil {
				return fmt.Errorf("it exited without answering %s: %w%s", method, ErrClosed, r.stderr)
			}
			return fmt.Errorf("it exited (%w)%s", r.err, r.stderr)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err != nil || result == nil {
		return err
	}
	if err := json.Unmarshal(raw, result); err != nil {
		// Its text stays out of the error: it may hold a secret.
		return fmt.Errorf("its answer to %s, %d bytes, does not decode as %T", method, len(raw), result)
	}
	return nil
}

// tail keeps the end of what a program logs, to say why it failed.
type tail struct {
	mu   sync.Mutex
	held []byte
}

const tailBytes = 2 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.held = append(t.held, p...)
	if extra := len(t.held) - tailBytes; extra > 0 {
		t.held = bytes.Clone(t.held[extra:])
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if text := strings.TrimSpace(string(t.held)); text != "" {
		return ": " + text
	}
	return ""
}

// InheritEnv is this process's variables a program is given: those named, and
// those starting with one of prefixes.
func InheritEnv(names, prefixes []string) []string {
	var out []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if matchesEnv(name, names, prefixes) {
			out = append(out, entry)
		}
	}
	return out
}

func matchesEnv(name string, names, prefixes []string) bool {
	for _, allowed := range names {
		if name == allowed {
			return true
		}
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
