// Package rpchttp provides request-scoped HTTP server timing that both the RPC
// executor path and hand-written handlers can feed, emitted once as a
// Server-Timing response header by TimingMiddleware.
//
// The package deliberately imports only the standard library (not its parent
// rpc package) so business logic can call AddTiming without pulling in rpc's
// cobra/openapi dependencies and without creating an import cycle.
package rpchttp

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// timingsKey keys the request-scoped *Timings accumulator into a context.
type timingsKey struct{}

// TimingCounter is a named integer aggregated into a metric's description.
type TimingCounter struct {
	Name  string
	Value int64
	// Aggregate is how contributions combine; the zero value sums them.
	Aggregate Aggregate
}

// Aggregate combines the contributions of one counter.
type Aggregate int

const (
	// AggregateSum adds every contribution (counts, CPU time, bytes).
	AggregateSum Aggregate = iota
	// AggregateMax keeps the largest contribution (peak memory).
	AggregateMax
)

// TimingMetric is one contribution to a request-scoped server timing metric.
type TimingMetric struct {
	Name     string
	Duration time.Duration
	Counters []TimingCounter
}

type timingTotal struct {
	duration     time.Duration
	counterOrder []string
	counters     map[string]int64
	aggregates   map[string]Aggregate
}

// Timings is a request-scoped, insertion-ordered accumulator of named metrics.
type Timings struct {
	mu      sync.Mutex
	started time.Time
	order   []string
	metrics map[string]*timingTotal
	elapsed time.Duration
}

// RecordRequestSetup accounts for routing and middleware up to entry into
// a handler, excluding any phases already recorded by the middleware.
func RecordRequestSetup(ctx context.Context) {
	if t, ok := TimingsFromContext(ctx); ok && !t.started.IsZero() {
		t.add(TimingMetric{Name: "request.setup", Duration: max(0, time.Since(t.started)-t.recordedDuration())})
	}
}

// WithTimings returns a context carrying a fresh accumulator and the accumulator
// itself, so a middleware can read it back after the handler returns.
func WithTimings(ctx context.Context) (context.Context, *Timings) {
	t := &Timings{metrics: make(map[string]*timingTotal)}
	return context.WithValue(ctx, timingsKey{}, t), t
}

// TimingsFromContext returns the accumulator installed by WithTimings, if any.
func TimingsFromContext(ctx context.Context) (*Timings, bool) {
	t, ok := ctx.Value(timingsKey{}).(*Timings)
	return t, ok
}

// AddTiming aggregates a metric into the current request. It is a no-op when no
// accumulator is present, such as on the CLI path.
func AddTiming(ctx context.Context, metric TimingMetric) {
	if t, ok := TimingsFromContext(ctx); ok {
		t.add(metric)
	}
}

// Track starts a timer for the named phase and returns a stop function that
// records the elapsed time when called. Use as `defer Track(ctx, "parse")()` or
// keep the returned func to stop explicitly inside a loop. Observers registered
// with ObserveTimings see the phase start and stop even without an accumulator.
func Track(ctx context.Context, name string) func() {
	ends := startObservedPhase(ctx, name)
	start := time.Now()
	return func() {
		AddTiming(ctx, TimingMetric{Name: name, Duration: time.Since(start)})
		for _, end := range ends {
			end()
		}
	}
}

// TrackUnmeasured measures the part of a synchronous phase not already reported
// by its calls. Overlapping measurements inside the phase can reduce it to zero.
func TrackUnmeasured(ctx context.Context, name string) func() {
	t, ok := TimingsFromContext(ctx)
	if !ok {
		return func() {}
	}
	previous := t.recordedDuration()
	started := time.Now()
	return func() {
		elapsed := time.Since(started)
		t.add(TimingMetric{Name: name, Duration: max(0, elapsed-(t.recordedDuration()-previous))})
	}
}

func (t *Timings) recordedDuration() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.elapsed
}

