package collection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache"
)

func (c *Collection[T]) tracksViews() bool { return c.source != nil && c.source.views != nil }

func (c *Collection[T]) accessKey(scope string) string { return c.scopeKey("access", scope) }

func (c *Collection[T]) updateView(k Key, at time.Time) {
	w := c.warmScopeOf(k.Scope)
	if w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
	}
	state := c.source.state(k)
	state.mu.Lock()
	defer state.mu.Unlock()
	if !at.After(state.viewed) {
		return
	}
	state.viewed = at
	if w == nil || w.entries[k.ID] == nil {
		return
	}
	due := c.dueAfter(w.entries[k.ID].value, state.refreshState, c.now())
	if !due.IsZero() && due.Before(state.retryAt) {
		due = state.retryAt
	}
	if previous, exists := w.due.at[k.ID]; exists && !due.IsZero() && previous.Before(due) {
		return
	}
	w.due.set(k.ID, due)
}

func (c *Collection[T]) loadViews(ctx context.Context, scope string, ids []string) error {
	if !c.tracksViews() {
		return nil
	}
	for chunk := range slices.Chunk(ids, scoreReadBatch) {
		for _, id := range chunk {
			c.source.state(Key{Scope: scope, ID: id})
		}
		scores, err := c.source.scores.ZMScore(ctx, c.accessKey(scope), chunk)
		if err != nil {
			return fmt.Errorf("collection %s: read viewer accesses of %q: %w", c.opts.Namespace, scope, err)
		}
		for _, id := range chunk {
			k := Key{Scope: scope, ID: id}
			if at := max(int64(scores[id]), c.source.views.at(k)); at != 0 {
				c.updateView(k, time.UnixMilli(at))
			}
		}
	}
	return nil
}

func (c *Collection[T]) flushViews(ctx context.Context) error {
	if !c.tracksViews() {
		return nil
	}
	pending := c.source.views.take()
	var errs []error
	for _, scope := range slices.Sorted(maps.Keys(pending)) {
		if err := c.flushViewScope(ctx, scope, pending[scope]); err != nil {
			c.source.views.restore(scope, pending[scope])
			errs = append(errs, fmt.Errorf("collection %s: flush viewer accesses of %q: %w", c.opts.Namespace, scope, err))
		}
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) flushViewScope(ctx context.Context, scope string, ids map[string]float64) error {
	key := c.accessKey(scope)
	if err := c.source.scores.ZAddGT(ctx, key, ids); err != nil {
		return err
	}
	if err := c.opts.Store.Expire(ctx, key, c.opts.TTL); err != nil {
		return err
	}
	cutoff := cache.Exclusive(float64(c.now().Add(-c.opts.TTL).UnixMilli()))
	if err := c.opts.Store.ZRemRangeByScore(ctx, key, cache.NegInf, cutoff); err != nil {
		return err
	}
	events := touchedEvents(scope, slices.Sorted(maps.Keys(ids)), c.now())
	for i := range events {
		events[i].Viewed = true
	}
	for chunk := range slices.Chunk(events, 256) {
		if err := c.opts.Store.AppendChanges(ctx, cache.ChangeBatch{Key: c.changesKey(), Limit: c.opts.ChangeRetention, Events: chunk}); err != nil {
			return err
		}
	}
	return nil
}

func (c *Collection[T]) clearRefreshScope(scope string) {
	if c.source == nil {
		return
	}
	c.source.views.dropScope(scope)
	c.source.states.Range(func(k, _ any) bool {
		if k.(Key).Scope == scope {
			c.source.states.Delete(k)
		}
		return true
	})
}
