package exec

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/task"
	flanksourceContext "github.com/flanksource/commons/context"
)

var _ = Describe("Exec task details", func() {
	It("freezes process duration while its attached task continues", func() {
		process := NewExec("true").WithoutShell()
		group := task.StartGroup[ExecResult]("completed process")
		release, finished := make(chan struct{}), make(chan ExecResult, 1)
		handle := group.Add("process and follow-up", func(_ flanksourceContext.Context, t *task.Task) (ExecResult, error) {
			result := *process.WithTask(t).Run().Result()
			finished <- result
			<-release
			return result, nil
		})
		DeferCleanup(func() { close(release); handle.WaitFor() })
		var result ExecResult
		Eventually(finished, 5*time.Second).Should(Receive(&result))
		Expect(result.Duration).To(BeNumerically(">", 0))
		Expect(handle.Status()).To(Equal(task.StatusRunning))
		details := task.SnapshotByID(group.ID())[1].Details.(ExecTaskDetails)
		Expect(details.Finished).NotTo(BeNil())
		Expect(details.Finished.Before(*details.Started)).To(BeFalse())
		Consistently(func() ExecTaskDetails {
			return task.SnapshotByID(group.ID())[1].Details.(ExecTaskDetails)
		}, 50*time.Millisecond).Should(Equal(details), "a finished process's details never change")
		Expect(details.Duration()).To(Equal(result.Duration))
	})

	It("derives no duration before the process starts", func() {
		Expect(ExecTaskDetails{}.Duration()).To(BeZero())
	})

	It("exposes a running process attached with WithTask", func() {
		process := NewExec("sleep 30").WithProcessGroup()
		group := task.StartGroup[ExecResult]("attached process")
		handle := group.Add("sleep", func(_ flanksourceContext.Context, t *task.Task) (ExecResult, error) {
			return *process.WithTask(t).Run().Result(), nil
		})
		DeferCleanup(func() { _ = process.KillTree(); handle.WaitFor() })
		Eventually(process.Pid, 5*time.Second).Should(BeNumerically(">", 0))
		details := task.SnapshotByID(group.ID())[1].Details
		Expect(details).To(BeAssignableToTypeOf(ExecTaskDetails{}))
		metadata := details.(ExecTaskDetails)
		Expect(metadata.PID).To(Equal(process.Pid()))
		Expect(metadata.Status).To(Equal("running"))
		Expect(metadata.Started).NotTo(BeNil())
		Expect(metadata.Finished).To(BeNil())
		Expect(metadata.ExitCode).To(Equal(-1))
		Expect(metadata.Duration()).To(BeNumerically(">", 0))
		Consistently(func() any {
			return task.SnapshotByID(group.ID())[1].Details
		}, 300*time.Millisecond).Should(Equal(details), "a running process's details carry no clock-derived value")
	})
	It("projects ExecResult output into an attached task group", func() {
		group := task.StartGroup[ExecResult]("commit", task.WithKind("gavel-commit"))
		process := NewExec("printf stdout; printf stderr >&2").WithCaptureLimit(3)
		handle := process.RunAsTask("create commit", task.WithGroup(group.Group))

		result, err := handle.GetResult()
		Expect(err).ToNot(HaveOccurred())
		Expect(result.Stdout).To(Equal("out"))
		Expect(result.Stderr).To(Equal("err"))

		snapshots := task.SnapshotByID(group.ID())
		Expect(snapshots).To(HaveLen(2))
		Expect(snapshots[1].Stdout).To(Equal("out"))
		Expect(snapshots[1].Stderr).To(Equal("err"))
		Expect(snapshots[1].StdoutOffset).To(BeEquivalentTo(3))
		Expect(snapshots[1].StderrOffset).To(BeEquivalentTo(3))
		Expect(snapshots[1].Details).ToNot(BeNil())
	})

	It("reports the working directory beside the command so it can be replayed", func() {
		workDir := GinkgoT().TempDir()
		group := task.StartGroup[ExecResult]("commit", task.WithKind("gavel-commit"))
		handle := NewExec("true", "--flag").WithoutShell().WithCwd(workDir).RunAsTask("replayable", task.WithGroup(group.Group))

		_, err := handle.GetResult()
		Expect(err).ToNot(HaveOccurred())

		details := task.SnapshotByID(group.ID())[1].Details.(ExecTaskDetails)
		Expect(details.Command).To(Equal("true"))
		Expect(details.Args).To(Equal([]string{"--flag"}))
		Expect(details.Cwd).To(Equal(workDir))
	})

	It("propagates task cancellation to the subprocess tree", func() {
		process := NewExec("sleep 30").WithProcessGroup()
		handle := process.StartAsTask("long command")
		Eventually(process.Pid, 5*time.Second).Should(BeNumerically(">", 0))

		handle.Cancel()
		Eventually(process.IsRunning, 5*time.Second).Should(BeFalse())
		Expect(handle.WaitFor().Status).To(Equal(task.StatusCancelled))
	})
})
