package collection

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/tidwall/btree"
)

const (
	defaultWarmWithin      = 2 * time.Second
	defaultWarmBatch       = 100
	defaultWarmConcurrency = 2
	defaultWarmBudget      = time.Minute
)

// Prewarm keeps records in L0, outside L1's eviction policy. All keeps
// complete finite catalogs. Ranked prewarm keeps a scope's highest-ranked
// records by last_ref and stops at the first configured target.
//
// A scope warms when it is first read (or by Collection.Prewarm): its ranked
// ids are read from L2 in rank order and loaded from the cheapest path for
// each batch (L2, SourceMany or one SourceChanged scan) by measured costs.
// The ranked prefix that fits Within loads synchronously; the rest loads in
// the background, bounded by Concurrency and Budget.
//
// MinCount and MinSince make L0's size adaptive between them and Count and
// Since: L0 keeps every record within its effective age, extended to its
// effective count of the highest-ranked records inside Since, never above
// Count or Bytes. The effective size starts at the minimums. When newest-first
// pages keep reaching below L0 (growMisses in one AdaptWindow) it doubles
// toward Count and Since, loading the records it admits as a warm does; when
// no page reaches below it and none reads past the halved size for
// shrinkWindows windows, it halves toward the minimums and evicts the
// lowest-ranked. A dimension without a minimum does not adapt: with MinCount
// alone L0 keeps its effective count, with MinSince alone its effective age.
type Prewarm struct {
	// All loads a scope's retained records from L2 synchronously and keeps
	// them in L0 until explicitly removed. Use for finite catalogs, populated
	// by writes or by SourceAll. L2 TTL limits what can be recovered after a
	// restart, which SourceAll reads again.
	All bool
	// Count bounds how many records L0 holds; with MinCount, the most its
	// effective count grows to.
	Count int
	// Bytes bounds the encoded size of the records L0 holds.
	Bytes int64
	// Since drops records whose last_ref is older than now-Since; with
	// MinSince, the most its effective age grows to.
	Since time.Duration
	// ExplicitTouches updates access rank only for explicit Touch calls.
	ExplicitTouches bool
	// MinCount is the fewest highest-ranked records inside Since an adaptive
	// L0 keeps; it needs Count and is at most Count.
	MinCount int
	// MinSince is the shortest age an adaptive L0 keeps every record within;
	// it needs Since and is at most Since.
	MinSince time.Duration
	// AdaptWindow is the period an adaptive L0 counts its coverage misses and
	// tail reads over; default 5 minutes. It needs MinCount or MinSince.
	AdaptWindow time.Duration
	// Within bounds how long a scope's synchronous warm may take; default 2s.
	Within time.Duration
	// Batch is how many ids one warm or refresh read carries; default 100.
	Batch int
	// Concurrency bounds the background warm's source reads in flight;
	// default 2.
	Concurrency int
	// Budget bounds the source time a scope's background warm may spend;
	// default one minute. A target it cannot reach is reported in Stats.
	Budget time.Duration
}

func (p Prewarm) enabled() bool { return p.All || p.Count > 0 || p.Bytes > 0 || p.Since > 0 }

// adaptive reports whether L0's size adapts between minimums and targets.
func (p Prewarm) adaptive() bool { return p.MinCount > 0 || p.MinSince > 0 }

func (p Prewarm) validate() error {
	if p.Count < 0 || p.Bytes < 0 || p.Since < 0 || p.MinCount < 0 || p.MinSince < 0 || p.AdaptWindow < 0 ||
		p.Within < 0 || p.Batch < 0 || p.Concurrency < 0 || p.Budget < 0 {
		return fmt.Errorf("collection: prewarm targets and limits cannot be negative")
	}
	switch {
	case p.All && (p.Count > 0 || p.Bytes > 0 || p.Since > 0 || p.adaptive() || p.AdaptWindow > 0 || p.Within > 0 || p.Concurrency > 0 || p.Budget > 0):
		return fmt.Errorf("collection: prewarm All cannot be combined with ranked targets or warm time limits")
	case !p.enabled() && (p.Within > 0 || p.Batch > 0 || p.Concurrency > 0 || p.Budget > 0):
		return fmt.Errorf("collection: prewarm needs a Count, Bytes or Since target")
	case p.MinCount > 0 && p.MinCount > p.Count:
		return fmt.Errorf("collection: prewarm MinCount %d must be at most Count %d", p.MinCount, p.Count)
	case p.MinSince > 0 && p.MinSince > p.Since:
		return fmt.Errorf("collection: prewarm MinSince %s must be at most Since %s", p.MinSince, p.Since)
	case p.AdaptWindow > 0 && !p.adaptive():
		return fmt.Errorf("collection: prewarm AdaptWindow paces an adaptive size, which needs MinCount or MinSince")
	}
	return nil
}

