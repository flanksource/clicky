package memory

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/maypok86/otter/v2"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMemory(t *testing.T) {
	RegisterFailHandler(ginkgo.Fail)
	ginkgo.RunSpecs(t, "Indexed Memory Cache Suite")
}

var _ = ginkgo.Describe("Indexed memory cache", func() {
	var ctx context.Context
	var store *Store

	ginkgo.BeforeEach(func() {
		ctx = context.Background()
		var err error
		store, err = New(Options{})
		Expect(err).NotTo(HaveOccurred())
	})

	ginkgo.It("seeks a literal prefix and intersects it with half-open full-key bounds", func() {
		for _, key := range []string{"group:[*]:c", "other", "group:[*]:b", "group:[0]:a", "group:[*]:a", "group:[*]:"} {
			Expect(store.Set(ctx, key, []byte(key), 0)).To(Succeed())
		}
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "group:[*]:"})).To(Equal([]string{
			"group:[*]:", "group:[*]:a", "group:[*]:b", "group:[*]:c",
		}))
		Expect(rangeKeys(ctx, store, RangeRequest{
			Prefix: "group:[*]:", Start: "group:[*]:a", End: "group:[*]:c",
		})).To(Equal([]string{"group:[*]:a", "group:[*]:b"}))
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "group:[*]:", Start: "other"})).To(BeEmpty())
	})

	ginkgo.It("orders empty and binary keys and stops at the exclusive end", func() {
		for _, key := range []string{"\xff\x00", "next", "", "\xff", "\xff\xff"} {
			Expect(store.Set(ctx, key, nil, 0)).To(Succeed())
		}
		Expect(rangeKeys(ctx, store, RangeRequest{End: "next"})).To(Equal([]string{""}))
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "\xff"})).To(Equal([]string{"\xff", "\xff\x00", "\xff\xff"}))
	})

	ginkgo.It("yields the current value by copy and lets callers write or stop inside the range", func() {
		data := []byte("original")
		Expect(store.Set(ctx, "doc:a", data, 0)).To(Succeed())
		Expect(store.Set(ctx, "doc:b", nil, 0)).To(Succeed())
		data[0] = 'X'
		for entry, err := range store.Range(ctx, RangeRequest{Prefix: "doc:"}) {
			Expect(err).NotTo(HaveOccurred())
			Expect(entry).To(Equal(cache.Entry{Key: "doc:a", Value: []byte("original"), Found: true}))
			entry.Value[0] = 'X'
			Expect(store.Set(ctx, "doc:c", nil, 0)).To(Succeed())
			break
		}
		Expect(store.Get(ctx, "doc:a")).To(Equal([]byte("original")))
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "doc:"})).To(Equal([]string{"doc:a", "doc:b", "doc:c"}))
	})

	ginkgo.It("reports cancellation once when a caller cancels during the range", func() {
		Expect(store.Set(ctx, "doc:a", nil, 0)).To(Succeed())
		Expect(store.Set(ctx, "doc:b", nil, 0)).To(Succeed())
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var keys []string
		var errs []error
		for entry, err := range store.Range(ctx, RangeRequest{}) {
			if err != nil {
				errs = append(errs, err)
				continue
			}
			keys = append(keys, entry.Key)
			cancel()
		}
		Expect(keys).To(Equal([]string{"doc:a"}))
		Expect(errs).To(Equal([]error{context.Canceled}))
	})

	ginkgo.It("excludes deleted and expired keys and keeps the replacement indexed", func() {
		for _, key := range []string{"doc:deleted", "doc:expired", "doc:replaced"} {
			Expect(store.Set(ctx, key, nil, 0)).To(Succeed())
		}
		Expect(store.Del(ctx, "doc:deleted")).To(Succeed())
		for _, key := range []string{"doc:expired", "doc:replaced"} {
			Expect(store.Expire(ctx, key, time.Nanosecond)).To(Succeed())
		}
		Expect(store.Set(ctx, "doc:replaced", []byte("replacement"), 0)).To(Succeed())
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "doc:"})).To(Equal([]string{"doc:replaced"}))
		Expect(store.Get(ctx, "doc:replaced")).To(Equal([]byte("replacement")))
	})

	ginkgo.It("evicts from the ordered index when Otter enforces its capacity", func() {
		bounded, err := New(Options{MaxEntries: 1})
		Expect(err).NotTo(HaveOccurred())
		for _, key := range []string{"doc:a", "doc:b", "doc:c"} {
			Expect(bounded.Set(ctx, key, nil, 0)).To(Succeed())
		}
		bounded.cache.values.CleanUp()
		bounded.cache.keys.mu.Lock()
		indexed := bounded.cache.keys.tree.Len()
		bounded.cache.keys.mu.Unlock()
		Expect(indexed).To(Equal(1))
		Expect(rangeKeys(ctx, bounded, RangeRequest{Prefix: "doc:"})).To(HaveLen(1))
	})

	ginkgo.It("preserves a key's expiry on ZAdd and clears it on persistent Set or Expire", func() {
		const key = "doc:ttl"
		Expect(store.Set(ctx, key, nil, time.Minute)).To(Succeed())
		original, found := store.cache.values.GetEntryQuietly(key)
		Expect(found).To(BeTrue())
		Expect(store.ZAdd(ctx, key, 1, "alice")).To(Succeed())
		Expect(store.ZAdd(ctx, key, 2, "bob")).To(Succeed())
		promoted, found := store.cache.values.GetEntryQuietly(key)
		Expect(found).To(BeTrue())
		Expect(promoted.ExpiresAtNano).To(Equal(original.ExpiresAtNano))
		Expect(store.Expire(ctx, key, 0)).To(Succeed())
		persistent, found := store.cache.values.GetEntryQuietly(key)
		Expect(found).To(BeTrue())
		Expect(persistent.ExpiresAtNano).To(BeNumerically(">", original.ExpiresAtNano))
		Expect(store.Expire(ctx, key, time.Minute)).To(Succeed())
		Expect(store.Set(ctx, key, []byte("persist"), 0)).To(Succeed())
		replaced, found := store.cache.values.GetEntryQuietly(key)
		Expect(found).To(BeTrue())
		Expect(replaced.ExpiresAtNano).To(Equal(persistent.ExpiresAtNano))
	})

	ginkgo.It("persists non-positive Set TTLs on creation and replacement with access expiry enabled", func() {
		clock := new(testClock)
		clock.now.Store(time.Now().UnixNano())
		bounded, err := New(Options{MaxBytes: 64}, otter.Options[string, []byte]{
			Clock: clock, ExpiryCalculator: otter.ExpiryAccessing[string, []byte](time.Second),
		})
		Expect(err).NotTo(HaveOccurred())
		for _, ttl := range []time.Duration{0, -time.Second} {
			Expect(bounded.Set(ctx, "created", []byte("new"), ttl)).To(Succeed())
			Expect(bounded.Set(ctx, "replaced", []byte("temporary"), time.Minute)).To(Succeed())
			Expect(bounded.Set(ctx, "replaced", []byte("updated"), ttl)).To(Succeed())
			Expect(bounded.Get(ctx, "created")).To(Equal([]byte("new")))
			Expect(bounded.GetOrLoad(ctx, "replaced", nil)).To(Equal([]byte("updated")))
			loader := otter.LoaderFunc[string, []byte](func(context.Context, string) ([]byte, error) {
				return []byte("loaded"), nil
			})
			Expect(bounded.GetOrLoad(ctx, "loaded", loader)).To(Equal([]byte("loaded")))
			clock.now.Add(int64(2 * time.Minute))
			Expect(rangeKeys(ctx, bounded, RangeRequest{})).To(Equal([]string{"created", "replaced"}))
			Expect(bounded.Del(ctx, "created")).To(Succeed())
		}
	})

	ginkgo.It("shares one keyspace with MGet and the sorted-set operations", func() {
		Expect(store.Set(ctx, "doc:a", nil, 0)).To(Succeed())
		Expect(store.Set(ctx, "doc:z", []byte("string"), 0)).To(Succeed())
		Expect(store.ZAdd(ctx, "doc:z", 10, "alice")).To(Succeed())
		Expect(store.ZAdd(ctx, "doc:z", 10, "bob")).To(Succeed())
		Expect(store.ZAdd(ctx, "doc:z", 20, "carol")).To(Succeed())
		Expect(store.ZRangeByScore(ctx, "doc:z", cache.Inclusive(10), cache.Exclusive(20))).To(Equal([]string{"alice", "bob"}))
		Expect(store.ZRevRange(ctx, "doc:z", 0, -1)).To(Equal([]string{"carol", "bob", "alice"}))
		Expect(store.ZRemRangeByRank(ctx, "doc:z", 0, 0)).To(Succeed())
		Expect(store.ZRemRangeByScore(ctx, "doc:z", cache.Exclusive(10), cache.PosInf)).To(Succeed())
		Expect(store.ZRevRange(ctx, "doc:z", 0, -1)).To(Equal([]string{"bob"}))
		var entries []cache.Entry
		for entry, err := range store.MGet(ctx, slices.Values([]string{"doc:z", "doc:a"})) {
			Expect(err).NotTo(HaveOccurred())
			entries = append(entries, entry)
		}
		Expect(entries).To(Equal([]cache.Entry{{Key: "doc:z"}, {Key: "doc:a", Found: true}}))
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "doc:"})).To(Equal([]string{"doc:a"}))
		Expect(store.Set(ctx, "doc:z", []byte("new"), 0)).To(Succeed())
		Expect(store.ZRevRange(ctx, "doc:z", 0, -1)).To(BeEmpty())
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "doc:"})).To(Equal([]string{"doc:a", "doc:z"}))
	})

	ginkgo.It("keeps the live generation indexed after concurrent replacements and scans", func() {
		const key = "doc:shared"
		var workers sync.WaitGroup
		for range 8 {
			workers.Go(func() {
				defer ginkgo.GinkgoRecover()
				for range 50 {
					Expect(store.Set(ctx, key, []byte("data"), 0)).To(Succeed())
					Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "doc:"})).To(HaveLen(1))
				}
			})
		}
		workers.Wait()
		Expect(rangeKeys(ctx, store, RangeRequest{Prefix: "doc:"})).To(Equal([]string{key}))
	})
})

func rangeKeys(ctx context.Context, store *Store, req RangeRequest) []string {
	var keys []string
	for entry, err := range store.Range(ctx, req) {
		Expect(err).NotTo(HaveOccurred())
		keys = append(keys, entry.Key)
	}
	return keys
}
