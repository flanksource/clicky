// Package otelspans bridges rpchttp server timings to OpenTelemetry: each Track
// phase becomes a span and reported metrics become attributes on the enclosing
// span. It lives outside rpchttp so that package keeps importing only the
// standard library.
package otelspans

import (
	"context"
	"time"

	rpchttp "github.com/flanksource/clicky/rpc/http"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// TracerName names the tracer phase spans are started on.
const TracerName = "github.com/flanksource/clicky/rpc/http"

// Install registers a rpchttp.TimingsObserver that records each Track phase as a span (child of trace.SpanFromContext(ctx), using the global otel tracer provider at call time) and stamps reported metrics as attributes on the enclosing span.
func Install() (release func()) {
	return rpchttp.ObserveTimings(spanObserver{})
}

type spanObserver struct{}

func (spanObserver) StartPhase(ctx context.Context, name string) func() {
	_, span := otel.Tracer(TracerName).Start(ctx, name, trace.WithSpanKind(trace.SpanKindInternal))
	return func() { span.End() }
}

func (spanObserver) Report(ctx context.Context, metrics []rpchttp.TimingMetric) {
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return
	}
	attrs := make([]attribute.KeyValue, 0, len(metrics))
	for _, metric := range metrics {
		prefix := "timing." + metric.Name + "."
		attrs = append(attrs, attribute.Float64(prefix+"ms", float64(metric.Duration)/float64(time.Millisecond)))
		for _, counter := range metric.Counters {
			attrs = append(attrs, attribute.Int64(prefix+counter.Name, counter.Value))
		}
	}
	span.SetAttributes(attrs...)
}
