package collection

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"
)

const (
	defaultAdaptWindow = 5 * time.Minute
	// growMisses is how many pages reaching below L0 in one window grow it.
	growMisses = 3
	// shrinkWindows is how many windows in a row without a miss, and without
	// a read past the halved size, shrink L0.
	shrinkWindows = 3
	// maxRolls bounds the windows one roll closes after a long idle spell:
	// enough to shrink from any target to the minimums.
	maxRolls = 32 * shrinkWindows
	// noRead is a window's deepest read before any.
	noRead = math.MaxInt64
)

// What changed an adaptive L0's size, as Adaptation.Change names it.
const (
	AdaptGrew   = "grew"
	AdaptShrank = "shrank"
)

// WarmSize is an L0 size: the highest-ranked records it keeps at least, and
// the age within which it keeps every record.
type WarmSize struct {
	Count int           `json:"count"`
	Since time.Duration `json:"since"`
}

// sizing is a scope's effective L0 size.
type sizing struct {
	adaptive bool
	WarmSize
}

func initialSize(p Prewarm) sizing {
	if p.adaptive() {
		return sizing{adaptive: true, WarmSize: WarmSize{Count: p.MinCount, Since: p.MinSince}}
	}
	return sizing{WarmSize: WarmSize{Count: p.Count, Since: p.Since}}
}

// keeps reports whether the effective size keeps a record ranked at with
// position records ranked above it: among the first Count, or within Since.
// A size that does not adapt keeps every record the targets admit.
func (s sizing) keeps(at int64, position int, now time.Time) bool {
	if !s.adaptive {
		return true
	}
	return position < s.Count || (s.Since > 0 && at >= now.Add(-s.Since).UnixMilli())
}

// full reports whether s is already as large as p lets L0 be: an adaptive
// dimension at its target, or held at Count.
func (s WarmSize) full(p Prewarm, held int) bool {
	return (p.MinCount > 0 && s.Count >= p.Count) || (p.MinSince > 0 && s.Since >= p.Since) || (p.Count > 0 && held >= p.Count)
}

// grown doubles each adaptive dimension toward its target; the count grows
// from what L0 holds, which its age may have taken past the count.
func (s WarmSize) grown(p Prewarm, held int) WarmSize {
	if s.full(p, held) {
		return s
	}
	if p.MinCount > 0 {
		s.Count = min(p.Count, 2*max(s.Count, held))
	}
	if p.MinSince > 0 {
		s.Since = min(p.Since, 2*s.Since)
	}
	return s
}

// shrunk halves each adaptive dimension toward its minimum.
func (s WarmSize) shrunk(p Prewarm) WarmSize {
	if p.MinCount > 0 {
		s.Count = max(p.MinCount, s.Count/2)
	}
	if p.MinSince > 0 {
		s.Since = max(p.MinSince, s.Since/2)
	}
	return s
}

// adaptState is the evidence an adaptive L0 sizes itself by: the current
// window's hits, misses and deepest read, the deepest reads of the windows
// closed since the last change, and how many closed in a row without a miss.
type adaptState struct {
	start        time.Time
	hits, misses int
	deepest      int64
	recent       []int64
	quiet        int
	last         *Adaptation
}

func newAdaptState(now time.Time) adaptState {
	a := adaptState{recent: make([]int64, shrinkWindows)}
	a.restart(now)
	return a
}

// restart opens a fresh window at now and forgets the evidence before it.
func (a *adaptState) restart(now time.Time) {
	a.start, a.hits, a.misses, a.quiet, a.deepest = now, 0, 0, 0, noRead
	for i := range a.recent {
		a.recent[i] = noRead
	}
}

