package collection

import (
	"context"
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const month = 30 * 24 * time.Hour

// agedVisits are n visits, v00 updated newest before a new fake clock's now
// and each next one step older.
func agedVisits(n int, newest, step time.Duration) []visit {
	now := newFakeClock().Now()
	out := make([]visit, n)
	for i := range n {
		out[i] = visit{ID: fmt.Sprintf("v%02d", i), Team: "dev", Status: "open", Updated: now.Add(-newest - time.Duration(i)*step)}
	}
	return out
}

// adaptive is a prewarmed collection over rows a writer stored, answering
// past L0 from a QuerySource.
func adaptive(p Prewarm, rows []visit) (*Collection[visit], *fakeClock, *fakeDB[visit]) {
	h, clock := newHarness(), newFakeClock()
	seed(h, clock, rows...)
	d := visitDB(clock, rows...)
	c := openVisits(h, clock, prewarmed(p, d), func(o *Options[visit]) { o.QuerySource = d.querySource(visitIndex) })
	Expect(c.Prewarm(context.Background(), "dev")).To(Succeed())
	return c, clock, d
}

// newest reads the newest-first page of limit records.
func newest(c *Collection[visit], limit int) {
	_, err := c.Query(context.Background(), Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: limit})
	Expect(err).NotTo(HaveOccurred())
}

// missThenWarm reads three pages of limit records, which reach below L0, and
// waits for the growth they cause to load.
func missThenWarm(c *Collection[visit], limit int) {
	for range growMisses {
		newest(c, limit)
	}
	Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())
}

// closeWindows advances the clock by n adaptation windows of a minute,
// reading before each the newest pages of limits.
func closeWindows(c *Collection[visit], clock *fakeClock, n int, limits ...int) {
	for range n {
		for _, limit := range limits {
			newest(c, limit)
		}
		clock.Advance(time.Minute)
		Expect(c.adaptWarm(context.Background(), "dev")).To(Succeed())
	}
}

func sourceQueries(d *fakeDB[visit]) int {
	_, _, queries := d.calls()
	return len(queries)
}