func (t *Timings) add(metric TimingMetric) {
	t.mu.Lock()
	defer t.mu.Unlock()
	total, seen := t.metrics[metric.Name]
	if !seen {
		total = &timingTotal{counters: make(map[string]int64), aggregates: make(map[string]Aggregate)}
		t.metrics[metric.Name] = total
		t.order = append(t.order, metric.Name)
	}
	total.duration += metric.Duration
	t.elapsed += metric.Duration
	for _, counter := range metric.Counters {
		current, seen := total.counters[counter.Name]
		if !seen {
			total.counterOrder = append(total.counterOrder, counter.Name)
			total.aggregates[counter.Name] = counter.Aggregate
		}
		if total.aggregates[counter.Name] == AggregateMax {
			total.counters[counter.Name] = max(current, counter.Value)
		} else {
			total.counters[counter.Name] = current + counter.Value
		}
	}
}

// Metrics returns a snapshot of the accumulated metrics in insertion order, so
// callers outside the HTTP path (benchmarks, CLI profiling) can read durations
// and counters without parsing the header string back apart.
func (t *Timings) Metrics() []TimingMetric {
	t.mu.Lock()
	defer t.mu.Unlock()
	metrics := make([]TimingMetric, 0, len(t.order))
	for _, name := range t.order {
		total := t.metrics[name]
		metric := TimingMetric{Name: name, Duration: total.duration}
		for _, counter := range total.counterOrder {
			metric.Counters = append(metric.Counters, TimingCounter{Name: counter, Value: total.counters[counter], Aggregate: total.aggregates[counter]})
		}
		metrics = append(metrics, metric)
	}
	return metrics
}

// Counter returns the accumulated value of a named counter on a named metric,
// and whether that counter was recorded at all.
func (t *Timings) Counter(metric, counter string) (int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	total, ok := t.metrics[metric]
	if !ok {
		return 0, false
	}
	value, ok := total.counters[counter]
	return value, ok
}

// Duration returns the accumulated wall time of a named metric, and whether the
// metric was recorded at all.
func (t *Timings) Duration(metric string) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	total, ok := t.metrics[metric]
	if !ok {
		return 0, false
	}
	return total.duration, true
}

// Header renders the accumulated phases as a Server-Timing value fragment
// (`find;dur=4.1, parse;dur=6.8`), durations in milliseconds to one decimal. It
// returns an empty string when no phases were recorded.
func (t *Timings) Header() string {
	return t.header(1)
}

// ServerTiming includes total and retains nanosecond resolution for cache lookups.
func (t *Timings) ServerTiming(total time.Duration) string {
	value := formatDuration("total", total, 6)
	if phases := t.header(6); phases != "" {
		value += ", " + phases
	}
	return value
}

func (t *Timings) header(precision int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	parts := make([]string, 0, len(t.order))
	for _, name := range t.order {
		total := t.metrics[name]
		parts = append(parts, formatDuration(name, total.duration, precision)+formatDescription(total.counterDescription()))
	}
	return strings.Join(parts, ", ")
}

func (t *timingTotal) counterDescription() string {
	if len(t.counterOrder) == 0 {
		return ""
	}
	parts := make([]string, 0, len(t.counterOrder))
	for _, name := range t.counterOrder {
		parts = append(parts, name+"="+strconv.FormatInt(t.counters[name], 10))
	}
	return strings.Join(parts, " ")
}

func formatDuration(name string, d time.Duration, precision int) string {
	return fmt.Sprintf("%s;dur=%.*f", name, precision, float64(d)/float64(time.Millisecond))
}

func formatDescription(description string) string {
	if description == "" {
		return ""
	}
	description = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(description)
	return `;desc="` + description + `"`
}

// MaxRSSBytes converts getrusage's ru_maxrss to bytes for a max_rss_bytes
// counter: Linux reports KiB, Darwin and the BSDs bytes.
func MaxRSSBytes(maxrss int64) int64 {
	if runtime.GOOS == "linux" {
		return maxrss * 1024
	}
	return maxrss
}
