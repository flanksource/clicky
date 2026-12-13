package collection

import (
	"context"
	"slices"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// limitedDB answers a seed scan as a SourceChanged honouring SeedLimit does:
// newest first, at most the limit; and records the limits it was asked for.
type limitedDB struct {
	*fakeDB[visit]
	mu     sync.Mutex
	limits []int
}

func (d *limitedDB) sourceChanged(ctx context.Context, scope string, since time.Time) ([]visit, error) {
	rows, err := d.fakeDB.sourceChanged(ctx, scope, since)
	limit, ok := SeedLimit(ctx)
	d.mu.Lock()
	d.limits = append(d.limits, limit)
	d.mu.Unlock()
	slices.SortFunc(rows, func(a, b visit) int { return b.Updated.Compare(a.Updated) })
	if ok && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, err
}

func (d *limitedDB) seen() []int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.limits)
}

// seedVisits is a collection whose scope warms by one seed scan: nothing is
// ranked yet, so the first read seeds the ranks.
func seedVisits(h *harness, clock *fakeClock, d *limitedDB, p Prewarm) *Collection[visit] {
	return openVisits(h, clock, func(o *Options[visit]) {
		o.Prewarm, o.SourceChanged, o.QuerySource = p, d.sourceChanged, d.querySource(visitIndex)
	})
}

var _ = Describe("Seeding a scope", func() {
	ctx := context.Background()

	It("admits unchanged rows written to L1 before the first rank flush without writing another revision", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(1)
		d := &limitedDB{fakeDB: visitDB(clock, rows...)}
		c := seedVisits(h, clock, d, Prewarm{Since: 24 * time.Hour})
		key := Key{Scope: "dev", ID: rows[0].ID}
		Expect(c.Put(ctx, rows[0])).To(Succeed())
		revision, err := c.revisionL2(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Expect(c.Prewarm(ctx, key.Scope)).To(Succeed())
		Expect(c.Stats(key.Scope).Warm.Synchronous).To(Equal(1), "L2 already holds the row before the asynchronous seed")
		Eventually(func() bool { return c.Stats(key.Scope).Warm.Warming }).Should(BeFalse())
		Expect(held(c, key.Scope)).To(Equal(visitIDs(rows)))
		Expect(c.revisionL2(ctx, key)).To(Equal(revision))
		page, err := c.Query(ctx, Query[visit]{Scopes: []string{key.Scope}, Since: epoch.Add(-time.Hour)})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(Equal(rows))
		Expect(c.Stats(key.Scope).Hits.QueryL0).To(Equal(int64(1)))
	})

	DescribeTable("asks the scan for Count rows and stores only the rows inside the targets, ranking the rest",
		func(p Prewarm, ignoreLimit bool, stored, ranked int, capped bool) {
			h, clock := newHarness(), newFakeClock()
			trips := newTripStore(h.store)
			h.store = trips
			rows := manyVisits(50, epoch)
			d := &limitedDB{fakeDB: visitDB(clock, rows...)}
			c := seedVisits(h, clock, d, p)
			if ignoreLimit {
				c.opts.SourceChanged = d.fakeDB.sourceChanged
				c.source.changed = d.fakeDB.sourceChanged
			}

			Expect(c.Prewarm(ctx, "dev")).To(Succeed())
			Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())

			newest := visitIDs(rows[len(rows)-stored:])
			Expect(held(c, "dev")).To(Equal(newest))
			Expect(payloads(h.store, "dev", visitIDs(rows))).To(Equal(newest), "L2 holds the payloads of L0's rows only")
			Expect(c.Stats("dev").Warm.Paths).To(Equal(map[string]int{PathFull: stored}), "each stored row is loaded once")
			Expect(trips.trips()["APPLY v"]).To(Equal((stored + recordsPerBatch - 1) / recordsPerBatch))
			w := c.warmScopeOf("dev")
			Expect(w.isKnown()).To(BeTrue(), "the scan seeded the scope's ranks")
			w.mu.Lock()
			Expect(w.capped).To(Equal(capped))
			w.mu.Unlock()
			if !ignoreLimit {
				Expect(d.seen()).To(Equal([]int{p.Count}))
			}
			scores, err := c.scores(ctx, "dev", visitIDs(rows))
			Expect(err).NotTo(HaveOccurred())
			Expect(scores).To(HaveLen(ranked), "every scanned row is ranked, up to the ref set's 4×Count")
		},
		Entry("a scan that returns Count rows caps L0 by count", Prewarm{Count: 10}, false, 10, 10, true),
		Entry("a scan returning fewer than Count rows is the whole window", Prewarm{Count: 80}, false, 50, 50, false),
		Entry("a source ignoring the limit still stores only Count rows", Prewarm{Count: 10}, true, 10, 40, true),
	)

	It("answers a newest-first page from L0 once a limited seed capped it, and the page past it from QuerySource", func() {
		h, clock := newHarness(), newFakeClock()
		rows := manyVisits(50, epoch)
		d := &limitedDB{fakeDB: visitDB(clock, rows...)}
		c := seedVisits(h, clock, d, Prewarm{Count: 10})
		Expect(c.Prewarm(ctx, "dev")).To(Succeed())
		Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())

		top, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 5})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(top.Items)).To(Equal([]string{"v0049", "v0048", "v0047", "v0046", "v0045"}))
		_, _, queries := d.calls()
		Expect(queries).To(BeEmpty())

		past, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 8, Limit: 5})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(past.Items)).To(Equal([]string{"v0041", "v0040", "v0039", "v0038", "v0037"}))
		_, _, queries = d.calls()
		Expect(queries).To(HaveLen(1), "rows below the capped L0 come from the QuerySource")
	})

	It("leaves L0 capped in another process that warms from the ranks a limited seed left", func() {
		h, clock := newHarness(), newFakeClock()
		rows := manyVisits(50, epoch)
		d := &limitedDB{fakeDB: visitDB(clock, rows...)}
		seeder := seedVisits(h, clock, d, Prewarm{Count: 10})
		Expect(seeder.Prewarm(ctx, "dev")).To(Succeed())
		Eventually(func() bool { return seeder.Stats("dev").Warm.Warming }).Should(BeFalse())

		other := seedVisits(h, clock, d, Prewarm{Count: 10})
		Expect(other.Prewarm(ctx, "dev")).To(Succeed())
		Expect(held(other, "dev")).To(Equal(visitIDs(rows[40:])))

		past, err := other.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 8, Limit: 5})
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(past.Items)).To(Equal([]string{"v0041", "v0040", "v0039", "v0038", "v0037"}))
	})

	It("fails loudly on a source that returns one record twice", func() {
		h, clock := newHarness(), newFakeClock()
		rows := manyVisits(3, epoch)
		d := &limitedDB{fakeDB: visitDB(clock, rows...)}
		c := seedVisits(h, clock, d, Prewarm{Count: 10})
		run := &warmRun[visit]{c: c, scope: "dev", w: c.startWarmScope("dev")}

		_, err := run.storeRows(ctx, []visit{rows[0], rows[1], rows[0]}, PathFull)

		Expect(err).To(MatchError(ContainSubstring("returned dev/v0000 twice")))
	})
})
