//go:build !windows

package task

import (
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/creack/pty"
	"github.com/flanksource/clicky/api"
	flanksourceContext "github.com/flanksource/commons/context"
	"github.com/flanksource/commons/logger"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/term"
)

// terminalReader plays everything a terminal receives onto a vtScreen.
type terminalReader struct {
	mu   sync.Mutex
	data []byte
}

func (r *terminalReader) read(ptmx io.Reader) {
	buf := make([]byte, 65536)
	for {
		n, err := ptmx.Read(buf)
		r.mu.Lock()
		r.data = append(r.data, buf[:n]...)
		r.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (r *terminalReader) history() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	screen := newVTScreen(60, 12)
	text := strings.NewReplacer("\x1b[?25l", "", "\x1b[?25h", "").Replace(string(r.data))
	_, _ = screen.Write([]byte(text))
	return screen.history()
}

var _ = Describe("Stdout and stderr while tasks are live", Serial, func() {
	var tm *Manager
	var tty *os.File
	var terminal *terminalReader

	BeforeEach(func() {
		ptmx, slave, err := pty.Open()
		Expect(err).NotTo(HaveOccurred())
		tty = slave
		Expect(pty.Setsize(tty, &pty.Winsize{Rows: 12, Cols: 60})).To(Succeed())
		terminal = &terminalReader{}
		go terminal.read(ptmx)

		stdout, stderr, logs := os.Stdout, os.Stderr, logger.GetOutput()
		os.Stdout, os.Stderr = tty, tty
		logger.SetOutput(tty)
		// Specs that follow must not inherit the width measured on this terminal.
		DeferCleanup(api.InvalidateTerminalSize)
		tm = newTestManager(2)
		tm.renderer = lipgloss.NewRenderer(tty)
		tm.isInteractive.Store(true)
		tm.noProgress.Store(false)
		DeferCleanup(func() {
			tm.stopRender()
			close(tm.shutdown)
			os.Stdout, os.Stderr = stdout, stderr
			logger.SetOutput(logs)
			_ = tty.Close()
			_ = ptmx.Close()
		})
	})

	start := func(name string, run func()) *Task {
		return startTask(tm, name, func(flanksourceContext.Context, *Task) (string, error) {
			run()
			return "", nil
		}).Task
	}

	expectOnce := func(history string, lines ...string) {
		GinkgoHelper()
		for _, line := range lines {
			Expect(strings.Count(history, line)).To(Equal(1), "%q in:\n%s", line, history)
		}
	}

	It("leaves stdout on a different terminal", func() {
		master, other, err := pty.Open()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(master.Close)
		DeferCleanup(other.Close)
		os.Stdout = other
		var out, stderr *os.File
		start("separate terminals", func() {
			out, stderr = os.Stdout, os.Stderr
		}).WaitFor()
		Expect(out).To(BeIdenticalTo(other))
		Expect(stderr).NotTo(BeIdenticalTo(tty))
		Expect(sameTerminal(other, tty)).To(BeFalse())
	})

	It("routes a separate descriptor for the same terminal", func() {
		out, err := os.OpenFile(tty.Name(), os.O_WRONLY, 0)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(out.Close)
		os.Stdout = out
		var captured *os.File
		start("shared terminal", func() { captured = os.Stdout }).WaitFor()
		Expect(captured).NotTo(BeIdenticalTo(out))
		Expect(os.Stdout).To(BeIdenticalTo(out))
	})

	DescribeTable("bounds terminal dimensions without wrapping", func(v viewport, want pty.Winsize) {
		resizeStream(tty, v)
		size, err := pty.GetsizeFull(tty)
		Expect(err).NotTo(HaveOccurred())
		Expect(*size).To(Equal(want))
	},
		Entry("oversized", viewport{width: math.MaxUint16 + 1, height: math.MaxUint16 + 2}, pty.Winsize{Rows: math.MaxUint16, Cols: math.MaxUint16}),
		Entry("negative", viewport{width: -1, height: 24}, pty.Winsize{Rows: 24, Cols: 0}),
		Entry("at the limits", viewport{width: math.MaxUint16, height: 0}, pty.Winsize{Rows: 0, Cols: math.MaxUint16}),
	)

	It("prints every line once above the frame and leaves no stale rows", func() {
		var printed, names []string
		var tasks []*Task
		for i := range 20 {
			names = append(names, fmt.Sprintf("task-%03d", i))
			printed = append(printed, fmt.Sprintf("stdout-%03d", i), fmt.Sprintf("stderr-%03d", i), fmt.Sprintf("child-%03d", i))
			tasks = append(tasks, start(names[i], func() {
				defer GinkgoRecover()
				Expect(term.IsTerminal(int(os.Stdout.Fd()))).To(BeTrue(), "colour and format detection must not change")
				fmt.Printf("stdout-%03d\n", i)
				fmt.Fprintf(os.Stderr, "stderr-%03d\n", i)
				child := exec.Command("echo", fmt.Sprintf("child-%03d", i))
				child.Stdout = os.Stdout
				Expect(child.Run()).To(Succeed())
				time.Sleep(60 * time.Millisecond)
			}))
		}
		for _, t := range tasks {
			t.WaitFor()
		}
		tm.stopRender()
		Expect(os.Stdout).To(BeIdenticalTo(tty))
		Expect(os.Stderr).To(BeIdenticalTo(tty))
		Eventually(terminal.history).Should(ContainSubstring("task-019"))
		// The final frame collapses finished tasks, so not every name is in it.
		history := terminal.history()
		expectOnce(history, printed...)
		for _, name := range names {
			Expect(strings.Count(history, name)).To(BeNumerically("<=", 1), "%s in:\n%s", name, history)
		}
	})

	It("hands the streams back before the last task's waiter wakes", func() {
		start("task-000", func() { fmt.Println("from-task") }).WaitFor()
		// A program may exit here without Wait: nothing may still be queued.
		Expect(os.Stdout).To(BeIdenticalTo(tty))
		Expect(tm.logSerializer.pending.Len() + tm.outputAbove.Len()).To(BeZero())
		Eventually(terminal.history).Should(ContainSubstring("from-task"))
	})

	It("passes output through once the renderer has stopped", func() {
		var kept *os.File
		start("task-000", func() { kept = os.Stdout }).WaitFor()
		tm.stopRender()
		Expect(kept).NotTo(BeIdenticalTo(tty))
		_, err := fmt.Fprintln(kept, "written-late")
		Expect(err).NotTo(HaveOccurred())
		Eventually(terminal.history).Should(ContainSubstring("written-late"))
	})

	It("does not wait for a child process that keeps the stream open", func() {
		var child *exec.Cmd
		start("task-000", func() {
			defer GinkgoRecover()
			child = exec.Command("sleep", "30")
			child.Stdout = os.Stdout
			Expect(child.Start()).To(Succeed())
		})
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			tm.awaitAll()
			tm.stopRender()
		}()
		Eventually(stopped, 5*time.Second).Should(BeClosed())
		Expect(child.Process.Kill()).To(Succeed())
		_ = child.Wait()
	})

	It("restores the real streams when a capture started mid-run ends", func() {
		start("task-000", func() {
			tm.StartCapturingOutput()
			fmt.Println("captured-line")
		}).WaitFor()
		tm.stopRender()
		tm.StopCapturingOutput()
		Expect(os.Stdout).To(BeIdenticalTo(tty))
		Eventually(terminal.history).Should(ContainSubstring("captured-line"))
	})
})
