package valkey_test

import (
	"crypto/rand"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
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
