package collection

import (
	"context"
	"errors"
	"fmt"
)

// UpdateSnapshot reads the current record and returns a writer that applies a
// replacement only if its revision still matches. The writer returns false
// on concurrent changes instead of retrying with a replacement derived from
// an older snapshot. A missing record returns ErrNotFound.
func (c *Collection[T]) UpdateSnapshot(ctx context.Context, k Key) (T, func(T) (bool, error), error) {
	current, err := c.readL2(ctx, k)
	if err != nil {
		return current.value, nil, err
	}
	if !current.found {
		return current.value, nil, ErrNotFound
	}
	return current.value, func(value T) (bool, error) {
		if next, err := c.keyOf(value); err != nil || next != k {
			return false, errors.Join(err, fmt.Errorf("collection %s: update of %s/%s moved it to %s/%s", c.opts.Namespace, k.Scope, k.ID, next.Scope, next.ID))
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		unchanged, err := c.sameValue(current.value, value)
		if err != nil {
			return false, err
		}
		if unchanged {
			revision, err := c.revisionL2(ctx, k)
			return revision == current.revision, err
		}
		out, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: current.revision})
		if err != nil || !out.ok {
			return out.ok, err
		}
		c.rankWritten(k, value)
		return true, c.observe(ctx, k, stored[T]{value: value, revision: out.revision, size: out.size, found: true}, true)
	}, nil
}
