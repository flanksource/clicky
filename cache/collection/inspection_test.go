package collection

import (
	"context"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache/registry"
	rpchttp "github.com/flanksource/clicky/rpc/http"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Registry inspection", func() {
	It("includes prewarmed L0 size, latency and query counts", func(ctx SpecContext) {
		h, clock := newHarness(), newFakeClock()
		rows := visits(10)
		seed(h, clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 5}, visitDB(clock, rows...)))
		request, timings := rpchttp.WithTimings(ctx)
		_, err := c.Query(request, Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 3})
		Expect(err).NotTo(HaveOccurred())
		Expect(timings.Header()).To(ContainSubstring("cache.l0;dur="))
		Expect(c.Get(ctx, Key{Scope: "dev", ID: "v09"})).To(HaveField("Updated", epoch.Add(9*time.Minute)))
		scopes, err := c.Resource(ResourceOptions[visit]{}).Inspect(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(scopes).To(HaveLen(1))
		Expect(scopes[0].Queries["l0"]).To(Equal(int64(1)))
		l0 := scopes[0].Tiers[0]
		Expect(l0.Entries).To(Equal(5))
		Expect(l0.Bytes).To(BeNumerically(">", 0))
		Expect(l0.MeanMs).To(BeNumerically(">", 0))
		Expect(l0.HitRate).To(Equal(1.0))
		Expect(scopes[0].Tiers[1].Attempts).To(BeZero())
	})

	It("snapshots each tier's Get count with the time those Gets took", func() {
		const perGet, gets, workers = time.Hour, 500, 4
		c := newHarness().open()
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				for range gets {
					c.countGet("dev", tierL1, time.Now().Add(-perGet))
				}
			})
		}
		for range 2000 {
			h, elapsed := c.hitSnapshot("dev")
			excess := elapsed[tierL1] - time.Duration(h.L1)*perGet
			Expect(excess).To(BeNumerically(">=", 0))
			Expect(excess).To(BeNumerically("<=", time.Duration(h.L1)*time.Minute))
		}
		wg.Wait()
		h, elapsed := c.hitSnapshot("dev")
		Expect(h.L1).To(Equal(int64(workers * gets)))
		Expect(elapsed[tierL1]).To(BeNumerically(">=", time.Duration(workers*gets)*perGet))
	})

	It("withholds scope-wide statistics when authorization filters individual rows", func(ctx SpecContext) {
		reader := newHarness().open()
		src := reader.Resource(ResourceOptions[run]{Match: func(context.Context) (func(run) bool, error) {
			return func(r run) bool { return r.Status == "passed" }, nil
		}})
		scopes, err := src.Inspect(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(scopes).To(BeNil())
	})

	It("reports live sizes and Get latency for authorized scopes without warming the reader", func(ctx SpecContext) {
		h := newHarness()
		writer, reader := h.open(), h.open()
		for _, scope := range []string{"dev", "restricted"} {
			Expect(writer.Put(ctx, run{ID: "one", Environment: scope, StartedAt: epoch})).To(Succeed())
		}
		var reg registry.Registry
		src := reader.Resource(ResourceOptions[run]{Scopes: func(context.Context) ([]string, error) { return []string{"dev"}, nil }})
		Expect(registry.NewResource[run]("runs").From(src).RegisterIn(&reg)).To(Succeed())
		before, err := reg.Inspect(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(before).To(HaveLen(1))
		Expect(before[0].Scopes).To(HaveLen(1))
		Expect(before[0].Scopes[0].Tiers[1].Entries).To(BeZero())
		request, timings := rpchttp.WithTimings(ctx)
		for range 2 {
			Expect(reader.Get(request, Key{Scope: "dev", ID: "one"})).To(HaveField("ID", "one"))
		}
		Expect(timings.Header()).To(And(ContainSubstring("cache.l1;dur="), ContainSubstring("cache.l2;dur=")))
		after, err := reg.Inspect(ctx)
		Expect(err).NotTo(HaveOccurred())
		tiers := after[0].Scopes[0].Tiers
		Expect(tiers).To(HaveLen(3))
		Expect(tiers[0].Hits).To(BeZero())
		Expect(tiers[0].Disabled).To(BeTrue())
		for _, tier := range tiers[1:] {
			Expect(tier.Entries).To(Equal(1))
			Expect(tier.Bytes).To(BeNumerically(">", 0))
			Expect(tier.Hits).To(Equal(int64(1)))
			Expect(tier.MeanMs).To(BeNumerically(">", 0))
		}
		Expect(tiers[1].HitRate).To(Equal(0.5))
		Expect(tiers[2].HitRate).To(Equal(1.0))
	})
})
