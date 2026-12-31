package collection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
)

// recordsPerBatch bounds the records one guarded batch writes: each takes a
// guard and two writes, and the batch's sorted-set writes (the scopes set and
// a membership set per scope) take the rest of cache.MaxConditionalOps.
const recordsPerBatch = 80

// batchOf is the one guarded batch that commits ms: each record's revision,
// payload and changelog event, guarded on the revision it was read at, and
// the membership and scope sets it joins, with their expiries.
func (c *Collection[T]) batchOf(ms []mutation[T]) (cache.ConditionalBatch, []written, error) {
	batch := cache.ConditionalBatch{Changes: &cache.ChangeBatch{Key: c.changesKey(), Limit: c.opts.ChangeRetention}}
	sets := map[string]*cache.ZWrite{}
	out := make([]written, len(ms))
	now := time.Now()
	for i, m := range ms {
		w, err := c.addMutation(&batch, sets, m, now)
		if err != nil {
			return cache.ConditionalBatch{}, nil, err
		}
		out[i] = w
	}
	for _, key := range slices.Sorted(maps.Keys(sets)) {
		batch.ZWrites = append(batch.ZWrites, *sets[key])
	}
	if len(batch.Changes.Events) == 0 {
		batch.Changes = nil
	}
	if c.opts.Partitioned {
		c.addPartitionChanges(&batch, ms)
	}
	return batch, out, nil
}

func (c *Collection[T]) addPartitionChanges(batch *cache.ConditionalBatch, ms []mutation[T]) {
	logs := make(map[string]int)
	var next int
	for _, m := range ms {
		if m.silent {
			continue
		}
		index, exists := logs[m.key.Scope]
		if !exists {
			index = len(batch.ChangeBatches)
			logs[m.key.Scope] = index
			batch.ChangeBatches = append(batch.ChangeBatches, cache.ChangeBatch{
				Key: c.partitionChangesKey(m.key.Scope), Limit: c.opts.ChangeRetention,
			})
		}
		log := &batch.ChangeBatches[index]
		log.Events = append(log.Events, batch.Changes.Events[next])
		next++
	}
}

// addMutation adds m to batch: a value joins its scope's membership set
// (scored for time ranges) and the scope set, which then live at least as
// long as it does.
func (c *Collection[T]) addMutation(batch *cache.ConditionalBatch, sets map[string]*cache.ZWrite, m mutation[T], now time.Time) (written, error) {
	out := written{revision: m.previous + 1}
	revisionKey, revision := c.key("v", m.key), []byte(strconv.FormatUint(out.revision, 10))
	guard := cache.Guard{Key: revisionKey}
	if m.previous > 0 {
		guard.Value = []byte(strconv.FormatUint(m.previous, 10))
	}
	batch.Guards = append(batch.Guards, guard)
	if m.requireAbsent {
		batch.Guards = append(batch.Guards, cache.Guard{Key: c.key("r", m.key)})
	}
	if c.opts.Partitioned && !m.movedIn {
		batch.Guards = append(batch.Guards, cache.Guard{Key: c.key("moved", m.key)})
	}
	kind := cache.Removed
	if m.value == nil {
		batch.Writes = append(batch.Writes, c.recordWrite(revisionKey, revision, time.Time{}), cache.Write{Key: c.key("r", m.key), Delete: true})
		if c.opts.Partitioned {
			removeFromSet(sets, c.membersKey(m.key.Scope), m.key.ID)
			if c.refs != nil {
				removeFromSet(sets, c.refKey(m.key.Scope), m.key.ID)
			}
			if c.tracksViews() {
				removeFromSet(sets, c.accessKey(m.key.Scope), m.key.ID)
			}
		}
	} else {
		expireAt, err := c.expireAt(m.key, *m.value)
		if err != nil {
			return written{}, err
		}
		payload, err := c.encode(*m.value, out.revision)
		if err != nil {
			return written{}, err
		}
		kind, out.size = cache.Updated, int64(len(payload))
		if m.previous == 0 || m.requireAbsent {
			kind = cache.Added
		}
		batch.Writes = append(batch.Writes, c.recordWrite(revisionKey, revision, expireAt), c.recordWrite(c.key("r", m.key), payload, expireAt))
		ttl := c.setTTL(expireAt)
		joinSet(sets, c.scopesKey(), m.key.Scope, 0, ttl)
		joinSet(sets, c.membersKey(m.key.Scope), m.key.ID, c.indexes.memberScore(*m.value), ttl)
		if m.movedIn && c.refs != nil {
			if at := c.refAt(*m.value); at > 0 {
				joinSet(sets, c.refKey(m.key.Scope), m.key.ID, float64(at), ttl)
			}
		}
	}
	if !m.silent {
		batch.Changes.Events = append(batch.Changes.Events, cache.Change{Kind: kind, Key: changeKey(m.key), Revision: string(revision), At: now})
	}
	return out, nil
}

func removeFromSet(sets map[string]*cache.ZWrite, key, member string) {
	if sets[key] == nil {
		sets[key] = &cache.ZWrite{Key: key}
	}
	sets[key].Remove = append(sets[key].Remove, member)
}

