package collection

import (
	"context"
	"iter"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	rpchttp "github.com/flanksource/clicky/rpc/http"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const backendLatency = 15 * time.Millisecond

func querySQL(ctx context.Context) {
	defer rpchttp.Track(ctx, "sql")()
	time.Sleep(backendLatency)
}

type timedBatchStore struct{ cache.ChangeStore }

func (s timedBatchStore) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	return func(yield func(cache.Entry, error) bool) {
		defer rpchttp.Track(ctx, "redis")()
		time.Sleep(backendLatency)
		s.ChangeStore.MGet(ctx, keys)(yield)
	}
}

var _ = Describe("Collection nested timing", func() {
	It("preserves SQL time separately from loading a missing record", func(ctx SpecContext) {
		want := runs()[0]
		c := newHarness().open(func(o *Options[run]) {
			o.Source = func(ctx context.Context, _ Key) (run, error) {
				querySQL(ctx)
				return want, nil
			}
		})
		request, timings := rpchttp.WithTimings(ctx)
		Expect(c.Get(request, Key{Scope: want.Environment, ID: want.ID})).To(Equal(want))
		expectSeparateTiming(timings, "sql", "cache.source")
	})

	It("preserves SQL time and row counts separately from querying the source", func(ctx SpecContext) {
		want := runs()[0]
		c := newHarness().open(func(o *Options[run]) {
			o.Ref = Ref(func(r run) time.Time { return r.StartedAt })
			o.Prewarm = Prewarm{Count: 1}
			o.SourceMany = func(context.Context, string, []string) ([]run, error) { return nil, nil }
			o.QuerySource = func(ctx context.Context, _ Query[run]) (Page[run], error) {
				querySQL(ctx)
				return Page[run]{Items: []run{want}, Total: 1}, nil
			}
		})
		request, timings := rpchttp.WithTimings(ctx)
		Expect(c.Query(request, Query[run]{Scopes: []string{want.Environment}})).To(Equal(Page[run]{Items: []run{want}, Total: 1}))
		expectSeparateTiming(timings, "sql", "collection.querysource")
		rows, ok := timings.Counter("collection.querysource", "rows")
		Expect(ok).To(BeTrue())
		Expect(rows).To(Equal(int64(1)))
	})

	It("records Redis time once when a registry list first prewarms a scope", func(ctx SpecContext) {
		h := newHarness()
		want := runs()[0]
		put(h.open(), want)
		h.store = timedBatchStore{h.store}
		reader := h.open(func(o *Options[run]) { o.Prewarm = Prewarm{All: true} })
		source := reader.Resource(ResourceOptions[run]{Scopes: func(context.Context) ([]string, error) {
			return []string{want.Environment}, nil
		}})
		request, timings := rpchttp.WithTimings(ctx)
		rows, err := source.Rows(request, registry.Request{})
		Expect(err).NotTo(HaveOccurred())
		var got []run
		for row, err := range rows {
			Expect(err).NotTo(HaveOccurred())
			got = append(got, row)
		}
		Expect(got).To(Equal([]run{want}))
		expectSeparateTiming(timings, "redis", "collection.prewarm", "cache.coverage")
		records, ok := timings.Counter("collection.prewarm", "records")
		Expect(ok).To(BeTrue())
		Expect(records).To(Equal(int64(1)))
	})
})

func expectSeparateTiming(timings *rpchttp.Timings, backend string, enclosing ...string) {
	GinkgoHelper()
	backendTime, ok := timings.Duration(backend)
	Expect(ok).To(BeTrue(), timings.Header())
	Expect(backendTime).To(BeNumerically(">=", backendLatency))
	for _, name := range enclosing {
		phaseTime, ok := timings.Duration(name)
		Expect(ok).To(BeTrue(), timings.Header())
		Expect(phaseTime).To(BeNumerically("<", backendTime), timings.Header())
	}
}
