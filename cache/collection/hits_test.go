package collection

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Hit counters", func() {
	ctx := context.Background()

	It("count Gets by the tier that served them, and index queries, per scope", func() {
		h := newHarness()
		writer := h.open()
		Expect(writer.Put(ctx, run{ID: "r1", Environment: "dev", StartedAt: epoch})).To(Succeed())
		reader := h.open(func(o *Options[run]) {
			o.Source = func(_ context.Context, k Key) (run, error) {
				if k.ID == "src" {
					return run{ID: "src", Environment: "dev", StartedAt: epoch}, nil
				}
				return run{}, ErrNotFound
			}
		})

		for _, id := range []string{"r1", "r1", "src", "gone"} {
			_, _ = reader.Get(ctx, Key{Scope: "dev", ID: id})
		}
		_, err := reader.Query(ctx, Query[run]{Scopes: []string{"dev"}})
		Expect(err).NotTo(HaveOccurred())

		Expect(reader.Stats("dev").Hits).To(Equal(Hits{L1: 1, L2: 1, Source: 1, Miss: 1, Ratio: 0.5, QueryIndex: 1}))
		Expect(reader.Stats("qa").Hits).To(Equal(Hits{}))
	})

	It("count Gets L0 served, and queries L0 answered apart from those the QuerySource answered", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(10)
		seed(h, clock, rows...)
		d := visitDB(clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 5}, d), func(o *Options[visit]) { o.QuerySource = d.querySource(visitIndex) })

		_, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		_, err = c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Desc: true, Offset: 4, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		Expect(c.Get(ctx, Key{Scope: "dev", ID: "v09"})).To(HaveField("Updated", epoch.Add(9*time.Minute)))

		Expect(c.Stats("dev").Hits).To(Equal(Hits{L0: 1, Ratio: 1, QueryL0: 1, QuerySource: 1}))
	})
})