func (p Prewarm) withDefaults() Prewarm {
	p.Batch = cmp.Or(p.Batch, defaultWarmBatch)
	if p.All {
		return p
	}
	p.Within = cmp.Or(p.Within, defaultWarmWithin)
	p.Concurrency = cmp.Or(p.Concurrency, defaultWarmConcurrency)
	p.Budget = cmp.Or(p.Budget, defaultWarmBudget)
	if p.adaptive() {
		p.AdaptWindow = cmp.Or(p.AdaptWindow, defaultAdaptWindow)
	}
	return p
}

// sinceFloor is the oldest last_ref Since keeps, MinInt64 without Since.
func (p Prewarm) sinceFloor(now time.Time) int64 {
	if p.Since <= 0 {
		return math.MinInt64
	}
	return now.Add(-p.Since).UnixMilli()
}

// rankKey orders L0 by (last_ref, id) ascending: its minimum is evicted first.
type rankKey struct {
	ref int64
	id  string
}

func rankLess(a, b rankKey) bool {
	return a.ref < b.ref || (a.ref == b.ref && a.id < b.id)
}

// warmScope is one scope's L0. mu guards it; never take a scopeState lock
// while holding it.
type warmScope[T any] struct {
	mu      sync.Mutex
	entries map[string]*entry[T]
	ranks   map[string]int64
	order   *btree.BTreeG[rankKey]
	bytes   int64
	// capped is set once Count or Bytes evicted or stopped a record, so L0
	// no longer holds every ranked record inside Since.
	capped bool
	// known is set once the scope's ranks are known to hold every record its
	// queries could select down to L0's floor: a SourceChanged scan seeded
	// them (here or in another process, which records the coverage it proved
	// in the scope's watermark), or the ranked candidates reached Count or
	// Bytes. Until then L0 answers no query on its own.
	known bool
	// proven is the lowest last_ref the seed's coverage proves the ranks
	// complete from, MinInt64 without a seed: L0's floor never drops below
	// it, whatever its targets admit.
	proven int64
	// outstanding are the planned ids the background warm has not loaded.
	outstanding map[string]int64
	report      WarmReport
	refresh     RefreshReport
	due         dueQueue
	// size is L0's effective size; adapt the evidence that grows and
	// shrinks it.
	size    sizing
	adapt   adaptState
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup
}

func newWarmScope[T any](parent context.Context, p Prewarm, now time.Time) *warmScope[T] {
	ctx, cancel := context.WithCancel(parent)
	return &warmScope[T]{
		entries: map[string]*entry[T]{}, ranks: map[string]int64{}, outstanding: map[string]int64{},
		order: btree.NewBTreeG(rankLess), due: newDueQueue(), ctx: ctx, cancel: cancel,
		size: initialSize(p), adapt: newAdaptState(now), proven: math.MinInt64,
	}
}

