package collection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
)

// stored is a record as L2 holds it: its revision, its value and its encoded
// size.
type stored[T any] struct {
	value    T
	revision uint64
	size     int64
	found    bool
}

// encode frames a payload as "<revision>\n<codec bytes>", so one read yields
// both and they can never disagree.
func (c *Collection[T]) encode(value T, revision uint64) ([]byte, error) {
	body, err := c.codec.Encode(value)
	if err != nil {
		return nil, fmt.Errorf("collection %s: encode: %w", c.opts.Namespace, err)
	}
	return append(append(strconv.AppendUint(nil, revision, 10), '\n'), body...), nil
}

func (c *Collection[T]) decode(k Key, raw []byte) (stored[T], error) {
	head, body, ok := bytes.Cut(raw, []byte{'\n'})
	revision, err := strconv.ParseUint(string(head), 10, 64)
	if !ok || err != nil {
		return stored[T]{}, fmt.Errorf("collection %s: record %s/%s has no revision header", c.opts.Namespace, k.Scope, k.ID)
	}
	value, err := c.codec.Decode(body)
	if err != nil {
		return stored[T]{}, fmt.Errorf("collection %s: decode %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	// A record past its anchor's L2 lifetime is gone, even before L2 reaps it.
	return stored[T]{value: value, revision: revision, size: int64(len(raw)), found: c.liveL2(value)}, nil
}

// readL2 reads a record from L2; found is false when L2 holds none.
func (c *Collection[T]) readL2(ctx context.Context, k Key) (stored[T], error) {
	defer measure(ctx, "cache.l2")()
	raw, err := c.store.Get(ctx, c.key("r", k))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return stored[T]{}, nil
	}
	if err != nil {
		return stored[T]{}, fmt.Errorf("collection %s: read %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	return c.decode(k, raw)
}

// revisionL2 is the record's last revision, kept as a tombstone after a
// delete so a re-created record never reuses a revision.
func (c *Collection[T]) revisionL2(ctx context.Context, k Key) (uint64, error) {
	defer measure(ctx, "cache.l2")()
	raw, err := c.store.Get(ctx, c.key("v", k))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("collection %s: read revision of %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	revision, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("collection %s: revision of %s/%s is %q: %w", c.opts.Namespace, k.Scope, k.ID, raw, err)
	}
	return revision, nil
}

// mutation is one record change for writeL2: a value to store, or a delete.
type mutation[T any] struct {
	key      Key
	value    *T
	previous uint64
}

// written is what writeL2 committed: ok is false on a conflict.
type written struct {
	ok       bool
	revision uint64
	size     int64
}

// writeL2 is the one path every single-record L2 write takes (writeMany
// batches the same batch for many): a guarded batch that commits the payload,
// the revision, the scope's membership and the changelog event together, or
// reports a conflict (false) when the record's revision moved since previous.
// A delete removes the member after the batch, so a reader never misses a
// record; a member without a payload is pruned when read. With an expiry
// anchor the payload and revision expire at anchor+ttl-l2 (PXAT), and a
// record already past it is ErrExpired.
func (c *Collection[T]) writeL2(ctx context.Context, m mutation[T]) (written, error) {
	defer measure(ctx, "cache.l2")()
	batch, out, err := c.batchOf([]mutation[T]{m})
	if err != nil {
		return written{}, err
	}
	ok, err := c.store.Apply(ctx, batch)
	if err != nil {
		return written{}, fmt.Errorf("collection %s: write %s/%s: %w", c.opts.Namespace, m.key.Scope, m.key.ID, err)
	}
	out[0].ok = ok
	if ok && m.value == nil {
		err = c.store.ZRem(ctx, c.membersKey(m.key.Scope), m.key.ID)
	}
	return out[0], err
}

// Get returns a record, from L0 or L1 unless it is missing or marked stale,
// then from L2, then from the Source when one is set. With a ref, a Get is an
// access: it raises the record's last_ref.
func (c *Collection[T]) Get(ctx context.Context, k Key) (T, error) {
	c.touch(k)
	value, err := c.get(ctx, k)
	if errors.Is(err, ErrNotFound) {
		c.refs.forget(k)
	}
	return value, err
}

// get serves k and counts the tier that served it.
func (c *Collection[T]) get(ctx context.Context, k Key) (T, error) {
	start := time.Now()
	if cached, held, ok := c.heldEntry(ctx, k); ok && !cached.stale {
		if held == tierL1 {
			if err := c.promote(ctx, k, cached); err != nil {
				var zero T
				return zero, err
			}
		}
		c.countGet(k.Scope, held, start)
		c.refreshAhead(k, cached.value)
		return cached.value, nil
	}
	record, err := c.readL2(ctx, k)
	if err != nil {
		var zero T
		return zero, err
	}
	if err := c.observe(ctx, k, record, false); err != nil {
		var zero T
		return zero, err
	}
	if !record.found {
		return c.getMissing(ctx, k, start)
	}
	c.countGet(k.Scope, tierL2, start)
	c.refreshAhead(k, record.value)
	return record.value, nil
}

// getMissing serves a k L2 does not hold: from the Source when one reads
// through, else ErrNotFound.
func (c *Collection[T]) getMissing(ctx context.Context, k Key, start time.Time) (T, error) {
	if !c.readsThrough() {
		c.countGet(k.Scope, tierMiss, start)
		var zero T
		return zero, fmt.Errorf("%w: %s/%s", ErrNotFound, k.Scope, k.ID)
	}
	value, err := c.load(ctx, k)
	switch {
	case err == nil:
		c.countGet(k.Scope, tierSource, start)
	case errors.Is(err, ErrNotFound):
		c.countGet(k.Scope, tierMiss, start)
	}
	return value, err
}

// Put stores value, replacing whatever the record held.
func (c *Collection[T]) Put(ctx context.Context, value T) error {
	k, err := c.keyOf(value)
	if err != nil {
		return err
	}
	record, err := c.write(ctx, k, value)
	if err != nil {
		return err
	}
	return c.observe(ctx, k, record, true)
}

// write stores value in L2 at k, retrying on a concurrent write, and ranks it
// by its ref field; L1, L0 and the index are the caller's to update.
func (c *Collection[T]) write(ctx context.Context, k Key, value T) (stored[T], error) {
	var record stored[T]
	err := c.retry(ctx, k, func() (bool, error) {
		previous, err := c.revisionL2(ctx, k)
		if err != nil {
			return false, err
		}
		out, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: previous})
		if err != nil || !out.ok {
			return out.ok, err
		}
		record = stored[T]{value: value, revision: out.revision, size: out.size, found: true}
		return true, nil
	})
	if err == nil {
		c.rankWritten(k, value)
	}
	return record, err
}

// rankWritten ranks a written record by its ref field, for the next flush.
func (c *Collection[T]) rankWritten(k Key, value T) {
	if c.refs == nil {
		return
	}
	if at := c.refAt(value); at > 0 {
		c.refs.record(k, at)
	}
}

// retry runs attempt until it commits (true) or fails, backing off with
// jitter after each conflict so contending writers interleave instead of
// starving each other; ErrConflict after writeAttempts conflicts.
func (c *Collection[T]) retry(ctx context.Context, k Key, attempt func() (bool, error)) error {
	for n := range writeAttempts {
		done, err := attempt()
		if err != nil || done {
			return err
		}
		ceiling := time.Millisecond << n
		sleep(ctx, ceiling/2+rand.N(ceiling/2+1))
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return fmt.Errorf("%w: %s/%s", ErrConflict, k.Scope, k.ID)
}

// Update applies change to the record's current value and stores the result,
// retrying on a concurrent write so no update is lost. A missing record is
// ErrNotFound; change may not move the record to another key.
func (c *Collection[T]) Update(ctx context.Context, k Key, change func(*T) error) (T, error) {
	var updated T
	err := c.retry(ctx, k, func() (bool, error) {
		current, err := c.readL2(ctx, k)
		if err != nil {
			return false, err
		}
		if !current.found {
			return false, fmt.Errorf("%w: %s/%s", ErrNotFound, k.Scope, k.ID)
		}
		value := current.value
		if err := change(&value); err != nil {
			return false, err
		}
		if moved, err := c.keyOf(value); err != nil || moved != k {
			return false, errors.Join(err, fmt.Errorf("collection %s: update of %s/%s moved it to %s/%s", c.opts.Namespace, k.Scope, k.ID, moved.Scope, moved.ID))
		}
		out, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: current.revision})
		if err != nil || !out.ok {
			return out.ok, err
		}
		updated = value
		return true, c.observe(ctx, k, stored[T]{value: value, revision: out.revision, size: out.size, found: true}, true)
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return updated, nil
}

// Delete removes a record; deleting a missing record is not an error.
func (c *Collection[T]) Delete(ctx context.Context, k Key) error {
	return c.retry(ctx, k, func() (bool, error) {
		current, err := c.readL2(ctx, k)
		if err != nil {
			return false, err
		}
		if !current.found {
			return true, c.observe(ctx, k, current, true)
		}
		out, err := c.writeL2(ctx, mutation[T]{key: k, previous: current.revision})
		if err != nil || !out.ok {
			return out.ok, err
		}
		return true, c.observe(ctx, k, stored[T]{}, true)
	})
}

// Warm stores every record values yields, as Put does, a guarded batch at a
// time, stopping at the first failure.
func (c *Collection[T]) Warm(ctx context.Context, values iter.Seq2[T, error]) error {
	pending := make([]T, 0, recordsPerBatch)
	for value, err := range values {
		if err != nil {
			return errors.Join(err, c.putMany(ctx, pending))
		}
		if pending = append(pending, value); len(pending) == recordsPerBatch {
			if err := c.putMany(ctx, pending); err != nil {
				return err
			}
			pending = pending[:0]
		}
	}
	return c.putMany(ctx, pending)
}

// putMany stores values as Put does, in guarded batches.
func (c *Collection[T]) putMany(ctx context.Context, values []T) error {
	records, err := c.writeMany(ctx, values)
	if err != nil {
		return err
	}
	for _, record := range records {
		k, _ := c.keyOf(record.value)
		if err := c.observe(ctx, k, record, true); err != nil {
			return err
		}
	}
	return nil
}

// Evict drops records from L1 only, and marks what L0 holds stale; the next
// read loads them from L2.
func (c *Collection[T]) Evict(ctx context.Context, keys ...Key) error {
	var errs []error
	for _, k := range keys {
		if held, ok := c.l0Get(k); ok {
			held.stale = true
		}
		errs = append(errs, c.values.Del(ctx, c.key("r", k)))
	}
	return errors.Join(errs...)
}

// MarkStale keeps records in L0 and L1 but makes the next Get re-read them
// from L2.
func (c *Collection[T]) MarkStale(ctx context.Context, keys ...Key) {
	for _, k := range keys {
		if held, ok := c.l0Get(k); ok {
			held.stale = true
		}
		if cached, err := c.values.Get(ctx, c.key("r", k)); err == nil {
			cached.stale = true
		}
	}
}

// refresh re-reads a record from L2 and applies it when its revision differs
// from L1's, so a change this process already applied is not applied twice.
func (c *Collection[T]) refresh(ctx context.Context, k Key) error {
	record, err := c.readL2(ctx, k)
	if err != nil {
		return err
	}
	return c.observe(ctx, k, record, false)
}

// observe brings L1 and the scope's index to record, which is what L2 holds
// for k, and tells listeners when that changes what this process held. What
// it held is the index's revision when the scope is loaded (L1 may have
// evicted the value), else L1's. force applies a record at the revision
// already held (a local write). A record past its L1 window is left out of
// L1 and the index, and is not a change this process holds.
func (c *Collection[T]) observe(ctx context.Context, k Key, record stored[T], force bool) error {
	held, known := c.heldRevision(ctx, k)
	if !record.found {
		if err := c.values.Del(ctx, c.key("r", k)); err != nil {
			return err
		}
		c.forget(k)
		c.unindex(k)
		if known {
			c.listeners.notify(Change[T]{Kind: cache.Removed, Key: k})
		}
		return nil
	}
	e, resident, err := c.hold(ctx, k, record)
	if err != nil {
		return err
	}
	if resident, err = c.place(ctx, k, e, resident); err != nil {
		return err
	}
	if !resident {
		c.unindex(k)
		return nil
	}
	if known && held == record.revision && !force {
		return nil
	}
	c.index(k, record.value, record.revision)
	kind := cache.Added
	if known {
		kind = cache.Updated
	}
	c.listeners.notify(Change[T]{Kind: kind, Key: k, Value: record.value, Revision: record.revision})
	return nil
}

// place offers a held record to its prewarmed scope's L0 and reports whether
// it stays resident: held in L0, or inside its expiry anchor's L1 window. A
// scope that is not prewarmed keeps anchorResident.
func (c *Collection[T]) place(ctx context.Context, k Key, e *entry[T], anchorResident bool) (bool, error) {
	if c.warmScopeOf(k.Scope) == nil {
		return anchorResident, nil
	}
	held, evicted := c.admit(k, e, c.rankOf(k, e.value), c.dueAfter(e.value, c.now()))
	if err := c.dropEvicted(ctx, k.Scope, evicted, true); err != nil {
		return false, err
	}
	return held || (c.indexes.anchor != nil && anchorResident), nil
}

// promote offers a record L1 serves to its prewarmed scope's L0, filing it in
// the index when it enters. A record stored before its scope warmed is held in
// L1 only; a read ranks it like any access, so it enters L0 when it ranks
// inside the targets.
func (c *Collection[T]) promote(ctx context.Context, k Key, e *entry[T]) error {
	if c.warmScopeOf(k.Scope) == nil {
		return nil
	}
	held, err := c.place(ctx, k, e, false)
	if err != nil || !held {
		return err
	}
	c.index(k, e.value, e.revision)
	return nil
}

// heldRevision is the revision this process holds for k: the loaded scope's
// index, else L1.
func (c *Collection[T]) heldRevision(ctx context.Context, k Key) (uint64, bool) {
	if revision, indexed, loaded := c.indexedRevision(k); loaded {
		return revision, indexed
	}
	if cached, err := c.values.Get(ctx, c.key("r", k)); err == nil {
		return cached.revision, true
	}
	return 0, false
}
