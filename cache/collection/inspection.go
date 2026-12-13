package collection

import (
	"context"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache/memory"
	"github.com/flanksource/clicky/cache/registry"
)

func (c *Collection[T]) inspect(ctx context.Context, opts ResourceOptions[T]) ([]registry.ScopeStats, error) {
	access, err := c.bindResource(ctx, opts, ResourceInspect)
	if err != nil {
		return nil, err
	}
	// A row predicate cannot authorize scope-wide counters.
	if access.visible != nil {
		return nil, nil
	}
	scopes := access.scopes
	if scopes == nil {
		scopes, err = c.Scopes(ctx)
		if err != nil {
			return nil, err
		}
		c.hits.Range(func(key, _ any) bool { scopes = append(scopes, key.(string)); return true })
		scopes = append(scopes, c.warmScopes()...)
	}
	scopes = slices.Clone(scopes)
	slices.Sort(scopes)
	out := []registry.ScopeStats{}
	for _, scope := range slices.Compact(scopes) {
		stats, err := c.inspectScope(ctx, scope)
		if err != nil {
			return nil, err
		}
		out = append(out, stats)
	}
	return out, nil
}

func (c *Collection[T]) inspectScope(ctx context.Context, scope string) (registry.ScopeStats, error) {
	stats := c.Stats(scope)
	h := stats.Hits
	out := registry.ScopeStats{Scope: scope, Source: h.Source, Misses: h.Miss, HitRate: h.Ratio,
		Queries: map[string]int64{"l0": h.QueryL0, "partial": h.QueryPartial, "source": h.QuerySource, "index": h.QueryIndex}}
	out.Tiers[0] = registry.TierStats{Tier: "L0", Disabled: !c.opts.Prewarm.enabled(), Hits: h.L0, Entries: stats.Warm.Reached.Count, Bytes: stats.Warm.Reached.Bytes}
	out.Tiers[1] = registry.TierStats{Tier: "L1", Hits: h.L1}
	out.Tiers[2] = registry.TierStats{Tier: "L2", Hits: h.L2}
	attempts := h.L0 + h.L1 + h.L2 + h.Source + h.Miss
	for i := range out.Tiers {
		t := &out.Tiers[i]
		if t.Disabled {
			continue
		}
		t.Attempts = attempts
		if t.Hits > 0 {
			t.HitRate = float64(t.Hits) / float64(attempts)
			t.MeanMs = float64(c.counters(scope).elapsed[i].Load()) / float64(time.Millisecond) / float64(t.Hits)
		}
		attempts -= t.Hits
	}
	for row, err := range c.values.Range(ctx, memory.RangeRequest{Prefix: c.key("r", Key{Scope: scope})}) {
		if err != nil {
			return out, err
		}
		out.Tiers[1].Entries++
		out.Tiers[1].Bytes += row.Value.size
	}
	err := c.measureL2(ctx, scope, &out.Tiers[2])
	return out, err
}

// Read a bounded sample directly. Loading the index or using Get would
// populate the upper tiers and change the very counters being inspected.
func (c *Collection[T]) measureL2(ctx context.Context, scope string, t *registry.TierStats) error {
	const limit = 512
	ids, err := c.store.ZRevRange(ctx, c.membersKey(scope), 0, limit)
	if err != nil {
		return err
	}
	t.Truncated = len(ids) > limit
	ids = ids[:min(limit, len(ids))]
	keys := func(yield func(string) bool) {
		for _, id := range ids {
			if !yield(c.key("r", Key{Scope: scope, ID: id})) {
				return
			}
		}
	}
	for row, err := range c.store.MGet(ctx, keys) {
		if err != nil {
			return err
		}
		if row.Found {
			t.Entries++
			t.Bytes += int64(len(row.Value))
		}
	}
	return nil
}
