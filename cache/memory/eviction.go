package memory

import (
	"fmt"
	"math"
	"reflect"
	"sync"

	"github.com/maypok86/otter/v2"
	"github.com/tidwall/btree"
)

// Sizable reports the payload byte size of a typed cache value. The cache
// measures values on Set. Set the value again if its size changes.
type Sizable interface {
	SizeBytes() int64
}

// EvictionPolicy chooses which entry to remove when a limit is exceeded.
type EvictionPolicy uint8

const (
	defaultEviction EvictionPolicy = iota
	// EvictLargest removes the largest payload first.
	EvictLargest
	// EvictSmallest removes the smallest payload first.
	EvictSmallest
)

type capacityEntry struct {
	key       string
	id        uint64
	bytes     uint64
	expiresAt int64
}

type capacity struct {
	// Explicit writes hold writers through eviction. Native load admissions and
	// deletions update the indexes under mu within Otter's key lock.
	writers    sync.Mutex
	mu         sync.Mutex
	maxBytes   uint64
	maxEntries int
	bytes      uint64
	entries    map[string]capacityEntry
	bySize     *btree.BTreeG[capacityEntry]
	byExpiry   *btree.BTreeG[capacityEntry]
}

func newCapacity(opts Options) (*capacity, error) {
	if opts.MaxBytes < 0 || opts.MaxEntries < 0 {
		return nil, fmt.Errorf("cache capacity limits must be non-negative")
	}
	if opts.EvictionPolicy > EvictSmallest {
		return nil, fmt.Errorf("unknown cache eviction policy %d", opts.EvictionPolicy)
	}
	if opts.MaxBytes == 0 && opts.EvictionPolicy == defaultEviction {
		return nil, nil
	}
	if opts.MaxEntries == 0 && opts.MaxBytes == 0 {
		return nil, fmt.Errorf("cache eviction policy requires MaxBytes or MaxEntries")
	}
	return &capacity{
		maxBytes:   uint64(opts.MaxBytes),
		maxEntries: opts.MaxEntries,
		entries:    make(map[string]capacityEntry),
		bySize: btree.NewBTreeGOptions(func(a, b capacityEntry) bool {
			if a.bytes == b.bytes {
				return a.key < b.key
			}
			if opts.EvictionPolicy == EvictSmallest {
				return a.bytes < b.bytes
			}
			return a.bytes > b.bytes
		}, btree.Options{NoLocks: true}),
		byExpiry: btree.NewBTreeGOptions(func(a, b capacityEntry) bool {
			if a.expiresAt == b.expiresAt {
				return a.key < b.key
			}
			return a.expiresAt < b.expiresAt
		}, btree.Options{NoLocks: true}),
	}, nil
}

func (p *capacity) lockWrites() func() {
	if p == nil {
		return func() {}
	}
	p.writers.Lock()
	return p.writers.Unlock
}

func (p *capacity) measure(key string, value any) (uint64, error) {
	if p == nil || value == nil {
		return 0, nil
	}
	payload := reflect.ValueOf(value)
	switch payload.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		if payload.IsNil() {
			return 0, nil
		}
	}
	sized, reportsSize := value.(Sizable)
	var bytes int64
	switch {
	case reportsSize:
		bytes = sized.SizeBytes()
	case payload.Kind() == reflect.String:
		bytes = int64(payload.Len())
	case payload.Kind() == reflect.Slice && payload.Type().Elem().Kind() == reflect.Uint8:
		bytes = int64(payload.Len())
	default:
		return 0, fmt.Errorf("cache key %q: %T must implement memory.Sizable", key, value)
	}
	if bytes < 0 {
		return 0, fmt.Errorf("cache key %q has a negative payload size of %d", key, bytes)
	}
	return uint64(bytes), p.checkSize(key, uint64(bytes))
}

func (p *capacity) checkSize(key string, bytes uint64) error {
	if p != nil && p.maxBytes > 0 && bytes > p.maxBytes {
		return fmt.Errorf("cache key %q has a payload of %d bytes, which exceeds MaxBytes (%d)", key, bytes, p.maxBytes)
	}
	return nil
}

func (p *capacity) add(entry capacityEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.replace(entry)
}

func (p *capacity) remove(key string, id uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if entry, ok := p.entries[key]; ok && entry.id == id {
		p.unlink(entry)
		delete(p.entries, key)
	}
}

