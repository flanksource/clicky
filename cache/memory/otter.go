package memory

import (
	"errors"
	"math"
	"time"

	"github.com/maypok86/otter/v2"
	"github.com/maypok86/otter/v2/stats"
)

func newCache[V, T any](opts Options, supplied []otter.Options[string, T], project func(V) T) (*Cache[V], error) {
	var backend otter.Options[string, T]
	switch len(supplied) {
	case 0:
	case 1:
		backend = supplied[0]
	default:
		return nil, errors.New("memory: configure Otter with a single options struct")
	}
	if backend.MaximumSize != 0 {
		if opts.MaxEntries != 0 {
			return nil, errors.New("memory: MaxEntries and Otter MaximumSize both set the entry limit")
		}
		opts.MaxEntries = backend.MaximumSize
	}
	limit, err := newCapacity(opts)
	if err != nil {
		return nil, err
	}
	maximum := opts.MaxEntries
	if limit != nil {
		if backend.MaximumWeight != 0 || backend.Weigher != nil || backend.RefreshCalculator != nil {
			return nil, errors.New("memory: Otter weight eviction and automatic refresh require Otter-managed capacity")
		}
		maximum = 0
	}
	policy := &otterPolicy[V, T]{backend: backend, project: project, keys: new(keyIndex), limit: limit}
	values, err := otter.New(policy.options(maximum))
	if err != nil {
		return nil, err
	}
	return &Cache[V]{
		values: values, keys: policy.keys, capacity: limit,
		readExpiry: limit != nil && backend.ExpiryCalculator != nil,
	}, nil
}

type otterPolicy[V, T any] struct {
	backend otter.Options[string, T]
	project func(V) T
	keys    *keyIndex
	limit   *capacity
}

func (p *otterPolicy[V, T]) options(maximum int) *otter.Options[string, *record[V]] {
	backend := p.backend
	opts := &otter.Options[string, *record[V]]{
		MaximumSize:      maximum,
		MaximumWeight:    backend.MaximumWeight,
		InitialCapacity:  backend.InitialCapacity,
		StatsRecorder:    backend.StatsRecorder,
		Executor:         backend.Executor,
		Clock:            backend.Clock,
		Logger:           backend.Logger,
		ExpiryCalculator: p,
		OnAtomicDeletion: p.onAtomicDeletion,
	}
	if backend.Weigher != nil {
		opts.Weigher = func(key string, value *record[V]) uint32 { return backend.Weigher(key, p.project(value.value)) }
	}
	if backend.RefreshCalculator != nil {
		opts.RefreshCalculator = p
	}
	if backend.OnDeletion != nil {
		opts.OnDeletion = func(event otter.DeletionEvent[string, *record[V]]) { backend.OnDeletion(p.deletion(event)) }
	}
	return opts
}

func identity[V any](value V) V { return value }

func (p *otterPolicy[V, T]) entry(entry otter.Entry[string, *record[V]]) otter.Entry[string, T] {
	return otter.Entry[string, T]{
		Key: entry.Key, Value: p.project(entry.Value.value), Weight: entry.Weight,
		ExpiresAtNano: entry.ExpiresAtNano, RefreshableAtNano: entry.RefreshableAtNano,
		SnapshotAtNano: entry.SnapshotAtNano,
	}
}

func (p *otterPolicy[V, T]) deletion(event otter.DeletionEvent[string, *record[V]]) otter.DeletionEvent[string, T] {
	cause := event.Cause
	if cause == otter.CauseInvalidation && event.Value.evicted {
		cause = otter.CauseOverflow
	}
	return otter.DeletionEvent[string, T]{Key: event.Key, Value: p.project(event.Value.value), Cause: cause}
}

func (p *otterPolicy[V, T]) onAtomicDeletion(event otter.DeletionEvent[string, *record[V]]) {
	if event.Value.searchable {
		p.keys.remove(event.Key, event.Value.id)
	}
	if p.limit != nil {
		p.limit.remove(event.Key, event.Value.id)
	}
	if event.Value.evicted && event.Cause == otter.CauseInvalidation && p.backend.StatsRecorder != nil {
		p.backend.StatsRecorder.RecordEviction(1)
	}
	if p.backend.OnAtomicDeletion != nil {
		p.backend.OnAtomicDeletion(p.deletion(event))
	}
}

