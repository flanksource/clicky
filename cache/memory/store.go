// Package memory provides an in-process cache with ordered string-key queries.
package memory

import (
	"bytes"
	"context"
	"iter"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/internal/zset"
	"github.com/maypok86/otter/v2"
)

// Store implements cache.Store and supports ordered queries over string keys.
type Store struct {
	cache *Cache[storeValue]
}

type storeValue struct {
	data    []byte
	members zset.Members
}

func (v storeValue) SizeBytes() int64 {
	return int64(len(v.data))
}

var _ cache.Store = (*Store)(nil)

// New constructs an in-process store with optional Otter configuration. A sorted
// set appears with a nil value in deletion events and to the native weigher.
func New(opts Options, backend ...otter.Options[string, []byte]) (*Store, error) {
	values, err := newCache(opts, backend, storeBytes)
	if err != nil {
		return nil, err
	}
	return &Store{cache: values}, nil
}

func storeBytes(value storeValue) []byte { return bytes.Clone(value.data) }

func (s *Store) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.cache.set(ctx, key, &record[storeValue]{
		value: storeValue{data: bytes.Clone(value)}, ttl: ttl, searchable: true, skipExpiryPolicy: ttl <= 0,
	})
}

func (s *Store) Get(ctx context.Context, key string) ([]byte, error) {
	value, err := s.cache.Get(ctx, key)
	return bytes.Clone(value.data), err
}

func (s *Store) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	return byteEntries(s.cache.MGet(ctx, keys))
}

func (s *Store) Del(ctx context.Context, key string) error {
	return s.cache.Del(ctx, key)
}

func (s *Store) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return s.cache.Expire(ctx, key, ttl)
}

// Range yields copies of live string entries in ascending bytewise key order.
// It shares Cache.Range's iteration and key snapshot semantics.
func (s *Store) Range(ctx context.Context, req RangeRequest) iter.Seq2[cache.Entry, error] {
	return byteEntries(s.cache.Range(ctx, req))
}

func byteEntries(entries iter.Seq2[Entry[storeValue], error]) iter.Seq2[cache.Entry, error] {
	return func(yield func(cache.Entry, error) bool) {
		for entry, err := range entries {
			if !yield(cache.Entry{Key: entry.Key, Value: bytes.Clone(entry.Value.data), Found: entry.Found}, err) {
				return
			}
		}
	}
}
