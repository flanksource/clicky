package collection

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/memory"
)

// visit ranks by Updated, which is also its sort index.
type visit struct {
	ID      string    `json:"id"`
	Team    string    `json:"team"`
	Status  string    `json:"status" index:"-"`
	Updated time.Time `json:"updated" index:"-,sort" cache:"ref"`
}

// release decides its own freshness: a final release never changes.
type release struct {
	visit
	Final bool `json:"final,omitempty"`
}

func (r release) RefreshAfter(RefreshContext) time.Duration {
	if r.Final {
		return 0
	}
	return time.Minute
}

func visits(n int) []visit {
	out := make([]visit, n)
	for i := range n {
		out[i] = visit{ID: fmt.Sprintf("v%02d", i), Team: "dev", Status: []string{"open", "shut"}[i%2], Updated: epoch.Add(time.Duration(i) * time.Minute)}
	}
	return out
}

func visitIDs(vs []visit) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.ID
	}
	return out
}

// fakeClock is the collection's time; sources advance it by their cost.
type fakeClock struct {
	mu sync.Mutex
	at time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{at: epoch.Add(time.Hour)} }

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	f.at = f.at.Add(d)
	f.mu.Unlock()
}

// fakeDB is the system of record: each read costs perID per id or perScan per
// scan of the fake clock, and SourceMany calls after the first open ones wait
// for gate.
type fakeDB[T any] struct {
	mu             sync.Mutex
	clock          *fakeClock
	id             func(T) string
	updated        func(T) time.Time
	rows           map[string]T
	perID, perScan time.Duration
	many           [][]string
	scans          []time.Time
	queries        []Query[T]
	gate           chan struct{}
	open           int
}

func newDB[T any](clock *fakeClock, id func(T) string, updated func(T) time.Time, rows ...T) *fakeDB[T] {
	d := &fakeDB[T]{clock: clock, id: id, updated: updated, rows: map[string]T{}, perID: 10 * time.Millisecond, perScan: 100 * time.Millisecond}
	for _, r := range rows {
		d.rows[id(r)] = r
	}
	return d
}

func visitDB(clock *fakeClock, rows ...visit) *fakeDB[visit] {
	return newDB(clock, func(v visit) string { return v.ID }, func(v visit) time.Time { return v.Updated }, rows...)
}

func (d *fakeDB[T]) set(row T) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.rows[d.id(row)] = row
}

func (d *fakeDB[T]) sourceMany(ctx context.Context, _ string, ids []string) ([]T, error) {
	d.mu.Lock()
	d.many = append(d.many, slices.Clone(ids))
	wait := d.gate != nil && len(d.many) > d.open
	gate := d.gate
	d.mu.Unlock()
	if wait {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	d.clock.Advance(time.Duration(len(ids)) * d.perID)
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []T
	for _, id := range ids {
		if row, ok := d.rows[id]; ok {
			out = append(out, row)
		}
	}
	return out, nil
}

func (d *fakeDB[T]) sourceChanged(_ context.Context, _ string, since time.Time) ([]T, error) {
	d.clock.Advance(d.perScan)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.scans = append(d.scans, since)
	var out []T
	for _, id := range slices.Sorted(maps.Keys(d.rows)) {
		if !d.updated(d.rows[id]).Before(since) {
			out = append(out, d.rows[id])
		}
	}
	return out, nil
}

// querySource answers newest first, filtered by exact index values, and
// counts facets by brute force.
func (d *fakeDB[T]) querySource(index func(T, string) string) QuerySource[T] {
	return func(_ context.Context, q Query[T]) (Page[T], error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.queries = append(d.queries, q)
		var all []T
		for _, row := range d.rows {
			keep := true
			for name, values := range q.Filters {
				keep = keep && slices.Contains(values, index(row, name))
			}
			if keep {
				all = append(all, row)
			}
		}
		slices.SortFunc(all, func(a, b T) int { return d.updated(b).Compare(d.updated(a)) })
		page := Page[T]{Items: window(all, q.Offset, q.Limit), Total: len(all), Counts: map[string]map[string]int{}}
		for _, facet := range q.Facets {
			page.Counts[facet] = map[string]int{}
			for _, row := range all {
				page.Counts[facet][index(row, facet)]++
			}
		}
		return page, nil
	}
}

func (d *fakeDB[T]) calls() ([][]string, []time.Time, []Query[T]) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.many), slices.Clone(d.scans), slices.Clone(d.queries)
}

