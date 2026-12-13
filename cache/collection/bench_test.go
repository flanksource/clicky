package collection

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache"
)

// benchRecords is the collection size the query and load benchmarks use:
// four scopes of 2,500 records.
const benchRecords = 10_000

var benchScopes = []string{"dev", "qa", "uat", "prod"}

func benchRuns(n int) []run {
	statuses := []string{"passed", "failed", "running", "queued"}
	labels := [][]string{{"smoke"}, {"smoke", "gl"}, {"regression"}, nil}
	out := make([]run, n)
	for i := range n {
		out[i] = run{
			ID: fmt.Sprintf("r%06d", i), Environment: benchScopes[i%len(benchScopes)],
			Status: statuses[(i/len(benchScopes))%len(statuses)], Labels: labels[i%len(labels)],
			StartedAt: epoch.Add(time.Duration(i) * time.Second), Count: i,
		}
	}
	return out
}

type benchConfig struct {
	store       cache.ChangeStore
	snapshot    SnapshotPolicy
	partitioned bool
	// resyncs, when set, counts follower resyncs instead of failing on them:
	// a write burst that outruns ChangeRetention per poll trims the changelog
	// past the follower's cursor.
	resyncs *atomic.Int64
}

func openBench(b *testing.B, cfg benchConfig) *Collection[run] {
	b.Helper()
	c, err := New(context.Background(), Options[run]{
		Namespace: "bench", ID: func(r run) string { return r.ID }, Scope: func(r run) string { return r.Environment },
		Store: cfg.store, TTL: time.Hour, Snapshot: cfg.snapshot, Partitioned: cfg.partitioned,
		OnError: func(err error) {
			if cfg.resyncs != nil && strings.Contains(err.Error(), "changelog trimmed past this process's cursor") {
				cfg.resyncs.Add(1)
				return
			}
			b.Errorf("collection: %v", err)
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	return c
}

func closeAfter(b *testing.B, c *Collection[run]) *Collection[run] {
	b.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// seededBench is a collection over an L2 holding benchRecords records.
func seededBench(b *testing.B, snapshot SnapshotPolicy) (*Collection[run], cache.ChangeStore) {
	b.Helper()
	store := cache.NewMemory().(cache.ChangeStore)
	c := closeAfter(b, openBench(b, benchConfig{store: store, snapshot: snapshot}))
	for _, r := range benchRuns(benchRecords) {
		if err := c.Put(context.Background(), r); err != nil {
			b.Fatal(err)
		}
	}
	return c, store
}

func BenchmarkCollectionPut(b *testing.B) {
	ctx := context.Background()
	var resyncs atomic.Int64
	c := closeAfter(b, openBench(b, benchConfig{store: cache.NewMemory().(cache.ChangeStore), resyncs: &resyncs}))
	records := benchRuns(1024)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		r := records[i%len(records)]
		r.Count = i
		if err := c.Put(ctx, r); err != nil {
			b.Fatal(err)
		}
		i++
	}
	b.ReportMetric(float64(resyncs.Load()), "resyncs")
}

func BenchmarkCollectionGet(b *testing.B) {
	ctx := context.Background()
	c, _ := seededBench(b, SnapshotPolicy{})
	records := benchRuns(benchRecords)
	keys := make([]Key, 1024)
	for i := range keys {
		r := records[i*7]
		keys[i] = Key{Scope: r.Environment, ID: r.ID}
	}
	b.Run("L1 hit", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			if _, err := c.Get(ctx, keys[i%len(keys)]); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	b.Run("L2 read", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			k := keys[i%len(keys)]
			c.MarkStale(ctx, k)
			if _, err := c.Get(ctx, k); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
}

func BenchmarkCollectionQuery(b *testing.B) {
	ctx := context.Background()
	c, _ := seededBench(b, SnapshotPolicy{})
	queries := []struct {
		name  string
		query Query[run]
	}{
		{"one scope, filter, page 50", Query[run]{Scopes: []string{"prod"}, Filters: map[string][]string{"status": {"failed"}}, Desc: true, Limit: 50}},
		{"all scopes, filter, page 50", Query[run]{Filters: map[string][]string{"status": {"failed"}}, Desc: true, Limit: 50}},
		{"all scopes, two filters, page 50", Query[run]{Filters: map[string][]string{"status": {"failed", "running"}, "labels": {"smoke", "!gl"}}, Desc: true, Limit: 50}},
		{"all scopes, no filter, page 50", Query[run]{Desc: true, Limit: 50}},
		{"all scopes, Match predicate, page 50", Query[run]{Match: func(r run) bool { return r.Count%10 == 0 }, Desc: true, Limit: 50}},
	}
	for _, q := range queries {
		if _, err := c.Query(ctx, q.query); err != nil {
			b.Fatal(err)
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

func BenchmarkCollectionCounts(b *testing.B) {
	ctx := context.Background()
	c, _ := seededBench(b, SnapshotPolicy{})
	q := Query[run]{Filters: map[string][]string{"labels": {"smoke"}}}
	if _, err := c.Counts(ctx, q, "status"); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := c.Counts(ctx, q, "status"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCollectionAuthorizedRead(b *testing.B) {
	ctx := context.Background()
	records := benchRuns(benchRecords)
	for _, mode := range []struct {
		name        string
		partitioned bool
		visible     func(run) bool
	}{
		{name: "collection"},
		{name: "partitions", partitioned: true},
		{name: "partitions with visibility", partitioned: true, visible: func(r run) bool { return r.Count%10 == 0 }},
	} {
		b.Run(mode.name, func(b *testing.B) {
			c := closeAfter(b, openBench(b, benchConfig{partitioned: mode.partitioned}))
			if _, err := c.putMany(ctx, records, batchOptions{}); err != nil {
				b.Fatal(err)
			}
			opts := ResourceOptions[run]{Scopes: func(context.Context) ([]string, error) { return benchScopes[:2], nil }}
			if mode.visible != nil {
				opts.Visible = func(context.Context) (func(run) bool, error) { return mode.visible, nil }
			}
			access := c.Access(opts)
			q := Query[run]{Desc: true, Limit: 50}
			if _, err := access.Query(ctx, q); err != nil {
				b.Fatal(err)
			}
			b.Run("page 50", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := access.Query(ctx, q); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("facet counts", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := access.Counts(ctx, q, "status"); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

// BenchmarkCollectionLoadScopes measures a new process's first query: it
// loads all four scopes' indexes, by reading every record from L2 or from a
// persisted snapshot.
func BenchmarkCollectionLoadScopes(b *testing.B) {
	ctx := context.Background()
	for _, mode := range []struct {
		name     string
		snapshot SnapshotPolicy
	}{
		{"rebuild from records", SnapshotPolicy{}},
		{"from snapshot", SnapshotPolicy{Every: 1 << 30}},
	} {
		b.Run(mode.name, func(b *testing.B) {
			seeded, store := seededBench(b, mode.snapshot)
			if _, err := seeded.Query(ctx, Query[run]{Limit: 1}); err != nil {
				b.Fatal(err)
			}
			if err := seeded.Close(ctx); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				c := openBench(b, benchConfig{store: store, snapshot: mode.snapshot})
				b.StartTimer()
				if _, err := c.Query(ctx, Query[run]{Limit: 1}); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if err := c.Close(ctx); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}