// joinSet adds member to the sorted-set write at key, which lives for the
// longest ttl any of its members needs.
func joinSet(sets map[string]*cache.ZWrite, key, member string, score float64, ttl time.Duration) {
	z := sets[key]
	if z == nil {
		z = &cache.ZWrite{Key: key}
		sets[key] = z
	}
	if z.Members == nil {
		z.Members = map[string]float64{}
	}
	z.Members[member] = score
	z.TTL = max(z.TTL, ttl)
}

type batchOptions struct {
	skipMoved bool
	skipped   map[Key]bool
	// previous pins source results to revisions captured before reading the source.
	previous map[string]uint64
}

// writeMany stores values in L2 as write does, a guarded batch at a time:
// one read of the batch's revisions and one Apply. A batch a concurrent
// writer moved is written again record by record, each retried as write
// retries. The records are returned in values' order.
func (c *Collection[T]) writeMany(ctx context.Context, values []T, opts batchOptions) ([]stored[T], error) {
	keys := make([]Key, len(values))
	for i, value := range values {
		k, err := c.keyOf(value)
		if err != nil {
			return nil, err
		}
		keys[i] = k
	}
	out := make([]stored[T], 0, len(values))
	for _, span := range batchSpans(keys, c.opts.Partitioned) {
		records, err := c.writeBatch(ctx, keys[span[0]:span[1]], values[span[0]:span[1]], opts)
		if err != nil {
			return nil, err
		}
		out = append(out, records...)
	}
	if opts.skipped != nil {
		for i, record := range out {
			if !record.found {
				opts.skipped[keys[i]] = true
			}
		}
	}
	return out, nil
}

// batchSpans cuts keys into [start, end) spans of at most recordsPerBatch
// records that fit one batch's operations; a key seen again starts a new span,
// so its writes apply in order.
func batchSpans(keys []Key, partitioned bool) [][2]int {
	var spans [][2]int
	recordOps, scopeOps := 3, 1
	if partitioned {
		recordOps, scopeOps = 4, 2
	}
	start, seen, scopes := 0, map[Key]bool{}, map[string]bool{}
	for i, k := range keys {
		newScope := 0
		if !scopes[k.Scope] {
			newScope = 1
		}
		ops := recordOps*(i-start+1) + 2 + scopeOps*(len(scopes)+newScope)
		if seen[k] || i-start == recordsPerBatch || ops > cache.MaxConditionalOps {
			spans = append(spans, [2]int{start, i})
			start, seen, scopes = i, map[Key]bool{}, map[string]bool{}
		}
		seen[k], scopes[k.Scope] = true, true
	}
	if start < len(keys) {
		spans = append(spans, [2]int{start, len(keys)})
	}
	return spans
}

// writeBatch writes one span of records, falling back to write per record
// when a guard fails.
func (c *Collection[T]) writeBatch(ctx context.Context, keys []Key, values []T, opts batchOptions) ([]stored[T], error) {
	ms := make([]mutation[T], len(values))
	if opts.previous == nil {
		previous, err := c.revisionsL2(ctx, keys)
		if err != nil {
			return nil, err
		}
		for i := range ms {
			ms[i].previous = previous[i]
		}
	}
	for i := range values {
		ms[i].key, ms[i].value = keys[i], &values[i]
		if opts.previous != nil {
			ms[i].previous = opts.previous[keys[i].ID]
		}
	}
	batch, out, err := c.batchOf(ms)
	if err != nil {
		return nil, err
	}
	stop := measure(ctx, "cache.l2")
	ok, err := c.store.Apply(ctx, batch)
	stop()
	if err != nil {
		return nil, fmt.Errorf("collection %s: write %d records of %s: %w", c.opts.Namespace, len(keys), keys[0].Scope, err)
	}
	records := make([]stored[T], len(values))
	for i := range values {
		if !ok {
			if opts.previous == nil {
				records[i], err = c.write(ctx, keys[i], values[i])
			} else {
				out[i], err = c.writeL2(ctx, ms[i])
			}
			if err != nil {
				if opts.skipMoved && errors.Is(err, ErrMoved) {
					continue
				}
				return nil, err
			}
			if opts.previous == nil || !out[i].ok {
				continue
			}
		}
		records[i] = stored[T]{value: values[i], revision: out[i].revision, size: out[i].size, found: true}
		c.rankWritten(keys[i], values[i])
	}
	return records, nil
}

// revisionsL2 reads keys' revisions in one MGET pass, as revisionL2 does.
func (c *Collection[T]) revisionsL2(ctx context.Context, keys []Key) ([]uint64, error) {
	defer measure(ctx, "cache.l2")()
	all := func(yield func(string) bool) {
		for _, k := range keys {
			if !yield(c.key("v", k)) {
				return
			}
		}
	}
	out := make([]uint64, 0, len(keys))
	for entry, err := range c.store.MGet(ctx, all) {
		if err != nil {
			return nil, fmt.Errorf("collection %s: read revisions: %w", c.opts.Namespace, err)
		}
		if !entry.Found {
			out = append(out, 0)
			continue
		}
		revision, err := strconv.ParseUint(string(entry.Value), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("collection %s: revision at %s is %q: %w", c.opts.Namespace, entry.Key, entry.Value, err)
		}
		out = append(out, revision)
	}
	if len(out) != len(keys) {
		return nil, fmt.Errorf("collection %s: read %d revisions for %d records", c.opts.Namespace, len(out), len(keys))
	}
	return out, nil
}
