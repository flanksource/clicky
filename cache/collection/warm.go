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

	"golang.org/x/sync/errgroup"

	"github.com/flanksource/clicky/cache"
)

// SourceMany reads the current records of ids in scope in one batch; an id
// it does not return is gone.
type SourceMany[T any] func(ctx context.Context, scope string, ids []string) ([]T, error)

// SourceChanged reads every record of scope changed since since, in one scan;
// a zero since reads every record.
type SourceChanged[T any] func(ctx context.Context, scope string, since time.Time) ([]T, error)

// Prewarm warms scopes now, as their first read would, returning once each
// one's synchronous prefix is loaded.
func (c *Collection[T]) Prewarm(ctx context.Context, scopes ...string) error {
	if !c.opts.Prewarm.enabled() {
		return fmt.Errorf("collection %s: Prewarm needs Options.Prewarm", c.opts.Namespace)
	}
	for _, scope := range scopes {
		if _, err := c.ensure(ctx, scope); err != nil {
			return err
		}
	}
	return nil
}

// warmRun loads one scope's planned ids into L0: first every planned id L2
// holds, batch by batch, then the ones it lacks from the cheaper source.
type warmRun[T any] struct {
	c     *Collection[T]
	scope string
	w     *warmScope[T]

	mu      sync.Mutex
	l2      [][]rankKey
	missing []rankKey
	many    [][]rankKey
	scan    bool
	// seed is set when the scope's ranks are not known to be complete and a
	// SourceChanged can seed them; seedScan is the pending scan that does,
	// which runs in the background only (index set), so the query that
	// started the warm is answered by the QuerySource.
	seed     bool
	seedScan bool
	decided  bool
	did      int
	spent    time.Duration
	// reserved is the projected source time of the steps in flight.
	reserved time.Duration
	// limit is the target that capped the plan, reported once it is done.
	limit string
	// index files loaded records in the scope's index, once it is loaded.
	index bool
}

// warmStep is one unit of a warm.
type warmStep struct {
	run func(context.Context) error
	// cost is the source time the step reserves against Budget while it runs.
	cost time.Duration
}

// loadWarm warms scope from scratch and returns its L0 as index members, and
// the run when part of it is left for the background.
func (c *Collection[T]) loadWarm(ctx context.Context, scope string) (map[string]member, *warmRun[T], error) {
	w := c.startWarmScope(scope)
	run, err := c.planWarm(ctx, scope, w)
	if err != nil {
		return nil, nil, err
	}
	finish := measureWithCounters(ctx, "collection.prewarm")
	started := c.now()
	within := c.opts.Prewarm.Within
	err = run.drive(ctx, func(cost, _ time.Duration) bool { return c.now().Sub(started)+cost <= within })
	took := c.now().Sub(started)
	members := c.warmMembers(w)
	pending := err == nil && run.pending()
	w.mu.Lock()
	w.report.Synchronous, w.report.Took = len(w.entries), took
	if pending {
		w.report.Limit, w.report.Warming = LimitWithin, true
	}
	w.mu.Unlock()
	finish(map[string]int64{"records": int64(len(members))})
	if err != nil {
		return nil, nil, err
	}
	if !pending {
		return members, nil, nil
	}
	return members, run, nil
}

