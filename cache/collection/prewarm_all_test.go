package collection

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

var _ = Describe("Prewarm all", func() {
	all := func(o *Options[run]) { o.Prewarm = Prewarm{All: true, Batch: 2} }

	It("loads all retained records on restart and keeps exact pages and facets through writes and removals", func(ctx SpecContext) {
		h := newHarness()
		writer := h.open(all)
		rows := runs()[:7]
		put(writer, rows...)
		reader := h.open(all)
		Expect(reader.Prewarm(ctx, "dev", "qa", "uat")).To(Succeed())

		q := Query[run]{Desc: true, Limit: 2}
		page, err := reader.Query(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(Equal(Page[run]{Items: []run{rows[6], rows[5]}, Total: len(rows), HasMore: true}))
		Expect(reader.Stats("dev").Warm.Reached.Count).To(Equal(3))
		Expect(reader.Stats("dev").Scheduled).To(BeZero())
		Expect(reader.source).To(BeNil())
		Expect(reader.Counts(ctx, Query[run]{Scopes: []string{"dev"}}, "status")).To(Equal(map[string]int{"passed": 1, "failed": 1, "running": 1}))

		newest := runs()[9]
		Expect(writer.Put(ctx, newest)).To(Succeed())
		Expect(writer.Delete(ctx, Key{Scope: "dev", ID: rows[6].ID})).To(Succeed())
		caughtUp(reader)
		page, err = reader.Query(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(Equal(Page[run]{Items: []run{newest, rows[5]}, Total: len(rows), HasMore: true}))
		Expect(reader.Stats("dev").Warm.Reached.Count).To(Equal(3))
		Expect(reader.Get(ctx, Key{Scope: newest.Environment, ID: newest.ID})).To(Equal(newest))
		Expect(reader.Stats("dev").Hits.L0).To(Equal(int64(1)))
	})

	It("refreshes due records in batches without needing a ref", func(ctx SpecContext) {
		h := newHarness()
		clock := newFakeClock()
		record := runs()[0]
		c := h.open(all, func(o *Options[run]) {
			o.manual, o.clock, o.RefreshAfter = true, clock.Now, time.Minute
			o.SourceMany = func(_ context.Context, scope string, ids []string) ([]run, error) {
				Expect(scope).To(Equal(record.Environment))
				Expect(ids).To(Equal([]string{record.ID}))
				return []run{record}, nil
			}
		})
		Expect(c.Prewarm(ctx, record.Environment)).To(Succeed())
		put(c, record)
		clock.Advance(time.Minute)
		record.Status = "changed"
		Expect(c.refreshDue(ctx, record.Environment)).To(Succeed())
		Expect(c.Get(ctx, Key{Scope: record.Environment, ID: record.ID})).To(Equal(record))
		Expect(c.Stats(record.Environment).Refresh.Mode).To(Equal(PathSelective))
	})

	It("uses existing payloads and publishes a removal even after L2 no longer retains the record", func(ctx SpecContext) {
		h := newHarness()
		row := runs()[0]
		legacy := h.open()
		put(legacy, row)
		reader := h.open(all)
		Expect(reader.Prewarm(ctx, row.Environment)).To(Succeed())
		k := Key{Scope: row.Environment, ID: row.ID}
		Expect(reader.Get(ctx, k)).To(Equal(row))
		Expect(h.store.Del(ctx, reader.key("r", k))).To(Succeed())
		Expect(h.store.Del(ctx, reader.key("v", k))).To(Succeed())
		Expect(reader.Query(ctx, Query[run]{Scopes: []string{k.Scope}})).To(Equal(Page[run]{Items: []run{row}, Total: 1}))

		writer := h.open(all)
		Expect(writer.Delete(ctx, k)).To(Succeed())
		caughtUp(reader)
		Expect(reader.Query(ctx, Query[run]{Scopes: []string{k.Scope}})).To(Equal(Page[run]{Items: []run{}}))
		Expect(reader.Stats("dev").Warm.Reached.Count).To(BeZero())
	})

	It("updates cached indexes when a newly pushed row reuses an expired L2 revision", func(ctx SpecContext) {
		h := newHarness()
		writer, reader := h.open(all), h.open(all)
		row := runs()[0]
		k := Key{Scope: row.Environment, ID: row.ID}
		put(writer, row)
		Expect(reader.Prewarm(ctx, k.Scope)).To(Succeed())
		Expect(h.store.Del(ctx, writer.key("r", k))).To(Succeed())
		Expect(h.store.Del(ctx, writer.key("v", k))).To(Succeed())
		row.Status = "new"
		Expect(writer.Put(ctx, row)).To(Succeed())
		caughtUp(reader)

		Expect(reader.Counts(ctx, Query[run]{Scopes: []string{k.Scope}}, "status")).To(Equal(map[string]int{"new": 1}))
		Expect(reader.Get(ctx, k)).To(Equal(row))
	})

	It("rejects combining all-resident prewarm with ranked limits", func(ctx SpecContext) {
		_, err := New(ctx, Options[run]{
			Namespace: "runs", ID: func(r run) string { return r.ID }, TTL: time.Hour,
			Store: cache.NewMemory().(cache.ChangeStore), OnError: func(error) {},
			Prewarm: Prewarm{All: true, Count: 10},
		})
		Expect(err).To(MatchError(ContainSubstring("All cannot be combined")))
	})
})
