package swr

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
)

// Tier is the cache tier whose miss starts a preload.
type Tier string

const (
	Memory Tier = "memory"
	Shared Tier = "shared"
)

// Preload defines a scoped bulk load on a tier miss. IDs returns the inventory
// for the authorized scope. Memory loads eligible shared records. Shared uses
// Load to fetch missing records from the authoritative source.
type Preload[T any] struct {
	On   Tier
	IDs  func(context.Context, Scope) ([]string, error)
	Load func(context.Context, map[string]string) (map[string]Loaded[T], error)
}

func preloadPolicies[T any](policies []Preload[T]) (map[Tier]Preload[T], error) {
	result := make(map[Tier]Preload[T], len(policies))
	for _, policy := range policies {
		if (policy.On != Memory && policy.On != Shared) || policy.IDs == nil || (policy.On == Shared) != (policy.Load != nil) {
			return nil, fmt.Errorf("preload needs a memory or shared miss tier, an inventory, and a loader only for the shared tier")
		}
		if _, exists := result[policy.On]; exists {
			return nil, fmt.Errorf("duplicate preload for %s tier", policy.On)
		}
		result[policy.On] = policy
	}
	return result, nil
}

func (c *Cache[T]) preloadMisses(ctx context.Context, scope Scope, ids []string, heads map[string]headRecord, values map[string]Value[T], warmed map[Tier]bool) (map[string]Value[T], error) {
	var missing []string
	memoryMiss := false
	now := c.now()
	for _, id := range ids {
		if value, ok := values[id]; ok {
			memoryMiss = memoryMiss || value.Tier == string(Shared)
		} else if h := heads[id]; !h.Deleted || !now.Before(h.ServeUntil) {
			missing = append(missing, id)
			memoryMiss = true
		}
	}
	if p, ok := c.preload[Shared]; ok && !warmed[Shared] && len(missing) > 0 {
		if err := c.warm(ctx, scope, p, warmed); err != nil {
			return nil, err
		}
		reloaded, _, err := c.lookup(ctx, scope, missing)
		if err != nil {
			return nil, err
		}
		for id, value := range reloaded {
			values[id] = value
		}
	}
	if p, ok := c.preload[Memory]; ok && !warmed[Memory] && memoryMiss {
		if err := c.warm(ctx, scope, p, warmed); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (c *Cache[T]) warm(ctx context.Context, scope Scope, p Preload[T], warmed map[Tier]bool) error {
	done := c.warming.DoChan(scope.ControlKey("preload:"+string(p.On)), func() (any, error) {
		ids, err := p.IDs(ctx, scope)
		if err != nil {
			return nil, err
		}
		ids, err = uniqueIDs(ids)
		if err != nil {
			return nil, err
		}
		batchSize := BatchSize
		if p.On == Memory {
			batchSize = c.readBatchSize()
		}
		for batch := range slices.Chunk(ids, batchSize) {
			if p.On == Memory {
				_, _, err = c.lookup(ctx, scope, batch)
			} else {
				err = c.warmShared(ctx, scope, batch, p)
			}
			if err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case result := <-done:
		if result.Err != nil {
			return fmt.Errorf("preload after %s cache miss: %w", p.On, result.Err)
		}
		if warmed != nil {
			warmed[p.On] = true
		}
	}
	return ctx.Err()
}

func (c *Cache[T]) warmShared(ctx context.Context, scope Scope, ids []string, p Preload[T]) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := c.loadMissing(ctx, scope, ids, p)
		if !errors.Is(err, ErrSuperseded) {
			return err
		}
	}
	return ErrSuperseded
}

func (c *Cache[T]) loadMissing(ctx context.Context, scope Scope, ids []string, p Preload[T]) error {
	heads, err := c.heads(ctx, scope, ids)
	if err != nil {
		return err
	}
	values, err := c.readBodies(ctx, scope, heads, Shared)
	if err != nil {
		return err
	}
	observedAt := c.now()
	revisions := make(map[string]string)
	for _, id := range ids {
		previous := heads[id]
		if _, ok := values[id]; !ok && (!previous.Deleted || !observedAt.Before(previous.ServeUntil)) {
			revisions[id] = previous.Revision
		}
	}
	if len(revisions) == 0 {
		return nil
	}
	loaded, err := p.Load(ctx, revisions)
	if err != nil {
		return err
	}
	return c.publish(ctx, scope, publication[T]{previous: heads, revisions: revisions, values: loaded, observedAt: observedAt})
}

// Rows yields eligible cached values in the caller's inventory order. The
// scope and IDs must already be authorized for the caller.
func (c *Cache[T]) Rows(ctx context.Context, scope Scope, ids []string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		ids, err := uniqueIDs(ids)
		if err != nil {
			var zero T
			yield(zero, err)
			return
		}
		warmed := make(map[Tier]bool)
		for batch := range slices.Chunk(ids, c.readBatchSize()) {
			values, err := c.lookupResults(ctx, scope, batch, warmed)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, id := range batch {
				if value, ok := values[id]; ok && !yield(value.Data, nil) {
					return
				}
			}
		}
	}
}

func uniqueIDs(ids []string) ([]string, error) {
	seen := make(map[string]struct{}, len(ids))
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("empty cache identity")
		}
		if _, exists := seen[id]; !exists {
			seen[id] = struct{}{}
			result = append(result, id)
		}
	}
	return result, nil
}
