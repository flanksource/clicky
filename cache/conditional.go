package cache

import (
	"bytes"
	"context"
	"fmt"
	"time"
)

// ConditionalStore atomically applies bounded string writes when all guards match.
// All keys in a batch must belong to one cluster slot. A batch with Changes
// requires a ChangeStore and commits the changelog with the guarded writes.
type ConditionalStore interface {
	Store
	Apply(context.Context, ConditionalBatch) (bool, error)
}

type Guard struct {
	Key   string
	Value []byte // nil requires an absent key
}

type Write struct {
	Key    string
	Value  []byte
	TTL    time.Duration
	Delete bool
}

type ConditionalBatch struct {
	Guards  []Guard
	Writes  []Write
	Changes *ChangeBatch
}

func (b ConditionalBatch) Validate() error {
	if len(b.Guards) == 0 || len(b.Writes) == 0 || len(b.Guards)+len(b.Writes) > 256 {
		return fmt.Errorf("conditional batch requires guards and writes, with at most 256 operations")
	}
	for _, guard := range b.Guards {
		if guard.Key == "" {
			return fmt.Errorf("conditional guard requires a key")
		}
	}
	for _, write := range b.Writes {
		if write.Key == "" || (!write.Delete && write.TTL <= 0) {
			return fmt.Errorf("conditional write requires a key and a positive TTL for SET")
		}
	}
	if b.Changes != nil {
		if err := b.Changes.Validate(); err != nil {
			return err
		}
		for _, guard := range b.Guards {
			if guard.Key == b.Changes.Key {
				return fmt.Errorf("change log key cannot also be a guard")
			}
		}
		for _, write := range b.Writes {
			if write.Key == b.Changes.Key {
				return fmt.Errorf("change log key cannot also be a string write")
			}
		}
	}
	return nil
}

func (m *memory) Apply(ctx context.Context, batch ConditionalBatch) (bool, error) {
	if err := batch.Validate(); err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, guard := range batch.Guards {
		m.dropIfExpiredAt(guard.Key, now)
		value, ok := m.strings[guard.Key]
		if _, sortedSet := m.zsets[guard.Key]; sortedSet {
			return false, fmt.Errorf("conditional guard requires a string key")
		}
		if m.changes[guard.Key] != nil {
			return false, fmt.Errorf("conditional guard requires a string key")
		}
		if ok != (guard.Value != nil) || !bytes.Equal(value, guard.Value) {
			return false, nil
		}
	}
	if batch.Changes != nil {
		if err := m.appendChanges(*batch.Changes, now); err != nil {
			return false, err
		}
	}
	for _, write := range batch.Writes {
		delete(m.zsets, write.Key)
		delete(m.changes, write.Key)
		if write.Delete {
			delete(m.strings, write.Key)
			delete(m.expiry, write.Key)
			continue
		}
		m.strings[write.Key] = bytes.Clone(write.Value)
		m.expiry[write.Key] = now.Add(write.TTL)
	}
	return true, nil
}