// Index a record only after Otter's user callbacks for the write have returned.
// Otter runs the refresh calculator last when present, and the expiry calculator otherwise.
func (p *otterPolicy[V, T]) index(entry otter.Entry[string, *record[V]], duration time.Duration) time.Duration {
	value := entry.Value
	value.id = p.keys.add(entry.Key, value.searchable)
	if p.limit != nil {
		// A concurrent trim must check a new record's deadline before choosing
		// a live victim, even if Otter is still publishing the record.
		p.limit.add(capacityEntry{key: entry.Key, id: value.id, bytes: value.bytes, expiresAt: math.MinInt64})
	}
	return duration
}

func (p *otterPolicy[V, T]) ExpireAfterCreate(entry otter.Entry[string, *record[V]]) time.Duration {
	duration := expiryDuration(entry.Value.ttl)
	if entry.Value.searchable && !entry.Value.skipExpiryPolicy && entry.Value.ttl <= 0 && p.backend.ExpiryCalculator != nil {
		duration = p.backend.ExpiryCalculator.ExpireAfterCreate(p.entry(entry))
	}
	if p.backend.RefreshCalculator == nil {
		return p.index(entry, duration)
	}
	return duration
}

func (p *otterPolicy[V, T]) ExpireAfterUpdate(entry otter.Entry[string, *record[V]], old *record[V]) time.Duration {
	duration := expiryDuration(entry.Value.ttl)
	if !entry.Value.searchable || entry.Value.keepExpiry {
		duration = entry.ExpiresAfter()
	} else if !entry.Value.skipExpiryPolicy && entry.Value.ttl <= 0 && p.backend.ExpiryCalculator != nil {
		duration = p.backend.ExpiryCalculator.ExpireAfterUpdate(p.entry(entry), p.project(old.value))
	}
	if p.backend.RefreshCalculator == nil {
		return p.index(entry, duration)
	}
	return duration
}

func (p *otterPolicy[V, T]) ExpireAfterRead(entry otter.Entry[string, *record[V]]) time.Duration {
	if entry.Value.searchable && !entry.Value.skipExpiryPolicy && p.backend.ExpiryCalculator != nil {
		return p.backend.ExpiryCalculator.ExpireAfterRead(p.entry(entry))
	}
	return entry.ExpiresAfter()
}

func (p *otterPolicy[V, T]) RefreshAfterCreate(entry otter.Entry[string, *record[V]]) time.Duration {
	if entry.Value.searchable {
		return p.index(entry, p.backend.RefreshCalculator.RefreshAfterCreate(p.entry(entry)))
	}
	return p.index(entry, math.MaxInt64)
}

func (p *otterPolicy[V, T]) RefreshAfterUpdate(entry otter.Entry[string, *record[V]], old *record[V]) time.Duration {
	if entry.Value.searchable {
		return p.index(entry, p.backend.RefreshCalculator.RefreshAfterUpdate(p.entry(entry), p.project(old.value)))
	}
	return p.index(entry, math.MaxInt64)
}

func (p *otterPolicy[V, T]) RefreshAfterReload(entry otter.Entry[string, *record[V]], old *record[V]) time.Duration {
	return p.index(entry, p.backend.RefreshCalculator.RefreshAfterReload(p.entry(entry), p.project(old.value)))
}

func (p *otterPolicy[V, T]) RefreshAfterReloadFailure(entry otter.Entry[string, *record[V]], err error) time.Duration {
	return p.backend.RefreshCalculator.RefreshAfterReloadFailure(p.entry(entry), err)
}

// Stats returns a snapshot when the configured Otter StatsRecorder supports it.
func (c *Cache[V]) Stats() stats.Stats { return c.values.Stats() }

// Stats returns a snapshot when the configured Otter StatsRecorder supports it.
func (s *Store) Stats() stats.Stats { return s.cache.Stats() }
