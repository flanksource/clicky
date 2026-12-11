package cache_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

var _ = Describe("In-memory guarded sorted-set writes", func() {
	ctx := context.Background()

	It("adds members and sets the set's expiry with the writes, only while the guards hold", func() {
		store := cache.NewMemory().(cache.ConditionalStore)
		batch := cache.ConditionalBatch{
			Guards:  []cache.Guard{{Key: "rev", Value: []byte("1")}},
			Writes:  []cache.Write{{Key: "payload", Value: []byte("v2"), TTL: time.Minute}},
			ZWrites: []cache.ZWrite{{Key: "members", Members: map[string]float64{"a": 1, "b": 2}, TTL: time.Minute}},
		}

		Expect(store.Apply(ctx, batch)).To(BeFalse())
		Expect(store.ZRevRange(ctx, "members", 0, -1)).To(BeEmpty(), "a failed guard writes no member")

		Expect(store.Set(ctx, "rev", []byte("1"), time.Minute)).To(Succeed())
		Expect(store.Apply(ctx, batch)).To(BeTrue())
		Expect(store.ZRevRange(ctx, "members", 0, -1)).To(Equal([]string{"b", "a"}))
	})

	DescribeTable("rejects a batch whose sorted-set writes are malformed or exceed the operation limit",
		func(zwrites []cache.ZWrite) {
			batch := cache.ConditionalBatch{Guards: []cache.Guard{{Key: "g"}}, Writes: []cache.Write{{Key: "w", Value: []byte("v"), TTL: time.Minute}}, ZWrites: zwrites}
			Expect(batch.Validate()).To(MatchError(ContainSubstring("conditional")))
		},
		Entry("no key", []cache.ZWrite{{Members: map[string]float64{"a": 1}}}),
		Entry("no members", []cache.ZWrite{{Key: "z"}}),
		Entry("negative ttl", []cache.ZWrite{{Key: "z", Members: map[string]float64{"a": 1}, TTL: -time.Second}}),
		Entry("over 256 operations", zwrites(255)),
	)
})

func zwrites(n int) []cache.ZWrite {
	out := make([]cache.ZWrite, n)
	for i := range out {
		out[i] = cache.ZWrite{Key: "z", Members: map[string]float64{"a": 1}}
	}
	return out
}
