package cache

import (
	"context"
	"iter"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache/internal/zset"
)

// memory is an in-process Store: a hand-written, dependency-free stand-in for
// the subset of valkey/redis the domain stores use (strings with TTL,
// sorted sets and changelogs). It is the zero-config default for CLIs, tests, and
// single-process servers. Safe for concurrent use behind a single mutex; the
// keyspaces it backs (a prompt index, per-metric series) are small enough that
// sorting sorted sets on demand is cheap.
type memory struct {
	mu           sync.Mutex
	strings      map[string][]byte
	zsets        map[string]zset.Members
	changes      map[string][]memoryChange
	changePrefix string
	nextID       uint64
	// expiry holds the absolute expiry for any keyed value; a key
	// absent here never expires. Expiry is enforced lazily on access.
	expiry map[string]time.Time
}

// NewMemory returns an in-process Store. It needs no backend and holds no
// external resources.
func NewMemory() Store {
	return &memory{
		strings:      make(map[string][]byte),
		zsets:        make(map[string]zset.Members),
		changes:      make(map[string][]memoryChange),
		changePrefix: strconv.FormatUint(rand.Uint64(), 10) + "-",
		expiry:       make(map[string]time.Time),
	}
}

// dropIfExpired removes key from every map and returns true when its TTL has
// passed. Caller holds m.mu. This is the single point where lazy expiry is
// applied, so every command observes a consistent live keyspace.
func (m *memory) dropIfExpired(key string) bool {
	return m.dropIfExpiredAt(key, time.Now())
}

func (m *memory) dropIfExpiredAt(key string, now time.Time) bool {
	exp, ok := m.expiry[key]
	if !ok {
		return false
	}
	if now.Before(exp) {
		return false
	}
	delete(m.strings, key)
	delete(m.zsets, key)
	delete(m.changes, key)
	delete(m.expiry, key)
	return true
}

func (m *memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.strings[key] = append([]byte(nil), value...)
	delete(m.zsets, key)
	delete(m.changes, key)
	if ttl > 0 {
		m.expiry[key] = time.Now().Add(ttl)
	} else {
		delete(m.expiry, key)
	}
	return nil
}

func (m *memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dropIfExpired(key) {
		return nil, ErrKeyNotFound
	}
	v, ok := m.strings[key]
	if !ok {
		return nil, ErrKeyNotFound
	}
	return append([]byte(nil), v...), nil
}

// MGet reads one key at a time and releases the store before yielding, so a
// reader may write to the store between entries.
func (m *memory) MGet(_ context.Context, keys iter.Seq[string]) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		for key := range keys {
			if !yield(m.entry(key), nil) {
				return
			}
		}
	}
}

func (m *memory) entry(key string) Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dropIfExpired(key) {
		return Entry{Key: key}
	}
	v, ok := m.strings[key]
	if !ok {
		return Entry{Key: key}
	}
	return Entry{Key: key, Value: append([]byte(nil), v...), Found: true}
}

func (m *memory) Del(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.strings, key)
	delete(m.zsets, key)
	delete(m.changes, key)
	delete(m.expiry, key)
	return nil
}

func (m *memory) Expire(_ context.Context, key string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dropIfExpired(key) {
		return nil
	}
	_, isStr := m.strings[key]
	_, isZ := m.zsets[key]
	if !isStr && !isZ && m.changes[key] == nil {
		return nil
	}
	if ttl > 0 {
		m.expiry[key] = time.Now().Add(ttl)
	} else {
		delete(m.expiry, key)
	}
	return nil
}

func (m *memory) ZAdd(_ context.Context, key string, score float64, member string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	// A key is a single type: promoting it to a sorted set clears any string value
	// (mirrors Set, which clears the zset), so a stale string can't leak via Get.
	delete(m.strings, key)
	delete(m.changes, key)
	z := m.zsets[key]
	if z == nil {
		z = make(zset.Members)
		m.zsets[key] = z
	}
	z[member] = score
	return nil
}

func (m *memory) ZRem(_ context.Context, key, member string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	m.removeMembers(key, member)
	return nil
}

func (m *memory) ZRevRange(_ context.Context, key string, start, stop int64) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	return m.zsets[key].ByRank(start, stop, true), nil
}

func (m *memory) ZRangeByScore(_ context.Context, key string, lower, upper Bound) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	return m.zsets[key].ByScore(func(score float64) bool { return lower.Includes(score, upper) }), nil
}

func (m *memory) ZRemRangeByScore(_ context.Context, key string, lower, upper Bound) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	m.zsets[key].RemoveByScore(func(score float64) bool { return lower.Includes(score, upper) }, nil)
	m.removeMembers(key)
	return nil
}

func (m *memory) ZRemRangeByRank(_ context.Context, key string, start, stop int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	m.removeMembers(key, m.zsets[key].ByRank(start, stop, false)...)
	return nil
}

// removeMembers deletes members from the sorted set at key and drops the set
// (and its TTL) once empty, matching Redis's collapse of empty keys. Caller
// holds m.mu.
func (m *memory) removeMembers(key string, members ...string) {
	z := m.zsets[key]
	if z == nil {
		return
	}
	for _, member := range members {
		delete(z, member)
	}
	if len(z) == 0 {
		delete(m.zsets, key)
		delete(m.expiry, key)
	}
}