// rankedCandidates are scope's ranked ids inside Since (or the first 4×Count
// without Since), highest last_ref first.
func (c *Collection[T]) rankedCandidates(ctx context.Context, scope string) ([]rankKey, error) {
	p, key := c.opts.Prewarm, c.refKey(scope)
	// A seeded window promises complete results. Include pending local ranks
	// before reading L2 since an unchanged row won't be rewritten by the scan.
	var pending map[string]float64
	if c.source.changed != nil {
		pending = c.refs.unflushed(scope)
	}
	floor := p.sinceFloor(c.now())
	var ids []string
	var err error
	if p.Since > 0 {
		ids, err = c.opts.Store.ZRangeByScore(ctx, key, cache.Inclusive(float64(floor)), cache.PosInf)
	} else {
		stop := int64(-1)
		if p.Count > 0 {
			stop = int64(4*p.Count) - 1
		}
		ids, err = c.opts.Store.ZRevRange(ctx, key, 0, stop)
	}
	if err != nil {
		return nil, fmt.Errorf("collection %s: rank scope %q: %w", c.opts.Namespace, scope, err)
	}
	scores, err := c.scores(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	for id, at := range pending {
		if int64(at) >= floor {
			scores[id] = max(scores[id], int64(at))
		}
	}
	out := make([]rankKey, 0, len(scores))
	for id, at := range scores {
		out = append(out, rankKey{ref: at, id: id})
	}
	slices.SortFunc(out, func(a, b rankKey) int { return cmp.Or(cmp.Compare(b.ref, a.ref), cmp.Compare(a.id, b.id)) })
	return out, nil
}

// planTargets is the ranked prefix the targets admit, by the mean record
// size, and the target that stopped it. Before any record is sized (mean 0)
// Bytes plans nothing out: the warm stops reading L2 once it is reached.
// Count ranks reach the Count target: a seed limited to Count rows leaves
// exactly that many, with the rest of the window ranked below them. An
// adaptive size stops at the first rank it does not keep.
func planTargets(ranked []rankKey, p Prewarm, size sizing, mean int64, now time.Time) ([]rankKey, string) {
	var bytes int64
	for i := range ranked {
		switch {
		case p.Count > 0 && i == p.Count:
			return ranked[:i], LimitCount
		case p.Bytes > 0 && mean > 0 && bytes+mean > p.Bytes:
			return ranked[:i], LimitBytes
		case !size.keeps(ranked[i].ref, i, now):
			return ranked[:i], LimitSize
		}
		bytes += mean
	}
	if p.Count > 0 && len(ranked) == p.Count {
		return ranked, LimitCount
	}
	if p.Since > 0 {
		return ranked, LimitSince
	}
	return ranked, ""
}

func (c *Collection[T]) planWarm(ctx context.Context, scope string, w *warmScope[T]) (*warmRun[T], error) {
	ranked, err := c.rankedCandidates(ctx, scope)
	if err != nil {
		return nil, err
	}
	proof, err := c.seedProof(ctx, scope)
	if err != nil {
		return nil, err
	}
	p, now := c.opts.Prewarm, c.now()
	w.mu.Lock()
	size, mean := w.size, w.meanLocked()
	w.mu.Unlock()
	planned, limit := planTargets(ranked, p, size, mean, now)
	capped := limit == LimitCount || limit == LimitBytes || limit == LimitSize
	known, proven, seed := c.rankProof(proof, capped || (p.Count > 0 && len(ranked) >= p.Count), now)
	run := &warmRun[T]{c: c, scope: scope, w: w, limit: limit, seed: seed}
	for chunk := range slices.Chunk(planned, p.Batch) {
		run.l2 = append(run.l2, chunk)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.known, w.proven = known, proven
	w.report = WarmReport{Target: p, Limit: limit, Paths: map[string]int{},
		Projected: WarmLevel{Count: len(planned), Bytes: int64(len(planned)) * mean},
		Duration:  c.source.costs.projectL2(int64(len(planned)) * mean)}
	if len(planned) > 0 {
		w.report.Projected.Oldest = time.UnixMilli(planned[len(planned)-1].ref)
	}
	w.capped = capped
	for _, rk := range planned {
		w.outstanding[rk.id] = rk.ref
	}
	return run, nil
}

// rankProof decides what the scope's ranks are known to hold. With a
// SourceChanged only a seed's recorded coverage proves them, down to its
// floor (proven), and a seed is due when none proves them or the proof misses
// records the targets keep. Without one nothing can seed them: ranks that cap
// L0's targets are taken as complete, down to a recorded proof's floor.
func (c *Collection[T]) rankProof(proof *seedCoverage, capped bool, now time.Time) (known bool, proven int64, seed bool) {
	proven = math.MinInt64
	if proof != nil {
		proven = proof.floor()
	}
	if c.source.changed == nil {
		return proof != nil || capped, proven, false
	}
	return proof != nil, proven, proof == nil || !proof.covers(c.opts.Prewarm, now)
}

// drive runs steps while fits admits their projected cost; the first step
// always runs.
func (r *warmRun[T]) drive(ctx context.Context, fits func(cost, spent time.Duration) bool) error {
	for {
		step, ok := r.next(fits)
		if !ok {
			return nil
		}
		if err := step.run(ctx); err != nil {
			return err
		}
	}
}

// next takes the next step when fits admits its cost: an L2 batch, then the
// source path decision, then a scan or a SourceMany batch.
func (r *warmRun[T]) next(fits func(cost, spent time.Duration) bool) (warmStep, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	costs := &r.c.source.costs
	admit := func(cost time.Duration) bool {
		if r.did > 0 && !fits(cost, r.spent+r.reserved) {
			return false
		}
		r.did++
		return true
	}
	if len(r.l2) > 0 && r.w.full(r.c.opts.Prewarm) {
		r.dropL2()
	}
	if len(r.l2) == 0 && !r.decided {
		r.decide()
	}
	switch {
	case len(r.l2) > 0:
		batch := r.l2[0]
		if !admit(costs.projectL2(int64(len(batch)) * r.w.meanSize())) {
			return warmStep{}, false
		}
		r.l2 = r.l2[1:]
		return warmStep{run: func(ctx context.Context) error { return r.readL2(ctx, batch) }}, true
	case r.scan:
		if !admit(costs.projectScan()) {
			return warmStep{}, false
		}
		r.scan = false
		return r.reserve(warmStep{run: r.readChanged, cost: costs.projectScan()}), true
	case len(r.many) > 0:
		batch := r.many[0]
		if !admit(costs.projectMany(len(batch))) {
			return warmStep{}, false
		}
		r.many = r.many[1:]
		return r.reserve(warmStep{run: func(ctx context.Context) error { return r.readMany(ctx, batch) }, cost: costs.projectMany(len(batch))}), true
	case r.seedScan && r.index:
		if !admit(costs.projectScan()) {
			return warmStep{}, false
		}
		r.seedScan = false
		seed := func(ctx context.Context) error { _, err := r.scanWindow(ctx); return err }
		return r.reserve(warmStep{run: seed, cost: costs.projectScan()}), true
	}
	return warmStep{}, false
}

// dropL2 gives up the L2 batches left once L0 reached its Count or Bytes:
// they rank below everything loaded. The ids L2 lacked rank above them and
// still load. A full L0 makes the ranks known only where nothing can seed
// them (rankProof). The caller holds r.mu.
func (r *warmRun[T]) dropL2() {
	r.w.mu.Lock()
	defer r.w.mu.Unlock()
	for _, batch := range r.l2 {
		for _, rk := range batch {
			delete(r.w.outstanding, rk.id)
		}
	}
	r.l2 = nil
	r.w.capped = true
	r.w.known = r.w.known || r.c.source.changed == nil
	r.limit = LimitBytes
	if r.c.opts.Prewarm.Count > 0 && len(r.w.entries) >= r.c.opts.Prewarm.Count {
		r.limit = LimitCount
	}
	r.w.report.Limit = r.limit
}

// reserve counts a source step's projected cost against Budget until it
// finishes, so concurrent steps cannot overrun it. The caller holds r.mu.
func (r *warmRun[T]) reserve(step warmStep) warmStep {
	r.reserved += step.cost
	run := step.run
	step.run = func(ctx context.Context) error {
		defer func() {
			r.mu.Lock()
			r.reserved -= step.cost
			r.mu.Unlock()
		}()
		return run(ctx)
	}
	return step
}

// pending reports whether steps are left.
func (r *warmRun[T]) pending() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.l2) > 0 || !r.decided || r.scan || len(r.many) > 0 || r.seedScan
}