func (c *Collection[T]) warmScopeOf(scope string) *warmScope[T] {
	if !c.opts.Prewarm.enabled() {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.warm[scope]
}

// startWarmScope gives scope a fresh L0, replacing any earlier one.
func (c *Collection[T]) startWarmScope(scope string) *warmScope[T] {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.warm[scope]; old != nil {
		old.cancel()
	}
	w := newWarmScope[T](c.loops.ctx, c.opts.Prewarm, c.now())
	c.warm[scope] = w
	return w
}

func (w *warmScope[T]) get(id string) (*entry[T], bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e, ok := w.entries[id]
	return e, ok
}

func (w *warmScope[T]) holds(id string) bool {
	_, ok := w.get(id)
	return ok
}

func (c *Collection[T]) inL0(k Key) bool {
	w := c.warmScopeOf(k.Scope)
	return w != nil && w.holds(k.ID)
}

func (c *Collection[T]) l0Get(k Key) (*entry[T], bool) {
	w := c.warmScopeOf(k.Scope)
	if w == nil {
		return nil, false
	}
	return w.get(k.ID)
}

// raise lifts a held record's rank.
func (w *warmScope[T]) raise(id string, at int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if old, ok := w.ranks[id]; ok && at > old {
		w.order.Delete(rankKey{ref: old, id: id})
		w.ranks[id] = at
		w.order.Set(rankKey{ref: at, id: id})
	}
}

// put holds e at rank at (or its held rank, when that is higher) and
// schedules its refresh at due (none when zero). The caller holds w.mu.
func (w *warmScope[T]) put(id string, e *entry[T], at int64, due time.Time) {
	if old, ok := w.ranks[id]; ok {
		w.order.Delete(rankKey{ref: old, id: id})
		w.bytes -= w.entries[id].size
		at = max(at, old)
	}
	w.entries[id], w.ranks[id] = e, at
	w.order.Set(rankKey{ref: at, id: id})
	w.bytes += e.size
	delete(w.outstanding, id)
	w.due.set(id, due)
}

// remove drops a held record. The caller holds w.mu.
func (w *warmScope[T]) remove(id string) {
	at, ok := w.ranks[id]
	if !ok {
		return
	}
	w.order.Delete(rankKey{ref: at, id: id})
	w.bytes -= w.entries[id].size
	delete(w.entries, id)
	delete(w.ranks, id)
	w.due.set(id, time.Time{})
}

// evict drops the lowest-ranked records until Count and Bytes hold, every
// record is inside Since, and the effective size keeps the lowest, and
// returns them. The caller holds w.mu.
func (w *warmScope[T]) evict(p Prewarm, now time.Time) []string {
	var out []string
	floor := p.sinceFloor(now)
	for {
		lowest, ok := w.order.Min()
		if !ok {
			return out
		}
		over := (p.Count > 0 && len(w.entries) > p.Count) || (p.Bytes > 0 && w.bytes > p.Bytes)
		trim := !w.size.keeps(lowest.ref, len(w.entries)-1, now)
		if !over && !trim && lowest.ref >= floor {
			return out
		}
		w.capped = w.capped || over || trim
		w.remove(lowest.id)
		out = append(out, lowest.id)
	}
}

// admits reports whether a record ranked at would enter L0 now.
func (w *warmScope[T]) admits(at int64, p Prewarm, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if at < p.sinceFloor(now) {
		return false
	}
	room := (p.Count == 0 || len(w.entries) < p.Count) && (p.Bytes == 0 || w.bytes < p.Bytes)
	if room && w.size.keeps(at, len(w.entries), now) {
		return true
	}
	lowest, ok := w.order.Min()
	return !ok || at > lowest.ref
}

// admitsWith reports whether a record ranked at enters L0 together with
// planned records ranked above it: inside Since, and with room under Count,
// Bytes (by the mean size) and the effective size, or enough L0 records
// ranked below it to evict.
func (w *warmScope[T]) admitsWith(at int64, planned int, p Prewarm, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if at < p.sinceFloor(now) {
		return false
	}
	held := len(w.entries) + planned
	countFull := p.Count > 0 && held >= p.Count
	bytesFull := p.Bytes > 0 && w.bytes+int64(planned)*w.meanLocked() >= p.Bytes
	sizeFull := !w.size.keeps(at, held, now)
	if !countFull && !bytesFull && !sizeFull {
		return true
	}
	need := planned + 1
	if countFull {
		need = max(need, held+1-p.Count)
	}
	if sizeFull {
		need = max(need, held+1-w.size.Count)
	}
	below := 0
	w.order.Scan(func(k rankKey) bool {
		if k.ref >= at || below >= need {
			return false
		}
		below++
		return true
	})
	return below >= need
}

// floor is the lowest last_ref at and above which L0 holds every ranked
// record and the ranks are proven complete, MinInt64 when it holds all of
// them.
func (w *warmScope[T]) floor(p Prewarm, now time.Time) int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := max(p.sinceFloor(now), w.proven)
	if lowest, ok := w.order.Min(); ok && w.capped {
		f = max(f, lowest.ref+1)
	}
	for _, at := range w.outstanding {
		f = max(f, at+1)
	}
	return f
}