// rankStore counts ZADD GT calls and record reads.
type rankStore struct {
	cache.ChangeStore
	mu    sync.Mutex
	zadds []string
	reads int
}

func (s *rankStore) ZAddGT(ctx context.Context, key string, members map[string]float64) error {
	s.mu.Lock()
	s.zadds = append(s.zadds, fmt.Sprintf("%s:%d", key, len(members)))
	s.mu.Unlock()
	return s.ChangeStore.(cache.ScoreRaiser).ZAddGT(ctx, key, members)
}

func (s *rankStore) ZMScore(ctx context.Context, key string, members []string) (map[string]float64, error) {
	return s.ChangeStore.(cache.ScoreRaiser).ZMScore(ctx, key, members)
}

func (s *rankStore) Get(ctx context.Context, key string) ([]byte, error) {
	s.count(key)
	return s.ChangeStore.Get(ctx, key)
}

func (s *rankStore) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	counted := func(yield func(string) bool) {
		for key := range keys {
			s.count(key)
			if !yield(key) {
				return
			}
		}
	}
	return s.ChangeStore.MGet(ctx, counted)
}

func (s *rankStore) count(key string) {
	if strings.Contains(key, "}:r:") {
		s.mu.Lock()
		s.reads++
		s.mu.Unlock()
	}
}

func (s *rankStore) counts() ([]string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.zadds), s.reads
}

func (s *rankStore) reset() {
	s.mu.Lock()
	s.zadds, s.reads = nil, 0
	s.mu.Unlock()
}

type visitOption func(*Options[visit])

