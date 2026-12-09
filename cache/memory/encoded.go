package memory

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/flanksource/clicky/cache/codec"
	"github.com/maypok86/otter/v2"
	"github.com/maypok86/otter/v2/stats"
)

// EncodedCache owns serialized values and returns a fresh JSON decoding on
// each read. Byte limits and Otter weights apply to the stored representation.
type EncodedCache[V any] struct {
	values *Cache[[]byte]
	codec  codec.JSON[V]
}

// NewEncodedCache creates a typed memory cache with automatic JSON marshaling.
// Pass nil for JSON alone or a byte filter such as codec.Zstd.
func NewEncodedCache[V any](opts Options, filter codec.Filter, backend ...otter.Options[string, []byte]) (*EncodedCache[V], error) {
	values, err := NewCache(opts, backend...)
	if err != nil {
		return nil, err
	}
	return &EncodedCache[V]{values: values, codec: codec.JSON[V]{Filter: filter}}, nil
}

func (c *EncodedCache[V]) Set(ctx context.Context, key string, value V, ttl time.Duration) error {
	raw, err := c.codec.Encode(value)
	if err != nil {
		return fmt.Errorf("encode cache key %q: %w", key, err)
	}
	return c.values.Set(ctx, key, raw, ttl)
}

func (c *EncodedCache[V]) Get(ctx context.Context, key string) (V, error) {
	raw, err := c.values.Get(ctx, key)
	if err != nil {
		var zero V
		return zero, err
	}
	return c.decode(key, raw)
}

func (c *EncodedCache[V]) GetOrLoad(ctx context.Context, key string, loader otter.Loader[string, V]) (V, error) {
	if loader == nil {
		var zero V
		return zero, fmt.Errorf("memory: GetOrLoad requires a loader")
	}
	raw, err := c.values.GetOrLoad(ctx, key, encodedLoader[V]{codec: c.codec, loader: loader})
	if err != nil {
		var zero V
		return zero, err
	}
	return c.decode(key, raw)
}

func (c *EncodedCache[V]) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[Entry[V], error] {
	return c.decodeEntries(c.values.MGet(ctx, keys))
}

func (c *EncodedCache[V]) Range(ctx context.Context, req RangeRequest) iter.Seq2[Entry[V], error] {
	return c.decodeEntries(c.values.Range(ctx, req))
}

func (c *EncodedCache[V]) Rows(ctx context.Context, req RangeRequest) iter.Seq2[V, error] {
	return rows(c.Range(ctx, req))
}

func (c *EncodedCache[V]) Del(ctx context.Context, key string) error {
	return c.values.Del(ctx, key)
}

func (c *EncodedCache[V]) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return c.values.Expire(ctx, key, ttl)
}

func (c *EncodedCache[V]) Stats() stats.Stats { return c.values.Stats() }

func (c *EncodedCache[V]) decode(key string, raw []byte) (V, error) {
	value, err := c.codec.Decode(raw)
	if err != nil {
		return value, fmt.Errorf("decode cache key %q: %w", key, err)
	}
	return value, nil
}

func (c *EncodedCache[V]) decodeEntries(entries iter.Seq2[Entry[[]byte], error]) iter.Seq2[Entry[V], error] {
	return func(yield func(Entry[V], error) bool) {
		for entry, err := range entries {
			decoded := Entry[V]{Key: entry.Key, Found: entry.Found}
			if err == nil && entry.Found {
				decoded.Value, err = c.decode(entry.Key, entry.Value)
			}
			if !yield(decoded, err) || err != nil {
				return
			}
		}
	}
}

type encodedLoader[V any] struct {
	codec  codec.JSON[V]
	loader otter.Loader[string, V]
}

func (l encodedLoader[V]) Load(ctx context.Context, key string) ([]byte, error) {
	value, err := l.loader.Load(ctx, key)
	if err != nil {
		return nil, err
	}
	return l.codec.Encode(value)
}

func (l encodedLoader[V]) Reload(ctx context.Context, key string, old []byte) ([]byte, error) {
	previous, err := l.codec.Decode(old)
	if err != nil {
		return nil, err
	}
	value, err := l.loader.Reload(ctx, key, previous)
	if err != nil {
		return nil, err
	}
	return l.codec.Encode(value)
}