var _ = Describe("Adaptive L0 size", func() {
	bounded := Prewarm{MinCount: 4, Count: 10, MinSince: time.Hour, Since: month}

	DescribeTable("starts with every record inside MinSince, extended to MinCount inside Since and capped at Count",
		func(rows []visit, want []string, limit string) {
			c, _, _ := adaptive(bounded, rows)

			Expect(held(c, "dev")).To(Equal(want))
			Expect(c.Stats("dev").Warm.Limit).To(Equal(limit))
			Expect(c.Stats("dev").Size.Effective).To(Equal(WarmSize{Count: 4, Since: time.Hour}))
		},
		Entry("a quiet scope, one record in the hour, extends to MinCount",
			agedVisits(20, 30*time.Minute, time.Hour), []string{"v00", "v01", "v02", "v03"}, LimitSize),
		Entry("a scope with nine records in the hour keeps all nine",
			agedVisits(20, time.Minute, 7*time.Minute), []string{"v00", "v01", "v02", "v03", "v04", "v05", "v06", "v07", "v08"}, LimitSize),
		Entry("a busy scope, twenty records in the hour, is capped at Count",
			agedVisits(20, time.Minute, time.Minute), []string{"v00", "v01", "v02", "v03", "v04", "v05", "v06", "v07", "v08", "v09"}, LimitCount),
	)

	It("seeds with the upper Count and keeps MinCount of a quiet scope, ranking the rest", func() {
		h, clock := newHarness(), newFakeClock()
		d := &limitedDB{fakeDB: visitDB(clock, agedVisits(20, time.Hour, time.Hour)...)}
		c := seedVisits(h, clock, d, Prewarm{MinCount: 4, Count: 10, MinSince: 30 * time.Minute, Since: month})

		Expect(c.Prewarm(context.Background(), "dev")).To(Succeed())
		Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())

		Expect(d.seen()).To(Equal([]int{10}))
		Expect(held(c, "dev")).To(Equal([]string{"v00", "v01", "v02", "v03"}))
		w := c.warmScopeOf("dev")
		w.mu.Lock()
		defer w.mu.Unlock()
		Expect([]bool{w.known, w.capped}).To(Equal([]bool{true, true}), "the seed ranked records below L0")
	})

	It("grows toward Count on repeated coverage misses, answers the missed page from L0, and stops at Count", func() {
		c, _, d := adaptive(Prewarm{MinCount: 2, Count: 8, Since: month, AdaptWindow: time.Minute}, agedVisits(20, time.Hour, time.Minute))
		Expect(held(c, "dev")).To(Equal([]string{"v00", "v01"}))

		missThenWarm(c, 3)
		Expect(held(c, "dev")).To(Equal([]string{"v00", "v01", "v02", "v03"}))
		before := sourceQueries(d)
		newest(c, 3)
		Expect(sourceQueries(d)).To(Equal(before), "the grown L0 answers the page that missed")

		missThenWarm(c, 6)
		missThenWarm(c, 10)

		Expect(held(c, "dev")).To(HaveLen(8))
		size := c.Stats("dev").Size
		Expect(size.Last).To(And(HaveField("Change", AdaptGrew), HaveField("From", WarmSize{Count: 4}), HaveField("To", WarmSize{Count: 8})))
		size.Last, size.Window.Start = nil, time.Time{}
		Expect(size).To(Equal(SizeReport{
			Adaptive: true, Min: WarmSize{Count: 2}, Max: WarmSize{Count: 8, Since: month}, Effective: WarmSize{Count: 8},
			Window: AdaptWindowReport{Misses: growMisses, MissRate: 1},
		}), "at Count the misses go on, and L0 stays")
	})

	It("shrinks toward MinCount once its tail goes unread, evicting the lowest-ranked", func() {
		c, clock, _ := adaptive(Prewarm{MinCount: 2, Count: 8, Since: month, AdaptWindow: time.Minute}, agedVisits(20, time.Hour, time.Minute))
		missThenWarm(c, 3)
		missThenWarm(c, 6)
		Expect(held(c, "dev")).To(HaveLen(8))

		closeWindows(c, clock, shrinkWindows, 2)
		Expect(held(c, "dev")).To(Equal([]string{"v00", "v01", "v02", "v03"}))
		Expect(c.Stats("dev").Size.Last).To(And(HaveField("Change", AdaptShrank), HaveField("From", WarmSize{Count: 8}), HaveField("To", WarmSize{Count: 4})))

		closeWindows(c, clock, 2*shrinkWindows)
		Expect(held(c, "dev")).To(Equal([]string{"v00", "v01"}))
		Expect(c.Stats("dev").Size.Effective).To(Equal(WarmSize{Count: 2}))
	})

	It("does not shrink while a deep page is read every other window, and does once those reads stop", func() {
		c, clock, d := adaptive(Prewarm{MinCount: 2, Count: 8, Since: month, AdaptWindow: time.Minute}, agedVisits(20, time.Hour, time.Minute))
		missThenWarm(c, 3)
		before := sourceQueries(d)

		for range 6 {
			closeWindows(c, clock, 1, 3, 1)
			closeWindows(c, clock, 1, 1)
		}

		Expect(sourceQueries(d)).To(Equal(before))
		Expect(held(c, "dev")).To(Equal([]string{"v00", "v01", "v02", "v03"}))
		Expect(c.Stats("dev").Size.Last).To(HaveField("Change", AdaptGrew))

		closeWindows(c, clock, shrinkWindows, 1)
		Expect(c.Stats("dev").Size.Effective).To(Equal(WarmSize{Count: 2}))
	})

	DescribeTable("refuses bounds a minimum cannot sit inside",
		func(p Prewarm, want string) {
			_, err := New(context.Background(), Options[visit]{Namespace: "visits", ID: func(v visit) string { return v.ID }, TTL: time.Hour,
				OnError: func(error) {}, Prewarm: p, SourceMany: visitDB(newFakeClock()).sourceMany})
			Expect(err).To(MatchError(ContainSubstring(want)))
		},
		Entry("MinCount above Count", Prewarm{MinCount: 5, Count: 4}, "MinCount 5 must be at most Count 4"),
		Entry("MinCount without Count", Prewarm{MinCount: 5, Since: time.Hour}, "MinCount 5 must be at most Count 0"),
		Entry("MinSince above Since", Prewarm{MinSince: 2 * time.Hour, Since: time.Hour}, "MinSince 2h0m0s must be at most Since 1h0m0s"),
		Entry("MinSince without Since", Prewarm{MinSince: time.Hour, Count: 10}, "MinSince 1h0m0s must be at most Since 0s"),
		Entry("a negative MinCount", Prewarm{MinCount: -1, Count: 10}, "cannot be negative"),
		Entry("an AdaptWindow without a minimum", Prewarm{Count: 10, AdaptWindow: time.Minute}, "AdaptWindow paces an adaptive size"),
	)
})