// openVisits is one process's collection of visits over h's store, on clock,
// flushing and refreshing only when a spec asks.
func openVisits(h *harness, clock *fakeClock, opts ...visitOption) *Collection[visit] {
	o := Options[visit]{
		Namespace: "visits", ID: func(v visit) string { return v.ID }, Scope: func(v visit) string { return v.Team },
		Store: h.store, TTL: 24 * time.Hour, PollInterval: 10 * time.Millisecond,
		OnError: func(err error) { h.errors <- err }, clock: clock.Now, manual: true,
	}
	for _, opt := range opts {
		opt(&o)
	}
	c, err := New(context.Background(), o)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func prewarmed(p Prewarm, d *fakeDB[visit]) visitOption {
	return func(o *Options[visit]) {
		o.Prewarm, o.SourceMany = p, d.sourceMany
	}
}

func visitIndex(v visit, name string) string {
	if name == "status" {
		return v.Status
	}
	return ""
}

// seed writes rows to L2 and ranks them by Updated, as a writer process does.
func seed(h *harness, clock *fakeClock, rows ...visit) {
	writer := openVisits(h, clock)
	for _, r := range rows {
		Expect(writer.Put(context.Background(), r)).To(Succeed())
	}
	Expect(writer.Flush(context.Background())).To(Succeed())
}

// rankOnly ranks rows without storing them, as for records only the source
// holds.
func rankOnly(h *harness, rows ...visit) {
	scores := map[string]float64{}
	for _, r := range rows {
		scores[r.ID] = float64(r.Updated.UnixMilli())
	}
	Expect(h.store.(cache.ScoreRaiser).ZAddGT(context.Background(), "{visits}:ref:dev", scores)).To(Succeed())
}

func held[T any](c *Collection[T], scope string) []string {
	w := c.warmScopeOf(scope)
	Expect(w).NotTo(BeNil(), "scope %q is not prewarmed", scope)
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Sorted(maps.Keys(w.entries))
}

var _ = Describe("Access ranking", func() {
	ctx := context.Background()

	It("raises last_ref on a Get without writing the record, and flushes each scope's accesses in one ZADD GT", func() {
		h := newHarness()
		counted := &rankStore{ChangeStore: h.store}
		h.store = counted
		clock := newFakeClock()
		rows := visits(3)
		rows[2].Team = "qa"
		seed(h, clock, rows...)
		counted.reset()
		clock.Advance(time.Hour)
		reader := openVisits(h, clock)

		for _, k := range []Key{{"dev", "v00"}, {"dev", "v00"}, {"dev", "v01"}, {"qa", "v02"}} {
			_, err := reader.Get(ctx, k)
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(reader.Flush(ctx)).To(Succeed())

		zadds, _ := counted.counts()
		Expect(zadds).To(Equal([]string{"{visits}:ref:dev:2", "{visits}:ref:qa:1"}))
		scores, err := reader.scores(ctx, "dev", []string{"v00"})
		Expect(err).NotTo(HaveOccurred())
		Expect(scores["v00"]).To(Equal(clock.Now().UnixMilli()))
		Expect(reader.revisionL2(ctx, Key{Scope: "dev", ID: "v00"})).To(Equal(uint64(1)), "a touch is not a write")
	})

	It("keys the index schema on the ref", func() {
		set, err := buildIndexes[run](nil, nil)
		Expect(err).NotTo(HaveOccurred())
		before := set.hash
		Expect(set.declareRefs(Ref(func(r run) time.Time { return r.StartedAt }))).To(Succeed())
		Expect(set.hash).NotTo(Equal(before))
	})
})

// scoreless hides the memory store's ScoreRaiser.
type scoreless struct{ cache.ChangeStore }

var _ = DescribeTable("ranking and prewarm declarations are checked when the collection is built",
	func(opts Options[visit], want string) {
		opts.Namespace, opts.ID, opts.TTL, opts.OnError = "visits", func(v visit) string { return v.ID }, time.Hour, func(error) {}
		_, err := New(context.Background(), opts)
		Expect(err).To(MatchError(ContainSubstring(want)))
	},
	Entry("a ref on a store that cannot raise scores", Options[visit]{Store: scoreless{memoryStore()}}, "cache.ScoreRaiser"),
	Entry("a ref tag and Options.Ref", Options[visit]{Ref: Ref(func(v visit) time.Time { return v.Updated })}, "both declared"),
	Entry("a prewarm without a source to warm from", Options[visit]{Prewarm: Prewarm{Count: 10}}, "SourceMany or SourceChanged"),
	Entry("a query source without a prewarm", Options[visit]{QuerySource: func(context.Context, Query[visit]) (Page[visit], error) { return Page[visit]{}, nil }}, "needs Prewarm"),
)

var _ = Describe("Prewarm targets", func() {
	ctx := context.Background()

	DescribeTable("cap L0 at the first target reached, evicting the lowest last_ref on load, write and touch",
		func(target func(size int64) Prewarm, afterTouch []string) {
			h, clock := newHarness(), newFakeClock()
			clock.at = epoch.Add(10 * time.Minute)
			rows := visits(7)
			seed(h, clock, rows[:6]...)
			probe := openVisits(h, clock)
			payload, err := probe.encode(rows[0], 1)
			Expect(err).NotTo(HaveOccurred())
			c := openVisits(h, clock, prewarmed(target(int64(len(payload))), visitDB(clock)))

			Expect(c.Prewarm(ctx, "dev")).To(Succeed())
			Expect(held(c, "dev")).To(Equal([]string{"v03", "v04", "v05"}), "load")

			clock.Advance(time.Minute)
			Expect(c.Put(ctx, rows[6])).To(Succeed())
			Expect(held(c, "dev")).To(Equal([]string{"v04", "v05", "v06"}), "write")

			Expect(c.Touch(ctx, Key{Scope: "dev", ID: "v00"})).To(Succeed())
			Expect(held(c, "dev")).To(Equal(afterTouch), "touch")
		},
		Entry("count", func(int64) Prewarm { return Prewarm{Count: 3} }, []string{"v00", "v05", "v06"}),
		Entry("bytes", func(size int64) Prewarm { return Prewarm{Bytes: 3*size + size/2} }, []string{"v00", "v05", "v06"}),
		Entry("since", func(int64) Prewarm { return Prewarm{Since: 7 * time.Minute} }, []string{"v00", "v04", "v05", "v06"}),
	)

	It("keeps a prewarmed record when L1 evicts it, and serves it without reading L2", func() {
		h, clock := newHarness(), newFakeClock()
		counted := &rankStore{ChangeStore: h.store}
		h.store = counted
		seed(h, clock, visits(6)...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 6}, visitDB(clock)), func(o *Options[visit]) { o.Memory = memory.Options{MaxEntries: 2} })
		Expect(c.Prewarm(ctx, "dev")).To(Succeed())
		counted.reset()

		for _, id := range visitIDs(visits(6)) {
			got, err := c.Get(ctx, Key{Scope: "dev", ID: id})
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal(id))
		}

		_, reads := counted.counts()
		Expect(reads).To(BeZero())
	})

	DescribeTable("promotes a record stored before its scope warmed into L0 when it is read, and files it in the index",
		func(read func(c *Collection[visit], k Key) error) {
			h, clock := newHarness(), newFakeClock()
			rows := visits(4)
			seed(h, clock, rows[:3]...)
			c := openVisits(h, clock, prewarmed(Prewarm{Count: 5}, visitDB(clock)))
			Expect(c.Put(ctx, rows[3])).To(Succeed())
			caughtUp(c)
			Expect(c.Prewarm(ctx, "dev")).To(Succeed())
			Expect(held(c, "dev")).To(Equal([]string{"v00", "v01", "v02"}), "the warm ranks only what L2 ranked")

			Expect(read(c, Key{Scope: "dev", ID: "v03"})).To(Succeed())

			Expect(held(c, "dev")).To(Equal([]string{"v00", "v01", "v02", "v03"}))
			_, indexed := c.LastRef(Key{Scope: "dev", ID: "v03"})
			Expect(indexed).To(BeTrue())
		},
		Entry("a Get", func(c *Collection[visit], k Key) error { _, err := c.Get(ctx, k); return err }),
		Entry("a Touch", func(c *Collection[visit], k Key) error { return c.Touch(ctx, k) }),
	)
})

