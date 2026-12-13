package collection

import (
	"context"
	"maps"
	"slices"
	"time"

	rpchttp "github.com/flanksource/clicky/rpc/http"
)

func measure(ctx context.Context, phase string) func() {
	if _, ok := rpchttp.TimingsFromContext(ctx); !ok {
		return func() {}
	}
	start := time.Now()
	return func() {
		rpchttp.AddTiming(ctx, rpchttp.TimingMetric{Name: phase, Duration: time.Since(start)})
	}
}

// What capped a scope's L0, as WarmReport.Limit names it.
const (
	LimitCount  = "count"
	LimitBytes  = "bytes"
	LimitSince  = "since"
	LimitWithin = "within"
	LimitBudget = "budget"
	LimitSource = "source"
	// LimitSize is an adaptive L0's effective size, below Count and Since.
	LimitSize = "size"
)

// SizeReport is a scope's L0 size: its bounds, the effective size it keeps
// now, the current window's evidence and the last change. Without minimums
// the effective size is the targets and never changes.
type SizeReport struct {
	Adaptive  bool     `json:"adaptive"`
	Min       WarmSize `json:"min"`
	Max       WarmSize `json:"max"`
	Effective WarmSize `json:"effective"`
	// Window is the current adaptation window's evidence.
	Window AdaptWindowReport `json:"window"`
	// QuietWindows counts the windows closed in a row without a miss.
	QuietWindows int         `json:"quietWindows"`
	Last         *Adaptation `json:"last,omitempty"`
}

// AdaptWindowReport is one adaptation window: Hits counts the queries L0
// answered, Misses the newest-first pages and spans that reached below its
// floor; MissRate is Misses over both, 0 before any.
type AdaptWindowReport struct {
	Start    time.Time `json:"start,omitzero"`
	Hits     int       `json:"hits"`
	Misses   int       `json:"misses"`
	MissRate float64   `json:"missRate"`
}

// Adaptation is one change of an adaptive L0's effective size.
type Adaptation struct {
	// Change is grew or shrank.
	Change string    `json:"change"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
	From   WarmSize  `json:"from"`
	To     WarmSize  `json:"to"`
}

// WarmLevel is an amount of L0: records, their encoded bytes, and the oldest
// last_ref among them.
type WarmLevel struct {
	Count  int       `json:"count"`
	Bytes  int64     `json:"bytes"`
	Oldest time.Time `json:"oldest,omitzero"`
}

// WarmReport is how a scope's last warm went against its targets.
type WarmReport struct {
	Target Prewarm `json:"target"`
	// Reached is what L0 holds now.
	Reached WarmLevel `json:"reached"`
	// Projected is what the plan set out to load, and how long it estimated.
	Projected WarmLevel     `json:"projected"`
	Duration  time.Duration `json:"projectedDuration"`
	// Limit is what capped L0: count, bytes or since when a target was met,
	// within while the rest warms in the background, budget when the
	// background ran out of source time, source when a read failed.
	Limit string `json:"limit,omitempty"`
	// Synchronous is how many records the warm loaded before readers were
	// served; Paths counts the records each path loaded.
	Synchronous int            `json:"synchronous"`
	Paths       map[string]int `json:"paths,omitempty"`
	Warming     bool           `json:"warming"`
	Took        time.Duration  `json:"took"`
}

// RefreshReport is the scope's last refresh decision.
type RefreshReport struct {
	// Mode is selective or full; Selective and Full are the estimates it
	// compared.
	Mode      string        `json:"mode,omitempty"`
	Selective time.Duration `json:"selective"`
	Full      time.Duration `json:"full"`
	// Due is how many records were due; Changed how many the source changed.
	Due     int       `json:"due"`
	Changed int       `json:"changed"`
	At      time.Time `json:"at,omitzero"`
	// Skipped is set when another process held the scope's refresh lease.
	Skipped bool `json:"skipped,omitempty"`
}

// Stats is one scope's L0, warm and refresh state.
type Stats struct {
	Scope   string        `json:"scope"`
	Warm    WarmReport    `json:"warm"`
	Refresh RefreshReport `json:"refresh"`
	Costs   Costs         `json:"costs"`
	// Scheduled is how many L0 records wait for a refresh.
	Scheduled int `json:"scheduled"`
	// Hits counts how the scope's Gets and Queries were answered.
	Hits Hits `json:"hits"`
	// Size is the scope's L0 size and how it adapted.
	Size SizeReport `json:"size"`
}

// Stats reports scope's hit counters, L0 (prewarm) and refresh state; a scope
// that is not prewarmed reports only its hits and the measured costs.
func (c *Collection[T]) Stats(scope string) Stats {
	out := Stats{Scope: scope, Hits: c.hitsOf(scope)}
	if c.source != nil {
		out.Costs = c.source.costs.snapshot()
	}
	w := c.warmScopeOf(scope)
	if w == nil {
		return out
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	out.Warm = w.report
	out.Warm.Paths = cloneCounts(w.report.Paths)
	out.Warm.Reached = WarmLevel{Count: len(w.entries), Bytes: w.bytes}
	if lowest, ok := w.order.Min(); ok && (!c.opts.Prewarm.All || c.refs != nil) {
		out.Warm.Reached.Oldest = time.UnixMilli(lowest.ref)
	}
	out.Refresh = w.refresh
	out.Scheduled = len(w.due.at)
	out.Size = w.sizeReport(c.opts.Prewarm)
	return out
}

func cloneCounts(in map[string]int) map[string]int {
	if in == nil {
		return nil
	}
	return maps.Clone(in)
}

func measureWithCounters(ctx context.Context, phase string) func(map[string]int64) {
	if _, ok := rpchttp.TimingsFromContext(ctx); !ok {
		return func(map[string]int64) {}
	}
	stop := measure(ctx, phase)
	return func(counters map[string]int64) {
		stop()
		metric := rpchttp.TimingMetric{Name: phase}
		for _, name := range slices.Sorted(maps.Keys(counters)) {
			metric.Counters = append(metric.Counters, rpchttp.TimingCounter{Name: name, Value: counters[name]})
		}
		rpchttp.AddTiming(ctx, metric)
	}
}
