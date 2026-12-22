package task

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"sync"

	"github.com/flanksource/commons/logger"
	"github.com/google/uuid"
	"golang.org/x/term"
)

// liveStream stands in for os.Stdout or os.Stderr while the interactive
// renderer owns the terminal, so a bare fmt.Println prints above the live frame
// instead of moving the cursor behind the renderer's back.
//
// It is opened once and never closed: code may keep the stand-in (a logger
// built inside a task, a child process) after the renderer lets go, and what it
// writes then passes through to the real stream.
type liveStream struct {
	slot   **os.File // &os.Stdout or &os.Stderr
	real   *os.File
	input  *os.File // installed in slot
	marker []byte   // written to input to find out when it has been read empty

	mu       sync.Mutex
	owner    *Manager // receives complete lines; nil passes bytes to real
	partial  []byte
	released chan struct{}
}

// liveStreams holds the process-wide stand-ins. mu serializes taking and
// releasing them; it is acquired before Manager.mu and Manager.bufferMutex.
var liveStreams struct {
	mu     sync.Mutex
	opened []*liveStream
	failed bool
}

func openLiveStreams() ([]*liveStream, error) {
	var streams []*liveStream
	for _, slot := range []**os.File{&os.Stdout, &os.Stderr} {
		output, input, err := openStreamPair()
		if err != nil {
			return nil, err
		}
		s := &liveStream{slot: slot, input: input, marker: []byte("clicky-released-" + uuid.NewString())}
		streams = append(streams, s)
		go s.forward(output)
	}
	return streams, nil
}

func (s *liveStream) forward(output io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := output.Read(buf)
		s.deliver(buf[:n])
		if err != nil {
			return
		}
	}
}

// deliver hands complete lines to the owner. The release marker ends the
// owner's share: everything written before it is the owner's, the rest is not.
func (s *liveStream) deliver(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner == nil {
		_, _ = s.real.Write(p)
		return
	}
	s.partial = append(s.partial, p...)
	if before, after, found := bytes.Cut(s.partial, s.marker); found && len(s.marker) > 0 {
		if len(before) > 0 {
			s.owner.printAbove(before)
		}
		s.owner, s.partial = nil, nil
		_, _ = s.real.Write(after)
		close(s.released)
		return
	}
	if end := bytes.LastIndexByte(s.partial, '\n') + 1; end > 0 {
		s.owner.printAbove(s.partial[:end])
		s.partial = append([]byte(nil), s.partial[end:]...)
	}
}

// takeStreams routes only streams that can disturb the renderer's terminal.
func (tm *Manager) takeStreams() {
	liveStreams.mu.Lock()
	defer liveStreams.mu.Unlock()
	tm.mu.RLock()
	live := tm.renderState == renderRunning && tm.renderOwnsTTY
	tm.mu.RUnlock()
	if !live || liveStreams.failed {
		return
	}
	if liveStreams.opened == nil {
		opened, err := openLiveStreams()
		if err != nil {
			liveStreams.failed = true
			logger.Warnf("Direct writes to stdout and stderr will disturb the task display: %v", err)
			return
		}
		liveStreams.opened = opened
	}
	size := tm.viewport()
	for _, s := range liveStreams.opened {
		s.mu.Lock()
		target := *s.slot
		if target == s.input {
			target = s.real
		}
		if s.owner == nil && term.IsTerminal(int(target.Fd())) && sameTerminal(target, tm.renderer.Output().Writer()) {
			s.real = target
			s.owner, s.released = tm, make(chan struct{})
			resizeStream(s.input, size)
			*s.slot = s.input
		}
		s.mu.Unlock()
	}
}

// releaseStreams restores the streams and waits until everything written to the
// stand-ins is queued for the next frame. It reports whether it released any.
// With onlyIdle it leaves them in place while foreground tasks remain.
func (tm *Manager) releaseStreams(onlyIdle bool) bool {
	liveStreams.mu.Lock()
	defer liveStreams.mu.Unlock()
	var taken []*liveStream
	for _, s := range liveStreams.opened {
		s.mu.Lock()
		if s.owner == tm {
			taken = append(taken, s)
		}
		s.mu.Unlock()
	}
	if len(taken) == 0 || onlyIdle && !tm.allTasksCompleted() {
		return false
	}
	for _, s := range taken {
		// Something else, such as StartCapturingOutput, may have replaced it since.
		if *s.slot == s.input {
			*s.slot = s.real
		}
		if _, err := s.input.Write(s.marker); err != nil {
			panic(fmt.Sprintf("task: failed to release %s: %v", s.real.Name(), err))
		}
		<-s.released
	}
	return true
}

// releaseStreamsWhenIdle gives the streams back once the last foreground task
// is done, before its waiters wake: a program may print a result and exit
// without calling Wait, and output still queued for a frame would be lost.
func (tm *Manager) releaseStreamsWhenIdle() {
	if !tm.isInteractive.Load() || !tm.releaseStreams(true) {
		return
	}
	tm.mu.RLock()
	flush, stopped := tm.flushFrame, tm.renderDone
	tm.mu.RUnlock()
	done := make(chan struct{})
	select {
	case flush <- done:
		<-done
	case <-stopped:
	}
}

func resizeStreams(size viewport) {
	liveStreams.mu.Lock()
	defer liveStreams.mu.Unlock()
	for _, s := range liveStreams.opened {
		resizeStream(s.input, size)
	}
}

// underlyingStream returns the real stream when f is a stand-in the renderer no
// longer routes, and f itself otherwise.
func underlyingStream(f *os.File) *os.File {
	liveStreams.mu.Lock()
	defer liveStreams.mu.Unlock()
	for _, s := range liveStreams.opened {
		s.mu.Lock()
		owned, isInput, target := s.owner != nil, s.input == f, s.real
		s.mu.Unlock()
		if isInput && !owned {
			return target
		}
	}
	return f
}

// printAbove queues terminal output for the next tick, which prints it above
// the frame, in order with log lines bound for the same terminal.
func (tm *Manager) printAbove(p []byte) {
	tm.bufferMutex.Lock()
	defer tm.bufferMutex.Unlock()
	queue := &tm.outputAbove
	if ser := tm.logSerializer; ser != nil && ser.buffered && sameTerminal(ser.next, tm.renderer.Output().Writer()) {
		queue = &ser.pending
	}
	queue.Write(p)
	if p[len(p)-1] != '\n' {
		queue.WriteByte('\n')
	}
}

// sameTerminal reports whether both writers put bytes on the same screen, so
// their output can share one write. A wrapper around the terminal is not
// recognised; it keeps receiving its own writes.
func sameTerminal(a, b io.Writer) bool {
	if a == nil || b == nil {
		return false
	}
	fa, aIsFile := a.(*os.File)
	fb, bIsFile := b.(*os.File)
	if aIsFile && bIsFile {
		if fa == fb {
			return true
		}
		if !term.IsTerminal(int(fa.Fd())) || !term.IsTerminal(int(fb.Fd())) {
			return false
		}
		// Windows console handles share the process console and lack file IDs.
		if runtime.GOOS == "windows" {
			return true
		}
		left, errA := fa.Stat()
		right, errB := fb.Stat()
		return errA == nil && errB == nil && os.SameFile(left, right)
	}
	return reflect.TypeOf(a).Comparable() && a == b
}