var _ = Describe("Adaptive prewarm", func() {
	ctx := context.Background()

	DescribeTable("loads each id from its cheapest path: L2, SourceMany, or one SourceChanged scan",
		func(perID time.Duration, many [][]string, scans int, paths map[string]int) {
			h, clock := newHarness(), newFakeClock()
			rows := visits(10)
			seed(h, clock, rows[:5]...)
			rankOnly(h, rows[5:]...)
			d := visitDB(clock, rows[5:]...)
			d.perID = perID
			c := openVisits(h, clock, prewarmed(Prewarm{Count: 10, Within: time.Minute}, d), func(o *Options[visit]) { o.SourceChanged = d.sourceChanged })
			seededElsewhere(c, "dev")
			c.source.costs.observeMany(perID, 1)
			c.source.costs.observeScan(d.perScan)

			Expect(c.Prewarm(ctx, "dev")).To(Succeed())

			gotMany, gotScans, _ := d.calls()
			Expect(gotMany).To(Equal(many))
			Expect(gotScans).To(HaveLen(scans))
			Expect(held(c, "dev")).To(Equal(visitIDs(rows)))
			Expect(c.Stats("dev").Warm.Paths).To(Equal(paths))
		},
		Entry("5 ids × 10ms < one 100ms scan: SourceMany", 10*time.Millisecond,
			[][]string{{"v09", "v08", "v07", "v06", "v05"}}, 0, map[string]int{PathL2: 5, PathSelective: 5}),
		Entry("5 ids × 50ms > one 100ms scan: SourceChanged", 50*time.Millisecond,
			[][]string(nil), 1, map[string]int{PathL2: 5, PathFull: 5}),
	)

	It("loads the ranked prefix that fits Within, answers past it from QuerySource, and warms the rest in rank order", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(10)
		rankOnly(h, rows...)
		d := visitDB(clock, rows...)
		d.perID, d.gate, d.open = 100*time.Millisecond, make(chan struct{}), 2
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 10, Batch: 2, Within: 500 * time.Millisecond, Concurrency: 1}, d),
			func(o *Options[visit]) { o.QuerySource = d.querySource(visitIndex) })

		Expect(c.Prewarm(ctx, "dev")).To(Succeed())
		Expect(c.Stats("dev").Warm.Synchronous).To(Equal(4), "2 batches of 2 × 100ms fit 500ms, a third does not")
		Expect(held(c, "dev")).To(Equal([]string{"v06", "v07", "v08", "v09"}))

		top, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(top.Items)).To(Equal([]string{"v09", "v08", "v07"}))
		_, _, queries := d.calls()
		Expect(queries).To(BeEmpty(), "the warmed prefix answers the first page")

		next, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 3, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(next.Items)).To(Equal([]string{"v06", "v05", "v04"}))
		_, _, queries = d.calls()
		Expect(queries).To(HaveLen(1))
		Expect(queries[0]).To(And(HaveField("Offset", 3), HaveField("Limit", 3)))

		close(d.gate)
		Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())
		many, _, _ := d.calls()
		Expect(many).To(Equal([][]string{{"v09", "v08"}, {"v07", "v06"}, {"v05", "v04"}, {"v03", "v02"}, {"v01", "v00"}}))
		_, err = c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 3, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		_, _, queries = d.calls()
		Expect(queries).To(HaveLen(1), "a fully warmed scope answers every page")
	})

	It("reports a target the source budget cannot reach, with its limiting factor", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(10)
		rankOnly(h, rows...)
		d := visitDB(clock, rows...)
		d.perID = 100 * time.Millisecond
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 10, Batch: 2, Within: 200 * time.Millisecond, Budget: 300 * time.Millisecond, Concurrency: 1}, d))

		Expect(c.Prewarm(ctx, "dev")).To(Succeed())

		Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())
		warm := c.Stats("dev").Warm
		Expect(warm.Limit).To(Equal(LimitBudget))
		Expect(warm.Target.Count).To(Equal(10))
		Expect(warm.Projected.Count).To(Equal(10))
		Expect(warm.Reached.Count).To(Equal(4))
	})
})

