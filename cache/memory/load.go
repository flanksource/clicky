package memory

import (
	"bytes"
	"context"
	"errors"

	"github.com/flanksource/clicky/cache"
	"github.com/maypok86/otter/v2"
)

// GetOrLoad returns a cached value or loads it through Otter. With a configured
// RefreshCalculator, a read of a stale entry returns it and starts a reload.
// A reload keeps the entry's effective expiry deadline. A loader must follow
// Otter's rules for calling back into the cache.
func (c *Cache[V]) GetOrLoad(ctx context.Context, key string, loader otter.Loader[string, V]) (V, error) {
	return c.getOrLoad(ctx, key, cacheLoader[V, V]{loader: loader, wrap: identity[V], project: identity[V], limit: c.capacity})
}

// GetOrLoad returns a cached string value or loads one through Otter. Sorted
// sets have no byte value and return cache.ErrKeyNotFound.
func (s *Store) GetOrLoad(ctx context.Context, key string, loader otter.Loader[string, []byte]) ([]byte, error) {
	value, err := s.cache.getOrLoad(ctx, key, cacheLoader[storeValue, []byte]{
		loader: loader, project: storeBytes, limit: s.cache.capacity,
		wrap: func(data []byte) storeValue { return storeValue{data: bytes.Clone(data)} },
	})
	return storeBytes(value), err
}

type cacheLoader[V, T any] struct {
	loader  otter.Loader[string, T]
	wrap    func(T) V
	project func(V) T
	limit   *capacity
}

func (l cacheLoader[V, T]) Load(ctx context.Context, key string) (*record[V], error) {
	if l.loader == nil {
		return nil, errors.New("memory: GetOrLoad requires a loader")
	}
	value, err := l.loader.Load(ctx, key)
	if errors.Is(err, cache.ErrKeyNotFound) {
		return nil, otter.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	wrapped := l.wrap(value)
	size, err := l.limit.measure(key, wrapped)
	if err != nil {
		return nil, err
	}
	return &record[V]{value: wrapped, bytes: size, searchable: true}, nil
}

func (l cacheLoader[V, T]) Reload(ctx context.Context, key string, old *record[V]) (*record[V], error) {
	if l.loader == nil {
		return nil, errors.New("memory: GetOrLoad requires a loader")
	}
	value, err := l.loader.Reload(ctx, key, l.project(old.value))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return nil, otter.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &record[V]{value: l.wrap(value), keepExpiry: true, skipExpiryPolicy: old.skipExpiryPolicy, searchable: true}, nil
}

func (c *Cache[V]) getOrLoad(ctx context.Context, key string, loader otter.Loader[string, *record[V]]) (V, error) {
	var zero V
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	entry, err := c.values.Get(ctx, key, loader)
	if errors.Is(err, otter.ErrNotFound) {
		return zero, cache.ErrKeyNotFound
	}
	if err != nil {
		return zero, err
	}
	if c.capacity != nil {
		unlock := c.capacity.lockWrites()
		defer unlock()
		c.trackExpiry(key)
		c.trim()
	}
	if !entry.searchable {
		return zero, cache.ErrKeyNotFound
	}
	return entry.value, nil
}
