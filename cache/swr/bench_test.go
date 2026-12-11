package swr_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/swr"
)

type benchIssue struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Status  string   `json:"status"`
	Labels  []string `json:"labels"`
	Summary string   `json:"summary"`
}

var benchPolicy = swr.Policy{
	FreshFor: time.Minute, MaxFreshFor: time.Hour, StaleFor: 72 * time.Hour,
	MaxLocalAge: 2 * time.Hour, MaxSharedAge: 7 * 24 * time.Hour,
}

var benchScope = swr.Scope{Prefix: "bench:issues:v1:tenant-a", Group: "connection-a"}

func benchIDs() []string {
	ids := make([]string, swr.BatchSize)
	for i := range ids {
		ids[i] = fmt.Sprintf("TASK-%03d", i)
	}
	return ids
}

func newBenchCache(b *testing.B, store cache.ConditionalStore) *swr.Cache[benchIssue] {
	b.Helper()
	c, err := swr.New[benchIssue](swr.Config{Shared: store, Policy: benchPolicy})
	if err != nil {
		b.Fatal(err)
	}
	return c
}

func benchLoad(revision string) func(context.Context, map[string]string) (map[string]swr.Loaded[benchIssue], error) {
	return func(_ context.Context, ids map[string]string) (map[string]swr.Loaded[benchIssue], error) {
		out := make(map[string]swr.Loaded[benchIssue], len(ids))
		for id := range ids {
			out[id] = swr.Loaded[benchIssue]{Revision: revision, Data: benchIssue{
				Key: id, Title: "Review the roadmap for " + id, Status: "open", Labels: []string{"planning", "q3"},
				Summary: strings.Repeat("Discussion of the work this issue tracks. ", 10),
			}}
		}
		return out, nil
	}
}

// BenchmarkLookup reads a batch of 100 snapshots: from this process's Otter
// tier, or from the shared store by a process that has not read them yet.
func BenchmarkLookup(b *testing.B) {
	ctx := context.Background()
	store := cache.NewMemory().(cache.ConditionalStore)
	ids := benchIDs()
	writer := newBenchCache(b, store)
	if err := writer.Revalidate(ctx, benchScope, swr.Refresh[benchIssue]{IDs: ids, Load: benchLoad("1")}); err != nil {
		b.Fatal(err)
	}
	b.Run("memory tier, 100 ids", func(b *testing.B) {
		if _, err := writer.Lookup(ctx, benchScope, ids); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if _, err := writer.Lookup(ctx, benchScope, ids); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("shared tier, 100 ids", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			reader := newBenchCache(b, store)
			b.StartTimer()
			found, err := reader.Lookup(ctx, benchScope, ids)
			if err != nil || len(found) != len(ids) {
				b.Fatalf("lookup found %d of %d: %v", len(found), len(ids), err)
			}
		}
	})
}

// BenchmarkRevalidate publishes 100 snapshots whose revision changed, in one
// guarded batch per scope.
func BenchmarkRevalidate(b *testing.B) {
	ctx := context.Background()
	c := newBenchCache(b, cache.NewMemory().(cache.ConditionalStore))
	ids := benchIDs()
	b.ReportAllocs()
	revision := 0
	for b.Loop() {
		revision++
		if err := c.Revalidate(ctx, benchScope, swr.Refresh[benchIssue]{IDs: ids, Load: benchLoad(strconv.Itoa(revision))}); err != nil {
			b.Fatal(err)
		}
	}
}