var _ = Describe("Per-record freshness", func() {
	ctx := context.Background()

	It("never refreshes an immutable record and refreshes a due one", func() {
		h, clock := newHarness(), newFakeClock()
		rows := []release{{visit: visits(2)[0], Final: true}, {visit: visits(2)[1]}}
		d := newDB(clock, func(r release) string { return r.ID }, func(r release) time.Time { return r.Updated }, rows...)
		open := func(opts ...func(*Options[release])) *Collection[release] {
			o := Options[release]{Namespace: "visits", ID: func(r release) string { return r.ID }, Scope: func(r release) string { return r.Team },
				Store: h.store, TTL: 24 * time.Hour, OnError: func(err error) { h.errors <- err }, clock: clock.Now, manual: true,
				SourceMany: d.sourceMany}
			for _, opt := range opts {
				opt(&o)
			}
			c, err := New(ctx, o)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() { _ = c.Close(context.Background()) })
			return c
		}
		writer := open(func(o *Options[release]) {
			o.SourceMany = nil
			o.Source = func(context.Context, Key) (release, error) { return release{}, ErrNotFound }
		})
		for _, r := range rows {
			Expect(writer.Put(ctx, r)).To(Succeed())
		}
		Expect(writer.Flush(ctx)).To(Succeed())
		c := open(func(o *Options[release]) { o.Prewarm = Prewarm{Count: 10} })
		Expect(c.Prewarm(ctx, "dev")).To(Succeed())

		Expect(c.refreshDue(ctx, "dev")).To(Succeed())
		updated := rows[1]
		updated.Status = "closed"
		d.set(updated)
		clock.Advance(61 * time.Second)
		Expect(c.refreshDue(ctx, "dev")).To(Succeed())

		many, _, _ := d.calls()
		Expect(many).To(Equal([][]string{{"v01"}, {"v01"}}))
		got, err := c.Get(ctx, Key{Scope: "dev", ID: "v01"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Status).To(Equal("closed"))
	})

	It("refreshes selectively until n×perID exceeds one scan, then fully", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(20)
		seed(h, clock, rows...)
		d := visitDB(clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 20}, d), func(o *Options[visit]) {
			o.SourceChanged, o.RefreshAfter = d.sourceChanged, time.Minute
		})
		seededElsewhere(c, "dev")
		c.source.costs.observeMany(d.perID, 1)
		c.source.costs.observeScan(d.perScan)
		Expect(c.Prewarm(ctx, "dev")).To(Succeed())

		Expect(c.refreshDue(ctx, "dev")).To(Succeed())
		Expect(c.Stats("dev").Refresh).To(And(HaveField("Mode", PathFull), HaveField("Due", 20)))
		w := c.warmScopeOf("dev")
		w.mu.Lock()
		for _, id := range visitIDs(rows[:5]) {
			w.due.set(id, clock.Now())
		}
		w.mu.Unlock()
		Expect(c.refreshDue(ctx, "dev")).To(Succeed())

		Expect(c.Stats("dev").Refresh).To(And(HaveField("Mode", PathSelective), HaveField("Selective", 50*time.Millisecond), HaveField("Full", 100*time.Millisecond)))
		many, scans, _ := d.calls()
		Expect(scans).To(HaveLen(1))
		Expect(many).To(HaveLen(1))
		Expect(many[0]).To(ConsistOf(visitIDs(rows[:5])))
	})

	It("refreshes a scope only in the process holding its refresh lease", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(3)
		seed(h, clock, rows...)
		d := visitDB(clock, rows...)
		fresh := func(o *Options[visit]) { o.RefreshAfter = time.Minute }
		a := openVisits(h, clock, prewarmed(Prewarm{Count: 10}, d), fresh)
		b := openVisits(h, clock, prewarmed(Prewarm{Count: 10}, d), fresh)
		Expect(a.Prewarm(ctx, "dev")).To(Succeed())
		Expect(b.Prewarm(ctx, "dev")).To(Succeed())

		Expect(a.refreshDue(ctx, "dev")).To(Succeed())
		Expect(b.refreshDue(ctx, "dev")).To(Succeed())

		many, _, _ := d.calls()
		Expect(many).To(HaveLen(1))
		Expect(b.Stats("dev").Refresh.Skipped).To(BeTrue())
	})
})