// decide picks how to load the ids L2 lacks: one SourceChanged scan when it
// is cheaper than SourceMany for all of them, which also seeds the ranks.
// Otherwise a scope to seed gets its own background scan. The caller holds
// r.mu.
func (r *warmRun[T]) decide() {
	r.decided = true
	if len(r.missing) > 0 {
		s := r.c.source
		path, _, _ := s.costs.choose(len(r.missing), s.many != nil, s.changed != nil)
		if path == PathFull {
			r.scan = true
			return
		}
		r.queueMany(r.missing)
	}
	r.seedScan = r.seed
}

// queueMany queues SourceMany batches for ids. The caller holds r.mu.
func (r *warmRun[T]) queueMany(ids []rankKey) {
	for chunk := range slices.Chunk(ids, r.c.opts.Prewarm.Batch) {
		r.many = append(r.many, chunk)
	}
}

func (r *warmRun[T]) readL2(ctx context.Context, batch []rankKey) error {
	c := r.c
	ids := make([]string, len(batch))
	for i, rk := range batch {
		ids[i] = rk.id
	}
	started := c.now()
	records, err := c.readScope(ctx, r.scope, ids)
	if err != nil {
		return err
	}
	if c.tracksViews() {
		if err := c.loadViews(ctx, r.scope, slices.Sorted(maps.Keys(records))); err != nil {
			return err
		}
	}
	var bytes int64
	for _, record := range records {
		bytes += record.size
	}
	c.source.costs.observeL2(c.now().Sub(started), bytes)
	var missing []rankKey
	for _, rk := range batch {
		record, ok := records[rk.id]
		if !ok {
			missing = append(missing, rk)
			continue
		}
		if err := r.load(ctx, rk.ref, record, PathL2, true); err != nil {
			return err
		}
	}
	r.mu.Lock()
	r.missing = append(r.missing, missing...)
	r.mu.Unlock()
	return nil
}

