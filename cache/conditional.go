package cache

import (
	"bytes"
	"context"
	"fmt"
	"iter"
	"math"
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
// TTL, or at ExpireAt (PXAT) when that is set instead.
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

// ZWrite removes and adds members to the sorted set at Key with the batch's
// writes. A positive TTL replaces the set's expiry.
type ZWrite struct {
	Key     string
	Members map[string]float64
	Remove  []string
	TTL     time.Duration
}

// MaxConditionalOps bounds a ConditionalBatch: its guards, writes and
// sorted-set writes and change logs together.
const MaxConditionalOps = 256

type ConditionalBatch struct {
	Guards []Guard
	Writes []Write
	// ZWrites apply with Writes, only when every guard holds.
	ZWrites       []ZWrite
	Changes       *ChangeBatch
	ChangeBatches []ChangeBatch
}

func (b ConditionalBatch) ChangeLogs() iter.Seq[ChangeBatch] {
	return func(yield func(ChangeBatch) bool) {
		if b.Changes != nil && !yield(*b.Changes) {
			return
		}
		for _, batch := range b.ChangeBatches {
			if !yield(batch) {
				return
			}
		}
	}
}

func (b ConditionalBatch) Validate() error {
	ops := len(b.Guards) + len(b.Writes) + len(b.ZWrites) + len(b.ChangeBatches)
	if b.Changes != nil {
		ops++
	}
	if len(b.Guards) == 0 || len(b.Writes) == 0 || ops > MaxConditionalOps {
		return fmt.Errorf("conditional batch requires guards and writes, with at most %d operations", MaxConditionalOps)
	}
	for _, z := range b.ZWrites {
		if z.Key == "" || len(z.Members)+len(z.Remove) == 0 || z.TTL < 0 {
			return fmt.Errorf("conditional sorted-set write requires a key, members and a non-negative TTL")
		}
		for _, score := range z.Members {
			if math.IsNaN(score) {
				return fmt.Errorf("conditional sorted-set write %q has a NaN score", z.Key)
			}
		}
		for _, write := range b.Writes {
			if write.Key == z.Key {
				return fmt.Errorf("sorted-set key cannot also be a string write")
			}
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
	return b.validateChangeLogs()
}

func (b ConditionalBatch) validateChangeLogs() error {
	var seen map[string]struct{}
	if len(b.ChangeBatches) > 0 {
		seen = make(map[string]struct{}, len(b.ChangeBatches)+1)
	}
	for changes := range b.ChangeLogs() {
		if err := changes.Validate(); err != nil {
			return err
		}
		if seen != nil {
			if _, exists := seen[changes.Key]; exists {
				return fmt.Errorf("duplicate change log %q", changes.Key)
			}
			seen[changes.Key] = struct{}{}
		}
		for _, guard := range b.Guards {
			if guard.Key == changes.Key {
				return fmt.Errorf("change log key cannot also be a guard")
			}
		}
		for _, write := range b.Writes {
			if write.Key == changes.Key {
				return fmt.Errorf("change log key cannot also be a string write")
			}
		}
		for _, z := range b.ZWrites {
			if z.Key == changes.Key {
				return fmt.Errorf("change log key cannot also be a sorted-set write")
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
	for changes := range batch.ChangeLogs() {
		if err := m.checkChangeLog(changes.Key, now); err != nil {
			return false, err
		}
	}
	for _, z := range batch.ZWrites {
		m.dropIfExpiredAt(z.Key, now)
		if _, ok := m.strings[z.Key]; ok || m.changes[z.Key] != nil {
			return false, fmt.Errorf("sorted-set key %q holds a different type", z.Key)
		}
	}
	for changes := range batch.ChangeLogs() {
		m.appendValidatedChanges(changes)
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
	set := m.zsets[z.Key]
	for _, member := range z.Remove {
		delete(set, member)
	}
	if len(set)+len(z.Members) == 0 {
		delete(m.zsets, z.Key)
		delete(m.expiry, z.Key)
		return
	}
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