var _ = Describe("Queries past L0", func() {
	ctx := context.Background()

	It("answer inside L0 without the source, and past it from QuerySource with limit, offset and facets pushed down", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(10)
		seed(h, clock, rows...)
		d := visitDB(clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 5}, d), func(o *Options[visit]) { o.QuerySource = d.querySource(visitIndex) })

		inside, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(inside.Items)).To(Equal([]string{"v09", "v08", "v07"}))
		Expect(inside.Partial).To(BeTrue(), "L0 holds the page but not every match")
		_, _, queries := d.calls()
		Expect(queries).To(BeEmpty())

		past, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 4, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(past.Items)).To(Equal([]string{"v05", "v04", "v03"}))
		Expect(past.Total).To(Equal(10))
		counts, err := c.Counts(ctx, Query[visit]{Scopes: []string{"dev"}, Filters: map[string][]string{"status": {"open"}}}, "status")
		Expect(err).NotTo(HaveOccurred())
		Expect(counts).To(Equal(map[string]int{"open": 5, "shut": 5}))

		_, _, queries = d.calls()
		Expect(queries).To(HaveLen(2))
		Expect(queries[0]).To(And(HaveField("Offset", 4), HaveField("Limit", 3)))
		Expect(queries[1].Facets).To(Equal([]string{"status"}))
		Expect(c.Get(ctx, Key{Scope: "dev", ID: "v03"})).To(HaveField("ID", "v03"))
		Expect(held(c, "dev")).To(ContainElement("v03"), "a record read after the query enters L0, not the query's rows")
	})
})