// observe counts a query's read of L0 down to needed: a hit when L0 answered
// it, else a miss when it reached below floor, L0's floor, and that floor is
// L0's size rather than Since's. It closes the elapsed windows first, and
// returns the records a shrink evicted and whether L0 grew. The caller holds
// w.mu.
func (w *warmScope[T]) observe(p Prewarm, now time.Time, needed, floor int64, hit bool) ([]string, bool) {
	evicted := w.roll(p, now)
	a := &w.adapt
	switch {
	case hit:
		a.hits++
		a.deepest = min(a.deepest, needed)
		return evicted, false
	case w.report.Warming || floor <= needed || floor <= p.sinceFloor(now):
		return evicted, false
	}
	a.misses++
	return evicted, a.misses >= growMisses && w.grow(p, now)
}

// grow doubles L0's effective size toward the targets, unless it is full,
// and marks the scope warming until the records it admits load. The caller
// holds w.mu.
func (w *warmScope[T]) grow(p Prewarm, now time.Time) bool {
	from := w.size.WarmSize
	to := from.grown(p, len(w.entries))
	if to == from {
		return false
	}
	w.size.WarmSize = to
	w.adapt.last = &Adaptation{Change: AdaptGrew, At: now, From: from, To: to,
		Reason: fmt.Sprintf("%d pages reached below L0 within %s", w.adapt.misses, p.AdaptWindow)}
	w.adapt.restart(now)
	w.report.Warming = true
	return true
}

// roll closes the windows elapsed by now, at most maxRolls of them, and
// returns the records the shrinks they caused evicted. The caller holds w.mu.
func (w *warmScope[T]) roll(p Prewarm, now time.Time) []string {
	if !p.adaptive() {
		return nil
	}
	n := int(now.Sub(w.adapt.start) / p.AdaptWindow)
	var evicted []string
	for range min(n, maxRolls) {
		evicted = append(evicted, w.closeWindow(p, now)...)
	}
	w.adapt.start = w.adapt.start.Add(time.Duration(max(n, 0)) * p.AdaptWindow)
	return evicted
}

// closeWindow files the window's deepest read, counts it quiet without a
// miss, and shrinks L0 after shrinkWindows quiet windows. The caller holds
// w.mu.
func (w *warmScope[T]) closeWindow(p Prewarm, now time.Time) []string {
	a := &w.adapt
	a.recent = append(a.recent[1:], a.deepest)
	if a.misses > 0 {
		a.quiet = 0
	} else {
		a.quiet++
	}
	a.hits, a.misses, a.deepest = 0, 0, noRead
	if a.quiet < shrinkWindows || w.report.Warming {
		return nil
	}
	return w.shrink(p, now)
}

// shrink halves L0's effective size toward the minimums when the recent
// windows read nothing the halved size would not keep, and evicts what it no
// longer keeps. The caller holds w.mu.
func (w *warmScope[T]) shrink(p Prewarm, now time.Time) []string {
	from := w.size.WarmSize
	to := from.shrunk(p)
	tail := slices.Min(w.adapt.recent)
	smaller := sizing{adaptive: true, WarmSize: to}
	if to == from || (tail != noRead && !smaller.keeps(tail, w.above(tail), now)) {
		return nil
	}
	w.size.WarmSize = to
	w.adapt.last = &Adaptation{Change: AdaptShrank, At: now, From: from, To: to,
		Reason: fmt.Sprintf("no page reached below L0 or read past the smaller size in %d windows of %s", shrinkWindows, p.AdaptWindow)}
	w.adapt.restart(w.adapt.start)
	return w.evict(p, now)
}

// above is how many L0 records rank above at. The caller holds w.mu.
func (w *warmScope[T]) above(at int64) int {
	n := 0
	w.order.Ascend(rankKey{ref: at + 1}, func(rankKey) bool { n++; return true })
	return n
}

// needed is the lowest last_ref q reads: a full newest-first page's last
// record on a sort index that is the ref, else its Since; MinInt64, every
// record, without either.
func (c *Collection[T]) needed(q Query[T], items []T) int64 {
	since := int64(math.MinInt64)
	if !q.Since.IsZero() {
		since = q.Since.UnixMilli()
	}
	if q.Desc && q.Limit > 0 && len(items) == q.Limit && c.indexes.sortIsRef() {
		return max(since, int64(c.indexes.score(items[len(items)-1])))
	}
	return since
}

