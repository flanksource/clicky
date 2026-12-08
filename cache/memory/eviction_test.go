package memory

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type sizedRecord int64

func (r sizedRecord) SizeBytes() int64 { return int64(r) }

var _ = ginkgo.Describe("Size-based memory eviction", func() {
	ctx := context.Background()

	ginkgo.DescribeTable("evicts toward the byte limit in size order",
		func(policy EvictionPolicy, remaining []Entry[sizedRecord]) {
			values, err := NewCache[sizedRecord](Options{MaxBytes: 10, EvictionPolicy: policy})
			Expect(err).NotTo(HaveOccurred())
			Expect(values.Set(ctx, "doc:small", 2, 0)).To(Succeed())
			Expect(values.Set(ctx, "doc:large", 7, 0)).To(Succeed())
			Expect(values.Set(ctx, "doc:medium", 5, 0)).To(Succeed())
			Expect(collectEntries(ctx, values)).To(Equal(remaining))
		},
		ginkgo.Entry("largest first", EvictLargest, []Entry[sizedRecord]{
			{Key: "doc:medium", Value: 5, Found: true}, {Key: "doc:small", Value: 2, Found: true},
		}),
		ginkgo.Entry("smallest first", EvictSmallest, []Entry[sizedRecord]{
			{Key: "doc:large", Value: 7, Found: true},
		}),
	)

	ginkgo.It("uses key order to break size ties when enforcing both limits", func() {
		values, err := NewCache[sizedRecord](Options{MaxEntries: 2, MaxBytes: 20})
		Expect(err).NotTo(HaveOccurred())
		for _, key := range []string{"doc:b", "doc:a", "doc:c"} {
			Expect(values.Set(ctx, key, 5, 0)).To(Succeed())
		}
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[sizedRecord]{
			{Key: "doc:b", Value: 5, Found: true}, {Key: "doc:c", Value: 5, Found: true},
		}))
	})

	ginkgo.It("uses payload size to enforce an explicit count-only policy", func() {
		values, err := NewCache[string](Options{MaxEntries: 1, EvictionPolicy: EvictSmallest})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:large", "summary", 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:small", "hi", 0)).To(Succeed())
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{{Key: "doc:large", Value: "summary", Found: true}}))
	})

	ginkgo.It("sizes named byte slices and treats typed nil values as empty payloads", func() {
		type payload []byte
		values, err := NewCache[any](Options{MaxBytes: 4})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:nil", (*sizedRecord)(nil), 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:body", payload("body"), 0)).To(Succeed())
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[any]{
			{Key: "doc:body", Value: payload("body"), Found: true},
			{Key: "doc:nil", Value: (*sizedRecord)(nil), Found: true},
		}))
	})

	ginkgo.It("releases bytes on replacement, expiry, and deletion before selecting a victim", func() {
		values, err := NewCache[sizedRecord](Options{MaxBytes: 10, EvictionPolicy: EvictSmallest})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:a", 2, 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:expired", 8, 0)).To(Succeed())
		Expect(values.Expire(ctx, "doc:expired", 10*time.Millisecond)).To(Succeed())
		Eventually(func() error {
			_, err := values.Get(ctx, "doc:expired")
			return err
		}).Should(MatchError(cache.ErrKeyNotFound))
		Expect(values.Set(ctx, "doc:b", 7, 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:b", 3, 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:c", 5, 0)).To(Succeed())
		Expect(values.Del(ctx, "doc:c")).To(Succeed())
		Expect(values.Set(ctx, "doc:d", 5, 0)).To(Succeed())
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[sizedRecord]{
			{Key: "doc:a", Value: 2, Found: true}, {Key: "doc:b", Value: 3, Found: true}, {Key: "doc:d", Value: 5, Found: true},
		}))
	})

	ginkgo.It("rejects oversized replacements and unsized or negative records", func() {
		values, err := NewCache[any](Options{MaxBytes: 10, EvictionPolicy: EvictSmallest})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:a", sizedRecord(5), 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:b", "xx", 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:a", sizedRecord(11), 0)).To(MatchError(ContainSubstring("exceeds")))
		Expect(values.Set(ctx, "doc:a", sizedRecord(-1), 0)).To(MatchError(ContainSubstring("negative")))
		Expect(values.Set(ctx, "doc:b", struct{}{}, 0)).To(MatchError(ContainSubstring("Sizable")))
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[any]{
			{Key: "doc:a", Value: sizedRecord(5), Found: true}, {Key: "doc:b", Value: "xx", Found: true},
		}))
	})

	ginkgo.It("accounts for byte strings and sorted-set growth and shrinkage in the same budget", func() {
		store, err := New(Options{MaxBytes: 20})
		Expect(err).NotTo(HaveOccurred())
		Expect(store.ZAdd(ctx, "doc:set", 1, "a")).To(Succeed())
		Expect(store.ZAdd(ctx, "doc:set", 2, "b")).To(Succeed())
		Expect(store.ZAdd(ctx, "doc:set", 3, "c")).To(MatchError(ContainSubstring("exceeds")))
		Expect(store.ZRem(ctx, "doc:set", "a")).To(Succeed())
		Expect(store.Set(ctx, "doc:str", []byte("12345678901"), 0)).To(Succeed())
		Expect(store.ZRevRange(ctx, "doc:set", 0, -1)).To(Equal([]string{"b"}))
		Expect(store.Get(ctx, "doc:str")).To(Equal([]byte("12345678901")))
		Expect(store.ZAdd(ctx, "doc:set", 4, "d")).To(Succeed())
		Expect(store.ZRevRange(ctx, "doc:set", 0, -1)).To(BeEmpty())
		Expect(store.Set(ctx, "doc:z", []byte("abcdefghij"), 0)).To(Succeed())
		_, err = store.Get(ctx, "doc:str")
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
	})

	ginkgo.It("only releases the bytes for members removed by name, score, or rank", func() {
		store, err := New(Options{MaxBytes: 64})
		Expect(err).NotTo(HaveOccurred())
		const key = "doc:set"
		for score, name := range []string{"", "one", "two", "three"} {
			Expect(store.ZAdd(ctx, key, float64(score), name)).To(Succeed())
		}
		limit := store.cache.capacity
		used := func() uint64 {
			limit.mu.Lock()
			defer limit.mu.Unlock()
			return limit.bytes
		}
		Expect(store.ZRem(ctx, key, "missing")).To(Succeed())
		Expect(used()).To(Equal(uint64(43)))
		Expect(store.ZRem(ctx, key, "")).To(Succeed())
		Expect(used()).To(Equal(uint64(35)))
		Expect(store.ZRemRangeByScore(ctx, key, cache.Inclusive(2), cache.PosInf)).To(Succeed())
		Expect(used()).To(Equal(uint64(11)))
		Expect(store.ZRemRangeByRank(ctx, key, 0, -1)).To(Succeed())
		Expect(used()).To(BeZero())
		_, live := store.cache.values.GetEntryQuietly(key)
		Expect(live).To(BeFalse())
	})

	ginkgo.It("keeps the size and key indexes consistent after concurrent replacements", func() {
		const budget = 20
		values, err := NewCache[sizedRecord](Options{MaxBytes: budget, EvictionPolicy: EvictLargest})
		Expect(err).NotTo(HaveOccurred())
		var workers sync.WaitGroup
		for worker := range 8 {
			workers.Go(func() {
				defer ginkgo.GinkgoRecover()
				key := fmt.Sprintf("doc:%d", worker)
				for _, size := range []sizedRecord{1, 3, 6, 2, 5, 4} {
					Expect(values.Set(ctx, key, size, 0)).To(Succeed())
				}
			})
		}
		workers.Wait()
		var bytes int64
		entries := collectEntries(ctx, values)
		for _, entry := range entries {
			bytes += entry.Value.SizeBytes()
		}
		Expect(bytes).To(BeNumerically("<=", budget))
		values.capacity.mu.Lock()
		used, indexed := values.capacity.bytes, values.capacity.bySize.Len()
		values.capacity.mu.Unlock()
		Expect(used).To(Equal(uint64(bytes)))
		Expect(indexed).To(Equal(len(entries)))
	})
})

func collectEntries[V any](ctx context.Context, values *Cache[V]) []Entry[V] {
	var out []Entry[V]
	for entry, err := range values.Range(ctx, RangeRequest{Prefix: "doc:"}) {
		Expect(err).NotTo(HaveOccurred())
		out = append(out, entry)
	}
	return out
}
