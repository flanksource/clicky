package memory

import (
	"context"
	"iter"
	"math"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/maypok86/otter/v2"
	"github.com/tidwall/btree"
)

// Options configures the in-process cache.
type Options struct {
	// MaxEntries limits the number of keys when positive.
	// In a Store, each sorted set counts as one key.
	MaxEntries int
	// MaxBytes limits the combined size of value payloads when positive.
	// Strings and byte slices are measured by length. Other non-nil values must
	// implement Sizable when using a byte limit or an explicit eviction policy.
	// Store sorted sets count member bytes plus eight bytes per score.
	MaxBytes int64
	// EvictionPolicy applies to both limits and breaks equal-size ties by key.
	// With MaxBytes set, the default is EvictLargest. With only MaxEntries set,
	// the default is Otter's frequency and recency policy.
	EvictionPolicy EvictionPolicy
}

// Cache stores values of type V under string keys and is safe for concurrent
// use. Values are stored and returned using Go assignment, so callers must
// synchronize mutations to shared maps, slices, and pointers.
type Cache[V any] struct {
	values     *otter.Cache[string, *record[V]]
	keys       *keyIndex
	capacity   *capacity
	readExpiry bool
}

// Entry is a single result from MGet or Range. Found distinguishes a cached
// zero value from a missing key.
type Entry[V any] struct {
	Key   string
	Value V
	Found bool
}

type record[V any] struct {
	value            V
	ttl              time.Duration
	id               uint64
	bytes            uint64
	searchable       bool
	evicted          bool
	keepExpiry       bool
	skipExpiryPolicy bool
}

type keyIndex struct {
	mu     sync.Mutex
	tree   btree.Map[string, uint64]
	nextID uint64
}

// NewCache constructs an in-process cache for values of type V. It accepts one
// optional set of Otter options. Atomic deletion listeners run under Otter's
// key lock. Deletion listeners that call the cache require an async executor.
// Otter weight eviction and automatic refresh require Otter-managed capacity.
func NewCache[V any](opts Options, backend ...otter.Options[string, V]) (*Cache[V], error) {
	return newCache(opts, backend, identity[V])
}

// Set stores value under key. A positive ttl overrides Otter's expiry policy for
// the write. A non-positive ttl uses the policy if configured and persists the
// value otherwise. An access expiry policy can change the deadline on reads.
// A value larger than MaxBytes is rejected before changing the cache.
func (c *Cache[V]) Set(ctx context.Context, key string, value V, ttl time.Duration) error {
	return c.set(ctx, key, &record[V]{value: value, ttl: ttl, searchable: true})
}

func (c *Cache[V]) set(ctx context.Context, key string, entry *record[V]) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bytes, err := c.capacity.measure(key, entry.value)
	if err != nil {
		return err
	}
	unlock := c.capacity.lockWrites()
	defer unlock()
	entry.bytes = bytes
	c.values.Compute(key, func(*record[V], bool) (*record[V], otter.ComputeOp) {
		return entry, otter.WriteOp
	})
	c.trackExpiry(key)
	c.trim()
	return nil
}

// Get returns the live value at key or cache.ErrKeyNotFound.
func (c *Cache[V]) Get(ctx context.Context, key string) (V, error) {
	if err := ctx.Err(); err != nil {
		var zero V
		return zero, err
	}
	value, found := c.lookup(key)
	if !found {
		return value, cache.ErrKeyNotFound
	}
	return value, nil
}

// MGet reads one entry per input key in input order and stops when the caller
// ends iteration or the context is canceled.
func (c *Cache[V]) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[Entry[V], error] {
	return func(yield func(Entry[V], error) bool) {
		for key := range keys {
			if err := ctx.Err(); err != nil {
				yield(Entry[V]{}, err)
				return
			}
			value, found := c.lookup(key)
			if !yield(Entry[V]{Key: key, Value: value, Found: found}, nil) {
				return
			}
		}
	}
}

func (c *Cache[V]) lookup(key string) (V, bool) {
	entry, ok := c.values.GetIfPresent(key)
	if ok && entry.searchable {
		if c.readExpiry {
			c.trackReadExpiry(key, entry.id)
		}
		return entry.value, true
	}
	var zero V
	return zero, false
}

// Del removes key. Deleting an absent key succeeds.
func (c *Cache[V]) Del(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	unlock := c.capacity.lockWrites()
	defer unlock()
	c.values.Invalidate(key)
	return nil
}

// Expire sets the TTL on a live key. A non-positive ttl clears its expiry.
func (c *Cache[V]) Expire(ctx context.Context, key string, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	unlock := c.capacity.lockWrites()
	defer unlock()
	c.values.SetExpiresAfter(key, expiryDuration(ttl))
	c.trackExpiry(key)
	return nil
}

func (idx *keyIndex) add(key string, searchable bool) uint64 {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.nextID++
	if searchable {
		idx.tree.Set(key, idx.nextID)
	}
	return idx.nextID
}

func (idx *keyIndex) remove(key string, id uint64) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if current, ok := idx.tree.Get(key); ok && current == id {
		idx.tree.Delete(key)
	}
}

func expiryDuration(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return math.MaxInt64
	}
	return ttl
}
