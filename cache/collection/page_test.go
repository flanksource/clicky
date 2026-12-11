package collection

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

// l0Members is how many records the L0 page specs and benchmarks hold.
const l0Members = 5000

// l0Collection is a collection whose "dev" scope holds n records in L0,
// warmed from an L2 a writer filled, over store.
func l0Collection(store cache.ChangeStore, n int, onError func(error)) (*Collection[visit], error) {
	ctx := context.Background()
	rows := manyVisits(n, epoch)
	opts := Options[visit]{Namespace: "visits", ID: func(v visit) string { return v.ID }, Scope: func(v visit) string { return v.Team },
		Store: store, TTL: 24 * time.Hour, OnError: onError}
	writer, err := New(ctx, opts)
	if err != nil {
		return nil, err
	}
	err = writer.Warm(ctx, func(yield func(visit, error) bool) {
		for _, r := range rows {
			if !yield(r, nil) {
				return
			}
		}
	})
	if err = errors.Join(err, writer.Close(ctx)); err != nil {
		return nil, err
	}
	opts.Prewarm = Prewarm{Count: n, Batch: 1000, Within: time.Minute}
	opts.SourceMany = func(context.Context, string, []string) ([]visit, error) {
		return nil, fmt.Errorf("the warm reads L2 only")
	}
	c, err := New(ctx, opts)
	if err != nil {
		return nil, err
	}
	return c, c.Prewarm(ctx, "dev")
}

// l0Pages are newest-first pages L0 answers: plain, filtered, and matched by
// a predicate no index covers.
var l0Pages = []struct {
	name  string
	query Query[visit]
}{
	{"newest 50", Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 50}},
	{"filtered newest 50", Query[visit]{Scopes: []string{"dev"}, Filters: map[string][]string{"status": {"open"}}, Desc: true, Limit: 50}},
	{"matched newest 50", Query[visit]{Scopes: []string{"dev"}, Desc: true, Limit: 50, Match: func(v visit) bool { return strings.HasSuffix(v.ID, "7") }}},
}

var _ = Describe("L0 pages", func() {
	ctx := context.Background()

	It("are answered from L0 with no store call", func() {
		trips := newTripStore(memoryStore())
		c, err := l0Collection(trips, l0Members, func(err error) { Fail(err.Error()) })
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = c.Close(context.Background()) })
		Expect(held(c, "dev")).To(HaveLen(l0Members))
		trips.reset()

		for _, page := range l0Pages {
			got, err := c.Query(ctx, page.query)
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Items).To(HaveLen(50), page.name)
			Expect(got.Items[0].Updated.After(got.Items[49].Updated)).To(BeTrue(), page.name)
		}

		Expect(trips.trips()).To(BeEmpty())
		Expect(c.Stats("dev").Hits.QueryL0).To(Equal(int64(len(l0Pages))))
	})
})

// BenchmarkL0Page measures a newest-first 50-record page L0 answers out of
// l0Members records.
func BenchmarkL0Page(b *testing.B) {
	c, err := l0Collection(memoryStore(), l0Members, func(err error) { b.Errorf("collection: %v", err) })
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = c.Close(context.Background()) })
	ctx := context.Background()
	for _, page := range l0Pages {
		b.Run(page.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := c.Query(ctx, page.query); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
