package valkey_test

import (
	"crypto/rand"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
)

var _ = Describe("Valkey guarded sorted-set writes", func() {
	It("adds members and expires the set with the writes and changes, only while the guards hold", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		scope := "{zwrite-" + rand.Text()[:6] + "}:"
		rev, members, scopes, stream := scope+"rev", scope+"members", scope+"scopes", scope+"changes"
		batch := cache.ConditionalBatch{
			Guards: []cache.Guard{{Key: rev, Value: []byte("1")}},
			Writes: []cache.Write{{Key: scope + "payload", Value: []byte("v2"), TTL: time.Minute}},
			ZWrites: []cache.ZWrite{
				{Key: members, Members: map[string]float64{"a": 1, "b": 2}, TTL: time.Hour},
				{Key: scopes, Members: map[string]float64{"dev": 0}},
			},
			Changes: &cache.ChangeBatch{Key: stream, Limit: 10, Events: []cache.Change{{Kind: cache.Updated, Key: "dev/a", At: time.Now()}}},
		}

		Expect(store.Apply(ctx, batch)).To(BeFalse())
		Expect(store.ZRevRange(ctx, members, 0, -1)).To(BeEmpty(), "a failed guard writes no member")

		Expect(store.Set(ctx, rev, []byte("1"), time.Minute)).To(Succeed())
		Expect(store.Apply(ctx, batch)).To(BeTrue())

		Expect(store.ZRevRange(ctx, members, 0, -1)).To(Equal([]string{"b", "a"}))
		Expect(store.ZRevRange(ctx, scopes, 0, -1)).To(Equal([]string{"dev"}))
		Expect(server.TTL(members)).To(Equal(time.Hour))
		Expect(server.TTL(scopes)).To(BeZero(), "a zero TTL leaves the set's expiry alone")
		changes, err := store.ReadChanges(ctx, cache.ChangeRead{Key: stream, Limit: 10})
		Expect(err).NotTo(HaveOccurred())
		Expect(changes).To(HaveLen(1))
	})
})

var _ = Describe("Valkey guarded change batches", func() {
	It("checks every log before publishing any change or write", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		prefix := "{changes-" + rand.Text()[:6] + "}:"
		payload, public, private := prefix+"payload", prefix+"public", prefix+"private"
		event := cache.Change{Kind: cache.Added, Key: "run", At: time.Now()}
		batch := cache.ConditionalBatch{
			Guards: []cache.Guard{{Key: payload}},
			Writes: []cache.Write{{Key: payload, Value: []byte("run"), TTL: time.Minute}},
			ChangeBatches: []cache.ChangeBatch{
				{Key: public, Limit: 10, Events: []cache.Change{event}},
				{Key: private, Limit: 10, Events: []cache.Change{event}},
			},
		}
		Expect(store.Set(ctx, private, []byte("string"), time.Minute)).To(Succeed())
		Expect(store.Apply(ctx, batch)).Error().To(HaveOccurred())
		Expect(store.Get(ctx, payload)).Error().To(MatchError(cache.ErrKeyNotFound))
		Expect(store.ReadChanges(ctx, cache.ChangeRead{Key: public, Limit: 10})).To(BeEmpty())
		Expect(store.Del(ctx, private)).To(Succeed())
		Expect(store.Apply(ctx, batch)).To(BeTrue())
		Expect(store.ReadChanges(ctx, cache.ChangeRead{Key: public, Limit: 10})).To(ConsistOf(HaveField("Change.Key", event.Key)))
		Expect(store.ReadChanges(ctx, cache.ChangeRead{Key: private, Limit: 10})).To(ConsistOf(HaveField("Change.Key", event.Key)))
	})

	It("removes the old partition membership and fences stale writes for the record lifetime", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		type row struct{ ID, Scope string }
		namespace := "move-" + rand.Text()[:6]
		c, err := collection.New(ctx, collection.Options[row]{
			Namespace: namespace, Store: store, Partitioned: true, TTL: time.Minute,
			ID: func(r row) string { return r.ID }, Scope: func(r row) string { return r.Scope },
			OnError: func(err error) { GinkgoWriter.Println(err) },
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(c.Close)
		public := row{ID: "sample", Scope: "team"}
		private := row{ID: public.ID, Scope: "team/user/alex"}
		Expect(c.Put(ctx, public)).To(Succeed())

		Expect(c.Move(ctx, collection.Key{Scope: public.Scope, ID: public.ID}, private)).To(Succeed())

		publicPrefix := "{" + namespace + "}:partition:team:"
		privatePrefix := "{" + namespace + "}:partition:team%2Fuser%2Falex:"
		Expect(store.ZRevRange(ctx, publicPrefix+"m", 0, -1)).To(BeEmpty())
		Expect(store.ZRevRange(ctx, privatePrefix+"m", 0, -1)).To(Equal([]string{private.ID}))
		Expect(server.TTL(publicPrefix + "moved:" + public.ID)).To(Equal(time.Minute))
		Expect(c.Put(ctx, public)).To(MatchError(collection.ErrMoved))
		Expect(store.ReadChanges(ctx, cache.ChangeRead{Key: publicPrefix + "changes", Limit: 10})).
			To(ConsistOf(HaveField("Change.Kind", cache.Added), HaveField("Change.Kind", cache.Removed)))
		Expect(store.ReadChanges(ctx, cache.ChangeRead{Key: privatePrefix + "changes", Limit: 10})).
			To(ConsistOf(HaveField("Change.Kind", cache.Added)))
		Expect(c.Delete(ctx, collection.Key{Scope: private.Scope, ID: private.ID})).To(Succeed())
		server.FastForward(time.Minute + time.Millisecond)
		Expect(c.Put(ctx, public)).To(Succeed(), "a record ID can be reused after the old partition fence expires")
	})
})