func (p *capacity) resize(key string, size func(uint64) uint64) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.entries[key]
	if !ok {
		panic("cache capacity is missing a live entry")
	}
	bytes := size(entry.bytes)
	if err := p.checkSize(key, bytes); err != nil {
		return err
	}
	if bytes != entry.bytes {
		entry.bytes = bytes
		p.replace(entry)
	}
	return nil
}

// replace and unlink are called with mu held.
func (p *capacity) replace(entry capacityEntry) {
	if old, ok := p.entries[entry.key]; ok {
		p.unlink(old)
	}
	p.entries[entry.key] = entry
	p.bySize.Set(entry)
	if entry.expiresAt != math.MaxInt64 {
		p.byExpiry.Set(entry)
	}
	if p.maxBytes > 0 {
		p.bytes += entry.bytes
	}
}

func (p *capacity) unlink(entry capacityEntry) {
	p.bySize.Delete(entry)
	if entry.expiresAt != math.MaxInt64 {
		p.byExpiry.Delete(entry)
	}
	if p.maxBytes > 0 {
		p.bytes -= entry.bytes
	}
}

func (p *capacity) victim() (capacityEntry, capacityEntry, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bytes <= p.maxBytes && (p.maxEntries == 0 || len(p.entries) <= p.maxEntries) {
		return capacityEntry{}, capacityEntry{}, false
	}
	victim, ok := p.bySize.Min()
	if !ok {
		panic("cache capacity is exceeded with an empty size index")
	}
	earliest, _ := p.byExpiry.Min()
	return victim, earliest, true
}

func (c *Cache[V]) trackExpiry(key string) {
	if c.capacity == nil {
		return
	}
	if entry, ok := c.values.GetEntryQuietly(key); ok {
		c.trackReadExpiry(key, entry.Value.id)
	} else {
		// A load can publish after the lookup. Only reclaim an expired entry.
		c.values.ComputeIfPresent(key, func(*record[V]) (*record[V], otter.ComputeOp) {
			return nil, otter.CancelOp
		})
	}
}

func (c *Cache[V]) trackReadExpiry(key string, id uint64) {
	p := c.capacity
	p.mu.Lock()
	defer p.mu.Unlock()
	tracked, ok := p.entries[key]
	if !ok || tracked.id != id {
		return
	}
	// Re-read the deadline without access side effects while updating the index.
	// Concurrent reads can otherwise report deadlines out of order.
	expiresAt := int64(0)
	if current, live := c.values.GetEntryQuietly(key); live {
		if current.Value.id != id {
			return
		}
		expiresAt = current.ExpiresAtNano
	}
	if tracked.expiresAt != expiresAt {
		tracked.expiresAt = expiresAt
		p.replace(tracked)
	}
}

// trim serializes eviction with explicit writers. A native load can still
// commit, so check the selected generation and capacity before evicting it.
func (c *Cache[V]) trim() {
	if c.capacity == nil {
		return
	}
	for {
		victim, earliest, ok := c.capacity.victim()
		if !ok {
			return
		}
		if earliest.id != 0 {
			entry, live := c.values.GetEntryQuietly(earliest.key)
			if !live || entry.Value.id != earliest.id {
				c.values.Compute(earliest.key, func(value *record[V], live bool) (*record[V], otter.ComputeOp) {
					if live {
						c.trackReadExpiry(earliest.key, value.id)
					}
					return nil, otter.CancelOp
				})
				continue
			}
			if entry.ExpiresAtNano != earliest.expiresAt {
				c.trackReadExpiry(earliest.key, earliest.id)
				continue
			}
		}
		c.values.Compute(victim.key, func(value *record[V], live bool) (*record[V], otter.ComputeOp) {
			if !live || value.id != victim.id {
				return nil, otter.CancelOp
			}
			current, nextExpiry, over := c.capacity.victim()
			if !over || current != victim || nextExpiry != earliest {
				return nil, otter.CancelOp
			}
			// A deadline can pass while Compute waits for the victim's key lock.
			if earliest.id != 0 {
				entry, live := c.values.GetEntryQuietly(earliest.key)
				if !live || entry.Value.id != earliest.id || entry.ExpiresAtNano != earliest.expiresAt {
					return nil, otter.CancelOp
				}
			}
			value.evicted = true
			return nil, otter.InvalidateOp
		})
	}
}