// observeDepth counts q's read of L0 toward each scope's adaptive size: a hit
// when L0 answered it, else a miss in each scope whose floor q reached below,
// when a deeper L0 would answer q. A growth loads what it admits in the
// background; a shrink's evictions leave L1 and the index.
func (c *Collection[T]) observeDepth(ctx context.Context, scopes []string, cover coverage, needed int64, hit bool) error {
	p := c.opts.Prewarm
	if !p.adaptive() || (!hit && !cover.deep) {
		return nil
	}
	now := c.now()
	for _, scope := range scopes {
		w := c.warmScopeOf(scope)
		if w == nil {
			continue
		}
		w.mu.Lock()
		evicted, grew := w.observe(p, now, needed, cover.floors[scope], hit)
		w.mu.Unlock()
		if grew {
			c.growWarm(scope, w)
		}
		if err := c.dropEvicted(ctx, scope, evicted, true); err != nil {
			return err
		}
	}
	return nil
}

// adaptWarm closes the scope's elapsed adaptation windows, shrinking L0 when
// its tail went unread.
func (c *Collection[T]) adaptWarm(ctx context.Context, scope string) error {
	w := c.warmScopeOf(scope)
	if w == nil || !c.opts.Prewarm.adaptive() {
		return nil
	}
	w.mu.Lock()
	evicted := w.roll(c.opts.Prewarm, c.now())
	w.mu.Unlock()
	return c.dropEvicted(ctx, scope, evicted, true)
}

// growWarm loads the ranked records a grown L0 admits in the background, as
// a warm does: from L2 first, then the cheaper source path.
func (c *Collection[T]) growWarm(scope string, w *warmScope[T]) {
	c.goWarm(w, func(ctx context.Context) (*warmRun[T], error) { return c.planGrowth(ctx, scope, w) })
}

// planGrowth plans the ranked records the grown size admits that L0 lacks,
// and re-decides whether L0 is capped: a size that now admits every ranked
// record inside Since leaves it uncapped once they load.
func (c *Collection[T]) planGrowth(ctx context.Context, scope string, w *warmScope[T]) (*warmRun[T], error) {
	ranked, err := c.rankedCandidates(ctx, scope)
	if err != nil {
		return nil, err
	}
	p := c.opts.Prewarm
	w.mu.Lock()
	defer w.mu.Unlock()
	mean := w.meanLocked()
	planned, limit := planTargets(ranked, p, w.size, mean, c.now())
	var missing []rankKey
	for _, rk := range planned {
		if _, held := w.entries[rk.id]; !held {
			missing = append(missing, rk)
			w.outstanding[rk.id] = rk.ref
		}
	}
	run := &warmRun[T]{c: c, scope: scope, w: w, limit: limit, index: true}
	for chunk := range slices.Chunk(missing, p.Batch) {
		run.l2 = append(run.l2, chunk)
	}
	w.capped = limit == LimitCount || limit == LimitBytes || limit == LimitSize
	w.report.Limit, w.report.Projected = limit, WarmLevel{Count: len(planned), Bytes: int64(len(planned)) * mean}
	return run, nil
}

// sizeReport is the scope's adaptive size for Stats. The caller holds w.mu.
func (w *warmScope[T]) sizeReport(p Prewarm) SizeReport {
	a := w.adapt
	out := SizeReport{
		Adaptive: w.size.adaptive, Min: WarmSize{Count: p.MinCount, Since: p.MinSince},
		Max: WarmSize{Count: p.Count, Since: p.Since}, Effective: w.size.WarmSize, QuietWindows: a.quiet,
		Window: AdaptWindowReport{Start: a.start, Hits: a.hits, Misses: a.misses},
	}
	if total := a.hits + a.misses; total > 0 {
		out.Window.MissRate = float64(a.misses) / float64(total)
	}
	if a.last != nil {
		last := *a.last
		out.Last = &last
	}
	return out
}
