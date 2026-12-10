package valkey_test

import (
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	rpchttp "github.com/flanksource/clicky/rpc/http"
	"github.com/flanksource/clicky/valkey"
)

// counters flattens the named metric's counters, with ok false when the
// request recorded no such metric.
func counters(timings *rpchttp.Timings, name string) (map[string]int64, time.Duration, bool) {
	for _, metric := range timings.Metrics() {
		if metric.Name != name {
			continue
		}
		out := map[string]int64{}
		for _, counter := range metric.Counters {
			out[counter.Name] = counter.Value
		}
		return out, metric.Duration, true
	}
	return nil, 0, false
}

func each(keys ...string) func(func(string) bool) { return slices.Values(keys) }

var _ = Describe("Server timing", func() {
	It("records each operation of a request with its hits, misses and errors, and keeps the store's capabilities", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client, valkey.WithServerTiming("redis"))
		_, changes := store.(cache.ChangeStore)
		_, conditional := store.(cache.ConditionalStore)
		_, watcher := store.(cache.ChangeWatcher)
		Expect([]bool{changes, conditional, watcher}).To(Equal([]bool{true, true, true}))
		request, timings := rpchttp.WithTimings(ctx)

		Expect(store.Set(request, "{t}:a", []byte("1"), time.Minute)).To(Succeed())
		_, err := store.Get(request, "{t}:a")
		Expect(err).NotTo(HaveOccurred())
		_, err = store.Get(request, "{t}:missing")
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
		for _, err := range store.MGet(request, each("{t}:a", "{t}:missing")) {
			Expect(err).NotTo(HaveOccurred())
		}
		applied, err := store.(cache.ConditionalStore).Apply(request, cache.ConditionalBatch{
			Guards: []cache.Guard{{Key: "{t}:b"}}, Writes: []cache.Write{{Key: "{t}:b", Value: []byte("2"), TTL: time.Minute}}})
		Expect(err).NotTo(HaveOccurred())
		Expect(applied).To(BeTrue())
		Expect(store.ZAdd(request, "{t}:a", 1, "member")).NotTo(Succeed(), "a sorted-set op on a string key fails")

		got, _, ok := counters(timings, "redis")
		Expect(ok).To(BeTrue())
		Expect(got).To(Equal(map[string]int64{"ops": 6, "hits": 2, "misses": 2, "errors": 1}))
	})

	It("records a blocking change watch as its read alone, not the wait", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client, valkey.WithServerTiming("redis"))
		request, timings := rpchttp.WithTimings(ctx)
		block := 300 * time.Millisecond

		entries, err := store.(cache.ChangeWatcher).WatchChanges(request, cache.ChangeRead{Key: "{t}:changes", Limit: 10}, block)

		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty())
		got, duration, _ := counters(timings, "redis")
		Expect(got["ops"]).To(Equal(int64(1)))
		Expect(duration).To(BeNumerically("<", block))
	})

	It("records nothing for a store built without it, even under a collector", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client)
		request, timings := rpchttp.WithTimings(ctx)

		Expect(store.Set(request, "{t}:a", []byte("1"), time.Minute)).To(Succeed())

		Expect(timings.Metrics()).To(BeEmpty())
	})
})