func (r *warmRun[T]) readMany(ctx context.Context, batch []rankKey) error {
	c := r.c
	ids := make([]string, len(batch))
	for i, rk := range batch {
		ids[i] = rk.id
	}
	started := c.now()
	rows, err := c.source.many(ctx, r.scope, ids)
	took := c.now().Sub(started)
	c.source.costs.observeMany(took, len(ids))
	r.spend(took)
	if err != nil {
		return fmt.Errorf("collection %s: warm %q from SourceMany: %w", c.opts.Namespace, r.scope, err)
	}
	returned, err := r.storeRows(ctx, rows, PathSelective)
	if err != nil {
		return err
	}
	var gone []string
	for _, id := range ids {
		if !returned[id] {
			gone = append(gone, id)
		}
	}
	return r.forgetRanked(ctx, gone)
}

// readChanged loads the missing ids from one SourceChanged scan of the
// prewarm window; the ids it does not return are read with SourceMany when
// there is one.
func (r *warmRun[T]) readChanged(ctx context.Context) error {
	c := r.c
	returned, err := r.scanWindow(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	var left []rankKey
	for _, rk := range r.missing {
		if !returned[rk.id] {
			left = append(left, rk)
		}
	}
	if c.source.many != nil {
		r.queueMany(left)
	}
	r.mu.Unlock()
	if c.source.many == nil {
		ids := make([]string, len(left))
		for i, rk := range left {
			ids[i] = rk.id
		}
		r.w.mu.Lock()
		for _, id := range ids {
			delete(r.w.outstanding, id)
		}
		r.w.mu.Unlock()
	}
	return nil
}

// scanWindow reads the prewarm window's highest-ranked records (SeedLimit)
// with one SourceChanged scan and stores the ones inside L0's targets,
// returning the ids it saw. The scan seeds the scope's ranks: they are
// flushed before its start and the coverage it proved (its window, and its
// lowest ref when it returned its full limit) become the scope's watermark,
// so a process that finds the watermark finds the ranks too, and knows them
// complete down to that coverage only. A scan that returned its full limit
// leaves L0 capped by count.
func (r *warmRun[T]) scanWindow(ctx context.Context) (map[string]bool, error) {
	c, p := r.c, r.c.opts.Prewarm
	var since time.Time
	if p.Since > 0 {
		since = c.now().Add(-p.Since)
	}
	started := c.now()
	rows, err := c.source.changed(withSeedLimit(ctx, p), r.scope, since)
	took := c.now().Sub(started)
	c.source.costs.observeScan(took)
	r.spend(took)
	if err != nil {
		return nil, fmt.Errorf("collection %s: warm %q from SourceChanged: %w", c.opts.Namespace, r.scope, err)
	}
	returned, err := r.storeRows(ctx, rows, PathFull)
	if err != nil {
		return nil, err
	}
	if err := c.flushTouches(ctx); err != nil {
		return nil, err
	}
	cover := c.seedCoverageOf(p, since, rows)
	if err := c.writeWatermark(ctx, r.scope, watermark{At: started.UnixMilli(), Seed: &cover}); err != nil {
		return nil, err
	}
	r.w.mu.Lock()
	r.w.known, r.w.proven = true, cover.floor()
	r.w.capped = r.w.capped || (p.Count > 0 && len(rows) >= p.Count)
	r.w.mu.Unlock()
	return returned, nil
}

// load holds a warmed record in L1 and L0, filed in the index once the scope
// is loaded, and schedules its refresh after its interval, or at once
// (dueNow) when it came from L2 and so may be stale; an immutable record is
// never scheduled.
func (r *warmRun[T]) load(ctx context.Context, at int64, record stored[T], path string, dueNow bool) error {
	c := r.c
	k := Key{Scope: r.scope, ID: c.opts.ID(record.value)}
	if path != PathL2 {
		c.reschedule(k)
	}
	e, _, err := c.hold(ctx, k, record)
	if err != nil {
		return err
	}
	held, evicted := c.admit(k, e, max(at, c.rankOf(k, record.value)), dueNow)
	r.mu.Lock()
	index := r.index
	r.mu.Unlock()
	if err := c.dropEvicted(ctx, r.scope, evicted, index); err != nil {
		return err
	}
	r.w.mu.Lock()
	r.w.report.Paths[path]++
	r.w.mu.Unlock()
	if held && index {
		c.index(k, record.value, record.revision)
	}
	return nil
}

// forgetRanked drops ids the source no longer has from the ref set.
func (r *warmRun[T]) forgetRanked(ctx context.Context, ids []string) error {
	r.w.mu.Lock()
	for _, id := range ids {
		delete(r.w.outstanding, id)
	}
	r.w.mu.Unlock()
	for _, id := range ids {
		if err := r.c.opts.Store.ZRem(ctx, r.c.refKey(r.scope), id); err != nil {
			return fmt.Errorf("collection %s: unrank %s/%s: %w", r.c.opts.Namespace, r.scope, id, err)
		}
	}
	return nil
}

func (r *warmRun[T]) spend(d time.Duration) {
	r.mu.Lock()
	r.spent += d
	r.mu.Unlock()
}

// background finishes a warm after the scope is loaded: L2 batches and the
// path decision in order, then source reads at Concurrency, until the
// scope's Budget of source time is spent.
func (c *Collection[T]) background(run *warmRun[T]) {
	run.mu.Lock()
	run.index = true
	run.mu.Unlock()
	c.goWarm(run.w, func(context.Context) (*warmRun[T], error) { return run, nil })
}

// goWarm plans a warm of w and finishes it in the background, then reports
// what limited it.
func (c *Collection[T]) goWarm(w *warmScope[T], plan func(context.Context) (*warmRun[T], error)) {
	w.running.Add(1)
	c.loops.wg.Add(1)
	go func() {
		defer c.loops.wg.Done()
		defer w.running.Done()
		started := c.now()
		run, err := plan(w.ctx)
		if err == nil {
			err = run.finish(w.ctx)
		}
		failed := err != nil && w.ctx.Err() == nil
		limit := LimitSource
		switch {
		case run == nil || failed:
		case run.pending():
			limit = LimitBudget
		default:
			limit = run.limit
		}
		w.mu.Lock()
		w.report.Warming, w.report.Took, w.report.Limit = false, w.report.Took+c.now().Sub(started), limit
		w.mu.Unlock()
		if failed {
			c.opts.OnError(err)
		}
	}()
}

func (r *warmRun[T]) finish(ctx context.Context) error {
	for r.readingL2() {
		step, ok := r.next(func(_, _ time.Duration) bool { return true })
		if !ok {
			break
		}
		if err := step.run(ctx); err != nil {
			return err
		}
	}
	budget := r.c.opts.Prewarm.Budget
	withinBudget := func(_, spent time.Duration) bool { return spent < budget }
	for ctx.Err() == nil {
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(r.c.opts.Prewarm.Concurrency)
		started := 0
		for step, ok := r.next(withinBudget); ok; step, ok = r.next(withinBudget) {
			started++
			g.Go(func() error { return step.run(gctx) })
		}
		if err := g.Wait(); err != nil || started == 0 {
			return err
		}
	}
	return ctx.Err()
}

func (r *warmRun[T]) readingL2() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.l2) > 0
}

