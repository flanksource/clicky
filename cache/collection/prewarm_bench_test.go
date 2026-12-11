package collection

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache"
)

// rankedRun ranks by Updated, which is also its sort index, so L0 can answer
// newest-first pages.
type rankedRun struct {
	ID          string    `json:"id"`
	Environment string    `json:"environment"`
	Status      string    `json:"status" index:"-"`
	Updated     time.Time `json:"updated" index:"-,sort" cache:"ref"`
}

// prewarmCount is how many records each scope's L0 holds in the prewarm
// benchmarks: 1,000 of each scope's 2,500.
const prewarmCount = 1000

func rankedRuns() []rankedRun {
	statuses := []string{"passed", "failed", "running", "queued"}
	out := make([]rankedRun, benchRecords)
	for i := range out {
		out[i] = rankedRun{ID: fmt.Sprintf("r%06d", i), Environment: benchScopes[i%len(benchScopes)],
			Status: statuses[(i/len(benchScopes))%len(statuses)], Updated: epoch.Add(time.Duration(i) * time.Second)}
	}
	return out
}

func rankedOptions(b *testing.B, store cache.ChangeStore, prewarm Prewarm, rows map[string]rankedRun) Options[rankedRun] {
	return Options[rankedRun]{
		Namespace: "bench-ranked", ID: func(r rankedRun) string { return r.ID }, Scope: func(r rankedRun) string { return r.Environment },
		Store: store, TTL: time.Hour, Prewarm: prewarm,
		OnError: func(err error) { b.Errorf("collection: %v", err) },
		SourceMany: func(_ context.Context, _ string, ids []string) ([]rankedRun, error) {
			out := make([]rankedRun, 0, len(ids))
			for _, id := range ids {
				if r, ok := rows[id]; ok {
					out = append(out, r)
				}
			}
			return out, nil
		},
	}
}

// seededRanked is an L2 holding benchRecords ranked records, written and
// ranked by a process that has since closed.
func seededRanked(b *testing.B) (cache.ChangeStore, map[string]rankedRun) {
	b.Helper()
	ctx := context.Background()
	store := cache.NewMemory().(cache.ChangeStore)
	rows := map[string]rankedRun{}
	opts := rankedOptions(b, store, Prewarm{}, rows)
	opts.SourceMany = nil
	writer, err := New(ctx, opts)
	if err != nil {
		b.Fatal(err)
	}
	for _, r := range rankedRuns() {
		rows[r.ID] = r
		if err := writer.Put(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
	if err := writer.Close(ctx); err != nil { // flushes the ranks
		b.Fatal(err)
	}
	return store, rows
}

func openPrewarmed(b *testing.B, store cache.ChangeStore, rows map[string]rankedRun) *Collection[rankedRun] {
	b.Helper()
	c, err := New(context.Background(), rankedOptions(b, store, Prewarm{Count: prewarmCount}, rows))
	if err != nil {
		b.Fatal(err)
	}
	return c
}

func BenchmarkCollectionPrewarm(b *testing.B) {
	ctx := context.Background()
	store, rows := seededRanked(b)

	// A new process warms each scope's 1,000 highest-ranked records from L2.
	b.Run("warm 4 scopes of 1,000 from L2", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			c := openPrewarmed(b, store, rows)
			b.StartTimer()
			if err := c.Prewarm(ctx, benchScopes...); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
			if err := c.Close(ctx); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
	})

	c := openPrewarmed(b, store, rows)
	b.Cleanup(func() { _ = c.Close(context.Background()) })
	if err := c.Prewarm(ctx, benchScopes...); err != nil {
		b.Fatal(err)
	}
	// The last 4,000 records are every scope's 1,000 highest-ranked.
	held := rankedRuns()[benchRecords-len(benchScopes)*prewarmCount:]
	b.Run("Get, L0 hit", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			r := held[(i*7)%len(held)]
			if _, err := c.Get(ctx, Key{Scope: r.Environment, ID: r.ID}); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	for _, q := range []struct {
		name  string
		query Query[rankedRun]
		// newest is the first item the page must start with.
		newest string
	}{
		{"Query one scope, newest 50, covered by L0", Query[rankedRun]{Scopes: []string{"prod"}, Desc: true, Limit: 50}, "r009999"},
		{"Query one scope, filter, page 50, L0 only (Partial)", Query[rankedRun]{Scopes: []string{"prod"}, Filters: map[string][]string{"status": {"failed"}}, Desc: true, Limit: 50}, "r009991"},
	} {
		page, err := c.Query(ctx, q.query)
		if err != nil || len(page.Items) != q.query.Limit || page.Items[0].ID != q.newest {
			b.Fatalf("%s: got %d items starting %v, want %d starting %s: %v", q.name, len(page.Items), page.Items, q.query.Limit, q.newest, err)
		}
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := c.Query(ctx, q.query); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
