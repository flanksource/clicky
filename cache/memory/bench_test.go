package memory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/flanksource/clicky/cache/codec"
	"github.com/flanksource/clicky/cache/memory"
)

const benchKeys = 10_000

type benchRepo struct {
	Name        string   `json:"name"`
	Owner       string   `json:"owner"`
	Stars       int      `json:"stars"`
	Topics      []string `json:"topics"`
	Description string   `json:"description"`
}

// SizeBytes makes benchRepo measurable under a MaxBytes limit.
func (r benchRepo) SizeBytes() int64 {
	return int64(len(r.Name) + len(r.Owner) + len(r.Description) + 64)
}

// benchKeyList is precomputed so key formatting stays out of the measured loops.
var benchKeyList = func() []string {
	keys := make([]string, benchKeys)
	for i := range keys {
		keys[i] = fmt.Sprintf("tenant-%d:repo-%05d", i%4, i)
	}
	return keys
}()

func benchKey(i int) string { return benchKeyList[i%benchKeys] }

func benchValue(i int) benchRepo {
	return benchRepo{
		Name: fmt.Sprintf("repo-%05d", i), Owner: "acme", Stars: i,
		Topics:      []string{"go", "cache", "cli"},
		Description: strings.Repeat("A repository used to measure cache throughput. ", 8),
	}
}

func seededCache(b *testing.B, opts memory.Options) *memory.Cache[benchRepo] {
	b.Helper()
	c, err := memory.NewCache[benchRepo](opts)
	if err != nil {
		b.Fatal(err)
	}
	for i := range benchKeys {
		if err := c.Set(context.Background(), benchKey(i), benchValue(i), 0); err != nil {
			b.Fatal(err)
		}
	}
	return c
}

func BenchmarkCacheGet(b *testing.B) {
	ctx := context.Background()
	c := seededCache(b, memory.Options{})
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		if _, err := c.Get(ctx, benchKey(i%benchKeys)); err != nil {
			b.Fatal(err)
		}
		i++
	}
}

func BenchmarkCacheGetParallel(b *testing.B) {
	ctx := context.Background()
	c := seededCache(b, memory.Options{})
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			if _, err := c.Get(ctx, benchKey(i)); err != nil {
				b.Error(err)
				return
			}
			i++
		}
	})
}

func BenchmarkCacheSet(b *testing.B) {
	ctx := context.Background()
	for _, limit := range []struct {
		name string
		opts memory.Options
	}{
		{"unbounded", memory.Options{}},
		{"MaxEntries (Otter policy)", memory.Options{MaxEntries: 5_000}},
		{"MaxBytes (EvictLargest)", memory.Options{MaxBytes: 1 << 20}},
	} {
		b.Run(limit.name, func(b *testing.B) {
			c, err := memory.NewCache[benchRepo](limit.opts)
			if err != nil {
				b.Fatal(err)
			}
			values := make([]benchRepo, 1024)
			for i := range values {
				values[i] = benchValue(i)
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				if err := c.Set(ctx, benchKey(i%benchKeys), values[i%len(values)], 0); err != nil {
					b.Fatal(err)
				}
				i++
			}
		})
	}
}

// BenchmarkCacheRange reads one page of 100 keys from a 10,000-key cache in
// key order, as a registry resource scoped to a tenant prefix does.
func BenchmarkCacheRange(b *testing.B) {
	ctx := context.Background()
	c := seededCache(b, memory.Options{})
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for _, err := range c.Range(ctx, memory.RangeRequest{Prefix: "tenant-2:"}) {
			if err != nil {
				b.Fatal(err)
			}
			if n++; n == 100 {
				break
			}
		}
	}
}

func BenchmarkEncodedCacheGet(b *testing.B) {
	ctx := context.Background()
	zstd, err := codec.NewZstd(1 << 20)
	if err != nil {
		b.Fatal(err)
	}
	for _, mode := range []struct {
		name   string
		filter codec.Filter
	}{{"json", nil}, {"json+zstd", zstd}} {
		b.Run(mode.name, func(b *testing.B) {
			c, err := memory.NewEncodedCache[benchRepo](memory.Options{}, mode.filter)
			if err != nil {
				b.Fatal(err)
			}
			for i := range 1024 {
				if err := c.Set(ctx, benchKey(i), benchValue(i), 0); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				if _, err := c.Get(ctx, benchKey(i%1024)); err != nil {
					b.Fatal(err)
				}
				i++
			}
		})
	}
}

func BenchmarkStoreGet(b *testing.B) {
	ctx := context.Background()
	s, err := memory.New(memory.Options{})
	if err != nil {
		b.Fatal(err)
	}
	payload := []byte(strings.Repeat("x", 512))
	for i := range benchKeys {
		if err := s.Set(ctx, benchKey(i), payload, 0); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		if _, err := s.Get(ctx, benchKey(i%benchKeys)); err != nil {
			b.Fatal(err)
		}
		i++
	}
}
