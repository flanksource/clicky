package collection

import (
	"context"
	"math"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// seededElsewhere records in scope's watermark that another process's seed
// proved every record ranked, as a scope a SourceChanged already seeded.
func seededElsewhere(c *Collection[visit], scope string) {
	cover := seedCoverage{Schema: c.indexes.hash, Since: math.MinInt64}
	Expect(c.writeWatermark(context.Background(), scope, watermark{At: c.now().UnixMilli(), Seed: &cover})).To(Succeed())
}

var _ = Describe("Seed coverage across restarts", func() {
	ctx := context.Background()
	const day = 24 * time.Hour

	DescribeTable("a reader never answers past what an earlier seed proved, and reseeds the window its bounds need",
		func(rows []visit, seeder, reader Prewarm, q func(now time.Time) Query[visit], want []string, limits []int) {
			h, clock := newHarness(), newFakeClock()
			d := &limitedDB{fakeDB: visitDB(clock, rows...)}
			a := seedVisits(h, clock, d, seeder)
			Expect(a.Prewarm(ctx, "dev")).To(Succeed())
			Eventually(func() bool { return a.Stats("dev").Warm.Warming }).Should(BeFalse())
			Expect(a.Close(ctx)).To(Succeed())

			b := seedVisits(h, clock, d, reader)
			Expect(b.Prewarm(ctx, "dev")).To(Succeed())
			page, err := b.Query(ctx, q(clock.Now()))
			Expect(err).NotTo(HaveOccurred())
			Expect(visitIDs(page.Items)).To(Equal(want), "the page is whole, from L0 or the QuerySource")

			Eventually(func() bool { return b.Stats("dev").Warm.Warming }).Should(BeFalse())
			Expect(d.seen()).To(Equal(limits), "the reader reseeds the window its bounds need")
			before := sourceQueries(d.fakeDB)
			again, err := b.Query(ctx, q(clock.Now()))
			Expect(err).NotTo(HaveOccurred())
			Expect(visitIDs(again.Items)).To(Equal(want))
			Expect(sourceQueries(d.fakeDB)).To(Equal(before), "the reseeded L0 answers the page")
		},
		Entry("a seed of the last day, reopened with a 30-day window",
			agedVisits(70, 30*time.Minute, 2*time.Hour),
			Prewarm{Count: 50, Since: day}, Prewarm{MinCount: 20, Count: 50, MinSince: day, Since: month},
			func(now time.Time) Query[visit] {
				return Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 15, Since: now.Add(-7 * day)}
			},
			visitIDs(agedVisits(15, 30*time.Minute, 2*time.Hour)), []int{50, 50}),
		Entry("a seed capped at Count, reopened with a larger Count",
			manyVisits(50, epoch), Prewarm{Count: 10}, Prewarm{Count: 20},
			func(time.Time) Query[visit] {
				return Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 8, Limit: 5}
			},
			[]string{"v0041", "v0040", "v0039", "v0038", "v0037"}, []int{10, 20}),
	)

	It("never replays a prewarmed process's snapshot, which files only its L0, as a whole scope", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(6)
		seed(h, clock, rows...)
		snapshots := func(o *Options[visit]) { o.Snapshot = SnapshotPolicy{Every: 1} }
		warm := openVisits(h, clock, prewarmed(Prewarm{Count: 3}, visitDB(clock, rows...)), snapshots)
		Expect(warm.Prewarm(ctx, "dev")).To(Succeed())
		Expect(held(warm, "dev")).To(HaveLen(3))

		plain := openVisits(h, clock, snapshots)
		page, err := plain.Query(ctx, Query[visit]{Scopes: []string{"dev"}})

		Expect(err).NotTo(HaveOccurred())
		Expect(page.Total).To(Equal(len(rows)), "a process without Prewarm rebuilds the scope from every record")
	})

	now := newFakeClock().Now()
	at := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	DescribeTable("a seed's coverage covers a reader's bounds only when it proves every record they keep",
		func(seed seedCoverage, p Prewarm, covers bool) {
			Expect(seed.covers(p, now)).To(Equal(covers))
		},
		Entry("the same window", seedCoverage{Since: at(day)}, Prewarm{Count: 50, Since: day}, true),
		Entry("a wider window", seedCoverage{Since: at(day)}, Prewarm{Count: 50, Since: month}, false),
		Entry("an unbounded window", seedCoverage{Since: at(day)}, Prewarm{Count: 50}, false),
		Entry("a seed of every record", seedCoverage{Since: math.MinInt64}, Prewarm{Count: 50, Since: month}, true),
		Entry("a capped seed of at least Count", seedCoverage{Since: at(day), Capped: true, Limit: 50, Floor: at(time.Hour)}, Prewarm{Count: 20, Since: month}, true),
		Entry("a capped seed of fewer than Count", seedCoverage{Since: at(day), Capped: true, Limit: 10, Floor: at(time.Hour)}, Prewarm{Count: 20, Since: day}, false),
		Entry("a capped seed and a reader without Count", seedCoverage{Since: at(day), Capped: true, Limit: 10, Floor: at(time.Hour)}, Prewarm{Since: day}, false),
	)
})
