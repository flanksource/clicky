package collection

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Coverage of a scope with no ranks", func() {
	ctx := context.Background()

	It("answers from QuerySource until a background SourceChanged scan seeds the ranks, from L0 after, and from QuerySource again once dropped", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(6)
		d := visitDB(clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 10}, d), func(o *Options[visit]) {
			o.SourceChanged, o.QuerySource = d.sourceChanged, d.querySource(visitIndex)
		})
		q := Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 3}
		newest := []string{"v05", "v04", "v03"}

		fresh, err := c.Query(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(fresh.Items)).To(Equal(newest))
		Expect(fresh.Partial).To(BeFalse())
		counts, err := c.Counts(ctx, Query[visit]{Scopes: []string{"dev"}}, "status")
		Expect(err).NotTo(HaveOccurred())
		Expect(counts).To(Equal(map[string]int{"open": 3, "shut": 3}))
		_, _, queries := d.calls()
		Expect(queries).To(HaveLen(2), "a scope with no ranks says nothing about its source")

		Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse())
		_, scans, _ := d.calls()
		Expect(scans).To(HaveLen(1))
		seeded, err := c.Query(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(seeded.Items)).To(Equal(newest))
		Expect(seeded.Partial).To(BeFalse())
		_, _, queries = d.calls()
		Expect(queries).To(HaveLen(2), "the seeded ranks answer without the source")

		Expect(c.DropScope(ctx, "dev")).To(Succeed())
		dropped, err := c.Query(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(visitIDs(dropped.Items)).To(Equal(newest))
		_, _, queries = d.calls()
		Expect(queries).To(HaveLen(3), "a dropped scope's coverage is unknown again")
	})
})
