package task

import (
	"runtime"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("silent task memory", func() {
	It("allocates the log buffer only when the context logs", func() {
		manager := newTestManager(1)
		DeferCleanup(func() { close(manager.shutdown) })
		t := manager.newTask("inspect")
		Expect(t.bufferedLogger == nil).To(BeTrue())
		t.FlanksourceContext().Logger.Infof("inspected")
		Expect(bufferedLogMessages(t)).To(Equal([]string{"inspected"}))
	})
})

func BenchmarkSilentTask(b *testing.B) {
	manager := newTestManager(1)
	defer close(manager.shutdown)
	b.ReportAllocs()
	for b.Loop() {
		manager.newTask("inspect")
	}

	var before, after runtime.MemStats
	var tasks [256]*Task
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := range tasks {
		tasks[i] = manager.newTask("inspect")
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(tasks)
	b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/float64(len(tasks)), "retained-B/task")
}
