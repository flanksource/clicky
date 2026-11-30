package otelspans_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	rpchttp "github.com/flanksource/clicky/rpc/http"
	"github.com/flanksource/clicky/rpc/http/otelspans"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestOtelSpans(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Server timing OpenTelemetry spans")
}

func spanNamed(spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	for _, span := range spans {
		if span.Name() == name {
			return span
		}
	}
	Fail("no span named " + name)
	return nil
}

var _ = Describe("otelspans", func() {
	var recorder *tracetest.SpanRecorder

	BeforeEach(func() {
		previous := otel.GetTracerProvider()
		recorder = tracetest.NewSpanRecorder()
		otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
		DeferCleanup(func() { otel.SetTracerProvider(previous) })
		DeferCleanup(otelspans.Install())
	})

	It("records a Track phase as a child span of the context's span", func() {
		ctx, parent := otel.Tracer("test").Start(context.Background(), "parent")
		rpchttp.Track(ctx, "parse")()
		parent.End()

		phase := spanNamed(recorder.Ended(), "parse")
		Expect(phase.Parent().SpanID()).To(Equal(parent.SpanContext().SpanID()))
		Expect(phase.SpanKind()).To(Equal(trace.SpanKindInternal))
	})

	It("stamps the request's reported metrics on the enclosing server span", func() {
		const sqlDuration = 3 * time.Millisecond
		inner := rpchttp.TimingMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			rpchttp.AddTiming(r.Context(), rpchttp.TimingMetric{Name: "sql", Duration: sqlDuration, Counters: []rpchttp.TimingCounter{{Name: "queries", Value: 2}}})
		}))
		outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, span := otel.Tracer("test").Start(r.Context(), "server", trace.WithSpanKind(trace.SpanKindServer))
			defer span.End()
			inner.ServeHTTP(w, r.WithContext(ctx))
		})
		outer.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

		attrs := attribute.NewSet(spanNamed(recorder.Ended(), "server").Attributes()...)
		queries, ok := attrs.Value("timing.sql.queries")
		Expect(ok).To(BeTrue())
		Expect(queries.AsInt64()).To(Equal(int64(2)))
		ms, ok := attrs.Value("timing.sql.ms")
		Expect(ok).To(BeTrue())
		Expect(ms.AsFloat64()).To(Equal(3.0))
	})
})