// warmMembers files scope's L0 as index members.
func (c *Collection[T]) warmMembers(w *warmScope[T]) map[string]member {
	w.mu.Lock()
	defer w.mu.Unlock()
	members := make(map[string]member, len(w.entries))
	for _, id := range slices.Sorted(maps.Keys(w.entries)) {
		e := w.entries[id]
		m := c.member(e.value, e.revision)
		m.LastRef = max(m.LastRef, w.ranks[id])
		members[id] = m
	}
	return members
}

// warmFromL2 reads ids of a loaded, prewarmed scope from L2 into L0, ranked
// at their scores.
func (c *Collection[T]) warmFromL2(ctx context.Context, scope string, ids []string, scores map[string]int64) error {
	w := c.warmScopeOf(scope)
	if w == nil || len(ids) == 0 {
		return nil
	}
	records, err := c.readScope(ctx, scope, ids)
	if err != nil {
		return err
	}
	if err := c.loadViews(ctx, scope, ids); err != nil {
		return err
	}
	run := &warmRun[T]{c: c, scope: scope, w: w, index: true}
	for _, id := range ids {
		if record, ok := records[id]; ok {
			if err := run.load(ctx, scores[id], record, PathL2, false); err != nil {
				return err
			}
		}
	}
	return nil
}
