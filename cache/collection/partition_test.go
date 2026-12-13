package collection

import (
	"context"
	"io/fs"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
)

var _ = Describe("Partitioned collection", func() {
	partitioned := func(o *Options[run]) { o.Partitioned = true }

	It("publishes both sides of a move and fences a stale write to the former partition", func(ctx SpecContext) {
		h := newHarness()
		c := h.open(partitioned)
		old := runs()[0]
		from := Key{Scope: old.Environment, ID: old.ID}
		dst := old
		dst.Environment = "dev/user/alex"
		to := Key{Scope: dst.Environment, ID: dst.ID}
		Expect(c.Put(ctx, old)).To(Succeed())

		Expect(c.Move(ctx, from, dst)).To(Succeed())
		_, err := c.Get(ctx, from)
		Expect(err).To(MatchError(ErrNotFound))
		Expect(c.Get(ctx, to)).To(Equal(dst))
		Expect(h.store.ZRevRange(ctx, c.membersKey(from.Scope), 0, -1)).To(BeEmpty())
		Expect(h.store.ZRevRange(ctx, c.membersKey(to.Scope), 0, -1)).To(Equal([]string{to.ID}))
		Expect(c.Put(ctx, old)).To(MatchError(ErrMoved))
		Expect(c.key("r", to)).To(HavePrefix("{runs}:partition:dev%2Fuser%2Falex:r:"))

		oldFeed, err := h.store.ReadChanges(ctx, cache.ChangeRead{Key: c.partitionChangesKey(from.Scope), Limit: 10})
		Expect(err).NotTo(HaveOccurred())
		Expect(oldFeed).To(ConsistOf(
			HaveField("Change", And(HaveField("Kind", cache.Added), HaveField("Key", changeKey(from)))),
			HaveField("Change", And(HaveField("Kind", cache.Removed), HaveField("Key", changeKey(from)))),
		))
		newFeed, err := h.store.ReadChanges(ctx, cache.ChangeRead{Key: c.partitionChangesKey(to.Scope), Limit: 10})
		Expect(err).NotTo(HaveOccurred())
		Expect(newFeed).To(ConsistOf(HaveField("Change", And(HaveField("Kind", cache.Added), HaveField("Key", changeKey(to))))))
		Expect(c.Move(ctx, to, old)).To(Succeed(), "only another explicit move clears the destination fence")
		Expect(c.Get(ctx, from)).To(Equal(old))
	})

	It("does not overwrite a destination created by a racing writer", func(ctx SpecContext) {
		h := newHarness()
		remote := h.open(partitioned)
		store := newTripStore(h.store)
		h.store = store
		c := h.open(partitioned)
		old := runs()[0]
		from := Key{Scope: old.Environment, ID: old.ID}
		dst := old
		dst.Environment = "dev/user/alex"
		Expect(c.Put(ctx, old)).To(Succeed())
		dest := dst
		dest.Status = "running"
		store.beforeApply = func() { Expect(remote.Put(ctx, dest)).To(Succeed()) }

		Expect(c.Move(ctx, from, dst)).To(MatchError(ErrConflict))
		Expect(c.Get(ctx, from)).To(Equal(old))
		Expect(remote.Get(ctx, Key{Scope: dst.Environment, ID: dst.ID})).To(Equal(dest))
	})

	It("rejects movement between tenants, even with system access", func(ctx SpecContext) {
		c := newHarness().open(partitioned, func(o *Options[run]) {
			o.PartitionTenant = func(scope string) string {
				tenant, _, _ := strings.Cut(scope, "/")
				return tenant
			}
		})
		old := runs()[0]
		put(c, old)
		dst := old
		dst.Environment = "qa/user/alex"
		Expect(c.Move(ctx, Key{Scope: old.Environment, ID: old.ID}, dst)).To(MatchError(fs.ErrPermission))
	})

	It("keeps refreshing other rows when a source response races a move", func(ctx SpecContext) {
		h := newHarness()
		writer := h.open(partitioned)
		store := newTripStore(h.store)
		h.store = store
		old, second := runs()[0], runs()[3]
		reader := h.open(partitioned, func(o *Options[run]) {
			o.Prewarm = Prewarm{Count: 2}
			o.Ref = Ref(func(r run) time.Time { return r.StartedAt })
			o.SourceMany = func(context.Context, string, []string) ([]run, error) { return []run{old, second}, nil }
			o.manual = true
		})
		from := Key{Scope: old.Environment, ID: old.ID}
		put(writer, old, second)
		destination := old
		destination.Environment = "dev/user/alex"
		store.beforeApply = func() { Expect(writer.Move(ctx, from, destination)).To(Succeed()) }
		old.Count++
		second.Count++

		changed, err := reader.refreshSelective(ctx, from.Scope, []string{old.ID, second.ID})
		Expect(err).NotTo(HaveOccurred())
		Expect(changed).To(Equal(1))
		record, err := reader.readL2(ctx, from)
		Expect(err).NotTo(HaveOccurred())
		Expect(record.found).To(BeFalse())
		Expect(reader.Get(ctx, Key{Scope: second.Environment, ID: second.ID})).To(Equal(second))
	})

	It("waits for a replica to remove a moved row before serving an authorized snapshot", func(ctx SpecContext) {
		h := newHarness()
		writer, reader := h.open(partitioned), h.open(partitioned)
		old := runs()[0]
		from := Key{Scope: old.Environment, ID: old.ID}
		put(writer, old)
		access := reader.Access(ResourceOptions[run]{
			Scopes: func(context.Context) ([]string, error) { return []string{from.Scope}, nil },
		})
		Expect(access.Get(ctx, from)).To(Equal(old))
		page, err := access.Query(ctx, Query[run]{})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(Equal([]run{old}))
		stale, err := reader.readL2(ctx, from)
		Expect(err).NotTo(HaveOccurred())

		destination := old
		destination.Environment = "dev/user/alex"
		Expect(writer.Move(ctx, from, destination)).To(Succeed())
		_, err = access.Get(ctx, from)
		Expect(err).To(MatchError(ErrNotFound))
		Expect(reader.observe(ctx, from, stale, true)).To(Succeed())
		page, err = access.Query(ctx, Query[run]{})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(BeEmpty())
	})

	It("fails a pending authorized snapshot if replication cannot apply an event", func(ctx SpecContext) {
		h := newHarness()
		reader := h.open(partitioned)
		access := reader.Access(ResourceOptions[run]{
			Scopes: func(context.Context) ([]string, error) { return []string{"dev"}, nil },
		})
		Expect(h.store.AppendChanges(ctx, cache.ChangeBatch{
			Key: reader.changesKey(), Limit: 10,
			Events: []cache.Change{{Kind: cache.Added, Key: "invalid", At: time.Now()}},
		})).To(Succeed())
		queryCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, err := access.Query(queryCtx, Query[run]{})
		Expect(err).To(MatchError(ContainSubstring("replication failed")))
		Eventually(h.errors).Should(Receive(MatchError(ContainSubstring("names no record"))))
	})

	It("queries rows stored beyond a prewarmed window without calling the source", func(ctx SpecContext) {
		clock := newFakeClock()
		records := visits(3)
		c := openVisits(newHarness(), clock, prewarmed(Prewarm{Count: 1}, visitDB(clock, records...)),
			func(o *Options[visit]) {
				o.QuerySource = func(context.Context, Query[visit]) (Page[visit], error) {
					Fail("Stored must only query L2")
					return Page[visit]{}, nil
				}
			},
		)
		for _, row := range records {
			Expect(c.Put(ctx, row)).To(Succeed())
		}
		page, err := c.Stored(ctx, Query[visit]{Scopes: []string{"dev"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(ConsistOf(records))
	})

	It("authorizes registry operations once and applies visibility before projection", func(ctx SpecContext) {
		c := newHarness().open(partitioned)
		rows := runs()
		put(c, rows...)
		denied := c.Resource(ResourceOptions[run]{})
		Expect(denied.Rows(ctx, registry.Request{})).Error().To(MatchError(fs.ErrPermission))

		var operations []ResourceOperation
		source := c.Resource(ResourceOptions[run]{
			Authorize: func(_ context.Context, operation ResourceOperation) error {
				operations = append(operations, operation)
				return nil
			},
			Scopes: func(context.Context) ([]string, error) { return []string{"dev", "dev"}, nil },
			Visible: func(context.Context) (func(run) bool, error) {
				return func(r run) bool { return r.ID == rows[0].ID }, nil
			},
			Project: func(context.Context) (func(run) run, error) {
				return func(r run) run { r.Status = ""; return r }, nil
			},
		})
		items, err := source.Rows(ctx, registry.Request{})
		Expect(err).NotTo(HaveOccurred())
		var listed []run
		for row, err := range items {
			Expect(err).NotTo(HaveOccurred())
			listed = append(listed, row)
		}
		projected := rows[0]
		projected.Status = ""
		Expect(listed).To(Equal([]run{projected}))
		Expect(source.Lookup(ctx, "dev/"+rows[0].ID)).To(Equal(projected))
		Expect(source.Lookup(ctx, "qa/"+rows[1].ID)).Error().To(MatchError(fs.ErrNotExist))
		Expect(source.Lookup(ctx, "dev/"+rows[3].ID)).Error().To(MatchError(fs.ErrNotExist))
		Expect(source.Inspect(ctx)).To(BeEmpty())
		Expect(operations).To(Equal([]ResourceOperation{ResourceList, ResourceLookup, ResourceLookup, ResourceLookup, ResourceInspect}))

		counts, err := c.Counts(ctx, Query[run]{Scopes: []string{"dev"}, Match: func(r run) bool { return r.ID == rows[0].ID }}, "status")
		Expect(err).NotTo(HaveOccurred())
		Expect(counts).To(Equal(map[string]int{rows[0].Status: 1}))
	})
})
