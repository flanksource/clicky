package task_test

import (
	"errors"
	"sync"
	"time"

	"github.com/flanksource/clicky/task"
	commonscontext "github.com/flanksource/commons/context"
	"github.com/flanksource/commons/logger"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// activityBaseline is the last activity once the clock has moved past it, so
// any later activity is strictly after it.
func activityBaseline() time.Time {
	baseline := task.LastActivity()
	for !time.Now().After(baseline) {
		time.Sleep(time.Microsecond)
	}
	return baseline
}

var _ = Describe("task activity", func() {
	runningTask := func() *task.Task {
		step := task.StartGroup[any]("activity group").StartStep("activity step")
		DeferCleanup(func() { step.Finish(nil) })
		step.Task().SetLogLevel(logger.Trace)
		return step.Task()
	}

	DescribeTable("advances LastActivity when a running task",
		func(act func(*task.Task)) {
			current := runningTask()
			baseline := activityBaseline()
			act(current)
			Expect(task.LastActivity()).To(BeTemporally(">", baseline))
		},
		Entry("progresses", func(t *task.Task) { t.SetProgress(1, 2) }),
		Entry("changes description", func(t *task.Task) { t.SetDescription("halfway") }),
		Entry("changes status", func(t *task.Task) { t.SetStatus(task.StatusWarning) }),
		Entry("is cancelled", func(t *task.Task) { t.Cancel() }),
		Entry("logs info", func(t *task.Task) { t.Infof("line") }),
		Entry("logs a warning", func(t *task.Task) { t.Warnf("line") }),
		Entry("logs an error", func(t *task.Task) { t.Errorf("line") }),
		Entry("logs through WithValues", func(t *task.Task) { t.WithValues("key", "value").Infof("line") }),
		Entry("logs through Named", func(t *task.Task) { t.Named("name").Warnf("line") }),
		Entry("logs through WithoutName", func(t *task.Task) { t.WithoutName().Infof("line") }),
		Entry("logs through WithV", func(t *task.Task) { t.WithV(logger.Info).Infof("line") }),
		Entry("logs through WithSkipReportLevel", func(t *task.Task) { t.WithSkipReportLevel(1).Infof("line") }),
		Entry("logs through its context", func(t *task.Task) { t.FlanksourceContext().Infof("line") }),
		Entry("logs through a logger derived from its context", func(t *task.Task) {
			t.FlanksourceContext().Logger.Named("name").Infof("line")
		}),
		Entry("logs through V at info", func(t *task.Task) { t.V(logger.Info).Infof("line") }),
		Entry("writes through V at info", func(t *task.Task) {
			_, err := t.V(logger.Info).WithFilter("skip").Write([]byte("skip\nline\n"))
			Expect(err).NotTo(HaveOccurred())
		}),
	)

	DescribeTable("leaves LastActivity alone when a running task",
		func(act func(*task.Task)) {
			current := runningTask()
			baseline := activityBaseline()
			act(current)
			Expect(task.LastActivity()).To(BeTemporally("==", baseline))
		},
		Entry("repeats its status", func(t *task.Task) { t.SetStatus(task.StatusRunning) }),
		Entry("logs debug", func(t *task.Task) { t.Debugf("line") }),
		Entry("logs trace", func(t *task.Task) { t.Tracef("line") }),
		Entry("logs debug through a derived logger", func(t *task.Task) { t.Named("name").Debugf("line") }),
		Entry("logs through V at debug", func(t *task.Task) { t.V(logger.Debug).Infof("line") }),
		Entry("logs a filtered line through V", func(t *task.Task) {
			t.V(logger.Info).WithFilter("skip").WithValues("key", "value").Infof("skip this")
		}),
	)

	It("counts completion as activity when the status was already set", func() {
		step := task.StartGroup[any]("activity group").StartStep("activity step")
		step.Task().SetStatus(task.StatusSuccess)
		baseline := activityBaseline()
		step.Finish(nil)
		Expect(task.LastActivity()).To(BeTemporally(">", baseline))
	})

	It("advances LastActivity when a failed attempt is retried", func() {
		var baseline time.Time
		run := task.StartTask("activity retry", func(_ commonscontext.Context, _ *task.Task) (bool, error) {
			if baseline.IsZero() {
				baseline = activityBaseline()
				return false, errors.New("temporary")
			}
			return task.LastActivity().After(baseline), nil
		}, task.WithRetryConfig(task.RetryConfig{RetryableErrors: []string{"temporary"}, MaxRetries: 1, BaseDelay: time.Millisecond, BackoffFactor: 1}))
		advanced, err := run.GetResult()
		Expect(err).NotTo(HaveOccurred())
		Expect(advanced).To(BeTrue())
	})

	It("never moves LastActivity backward under concurrent activity", func() {
		current := runningTask()
		var workers sync.WaitGroup
		regressed := make(chan time.Duration, 8)
		for range cap(regressed) {
			workers.Go(func() {
				var latest time.Time
				for range 20000 {
					current.SetProgress(1, 2)
					activity := task.LastActivity()
					if activity.Before(latest) {
						regressed <- latest.Sub(activity)
						return
					}
					latest = activity
				}
			})
		}
		workers.Wait()
		close(regressed)
		Expect(regressed).To(BeClosed())
	})

	It("lists a declared wait until its deadline passes or it is done", func() {
		now := time.Now()
		done := task.ExpectWait("wait until ready", now.Add(time.Minute))
		Expect(task.ExpectedWaits(now)).To(ContainElement(task.ExpectedWait{Reason: "wait until ready", Until: now.Add(time.Minute)}))
		Expect(task.ExpectedWaits(now.Add(2*time.Minute))).NotTo(ContainElement(HaveField("Reason", "wait until ready")), "past its deadline the wait is overdue, no longer expected")

		baseline := activityBaseline()
		done()
		ended := task.LastActivity()
		Expect(ended).To(BeTemporally(">", baseline), "a wait that ends is activity")
		Expect(task.ExpectedWaits(now)).NotTo(ContainElement(HaveField("Reason", "wait until ready")))

		activityBaseline()
		done()
		Expect(task.LastActivity()).To(BeTemporally("==", ended), "ending a wait twice is not activity")
	})
})
