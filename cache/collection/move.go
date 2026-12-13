package collection

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/flanksource/clicky/cache"
)

// Move transfers a record to another partition while preserving its ID.
// The source must exist and the destination must be vacant.
func (c *Collection[T]) Move(ctx context.Context, from Key, value T) error {
	to, err := c.keyOf(value)
	if err != nil {
		return err
	}
	return c.move(ctx, from, to, value, nil)
}

func (c *Collection[T]) move(ctx context.Context, from, to Key, value T, visible func(T) bool) error {
	if !c.opts.Partitioned {
		return fmt.Errorf("collection %s: Move requires a partitioned collection", c.opts.Namespace)
	}
	if from.Scope == to.Scope || from.ID != to.ID {
		return fmt.Errorf("collection %s: Move requires distinct partitions and the same record ID", c.opts.Namespace)
	}
	if tenant := c.opts.PartitionTenant; tenant != nil && tenant(from.Scope) != tenant(to.Scope) {
		return fmt.Errorf("collection %s: Move requires partitions in the same tenant: %w", c.opts.Namespace, fs.ErrPermission)
	}
	var target stored[T]
	err := c.retry(ctx, from, func() (bool, error) {
		batch, record, err := c.moveBatch(ctx, from, to, value, visible)
		if err != nil {
			return false, err
		}
		ok, err := c.store.Apply(ctx, batch)
		if err != nil {
			return false, fmt.Errorf("collection %s: move %s/%s: %w", c.opts.Namespace, from.Scope, from.ID, err)
		}
		target = record
		return ok, nil
	})
	if err != nil {
		return err
	}
	c.rankWritten(to, value)
	return errors.Join(c.refresh(ctx, from), c.observe(ctx, to, target, false))
}

func (c *Collection[T]) moveBatch(ctx context.Context, from, to Key, value T, visible func(T) bool) (cache.ConditionalBatch, stored[T], error) {
	var batch cache.ConditionalBatch
	var target stored[T]
	source, err := c.readL2(ctx, from)
	if err != nil {
		return batch, target, err
	}
	if !source.found || (visible != nil && !visible(source.value)) {
		return batch, target, fmt.Errorf("%w: %s/%s", ErrNotFound, from.Scope, from.ID)
	}
	destination, err := c.readL2(ctx, to)
	if err != nil {
		return batch, target, err
	}
	if destination.found {
		return batch, target, fmt.Errorf("%w: destination %s/%s is occupied", ErrConflict, to.Scope, to.ID)
	}
	previous, err := c.revisionL2(ctx, to)
	if err != nil {
		return batch, target, err
	}
	batch, out, err := c.batchOf([]mutation[T]{
		{key: from, previous: source.revision},
		{key: to, value: &value, previous: previous, requireAbsent: true, movedIn: true},
	})
	if err != nil {
		return batch, target, err
	}
	batch.Writes = append(batch.Writes,
		cache.Write{Key: c.key("moved", from), Value: []byte("1"), TTL: c.opts.TTL},
		cache.Write{Key: c.key("moved", to), Delete: true},
	)
	return batch, stored[T]{value: value, revision: out[1].revision, size: out[1].size, found: true}, nil
}

func (c *Collection[T]) wasMoved(ctx context.Context, k Key) (bool, error) {
	_, err := c.store.Get(ctx, c.key("moved", k))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("collection %s: read move fence for %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	return true, nil
}
