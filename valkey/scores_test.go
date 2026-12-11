package valkey_test

import (
	"context"
	"crypto/rand"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
)

var _ = Describe("Valkey score raising", func() {
	It("raises each member's score only above what it holds, and reads the scores back", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		raiser := valkey.NewStore(client).(cache.ScoreRaiser)
		Expect(raiser.ZAddGT(ctx, "{r}:refs", map[string]float64{"a": 10, "b": 20})).To(Succeed())

		Expect(raiser.ZAddGT(ctx, "{r}:refs", map[string]float64{"a": 5, "b": 30, "c": 1})).To(Succeed())

		Expect(raiser.ZMScore(ctx, "{r}:refs", []string{"a", "b", "c", "missing"})).To(Equal(map[string]float64{"a": 10, "b": 30, "c": 1}))
	})
})

var _ = Describe("Valkey changelog tail", func() {
	It("reads the last cursor in one step, and none of an empty stream", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		tailer := store.(cache.ChangeTailer)
		Expect(tailer.ChangeTail(ctx, "{t}:changes")).To(BeEmpty())
		for _, key := range []string{"a", "b", "c"} {
			Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: "{t}:changes", Limit: 10, Events: []cache.Change{{Kind: cache.Added, Key: key, At: time.Now()}}})).To(Succeed())
		}
		all, err := store.ReadChanges(ctx, cache.ChangeRead{Key: "{t}:changes", Limit: 10})
		Expect(err).NotTo(HaveOccurred())

		Expect(tailer.ChangeTail(ctx, "{t}:changes")).To(Equal(all[2].Cursor))
	})
})

type visit struct {
	ID   string    `json:"id"`
	Team string    `json:"team"`
	Seen time.Time `json:"seen" cache:"ref"`
}

var _ = Describe("Collection access ranking over valkey", func() {
	It("ranks a touch in another process without bumping the record's revision", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		namespace := "visits-" + rand.Text()[:6]
		open := func() *collection.Collection[visit] {
			c, err := collection.New(ctx, collection.Options[visit]{
				Namespace: namespace, ID: func(v visit) string { return v.ID }, Scope: func(v visit) string { return v.Team },
				Store: valkey.NewStore(client, valkey.WithOpTimeout(2*time.Second)).(cache.ChangeStore), TTL: time.Hour,
				OnError: func(err error) { GinkgoWriter.Println("collection:", err) },
			})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() { Expect(c.Close(context.Background())).To(Succeed()) })
			return c
		}
		a, b := open(), open()
		seen := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
		Expect(a.Put(ctx, visit{ID: "v1", Team: "red", Seen: seen})).To(Succeed())
		_, err := b.Query(ctx, collection.Query[visit]{Scopes: []string{"red"}})
		Expect(err).NotTo(HaveOccurred())

		Expect(a.Touch(ctx, collection.Key{Scope: "red", ID: "v1"})).To(Succeed())
		Expect(a.Flush(ctx)).To(Succeed())

		Eventually(func() time.Time {
			at, _ := b.LastRef(collection.Key{Scope: "red", ID: "v1"})
			return at
		}, 5*time.Second).Should(BeTemporally(">", seen.Add(30*time.Minute)))
		Expect(server.Get("{"+namespace+"}:v:red:v1")).To(Equal("1"), "a touch is not a write")
	})

	It("closes promptly while its follower waits on the changelog", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		c, err := collection.New(ctx, collection.Options[visit]{
			Namespace: "close-" + rand.Text()[:6], ID: func(v visit) string { return v.ID },
			Store: valkey.NewStore(client).(cache.ChangeStore), TTL: time.Hour, OnError: func(error) {},
		})
		Expect(err).NotTo(HaveOccurred())
		time.Sleep(100 * time.Millisecond)

		started := time.Now()
		Expect(c.Close(context.Background())).To(Succeed())
		Expect(time.Since(started)).To(BeNumerically("<", time.Second))
	})
})
