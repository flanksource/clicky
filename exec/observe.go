package exec

import (
	"os"
	"time"
	"unicode/utf8"

	"github.com/flanksource/clicky/exec/observe"
	gops "github.com/shirou/gopsutil/v4/process"
)

type ExecPhase = observe.Phase

const (
	ExecStart = observe.Start
	ExecExit  = observe.Exit
	TailBytes = observe.TailBytes
)

// ExecEvent describes one process start or exit (observe.Event).
type ExecEvent = observe.Event

// ObserveExec registers a process-wide observer (observe.Exec) of clicky's own
// processes and of the commands other packages report through observe.
func ObserveExec(deliver func(ExecEvent)) (release func()) { return observe.Exec(deliver) }

func publishExec(p *Process, phase ExecPhase) {
	if !observe.Active() {
		return
	}
	if phase == ExecStart {
		createdAt := processCreatedAt(p.Pid())
		p.mu.Lock()
		p.createdAt = createdAt
		p.mu.Unlock()
	}
	p.mu.RLock()
	event := ExecEvent{Phase: phase, Name: p.Cmd, Command: p.Cmd, Args: append([]string(nil), p.Args...), Dir: p.Cwd, PID: p.pid, PPID: os.Getpid(), CreatedAt: p.createdAt}
	if p.newProcessGroup && p.pid > 0 {
		event.PGID = p.pid
	}
	if p.Started != nil {
		event.StartedAt = *p.Started
	}
	if phase == ExecExit {
		event.Duration, event.Err = p.duration, p.Err
		event.ExitCode = -1
		if p.exitCode != nil {
			event.ExitCode = *p.exitCode
		}
	}
	var env []string
	if p.cmd != nil {
		event.Name = p.cmd.Path
		env = p.cmd.Env
	} else {
		env = p.environment()
	}
	p.mu.RUnlock()
	event.EnvKeys = observe.EnvKeys(env)
	if phase == ExecExit {
		p.captureOutput.mu.Lock()
		event.Stdout = observerTail(&p.captureOutput.stdout)
		event.Stderr = observerTail(&p.captureOutput.stderr)
		p.captureOutput.mu.Unlock()
	}
	observe.Publish(event)
}

// processCreatedAt is zero when pid is unknown or has already exited: a start
// observed after the child is gone has no create time left to read.
func processCreatedAt(pid int) time.Time {
	if pid <= 0 {
		return time.Time{}
	}
	proc, err := gops.NewProcess(int32(pid))
	if err != nil {
		return time.Time{}
	}
	millis, err := proc.CreateTime()
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(millis)
}

func observerTail(buffer *captureBuffer) string {
	if buffer.size == 0 {
		return ""
	}
	size := min(buffer.size, TailBytes)
	start := (buffer.start + buffer.size - size) % len(buffer.data)
	for size > 0 && !utf8.RuneStart(buffer.data[start]) {
		start = (start + 1) % len(buffer.data)
		size--
	}
	first := min(size, len(buffer.data)-start)
	if first == size {
		return string(buffer.data[start : start+size])
	}
	return string(buffer.data[start:]) + string(buffer.data[:size-first])
}
