package task_test

import (
	"time"

	"github.com/flanksource/clicky/task"
	commonscontext "github.com/flanksource/commons/context"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("task activity", func() {
	It("advances LastActivity when a task logs, progresses or changes status", func() {
		gate := make(chan struct{})
		var progressed, logged time.Time
		before := time.Now()
		run := task.StartTask("activity task", func(_ commonscontext.Context, current *task.Task) (bool, error) {
			current.SetProgress(1, 2)
			progressed = task.LastActivity()
			current.Infof("halfway")
			logged = task.LastActivity()
			<-gate
			return true, nil
		})
		Eventually(func() time.Time { return logged }).ShouldNot(BeZero())
		Expect(progressed).To(BeTemporally(">=", before))
		Expect(logged).To(BeTemporally(">=", progressed))
		close(gate)
		_, err := run.GetResult()
		Expect(err).NotTo(HaveOccurred())
		Expect(task.LastActivity()).To(BeTemporally(">=", logged))
	})

	It("lists a declared wait until its deadline passes or it is done", func() {
		now := time.Now()
		done := task.ExpectWait("wait until ready", now.Add(time.Minute))
		Expect(task.ExpectedWaits(now)).To(ContainElement(task.ExpectedWait{Reason: "wait until ready", Until: now.Add(time.Minute)}))
		Expect(task.ExpectedWaits(now.Add(2*time.Minute))).NotTo(ContainElement(HaveField("Reason", "wait until ready")), "past its deadline the wait is overdue, no longer expected")

		done()
		done()
		Expect(task.ExpectedWaits(now)).NotTo(ContainElement(HaveField("Reason", "wait until ready")))
		Expect(task.LastActivity()).To(BeTemporally(">=", now), "a wait that ends is activity")
	})
})
