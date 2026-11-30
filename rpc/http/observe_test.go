package rpchttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type ctxMarker struct{}

type recordingObserver struct {
	mu      sync.Mutex
	events  []string
	reports [][]TimingMetric
	marks   []any
}

func (o *recordingObserver) StartPhase(_ context.Context, name string) func() {
	o.record("start " + name)
	return func() { o.record("end " + name) }
}

func (o *recordingObserver) Report(ctx context.Context, metrics []TimingMetric) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reports = append(o.reports, metrics)
	o.marks = append(o.marks, ctx.Value(ctxMarker{}))
}

func (o *recordingObserver) record(event string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, event)
}

var _ = Describe("Timings observers", func() {
	var observer *recordingObserver
	var release func()

	BeforeEach(func() {
		observer = &recordingObserver{}
		release = ObserveTimings(observer)
		DeferCleanup(func() { release() })
	})

	It("sees Track phases with and without an accumulator", func() {
		Track(context.Background(), "bare")()
		ctx, timings := WithTimings(context.Background())
		Track(ctx, "accumulated")()

		Expect(observer.events).To(Equal([]string{"start bare", "end bare", "start accumulated", "end accumulated"}))
		_, recorded := timings.Duration("accumulated")
		Expect(recorded).To(BeTrue())
	})

	It("receives the handler's metrics from TimingMiddleware with the request context", func() {
		sql := TimingMetric{Name: "sql", Duration: 3 * time.Millisecond, Counters: []TimingCounter{{Name: "queries", Value: 2}}}
		handler := TimingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			AddTiming(r.Context(), sql)
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxMarker{}, "outer"))
		handler.ServeHTTP(httptest.NewRecorder(), req)

		Expect(observer.reports).To(Equal([][]TimingMetric{{sql}}))
		Expect(observer.marks).To(Equal([]any{"outer"}))
	})

	It("stops delivering after release, and release is idempotent", func() {
		release()
		release()
		Track(context.Background(), "after")()
		_, timings := WithTimings(context.Background())
		ReportTimings(context.Background(), timings)

		Expect(observer.events).To(BeEmpty())
		Expect(observer.reports).To(BeEmpty())
	})

	It("panics on a nil observer", func() {
		Expect(func() { ObserveTimings(nil) }).To(PanicWith("timings observer must not be nil"))
	})
})