// isKnown reports whether the scope's ranks are known to be complete.
func (w *warmScope[T]) isKnown() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.known
}

// meanSize is the mean encoded size of the held records; 0 before any.
func (w *warmScope[T]) meanSize() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.meanLocked()
}

// meanLocked is meanSize; the caller holds w.mu.
func (w *warmScope[T]) meanLocked() int64 {
	if len(w.entries) == 0 {
		return 0
	}
	return max(1, w.bytes/int64(len(w.entries)))
}

// full reports whether L0 has reached its Count or Bytes target.
func (w *warmScope[T]) full(p Prewarm) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return (p.Count > 0 && len(w.entries) >= p.Count) || (p.Bytes > 0 && w.bytes >= p.Bytes)
}

// admit holds e in k's scope's L0 when it ranks inside the targets, and
// reports whether it is held and which records it evicted. It does nothing
// for a scope that is not prewarmed.
func (c *Collection[T]) admit(k Key, e *entry[T], at int64, dueNow bool) (bool, []string) {
	w := c.warmScopeOf(k.Scope)
	if w == nil {
		return false, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := c.now()
	var due time.Time
	if c.schedulesL0() {
		due = c.admitRefresh(w, k, e, dueNow, now)
	}
	w.put(k.ID, e, at, due)
	if c.opts.Prewarm.All {
		return true, nil
	}
	evicted := w.evict(c.opts.Prewarm, now)
	_, held := w.entries[k.ID]
	return held, evicted
}

// dropEvicted takes evicted records out of L1 and, when indexed, out of the
// scope's index: they no longer rank inside L0.
func (c *Collection[T]) dropEvicted(ctx context.Context, scope string, ids []string, indexed bool) error {
	for _, id := range ids {
		k := Key{Scope: scope, ID: id}
		if err := c.values.Del(ctx, c.key("r", k)); err != nil {
			return err
		}
		if c.source != nil {
			c.source.states.Delete(k)
		}
		if indexed {
			c.unindex(k)
		}
	}
	return nil
}

// forget takes a removed record out of its scope's L0.
func (c *Collection[T]) forget(k Key) {
	if w := c.warmScopeOf(k.Scope); w != nil {
		w.mu.Lock()
		w.remove(k.ID)
		w.mu.Unlock()
	}
	if c.source != nil {
		c.source.states.Delete(k)
	}
}

// rankOf is a record's last_ref: its ref field, its access not yet flushed,
// and the rank L0 already holds for it.
func (c *Collection[T]) rankOf(k Key, value T) int64 {
	return max(c.refAt(value), c.refs.at(k))
}

// ageOutWarm drops the L0 records whose last_ref fell behind Since, or, in an
// adaptive L0, behind its effective age past its effective count.
func (c *Collection[T]) ageOutWarm(ctx context.Context) error {
	if c.opts.Prewarm.Since <= 0 && !c.opts.Prewarm.adaptive() {
		return nil
	}
	for _, name := range c.warmScopes() {
		w := c.warmScopeOf(name)
		if w == nil {
			continue
		}
		w.mu.Lock()
		evicted := w.evict(c.opts.Prewarm, c.now())
		w.mu.Unlock()
		if err := c.dropEvicted(ctx, name, evicted, true); err != nil {
			return err
		}
	}
	return nil
}

// warmScopes are the scopes holding an L0, sorted.
func (c *Collection[T]) warmScopes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Sorted(maps.Keys(c.warm))
}

// dropWarm forgets every scope's L0 and stops their background warms.
func (c *Collection[T]) dropWarm() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, w := range c.warm {
		w.cancel()
	}
	c.warm = map[string]*warmScope[T]{}
}
