package collection

import (
	"context"
	"fmt"
	"slices"
)

func (c *Collection[T]) loadComplete(ctx context.Context, scope string) (map[string]member, error) {
	finish := measureWithCounters(ctx, "collection.prewarm")
	start := c.now()
	if c.opts.SourceAll != nil {
		if err := c.populate(ctx, scope); err != nil {
			return nil, err
		}
	}
	w := c.startWarmScope(scope)
	ids, err := c.store.ZRevRange(ctx, c.membersKey(scope), 0, -1)
	if err != nil {
		return nil, fmt.Errorf("collection %s: list scope %q: %w", c.opts.Namespace, scope, err)
	}
	for ids := range slices.Chunk(ids, c.opts.Prewarm.Batch) {
		if err := c.loadCompleteBatch(ctx, scope, ids); err != nil {
			return nil, err
		}
	}
	took := c.now().Sub(start)
	w.mu.Lock()
	w.known = true
	w.report = WarmReport{
		Target: c.opts.Prewarm, Projected: WarmLevel{Count: len(ids), Bytes: w.bytes},
		Synchronous: len(w.entries), Paths: map[string]int{PathL2: len(w.entries)}, Took: took,
	}
	w.mu.Unlock()
	members := c.warmMembers(w)
	finish(map[string]int64{"records": int64(len(members))})
	return members, nil
}

func (c *Collection[T]) loadCompleteBatch(ctx context.Context, scope string, ids []string) error {
	records, err := c.readScope(ctx, scope, ids)
	if err != nil {
		return err
	}
	if err := c.loadViews(ctx, scope, ids); err != nil {
		return err
	}
	for id, record := range records {
		k := Key{Scope: scope, ID: id}
		e, _, err := c.hold(ctx, k, record)
		if err != nil {
			return err
		}
		c.admit(k, e, c.rankOf(k, record.value), true)
	}
	return nil
}
