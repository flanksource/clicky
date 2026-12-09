package swr

import (
	"context"
	"time"

	"github.com/flanksource/clicky/cache"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("SWR change log", func() {
	It("records committed additions, revision changes and removals once across cache instances", func(ctx SpecContext) {
		store := cache.NewMemory().(cache.ConditionalStore)
		scope := Scope{Prefix: "app:alpha:repos", Group: "connection"}
		cfg := Config{Shared: store, ChangeLogLimit: 10, Policy: Policy{
			FreshFor: time.Minute, MaxFreshFor: time.Hour, MaxLocalAge: time.Hour, MaxSharedAge: time.Hour,
		}}
		writer, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		other, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		ids := []string{"repo"}
		for _, rev := range []string{"1", "1", "2"} {
			Expect(writer.Revalidate(ctx, scope, Refresh[string]{IDs: ids, Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) {
				return map[string]Loaded[string]{"repo": {Data: "repo", Revision: rev}}, nil
			}})).To(Succeed())
		}
		Expect(other.Invalidate(ctx, scope, Invalidation{IDs: ids})).To(Succeed())
		Expect(other.Invalidate(ctx, scope, Invalidation{IDs: []string{"repo", "repo"}, Delete: true})).To(Succeed())
		Expect(writer.Invalidate(ctx, scope, Invalidation{IDs: ids, Delete: true})).To(Succeed())
		feed, err := other.Changes(scope)
		Expect(err).NotTo(HaveOccurred())
		first, err := feed.Read(ctx, "", 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		Expect(first[0].Change.At).NotTo(BeZero())
		Expect(first[0].Change).To(Equal(cache.Change{
			Kind: cache.Added, Key: "repo", Revision: "1", At: first[0].Change.At,
		}))
		remaining, err := feed.Read(ctx, first[0].Cursor, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(remaining).To(HaveLen(2))
		Expect(remaining[0].Change.Kind).To(Equal(cache.Updated))
		Expect(remaining[0].Change.Revision).To(Equal("2"))
		Expect(remaining[1].Change.Kind).To(Equal(cache.Removed))
		otherFeed, err := other.Changes(Scope{Prefix: "app:beta:repos", Group: scope.Group})
		Expect(err).NotTo(HaveOccurred())
		Expect(otherFeed.Read(ctx, "", 10)).To(BeEmpty())
	})
})
