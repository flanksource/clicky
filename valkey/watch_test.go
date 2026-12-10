package valkey_test

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Valkey changelog watch", func() {
	It("blocks at the tail until the next change, then delivers it", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		watcher := store.(cache.ChangeWatcher)
		stream := "{watch-" + rand.Text() + "}:changes"
		first := cache.Change{Kind: cache.Added, Key: "a", At: base}
		Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: stream, Limit: 10, Events: []cache.Change{first}})).To(Succeed())
		read, err := store.ReadChanges(ctx, cache.ChangeRead{Key: stream, Limit: 10})
		Expect(err).NotTo(HaveOccurred())
		tail := read[0].Cursor

		idle, err := watcher.WatchChanges(ctx, cache.ChangeRead{Key: stream, After: tail, Limit: 10}, 50*time.Millisecond)
		Expect(err).NotTo(HaveOccurred())
		Expect(idle).To(BeEmpty())

		next := cache.Change{Kind: cache.Updated, Key: "a", At: base}
		go func() {
			defer GinkgoRecover()
			time.Sleep(100 * time.Millisecond)
			Expect(store.AppendChanges(context.Background(), cache.ChangeBatch{Key: stream, Limit: 10, Events: []cache.Change{next}})).To(Succeed())
		}()
		woken, err := watcher.WatchChanges(ctx, cache.ChangeRead{Key: stream, After: tail, Limit: 10}, 5*time.Second)
		Expect(err).NotTo(HaveOccurred())
		Expect(woken).To(HaveLen(1))
		Expect(woken[0].Change).To(Equal(next))
	})

	It("still reports a cursor the stream trimmed instead of waiting past it", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		stream := "{watch-" + rand.Text() + "}:changes"
		for _, key := range []string{"a", "b", "c"} {
			Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: stream, Limit: 1, Events: []cache.Change{{Kind: cache.Added, Key: key, At: base}}})).To(Succeed())
		}
		_, err := store.(cache.ChangeWatcher).WatchChanges(ctx, cache.ChangeRead{Key: stream, After: "1-0", Limit: 10}, time.Second)
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))
	})
})

type job struct {
	ID     string `json:"id"`
	Team   string `json:"team"`
	Status string `json:"status" index:"-"`
}

var _ = Describe("Collection over valkey", func() {
	It("shares writes between two processes through the watched changelog", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		errs := make(chan error, 16)
		namespace := "jobs-" + rand.Text()[:6]
		// open is one process: its own store adapter over the shared server.
		open := func() *collection.Collection[job] {
			c, err := collection.New(ctx, collection.Options[job]{
				Namespace: namespace, ID: func(j job) string { return j.ID }, Scope: func(j job) string { return j.Team },
				Store: valkey.NewStore(client, valkey.WithOpTimeout(2*time.Second)).(cache.ChangeStore), TTL: time.Hour,
				OnError: func(err error) { errs <- err },
			})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(func() { Expect(c.Close(context.Background())).To(Succeed()) })
			return c
		}
		a, b := open(), open()
		Expect(b.Query(ctx, collection.Query[job]{Scopes: []string{"core"}})).To(HaveField("Total", 0))

		Expect(a.Put(ctx, job{ID: "j1", Team: "core", Status: "running"})).To(Succeed())

		Eventually(func(g Gomega) []job {
			page, err := b.Query(ctx, collection.Query[job]{Scopes: []string{"core"}, Filters: map[string][]string{"status": {"running"}}})
			g.Expect(err).NotTo(HaveOccurred())
			return page.Items
		}).Should(ConsistOf(job{ID: "j1", Team: "core", Status: "running"}))
		Consistently(errs).ShouldNot(Receive())
	})
})
