package cache

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/flanksource/clicky/cache/internal/zset"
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

// Write is one key a ConditionalBatch sets or deletes. A set expires after
// TTL, or at ExpireAt (PXAT) when that is set instead: exactly one of them.
type Write struct {
	Key      string
	Value    []byte
	TTL      time.Duration
	ExpireAt time.Time
	Delete   bool
}

// expiresAt is when a SET write expires, counted from now for a TTL.
func (w Write) expiresAt(now time.Time) time.Time {
	if !w.ExpireAt.IsZero() {
		return w.ExpireAt
	}
	return now.Add(w.TTL)
}

// ZWrite adds Members to the sorted set at Key (ZADD, replacing a member's
// score) with the batch's writes, and then expires the set after TTL when it
// is positive (PEXPIRE, replacing its expiry).
type ZWrite struct {
	Key     string
	Members map[string]float64
	TTL     time.Duration
}

// MaxConditionalOps bounds a ConditionalBatch: its guards, writes and
// sorted-set writes together.
const MaxConditionalOps = 256

type ConditionalBatch struct {
	Guards []Guard
	Writes []Write
	// ZWrites apply with Writes, only when every guard holds.
	ZWrites []ZWrite
	Changes *ChangeBatch
}

func (b ConditionalBatch) Validate() error {
	if len(b.Guards) == 0 || len(b.Writes) == 0 || len(b.Guards)+len(b.Writes)+len(b.ZWrites) > MaxConditionalOps {
		return fmt.Errorf("conditional batch requires guards and writes, with at most %d operations", MaxConditionalOps)
	}
	for _, z := range b.ZWrites {
		if z.Key == "" || len(z.Members) == 0 || z.TTL < 0 {
			return fmt.Errorf("conditional sorted-set write requires a key, members and a non-negative TTL")
		}
	}
	for _, guard := range b.Guards {
		if guard.Key == "" {
			return fmt.Errorf("conditional guard requires a key")
		}
	}
	for _, write := range b.Writes {
		if write.Key == "" || (!write.Delete && (write.TTL <= 0) == write.ExpireAt.IsZero()) {
			return fmt.Errorf("conditional write requires a key and, for SET, either a positive TTL or an ExpireAt")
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
		m.expiry[write.Key] = write.expiresAt(now)
	}
	for _, z := range batch.ZWrites {
		m.applyZWrite(z, now)
	}
	return true, nil
}

// applyZWrite adds z's members and sets its expiry. Caller holds m.mu.
func (m *memory) applyZWrite(z ZWrite, now time.Time) {
	m.dropIfExpiredAt(z.Key, now)
	delete(m.strings, z.Key)
	delete(m.changes, z.Key)
	set := m.zsets[z.Key]
	if set == nil {
		set = make(zset.Members, len(z.Members))
		m.zsets[z.Key] = set
	}
	for member, score := range z.Members {
		set[member] = score
	}
	if z.TTL > 0 {
		m.expiry[z.Key] = now.Add(z.TTL)
	}
}
