package collection

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	viewedRefresh = 10 * time.Second
	idleRefresh   = time.Minute
	activeView    = 20 * time.Second
)

type viewedRecord struct{ visit }

func (viewedRecord) RefreshAfter(state RefreshContext) time.Duration {
	if !state.LastAccessedAt.IsZero() && state.Now.Sub(state.LastAccessedAt) < activeView {
		return viewedRefresh
	}
	return idleRefresh
}

var _ = Describe("Adaptive freshness", func() {
	It("keeps ordinary reads from extending a view-ranked L0 window", func() {
		ctx := context.Background()
		h, clock := newHarness(), newFakeClock()
		window := 30 * time.Minute
		row := visits(1)[0]
		row.Updated = clock.Now()
		seed(h, clock, row)
		c := openVisits(h, clock, prewarmed(Prewarm{Since: window, ExplicitTouches: true}, visitDB(clock, row)))
		key := Key{Scope: row.Team, ID: row.ID}
		Expect(c.Prewarm(ctx, key.Scope)).To(Succeed())
		clock.Advance(window - time.Minute)
		Expect(c.Get(ctx, key)).To(Equal(row))
		clock.Advance(2 * time.Minute)
		_, held := c.PeekL0(key)
		Expect(held).To(BeFalse(), "the read did not prolong residency")
		Expect(c.ageOutWarm(ctx)).To(Succeed())
		Expect(c.Get(ctx, key)).To(Equal(row), "the cold record stays readable")
		_, held = c.PeekL0(key)
		Expect(held).To(BeFalse(), "serving a cold read did not re-admit it")
		Expect(c.Touch(ctx, key)).To(Succeed())
		found, held := c.PeekL0(key)
		Expect(held).To(BeTrue(), "an explicit view re-admits the record")
		Expect(found).To(Equal(row))
	})

	It("defers a scope refresh without reporting a failure or holding its lease", func() {
		ctx := context.Background()
		h, clock := newHarness(), newFakeClock()
		rows := visits(1)
		seed(h, clock, rows...)
		var calls int
		options := func(o *Options[visit]) {
			o.Prewarm, o.RefreshAfter = Prewarm{Count: 1}, time.Second
			o.SourceMany = func(context.Context, string, []string) ([]visit, error) {
				calls++
				return nil, &RefreshDeferred{After: time.Minute}
			}
		}
		a, b := openVisits(h, clock, options), openVisits(h, clock, options)
		scope := rows[0].Team
		Expect(a.Prewarm(ctx, scope)).To(Succeed())
		Expect(a.refreshDue(ctx, scope)).To(Succeed())
		Expect(a.Stats(scope).Refresh.Skipped).To(BeTrue())
		Expect(b.holdLease(ctx, b.refreshLeaseKey(scope))).To(BeTrue())
		clock.Advance(time.Second)
		Expect(a.refreshDue(ctx, scope)).To(Succeed())
		Expect(calls).To(Equal(1))
		Expect(b.releaseLeases(ctx, []string{scope})).To(Succeed())
	})

	It("advances a lease holder's due time on a remote view, without treating Get as a view or postponing overdue work", func() {
		ctx := context.Background()
		h, clock := newHarness(), newFakeClock()
		row := viewedRecord{visits(1)[0]}
		key := Key{Scope: row.Team, ID: row.ID}
		d := newDB(clock, func(r viewedRecord) string { return r.ID }, func(r viewedRecord) time.Time { return r.Updated }, row)
		open := func() *Collection[viewedRecord] {
			c, err := New(ctx, Options[viewedRecord]{Namespace: "views", ID: func(r viewedRecord) string { return r.ID },
				Scope: func(r viewedRecord) string { return r.Team }, TTL: time.Hour, Store: h.store,
				OnError: func(err error) { h.errors <- err }, clock: clock.Now, manual: true,
				SourceMany: d.sourceMany, Prewarm: Prewarm{Count: 1}})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(c.Close, context.Background())
			return c
		}
		a, b := open(), open()
		Expect(a.Put(ctx, row)).To(Succeed())
		Expect(a.Flush(ctx)).To(Succeed())
		Expect(a.Prewarm(ctx, key.Scope)).To(Succeed())
		Expect(b.Prewarm(ctx, key.Scope)).To(Succeed())
		caughtUp(a)
		caughtUp(b)
		Expect(a.refreshDue(ctx, key.Scope)).To(Succeed())

		clock.Advance(viewedRefresh * 2)
		Expect(b.Get(ctx, key)).To(Equal(row))
		Expect(b.Flush(ctx)).To(Succeed())
		caughtUp(a)
		Expect(a.refreshDue(ctx, key.Scope)).To(Succeed())
		many, _, _ := d.calls()
		Expect(many).To(HaveLen(1), "an internal read only raises rank")

		Expect(b.Touch(ctx, key)).To(Succeed())
		Expect(b.Flush(ctx)).To(Succeed())
		caughtUp(a)
		clock.Advance(time.Second)
		Expect(b.Touch(ctx, key)).To(Succeed())
		Expect(b.Flush(ctx)).To(Succeed())
		caughtUp(a)
		before, err := a.tail(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(a.refreshDue(ctx, key.Scope)).To(Succeed())
		many, _, _ = d.calls()
		Expect(many).To(HaveLen(2), "an explicit view advances the existing refresh schedule")
		Expect(a.tail(ctx)).To(Equal(before), "the unchanged refresh emits no data event")
	})
})
