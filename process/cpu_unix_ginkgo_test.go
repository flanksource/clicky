//go:build !windows

package process

import (
	"context"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// cpuTimeSlack covers ps and /proc truncating CPU time to 10ms clock ticks,
// user and system each, at both ends of an interval.
const cpuTimeSlack = 50 * time.Millisecond

var _ = Describe("IntervalCPUPercent of a live process", func() {
	It("reads a busy process as busy over the sampled interval", func() {
		var stop atomic.Bool
		defer stop.Store(true)
		go func() {
			runtime.LockOSThread()
			for !stop.Load() {
			}
		}()

		before, first, afterFirst := bracketedSelf()
		var beforeLast, after time.Duration
		var last CPUSample
		Eventually(func() time.Duration {
			beforeLast, last, after = bracketedSelf()
			return last.Process.CPUTime - first.Process.CPUTime
		}).WithTimeout(20*time.Second).WithPolling(100*time.Millisecond).Should(BeNumerically(">=", time.Second),
			"the busy loop's CPU time never advanced a second")

		used := last.Process.CPUTime - first.Process.CPUTime
		Expect(used).To(And(
			BeNumerically(">=", beforeLast-afterFirst-cpuTimeSlack),
			BeNumerically("<=", after-before+cpuTimeSlack),
		), "CPU time read by Discover must match getrusage to the clock tick")
		percent, err := IntervalCPUPercent(&first, last)
		Expect(err).NotTo(HaveOccurred())
		Expect(percent).To(HaveValue(BeNumerically("~", used.Seconds()/last.At.Sub(first.At).Seconds()*100, 1e-9)))
	})
})

// bracketedSelf samples this process with Discover, between two readings of
// the CPU time the kernel accounts to it.
func bracketedSelf() (before time.Duration, sample CPUSample, after time.Duration) {
	GinkgoHelper()
	before = selfCPUTime()
	snapshot, err := Discover(context.Background(), SnapshotOptions{})
	Expect(err).NotTo(HaveOccurred())
	at := time.Now()
	after = selfCPUTime()
	self, found := snapshot.Get(os.Getpid())
	Expect(found).To(BeTrue())
	return before, CPUSample{Process: self, At: at}, after
}

func selfCPUTime() time.Duration {
	GinkgoHelper()
	var usage syscall.Rusage
	Expect(syscall.Getrusage(syscall.RUSAGE_SELF, &usage)).To(Succeed())
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}
