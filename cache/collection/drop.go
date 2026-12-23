package collection

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/memory"
)

// dropBatchSize is how many records one guarded drop batch deletes: a guard
// and two writes each, with space for the replication and partition logs.
const dropBatchSize = 84

// DropScope deletes scope and every record it holds. In L2 that is the
// records' payloads (their revisions stay as tombstones, as Delete leaves
// them, so a re-created record never reuses one), the scope's membership and
// ref sets, its index snapshot, its refresh lease and watermark, and its
// entry among the scopes; in this process it is the scope's L0, L1 and index.
// It reads no source.
//
// The records go in guarded batches of dropBatchSize, each committing with a
// dropped changelog event naming its ids, so every process re-reads the ones
// it holds and tells its listeners they are removed; a last dropped event
// names the scope alone, so every process unloads it. A batch whose records
// a writer moves meanwhile is read again and retried.
//
// The drop is not atomic against writers in other processes: a record
// written after its batch survives, and one registered between the drop
// listing the scope and deleting its membership set is left out of the
// scope's queries until it is written again.
func (c *Collection[T]) DropScope(ctx context.Context, scope string) error {
	if c.writeBack != nil {
		if err := c.writeBack.Flush(ctx); err != nil {
			return fmt.Errorf("collection %s: drop scope %q: %w", c.opts.Namespace, scope, err)
		}
	}
	c.refs.dropScope(scope)
	c.markDropping(scope)
	ids, err := c.detachScope(ctx, scope)
	if err != nil {
		return err
	}
	for chunk := range slices.Chunk(ids, dropBatchSize) {
		if err := c.dropRecords(ctx, scope, chunk); err != nil {
			return err
		}
	}
	event := idsEvent(cache.Dropped, scope, nil, time.Now())
	if err := c.opts.Store.AppendChanges(ctx, cache.ChangeBatch{Key: c.changesKey(), Limit: c.opts.ChangeRetention, Events: []cache.Change{event}}); err != nil {
		return fmt.Errorf("collection %s: drop scope %q: %w", c.opts.Namespace, scope, err)
	}
	// A process that began writing the scope's snapshot before it saw the
	// first batch can finish after detachScope deleted it: delete it again.
	for _, key := range []string{c.snapshotKey(scope, ""), c.snapshotKey(scope, ":cursor")} {
		if err := c.opts.Store.Del(ctx, key); err != nil {
			return fmt.Errorf("collection %s: drop %s: %w", c.opts.Namespace, key, err)
		}
	}
	return c.unloadScope(ctx, scope)
}

// markDropping stops this process writing scope's snapshot while DropScope
// deletes it; unloadScope forgets the mark with the rest of the scope.
func (c *Collection[T]) markDropping(scope string) {
	st := c.scope(scope)
	st.mu.Lock()
	st.dropping = true
	st.mu.Unlock()
}

// detachScope lists the scope's records, then deletes every key of the scope
// that is not a record's, and its entry among the scopes, so no reader lists
// the scope while its records go.
func (c *Collection[T]) detachScope(ctx context.Context, scope string) ([]string, error) {
	store := c.opts.Store
	ids, err := store.ZRevRange(ctx, c.membersKey(scope), 0, -1)
	if err != nil {
		return nil, fmt.Errorf("collection %s: list scope %q: %w", c.opts.Namespace, scope, err)
	}
	keys := []string{c.membersKey(scope), c.refKey(scope), c.snapshotKey(scope, ""), c.snapshotKey(scope, ":cursor"),
		c.snapshotKey(scope, ":writer"), c.refreshLeaseKey(scope), c.watermarkKey(scope), c.completeKey(scope)}
	if c.tracksViews() {
		keys = append(keys, c.accessKey(scope))
	}
	for _, key := range keys {
		if err := store.Del(ctx, key); err != nil {
			return nil, fmt.Errorf("collection %s: drop %s: %w", c.opts.Namespace, key, err)
		}
	}
	if err := store.ZRem(ctx, c.scopesKey(), scope); err != nil {
		return nil, fmt.Errorf("collection %s: unregister scope %q: %w", c.opts.Namespace, scope, err)
	}
	return ids, nil
}

// dropRecords deletes ids in one guarded batch, retried while writers move
// them, then brings what this process holds of them to L2.
func (c *Collection[T]) dropRecords(ctx context.Context, scope string, ids []string) error {
	err := c.retry(ctx, Key{Scope: scope, ID: ids[0]}, func() (bool, error) {
		batch, err := c.dropBatch(ctx, scope, ids)
		if err != nil || len(batch.Writes) == 0 {
			return true, err
		}
		ok, err := c.opts.Store.Apply(ctx, batch)
		if err != nil {
			return false, fmt.Errorf("collection %s: drop records of %q: %w", c.opts.Namespace, scope, err)
		}
		return ok, nil
	})
	if err != nil {
		return err
	}
	return c.refreshHeld(ctx, scope, ids)
}

