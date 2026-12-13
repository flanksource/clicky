package collection

import "context"

// Lookup reads an existing record from the cache without loading or scheduling
// a source refresh. It does not extend the record's access window.
func (c *Collection[T]) Lookup(ctx context.Context, k Key) (T, bool, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, false, err
	}
	if held, _, ok := c.heldEntry(ctx, k); ok && !held.stale {
		return held.value, true, nil
	}
	row, err := c.readL2(ctx, k)
	return row.value, row.found, err
}
