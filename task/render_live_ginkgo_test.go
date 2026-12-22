package task

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/flanksource/clicky/api"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type multilineResult string

func (m multilineResult) Pretty() api.Text { return api.Text{Content: string(m)} }

var _ = Describe("Interactive task viewport", func() {
	var tm *Manager
	var output *syncBuffer

	BeforeEach(func() {
		tm = newTestManager(1)
		DeferCleanup(func() { close(tm.shutdown) })
		output = &syncBuffer{}
		tm.renderer = lipgloss.NewRenderer(output)
		tm.isInteractive.Store(true)
		api.SetTerminalLines(12)
		api.SetTerminalWidth(80)
		DeferCleanup(api.InvalidateTerminalSize)
	})

	add := func(name string, status Status) *Task {
		addTailTask(tm, name, status)
		return tm.tasks[len(tm.tasks)-1]
	}

	It("shows the whole queue and ticks off tasks in place without erasing scrollback", func() {
		for i := range 10 {
			add(fmt.Sprintf("step-%02d", i), StatusPending)
		}
		rows := tm.interactiveRender(-1, false)
		first := output.String()
		Expect(first).To(HavePrefix(ansi.SetModeSynchronizedOutput + strings.Repeat("\n", 11) + ansi.CursorHomePosition))
		Expect(first).NotTo(ContainSubstring("\x1b[2J"))
		Expect(strings.Count(first, StatusPending.Icon())).To(Equal(10))
		Expect(rows).To(Equal(9))

		tm.tasks[0].SetStatus(StatusSuccess)
		tm.tasks[1].SetStatus(StatusRunning)
		tm.tasks[3].SetStatus(StatusFailed)
		tm.interactiveRender(rows, false)
		next := output.String()[len(first):]
		Expect(next).NotTo(ContainSubstring(ansi.CursorHomePosition))
		lines := strings.Split(ansi.Strip(next), "\n")
		Expect(lines).To(HaveLen(10))
		for i, line := range lines {
			Expect(line).To(ContainSubstring(fmt.Sprintf("%s step-%02d", tm.tasks[i].Status().Icon(), i)))
		}
	})

	It("paints the initial queue before the normal refresh interval", func() {
		for i := range 10 {
			add(fmt.Sprintf("step-%02d", i), StatusPending)
		}
		tm.noProgress.Store(false)
		tm.startRenderLoop()
		DeferCleanup(tm.stopRender)
		Eventually(output.String, 200*time.Millisecond).Should(ContainSubstring("step-09"))
	})

	It("keeps task diagnostics visible alongside captured output on a short screen", func() {
		api.SetTerminalLines(5)
		tm.capturingOutput = true
		tm.outputBuffer = []OutputEntry{{Line: "old"}, {Line: "latest"}}
		add("compile", StatusRunning).Errorf("missing generator")
		add("package", StatusPending)
		Expect(tm.interactiveRender(-1, false)).To(Equal(4))
		Expect(output.String()).To(SatisfyAll(ContainSubstring("missing generator"), ContainSubstring("package"),
			ContainSubstring("last 1 of 2 lines"), ContainSubstring("latest")))
	})

	It("keeps multiline descriptions and custom results from displacing the rest of the queue", func() {
		api.SetTerminalLines(3)
		add("compile", StatusRunning).SetDescription("working\nsecond line")
		add("custom", StatusSuccess).result = multilineResult("custom result\nmore output")
		add("package", StatusPending)
		tm.interactiveRender(-1, false)
		Expect(output.String()).To(SatisfyAll(ContainSubstring("working"), ContainSubstring("custom result"), ContainSubstring("package")))
	})

	It("summarizes the older completions and distant pending work around the active tasks", func() {
		for i := range 100 {
			add(fmt.Sprintf("done-%03d", i), StatusSuccess)
		}
		add("failed-tool", StatusFailed)
		add("compiling", StatusRunning)
		for i := range 100 {
			add(fmt.Sprintf("next-%03d", i), StatusPending)
		}
		rows := tm.interactiveRender(-1, false)
		frame := ansi.Strip(output.String())
		Expect(rows).To(Equal(11))
		Expect(frame).To(SatisfyAll(ContainSubstring("done-099"), ContainSubstring("failed-tool"),
			ContainSubstring("compiling"), ContainSubstring("next-000"), ContainSubstring("completed"), ContainSubstring("pending")))
		Expect(frame).NotTo(ContainSubstring("done-000"))
		Expect(frame).NotTo(ContainSubstring("next-099"))
	})

	It("shares spare rows between the newest logs, including multiline and wide output", func() {
		first := add("compile", StatusRunning)
		second := add("package", StatusRunning)
		for i := range 20 {
			first.Infof("compile-%02d %s", i, strings.Repeat("界", 100))
			second.Infof("details\npackage-%02d", i)
		}
		add("deploy", StatusPending)
		api.SetTerminalWidth(32)
		rows := tm.interactiveRender(-1, false)
		Expect(rows).To(Equal(11))
		frame := output.String()
		Expect(frame).To(SatisfyAll(ContainSubstring("compile-19"), ContainSubstring("package-19"), ContainSubstring("deploy")))
		Expect(frame).NotTo(ContainSubstring("compile-00"))
		Expect(strings.Count(frame, "compile-")).To(BeNumerically(">=", 4))
		Expect(strings.Count(frame, "package-")).To(BeNumerically(">=", 2))
	})

	It("expands a single log beyond five lines and contracts it on resize", func() {
		active := add("process", StatusRunning)
		for i := range 30 {
			active.Infof("item-%02d", i)
		}
		rows := tm.interactiveRender(-1, false)
		first := output.String()
		Expect(strings.Count(first, "item-")).To(BeNumerically(">=", 10))
		api.SetTerminalLines(3)
		Expect(tm.interactiveRender(rows, false)).To(Equal(2))
		Expect(output.String()[len(first):]).To(ContainSubstring("item-29"))
	})
})
