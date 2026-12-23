package collection

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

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

// ByIndex returns the records of scope that index files under exactly value,
// by id. Unlike a Query filter, value is no pattern and keeps its case, and
// finding it does not scan the index. The collection must hold the whole
// scope, so that a record it does not return does not exist.
func (c *Collection[T]) ByIndex(ctx context.Context, scope, index, value string) ([]T, error) {
	if !c.indexes.has(index) {
		return nil, fmt.Errorf("collection %s: no index %q", c.opts.Namespace, index)
	}
	st, err := c.ensure(ctx, scope)
	if err != nil {
		return nil, err
	}
	if !c.holdsScope(scope) {
		return nil, fmt.Errorf("collection %s: does not hold every record of scope %q to look up by index %q", c.opts.Namespace, scope, index)
	}
	st.mu.RLock()
	ids := slices.Sorted(maps.Keys(st.postings[index][value]))
	found := make([]candidate[T], len(ids))
	for i, id := range ids {
		found[i] = candidate[T]{key: Key{Scope: scope, ID: id}, member: st.members[id]}
	}
	st.mu.RUnlock()
	return c.readValues(ctx, found)
}