// dropBatch guards each id's revision as L2 holds it now, and writes the next
// revision as its tombstone and the delete of its payload, with the dropped
// event naming them. An id without a revision holds nothing to drop.
func (c *Collection[T]) dropBatch(ctx context.Context, scope string, ids []string) (cache.ConditionalBatch, error) {
	var batch cache.ConditionalBatch
	var dropped []string
	var removals []cache.Change
	at := time.Now()
	i := 0
	for found, err := range c.opts.Store.MGet(ctx, c.recordKeys("v", scope, ids)) {
		if err != nil {
			return batch, fmt.Errorf("collection %s: read revisions of %q: %w", c.opts.Namespace, scope, err)
		}
		k := Key{Scope: scope, ID: ids[i]}
		i++
		if !found.Found {
			continue
		}
		revision, err := strconv.ParseUint(string(found.Value), 10, 64)
		if err != nil {
			return batch, fmt.Errorf("collection %s: revision of %s/%s is %q: %w", c.opts.Namespace, scope, k.ID, found.Value, err)
		}
		revisionKey := c.key("v", k)
		batch.Guards = append(batch.Guards, cache.Guard{Key: revisionKey, Value: found.Value})
		batch.Writes = append(batch.Writes, c.recordWrite(revisionKey, []byte(strconv.FormatUint(revision+1, 10)), time.Time{}),
			cache.Write{Key: c.key("r", k), Delete: true})
		dropped = append(dropped, k.ID)
		if c.opts.Partitioned {
			removals = append(removals, cache.Change{Kind: cache.Removed, Key: changeKey(k), Revision: strconv.FormatUint(revision+1, 10), At: at})
		}
	}
	if len(dropped) > 0 {
		batch.Changes = &cache.ChangeBatch{Key: c.changesKey(), Limit: c.opts.ChangeRetention,
			Events: []cache.Change{idsEvent(cache.Dropped, scope, dropped, at)}}
		if c.opts.Partitioned {
			batch.ChangeBatches = []cache.ChangeBatch{{Key: c.partitionChangesKey(scope), Limit: c.opts.ChangeRetention, Events: removals}}
		}
	}
	return batch, nil
}

// refreshHeld re-reads, in one MGET pass, the ids this process holds, and
// applies each as refresh does: a record L2 no longer holds is removed and
// its listeners told.
func (c *Collection[T]) refreshHeld(ctx context.Context, scope string, ids []string) error {
	held := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !c.holds(ctx, Key{Scope: scope, ID: id}, "") })
	if len(held) == 0 {
		return nil
	}
	i := 0
	for found, err := range c.store.MGet(ctx, c.recordKeys("r", scope, held)) {
		if err != nil {
			return fmt.Errorf("collection %s: read records of %q: %w", c.opts.Namespace, scope, err)
		}
		k := Key{Scope: scope, ID: held[i]}
		i++
		var record stored[T]
		if found.Found {
			if record, err = c.decode(k, found.Value); err != nil {
				return err
			}
		}
		if err := c.observe(ctx, k, record, false); err != nil {
			return err
		}
	}
	return nil
}

// recordKeys are the keys of kind for scope's ids, in order.
func (c *Collection[T]) recordKeys(kind, scope string, ids []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, id := range ids {
			if !yield(c.key(kind, Key{Scope: scope, ID: id})) {
				return
			}
		}
	}
}

// unloadScope forgets what this process holds of a dropped scope: its
// pending accesses, its L0 and background warm, its index, its L1 records and
// their refresh schedule. It is not a change: listeners heard of each record
// as its batch was dropped.
func (c *Collection[T]) unloadScope(ctx context.Context, scope string) error {
	c.refs.dropScope(scope)
	c.mu.Lock()
	if w := c.warm[scope]; w != nil {
		w.cancel()
		delete(c.warm, scope)
	}
	forgotten := c.scopes[scope]
	delete(c.scopes, scope)
	c.mu.Unlock()
	if forgotten != nil {
		if err := forgotten.closeText(); err != nil {
			return err
		}
	}
	prefix := c.key("r", Key{Scope: scope})
	c.clearRefreshScope(scope)
	var keys []string
	for e, err := range c.values.Range(ctx, memory.RangeRequest{Prefix: prefix}) {
		if err != nil {
			return err
		}
		keys = append(keys, e.Key)
	}
	for _, key := range keys {
		if err := c.values.Del(ctx, key); err != nil {
			return err
		}
	}
	return nil
}
