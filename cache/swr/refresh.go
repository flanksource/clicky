package swr

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache"
)

type Loaded[T any] struct {
	Data     T
	Revision string
	Deleted  bool
}

type Refresh[T any] struct {
	IDs    []string
	Guards []cache.Guard
	// Load returns observations for the requested IDs. An omitted ID is unchanged
	// in the cache. An unchanged source revision still needs a successful observation.
	Load func(context.Context, map[string]string) (map[string]Loaded[T], error)
}

func (c *Cache[T]) Revalidate(ctx context.Context, scope Scope, request Refresh[T]) error {
	if len(request.IDs) > BatchSize || request.Load == nil {
		return fmt.Errorf("refresh requires a loader and at most %d keys", BatchSize)
	}
	readCtx := ctx
	if c.readTimeout > 0 {
		var cancel context.CancelFunc
		readCtx, cancel = context.WithTimeout(ctx, c.readTimeout)
		defer cancel()
	}
	heads, err := c.heads(readCtx, scope, request.IDs)
	if err != nil || len(request.IDs) == 0 {
		return err
	}
	revisions := make(map[string]string, len(request.IDs))
	for _, id := range request.IDs {
		revisions[id] = heads[id].Revision
	}
	observedAt := c.now()
	loaded, err := request.Load(ctx, revisions)
	if err != nil {
		return err
	}
	return c.publish(ctx, scope, publication[T]{previous: heads, revisions: revisions,
		guards: request.Guards, values: loaded, observedAt: observedAt})
}

type publication[T any] struct {
	previous   map[string]headRecord
	revisions  map[string]string
	guards     []cache.Guard
	values     map[string]Loaded[T]
	observedAt time.Time
}

func (c *Cache[T]) publish(ctx context.Context, scope Scope, p publication[T]) error {
	batch := cache.ConditionalBatch{Guards: append([]cache.Guard(nil), p.guards...)}
	var bodyWrites []cache.Write
	var writeErrors []error
	for _, id := range slices.Sorted(maps.Keys(p.values)) {
		value := p.values[id]
		if _, ok := p.revisions[id]; !ok || (!value.Deleted && value.Revision == "") {
			return fmt.Errorf("loader returned an unexpected identity or missing revision")
		}
		prior := p.previous[id]
		if !prior.ValidatedAt.IsZero() && prior.ValidatedAt.After(p.observedAt) {
			return ErrSuperseded
		}
		next := head{Revision: value.Revision, Publication: rand.Text(), Deleted: value.Deleted,
			observation: c.policy.observe(p.observedAt, prior.observation, !prior.Deleted && !value.Deleted && prior.Revision == value.Revision)}
		if !value.Deleted {
			key := scope.dataKey(id, next)
			encoded, err := c.codec.encode(key, value.Data, next.observation)
			if err != nil {
				writeErrors = append(writeErrors, err)
				continue
			}
			bodyWrites = append(bodyWrites, cache.Write{Key: key, Value: encoded, TTL: next.ServeUntil.Sub(c.now())})
		}
		if err := appendHead(&batch, scope.headKey(id), prior.raw, next, c.now()); err != nil {
			return err
		}
		c.recordChange(&batch, scope, id, prior.head, next, p.observedAt)
	}
	if len(batch.Writes) == 0 {
		return errors.Join(writeErrors...)
	}
	if err := cache.SetAll(ctx, c.shared, bodyWrites); err != nil {
		return errors.Join(err, errors.Join(writeErrors...))
	}
	return errors.Join(c.apply(ctx, batch), errors.Join(writeErrors...))
}

func appendHead(batch *cache.ConditionalBatch, key string, previous []byte, next head, now time.Time) error {
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	ttl := next.ServeUntil.Sub(now)
	if ttl <= 0 {
		return ErrSuperseded
	}
	batch.Guards = append(batch.Guards, cache.Guard{Key: key, Value: previous})
	batch.Writes = append(batch.Writes, cache.Write{Key: key, Value: encoded, TTL: ttl})
	return nil
}

func (c *Cache[T]) apply(ctx context.Context, batch cache.ConditionalBatch) error {
	applied, err := c.shared.Apply(ctx, batch)
	if err != nil {
		return err
	}
	if !applied {
		return ErrSuperseded
	}
	return nil
}

type Invalidation struct {
	IDs    []string
	Delete bool
}

func (c *Cache[T]) Invalidate(ctx context.Context, scope Scope, request Invalidation) error {
	if len(request.IDs) > BatchSize {
		return fmt.Errorf("invalidations accept at most %d keys", BatchSize)
	}
	ids, err := uniqueIDs(request.IDs)
	if err != nil {
		return err
	}
	request.IDs = ids
	for attempt := 0; attempt < 3; attempt++ {
		err := c.invalidate(ctx, scope, request)
		if !errors.Is(err, ErrSuperseded) {
			return err
		}
	}
	return ErrSuperseded
}

func (c *Cache[T]) invalidate(ctx context.Context, scope Scope, request Invalidation) error {
	heads, err := c.heads(ctx, scope, request.IDs)
	if err != nil {
		return err
	}
	now := c.now()
	var batch cache.ConditionalBatch
	for _, id := range request.IDs {
		record := heads[id]
		next := record.head
		next.Fence = rand.Text()
		next.FreshUntil = now
		if request.Delete || !now.Before(next.ServeUntil) || record.Revision == "" {
			next.Deleted = true
			next.ServeUntil = now.Add(c.policy.MaxSharedAge)
		}
		if err := appendHead(&batch, scope.headKey(id), record.raw, next, now); err != nil {
			return err
		}
		if request.Delete {
			c.recordChange(&batch, scope, id, record.head, next, now)
		}
	}
	if len(batch.Writes) == 0 {
		return nil
	}
	return c.apply(ctx, batch)
}
