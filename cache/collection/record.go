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

// stored is a record as L2 holds it: its revision and its value.
type stored[T any] struct {
	value    T
	revision uint64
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
	return stored[T]{value: value, revision: revision, found: c.liveL2(value)}, nil
}

// readL2 reads a record from L2; found is false when L2 holds none.
func (c *Collection[T]) readL2(ctx context.Context, k Key) (stored[T], error) {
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

// writeL2 is the one path every L2 write takes: a guarded batch that commits
// the payload, the revision and the changelog event together, or reports a
// conflict (false) when the record's revision moved since previous. The
// scope's membership changes in the same batch, so membership and payload
// never disagree; a member whose payload expired is pruned under a guard that
// the payload is still absent. With an expiry anchor the payload and revision
// expire at anchor+ttl-l2 (PXAT), and a record already past it is ErrExpired.
func (c *Collection[T]) writeL2(ctx context.Context, m mutation[T]) (bool, uint64, error) {
	revision := m.previous + 1
	revisionKey := c.key("v", m.key)
	guard := cache.Guard{Key: revisionKey}
	if m.previous > 0 {
		guard.Value = []byte(strconv.FormatUint(m.previous, 10))
	}
	kind := cache.Removed
	var writes []cache.Write
	var sets []cache.SetOp
	if m.value != nil {
		if err := c.indexes.check(*m.value); err != nil {
			return false, 0, fmt.Errorf("collection %s: write %s/%s: %w", c.opts.Namespace, m.key.Scope, m.key.ID, err)
		}
		expireAt, err := c.expireAt(m.key, *m.value)
		if err != nil {
			return false, 0, err
		}
		payload, err := c.encode(*m.value, revision)
		if err != nil {
			return false, 0, err
		}
		kind = cache.Updated
		if m.previous == 0 {
			kind = cache.Added
		}
		ttl := c.setTTL(expireAt)
		sets = []cache.SetOp{
			{Key: c.scopesKey(), Member: m.key.Scope, TTL: ttl},
			{Key: c.membersKey(m.key.Scope), Member: m.key.ID, Score: c.indexes.memberScore(*m.value), TTL: ttl},
		}
		writes = append(writes, c.recordWrite(revisionKey, []byte(strconv.FormatUint(revision, 10)), expireAt),
			c.recordWrite(c.key("r", m.key), payload, expireAt))
	} else {
		sets = []cache.SetOp{{Key: c.membersKey(m.key.Scope), Member: m.key.ID, Remove: true}}
		writes = append(writes, c.recordWrite(revisionKey, []byte(strconv.FormatUint(revision, 10)), time.Time{}),
			cache.Write{Key: c.key("r", m.key), Delete: true})
	}
	change := cache.Change{Kind: kind, Key: changeKey(m.key), Revision: strconv.FormatUint(revision, 10), At: time.Now()}
	ok, err := c.store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{guard}, Writes: writes, Sets: sets,
		Changes: &cache.ChangeBatch{Key: c.changesKey(), Limit: c.opts.ChangeRetention, Events: []cache.Change{change}}})
	if err != nil {
		return false, 0, fmt.Errorf("collection %s: write %s/%s: %w", c.opts.Namespace, m.key.Scope, m.key.ID, err)
	}
	return ok, revision, nil
}

// Get returns a record, from L1 unless it is missing or marked stale, then
// from L2, then from the Source when one is set.
func (c *Collection[T]) Get(ctx context.Context, k Key) (T, error) {
	if cached, err := c.values.Get(ctx, c.key("r", k)); err == nil && !cached.stale.Load() {
		c.refreshAhead(k)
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
		if c.source != nil {
			return c.load(ctx, k)
		}
		var zero T
		return zero, fmt.Errorf("%w: %s/%s", ErrNotFound, k.Scope, k.ID)
	}
	c.refreshAhead(k)
	return record.value, nil
}

// Put stores value, replacing whatever the record held.
func (c *Collection[T]) Put(ctx context.Context, value T) error {
	k, err := c.keyOf(value)
	if err != nil {
		return err
	}
	return c.retry(ctx, k, func() (bool, error) {
		previous, err := c.revisionL2(ctx, k)
		if err != nil {
			return false, err
		}
		ok, revision, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: previous})
		if err != nil || !ok {
			return ok, err
		}
		return true, c.observe(ctx, k, stored[T]{value: value, revision: revision, found: true}, true)
	})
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
		ok, revision, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: current.revision})
		if err != nil || !ok {
			return ok, err
		}
		updated = value
		return true, c.observe(ctx, k, stored[T]{value: value, revision: revision, found: true}, true)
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
		ok, _, err := c.writeL2(ctx, mutation[T]{key: k, previous: current.revision})
		if err != nil || !ok {
			return ok, err
		}
		return true, c.observe(ctx, k, stored[T]{}, true)
	})
}

// Warm stores every record values yields, as Put does, stopping at the first
// failure.
func (c *Collection[T]) Warm(ctx context.Context, values iter.Seq2[T, error]) error {
	for value, err := range values {
		if err != nil {
			return err
		}
		if err := c.Put(ctx, value); err != nil {
			return err
		}
	}
	return nil
}

// Evict drops records from L1 only; the next read loads them from L2.
func (c *Collection[T]) Evict(ctx context.Context, keys ...Key) error {
	var errs []error
	for _, k := range keys {
		errs = append(errs, c.values.Del(ctx, c.key("r", k)))
	}
	return errors.Join(errs...)
}

// MarkStale keeps records in L1 but makes the next Get re-read them from L2.
func (c *Collection[T]) MarkStale(ctx context.Context, keys ...Key) {
	for _, k := range keys {
		if cached, err := c.values.Get(ctx, c.key("r", k)); err == nil {
			cached.stale.Store(true)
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
//
// Observations of one record are serialized, and a read that finds the record
// absent or older than what is held is re-read under that serialization, so a
// read that began before a newer observation was applied cannot roll L1, the
// index or the listeners back to what it saw, while a record recreated at a
// lower revision after its L2 keys expired is still accepted. Listeners are
// told after the serialization is released.
func (c *Collection[T]) observe(ctx context.Context, k Key, record stored[T], force bool) error {
	unlock, err := c.publish.lock(ctx, c.key("r", k))
	if err != nil {
		return err
	}
	err = c.observeLocked(ctx, k, record, force)
	unlock()
	c.listeners.drain()
	return err
}

func (c *Collection[T]) observeLocked(ctx context.Context, k Key, record stored[T], force bool) error {
	held, known := c.heldRevision(ctx, k)
	if !force && (!record.found || (known && record.revision < held)) {
		var err error
		if record, err = c.readL2(ctx, k); err != nil {
			return err
		}
	}
	if !record.found {
		if err := c.values.Del(ctx, c.key("r", k)); err != nil {
			return err
		}
		c.unindex(k)
		if known {
			c.listeners.enqueue(Change[T]{Kind: cache.Removed, Key: k})
		}
		return nil
	}
	resident, err := c.hold(ctx, k, record)
	if err != nil {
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
	c.listeners.enqueue(Change[T]{Kind: kind, Key: k, Value: record.value, Revision: record.revision})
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
