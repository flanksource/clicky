package collection

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// note ranks by Seen and has no expiry anchor.
type note struct {
	ID   string    `json:"id"`
	Seen time.Time `json:"seen" cache:"ref"`
}

var _ = Describe("RetainFromRef", func() {
	ctx := context.Background()

	It("keeps an accessed record in L2 until TTL after the access, and an untouched one TTL after its write", func() {
		h := newHarness()
		const ttl = 600 * time.Millisecond
		open := func() *Collection[note] {
			c, err := New(ctx, Options[note]{
				Namespace: "notes", ID: func(n note) string { return n.ID }, Store: h.store, TTL: ttl, RetainFromRef: true,
				OnError: func(err error) { h.errors <- err }, manual: true,
			})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() { _ = c.Close(context.Background()) })
			return c
		}
		a := open()
		old := time.Now().Add(-time.Hour)
		Expect(a.Put(ctx, note{ID: "hot", Seen: old})).To(Succeed())
		Expect(a.Put(ctx, note{ID: "cold", Seen: old})).To(Succeed())
		Expect(a.Flush(ctx)).To(Succeed(), "flushing an old ref never shortens a record's life")
		time.Sleep(ttl / 2)
		Expect(a.Get(ctx, Key{ID: "hot"})).To(HaveField("ID", "hot"))
		Expect(a.Flush(ctx)).To(Succeed())
		time.Sleep(ttl/2 + ttl/4)

		b := open()
		Expect(b.Get(ctx, Key{ID: "hot"})).To(HaveField("ID", "hot"))
		_, err := b.Get(ctx, Key{ID: "cold"})
		Expect(err).To(MatchError(ErrNotFound))
	})
})

var _ = DescribeTable("RetainFromRef declarations are checked when the collection is built",
	func(opts func() Options[visit], want string) {
		o := opts()
		o.Namespace, o.ID, o.OnError, o.RetainFromRef = "visits", func(v visit) string { return v.ID }, func(error) {}, true
		_, err := New(context.Background(), o)
		Expect(err).To(MatchError(ContainSubstring(want)))
	},
	Entry("with an expiry anchor", func() Options[visit] {
		return Options[visit]{Expiry: Expiry(func(v visit) time.Time { return v.Updated }, TTL{L1: time.Hour, L2: time.Hour})}
	}, "expiry anchor"),
	Entry("on a store that cannot extend expiries", func() Options[visit] {
		return Options[visit]{TTL: time.Hour, Store: &rankStore{ChangeStore: memoryStore()}}
	}, "cache.ExpiryExtender"),
)

var _ = It("refuses RetainFromRef without a ref", func() {
	_, err := New(context.Background(), Options[run]{
		Namespace: "runs", ID: func(r run) string { return r.ID }, TTL: time.Hour, OnError: func(error) {}, RetainFromRef: true,
	})
	Expect(err).To(MatchError(ContainSubstring("RetainFromRef needs a ref")))
})
