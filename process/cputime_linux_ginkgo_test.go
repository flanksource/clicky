//go:build linux

package process

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("CPU times on linux", func() {
	const gone, alive = 41, 42
	var snapshot *Snapshot
	BeforeEach(func() {
		snapshot = NewSnapshot([]Process{{PID: gone, CPUTime: time.Second}, {PID: alive, CPUTime: time.Second}})
	})
	refine := func(err error) error {
		return snapshot.setCPUTimes(context.Background(), func(_ context.Context, pid int) (time.Duration, error) {
			if pid == gone {
				return 0, err
			}
			return 1250 * time.Millisecond, nil
		})
	}
	cpuTime := func(pid int) time.Duration {
		item, found := snapshot.Get(pid)
		Expect(found).To(BeTrue())
		return item.CPUTime
	}

	It("keeps what ps listed for a process that exits between opening and reading its stat", func() {
		child := exec.Command("sleep", "60")
		Expect(child.Start()).To(Succeed())
		stat, err := os.Open(fmt.Sprintf("/proc/%d/stat", child.Process.Pid))
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(stat.Close)
		Expect(child.Process.Kill()).To(Succeed())
		Expect(child.Wait()).NotTo(Succeed())
		_, err = io.ReadAll(stat)
		Expect(err).To(MatchError(syscall.ESRCH))

		Expect(refine(err)).To(Succeed())
		Expect([]time.Duration{cpuTime(gone), cpuTime(alive)}).To(Equal([]time.Duration{time.Second, 1250 * time.Millisecond}))
	})

	It("fails for an error that is not about an exit", func() {
		Expect(refine(errors.New("malformed stat"))).To(MatchError(ContainSubstring("read cpu time of process 41: malformed stat")))
	})
})
