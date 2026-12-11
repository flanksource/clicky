package cache_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

var _ = Describe("In-memory cache.ScoreRaiser", func() {
	ctx := context.Background()

	It("raises each member's score only above what it holds, and reads the scores back", func() {
		raiser := cache.NewMemory().(cache.ScoreRaiser)
		Expect(raiser.ZAddGT(ctx, "refs", map[string]float64{"a": 10, "b": 20})).To(Succeed())

		Expect(raiser.ZAddGT(ctx, "refs", map[string]float64{"a": 5, "b": 30, "c": 1})).To(Succeed())

		Expect(raiser.ZMScore(ctx, "refs", []string{"a", "b", "c", "missing"})).To(Equal(map[string]float64{"a": 10, "b": 30, "c": 1}))
	})
})

var _ = Describe("In-memory cache.ChangeTailer", func() {
	It("reads the last cursor of a changelog in one step, and none of an empty one", func(ctx SpecContext) {
		store := cache.NewMemory().(cache.ChangeStore)
		tailer := store.(cache.ChangeTailer)
		Expect(tailer.ChangeTail(ctx, "log")).To(BeEmpty())
		for _, key := range []string{"a", "b", "c"} {
			Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: "log", Limit: 10, Events: []cache.Change{{Kind: cache.Added, Key: key, At: time.Now()}}})).To(Succeed())
		}
		all, err := store.ReadChanges(ctx, cache.ChangeRead{Key: "log", Limit: 10})
		Expect(err).NotTo(HaveOccurred())

		Expect(tailer.ChangeTail(ctx, "log")).To(Equal(all[2].Cursor))
	})
})

var _ = DescribeTable("a change kind is validated",
	func(kind cache.ChangeKind, valid bool) {
		err := cache.Change{Kind: kind, Key: "dev/a", At: time.Now()}.Validate()
		if valid {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(HaveOccurred())
		}
	},
	Entry("added", cache.Added, true),
	Entry("touched", cache.Touched, true),
	Entry("unknown", cache.ChangeKind("moved"), false),
)
