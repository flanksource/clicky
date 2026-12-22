package task

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/flanksource/commons/logger"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Task failure logs", func() {
	var tm *Manager
	var task *Task
	var output *syncBuffer
	var logs []string

	BeforeEach(func() {
		tm = newTestManager(1)
		DeferCleanup(func() { close(tm.shutdown) })
		output = &syncBuffer{}
		tm.renderer = lipgloss.NewRenderer(output)
		tm.noColor.Store(true)
		task = newTaskAtLogLevel(tm, "remote lint", logger.Info)
		task.SetStatus(StatusRunning)
		tm.tasks = append(tm.tasks, task)

		logs = []string{"go mod download: could not read required module"}
		for i := range 36 {
			logs = append(logs, fmt.Sprintf("dependency diagnostic %02d", i))
		}
		logs = append(logs, strings.Repeat("long diagnostic ", 40)+"end of message")
		for _, line := range logs {
			task.Infof("%s", line)
		}
	})

	DescribeTable("keeps every buffered line in the final failure output", func(status Status) {
		Expect(task.Pretty().ANSI()).To(ContainSubstring("... 33 more log lines ..."))

		task.SetStatus(status)
		tm.interactiveRender(-1, true)

		lines := strings.Split(strings.TrimSpace(ansi.Strip(output.String())), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		Expect(lines[1:]).To(Equal(logs))
	},
		Entry("failed task", StatusFailed),
		Entry("failed test", StatusFAIL),
		Entry("task error", StatusERR),
	)

	It("keeps every line across plain progress ticks and task failure", func() {
		tm.PlainRender()
		task.SetStatus(StatusFailed)
		tm.PlainRender()

		Expect(output.String()).To(ContainSubstring(strings.Join(logs, "\n")))
		Expect(strings.Count(output.String(), logs[0])).To(Equal(1))
		Expect(output.String()).NotTo(ContainSubstring("more log lines"))
	})
})

var _ = Describe("Plain task log retention", func() {
	It("prints new retained lines exactly once after the buffer evicts older lines", func() {
		tm := newTestManager(1)
		DeferCleanup(func() { close(tm.shutdown) })
		output := &syncBuffer{}
		tm.renderer = lipgloss.NewRenderer(output)
		tm.noColor.Store(true)
		task := newTaskAtLogLevel(tm, "remote lint", logger.Info)
		task.getBufferedLogger().SetRetentionPolicy(logger.RetentionConfig{logger.Info: 2})
		task.SetStatus(StatusRunning)
		tm.tasks = append(tm.tasks, task)

		logs := []string{"diagnostic A", "diagnostic B", "diagnostic C"}
		task.Infof("%s", logs[0])
		task.Infof("%s", logs[1])
		tm.PlainRender()
		firstTick := output.String()
		Expect(firstTick).To(ContainSubstring(strings.Join(logs[:2], "\n")))

		task.Infof("%s", logs[2])
		task.SetStatus(StatusFailed)
		tm.PlainRender()
		failureTick := strings.TrimPrefix(output.String(), firstTick)
		Expect(failureTick).To(ContainSubstring(logs[2]))
		for _, line := range logs {
			Expect(strings.Count(output.String(), line)).To(Equal(1), line)
		}
	})
})
