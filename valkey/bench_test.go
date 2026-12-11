package valkey_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	valkeygo "github.com/valkey-io/valkey-go"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
)

// benchStore connects to CLICKY_TEST_REDIS_ADDRESS when it is set, and to an
// in-process miniredis otherwise. The numbers the cache guide publishes come
// from a real server.
func benchStore(b *testing.B) cache.ChangeStore {
	b.Helper()
	address := os.Getenv("CLICKY_TEST_REDIS_ADDRESS")
	if address == "" {
		server, err := miniredis.Run()
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(server.Close)
		address = server.Addr()
	}
	client, err := valkeygo.NewClient(valkeygo.ClientOption{InitAddress: []string{address}, DisableCache: true})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(client.Close)
	return valkey.NewStore(client, valkey.WithOpTimeout(5*time.Second)).(cache.ChangeStore)
}

func BenchmarkStore(b *testing.B) {
	ctx := context.Background()
	store := benchStore(b)
	prefix := "bench:{" + rand.Text() + "}:"
	payload := []byte(strings.Repeat("x", 512))
	keys := make([]string, 100)
	for i := range keys {
		keys[i] = fmt.Sprintf("%skey-%03d", prefix, i)
		if err := store.Set(ctx, keys[i], payload, time.Hour); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("Get 512B", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			if _, err := store.Get(ctx, keys[i%len(keys)]); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	b.Run("Set 512B", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			if err := store.Set(ctx, keys[i%len(keys)], payload, time.Hour); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	b.Run("MGet 100x512B", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, err := range store.MGet(ctx, func(yield func(string) bool) {
				for _, k := range keys {
					if !yield(k) {
						return
					}
				}
			}) {
				if err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("Apply guard+2 writes+changelog", func(b *testing.B) {
		b.ReportAllocs()
		revision := prefix + "revision-" + rand.Text()
		previous := []byte(nil)
		i := 0
		for b.Loop() {
			next := []byte(fmt.Sprint(i))
			ok, err := store.Apply(ctx, cache.ConditionalBatch{
				Guards: []cache.Guard{{Key: revision, Value: previous}},
				Writes: []cache.Write{{Key: revision, Value: next, TTL: time.Hour}, {Key: prefix + "payload", Value: payload, TTL: time.Hour}},
				Changes: &cache.ChangeBatch{Key: prefix + "changes", Limit: 10_000,
					Events: []cache.Change{{Kind: cache.Updated, Key: "payload", Revision: string(next), At: time.Now()}}},
			})
			if err != nil || !ok {
				b.Fatalf("apply %d: ok=%v err=%v", i, ok, err)
			}
			previous = next
			i++
		}
	})
}

type benchRun struct {
	ID          string    `json:"id"`
	Environment string    `json:"environment" index:"-"`
	Status      string    `json:"status" index:"-"`
	Labels      []string  `json:"labels" index:"-,multi"`
	StartedAt   time.Time `json:"startedAt" index:"-,sort"`
	Count       int       `json:"count"`
}

const benchRecords = 10_000

var benchScopes = []string{"dev", "qa", "uat", "prod"}

func benchRuns() []benchRun {
	statuses := []string{"passed", "failed", "running", "queued"}
	labels := [][]string{{"smoke"}, {"smoke", "gl"}, {"regression"}, nil}
	epoch := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	out := make([]benchRun, benchRecords)
	for i := range out {
		out[i] = benchRun{ID: fmt.Sprintf("r%06d", i), Environment: benchScopes[i%len(benchScopes)],
			Status: statuses[(i/len(benchScopes))%len(statuses)], Labels: labels[i%len(labels)],
			StartedAt: epoch.Add(time.Duration(i) * time.Second), Count: i}
	}
	return out
}

type runsConfig struct {
	store     cache.ChangeStore
	namespace string
	snapshot  collection.SnapshotPolicy
	retention int
}

func openRuns(b *testing.B, cfg runsConfig) *collection.Collection[benchRun] {
	b.Helper()
	c, err := collection.New(context.Background(), collection.Options[benchRun]{
		Namespace: cfg.namespace, ID: func(r benchRun) string { return r.ID }, Scope: func(r benchRun) string { return r.Environment },
		Store: cfg.store, TTL: time.Hour, Snapshot: cfg.snapshot, ChangeRetention: cfg.retention,
		OnError: func(err error) { b.Errorf("collection %s: %v", cfg.namespace, err) },
	})
	if err != nil {
		b.Fatal(err)
	}
	return c
}

// seededRuns opens a collection in a new namespace, stores benchRecords
// records and loads every scope, which persists their snapshots when cfg has
// a snapshot policy.
func seededRuns(b *testing.B, cfg runsConfig) (*collection.Collection[benchRun], runsConfig) {
	b.Helper()
	ctx := context.Background()
	cfg.store, cfg.namespace = benchStore(b), "bench-runs-"+rand.Text()
	c := openRuns(b, cfg)
	b.Cleanup(func() { _ = c.Close(context.Background()) })
	for _, r := range benchRuns() {
		if err := c.Put(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := c.Query(ctx, collection.Query[benchRun]{Limit: 1}); err != nil {
		b.Fatal(err)
	}
	return c, cfg
}

// BenchmarkCollection runs a collection over the valkey store: every write is
// a guarded MULTI/EXEC with its changelog event, and every L1 miss a round trip.
func BenchmarkCollection(b *testing.B) {
	ctx := context.Background()
	seeded, cfg := seededRuns(b, runsConfig{retention: 100_000})
	records := benchRuns()
	// New finds the changelog's tail in one XREVRANGE, so its cost should not
	// grow with the retained changelog.
	b.Run("New, 10k-event changelog", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := openRuns(b, cfg).Close(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Put", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			r := records[i%1024]
			r.Count = i
			if err := seeded.Put(ctx, r); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	b.Run("Get L1 hit", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			r := records[(i*7)%benchRecords]
			if _, err := seeded.Get(ctx, collection.Key{Scope: r.Environment, ID: r.ID}); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	b.Run("Get L2 read", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			r := records[(i*7)%benchRecords]
			k := collection.Key{Scope: r.Environment, ID: r.ID}
			seeded.MarkStale(ctx, k)
			if _, err := seeded.Get(ctx, k); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
	b.Run("Query all scopes, filter, page 50", func(b *testing.B) {
		q := collection.Query[benchRun]{Filters: map[string][]string{"status": {"failed"}}, Desc: true, Limit: 50}
		b.ReportAllocs()
		for b.Loop() {
			if _, err := seeded.Query(ctx, q); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkCollectionLoad measures a new process's first query, which loads
// all four scopes' indexes over 10,000 records: by reading every record, or
// from the snapshots the seeding process persisted.
func BenchmarkCollectionLoad(b *testing.B) {
	ctx := context.Background()
	_, cfg := seededRuns(b, runsConfig{retention: 1024, snapshot: collection.SnapshotPolicy{Every: 1 << 30}})
	for _, mode := range []struct {
		name     string
		snapshot collection.SnapshotPolicy
	}{
		{"rebuild from records", collection.SnapshotPolicy{}},
		{"from snapshot", cfg.snapshot},
	} {
		b.Run(mode.name, func(b *testing.B) {
			load := cfg
			load.snapshot = mode.snapshot
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				c := openRuns(b, load)
				b.StartTimer()
				if _, err := c.Query(ctx, collection.Query[benchRun]{Limit: 1}); err != nil {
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
