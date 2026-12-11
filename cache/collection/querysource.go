package collection

import (
	"context"
	"fmt"
	"math"
	"slices"
)

// coverage is how much of a query L0 answers: all of it, none of it, or the
// page when its last record ranks at or above floor.
type coverage struct {
	all   bool
	none  bool
	floor int64
	// floors are each scope's own floor; deep is set when the scopes' ranks
	// are known and L0 answers q's shape (a span or a newest-first page on
	// the ref) down to its floor, so a deeper L0 answers more of it.
	floors map[string]int64
	deep   bool
}

// coverage decides whether the resident indexes hold every record q could
// select. Without Prewarm they do. A prewarmed scope holds every ranked
// record at or above its floor; that answers q when the floor is open, when
// q's Since starts at or above it on a sort index that is the ref field, or,
// for a newest-first page on that index, when the page's last record is at
// or above it (pageInside). A scope whose ranks are not known to be complete
// (warmScope.known) answers nothing: a new or dropped scope ranks no record
// yet, which says nothing about what its source holds.
func (c *Collection[T]) coverage(ctx context.Context, q Query[T], scopes []string) (coverage, error) {
	if !c.opts.Prewarm.enabled() {
		return coverage{all: true}, nil
	}
	out, known := coverage{floor: math.MinInt64, floors: make(map[string]int64, len(scopes))}, true
	for _, scope := range scopes {
		if _, err := c.ensure(ctx, scope); err != nil {
			return coverage{}, err
		}
		// A scope unloaded since ensure (DropScope) has no L0 to answer from.
		w := c.warmScopeOf(scope)
		if w == nil {
			known = false
			continue
		}
		out.floors[scope] = w.floor(c.opts.Prewarm, c.now())
		out.floor = max(out.floor, out.floors[scope])
		known = known && w.isKnown()
	}
	ranked := c.indexes.sortIsRef() && c.indexes.anchor == nil
	page := ranked && q.Desc && q.Limit > 0
	out.deep = known && ranked && (page || !q.Since.IsZero())
	switch {
	case !known:
		out.none = true
	case out.floor == math.MinInt64:
		out.all = true
	case ranked && !q.Since.IsZero() && q.Since.UnixMilli() >= out.floor:
		out.all = true
	case !page:
		out.none = true
	}
	return out, nil
}

// pageInside reports whether a newest-first page L0 answered is exact: full,
// and its last record ranked at or above floor, so every record L0 lacks
// sorts after it.
func (c *Collection[T]) pageInside(page Page[T], q Query[T], floor int64) bool {
	if len(page.Items) < q.Limit {
		return false
	}
	return int64(c.indexes.score(page.Items[len(page.Items)-1])) >= floor
}

// querySource answers q from the QuerySource without storing its rows.
func (c *Collection[T]) querySource(ctx context.Context, q Query[T]) (Page[T], error) {
	started := c.now()
	page, err := c.opts.QuerySource(ctx, q)
	if err != nil {
		return Page[T]{}, fmt.Errorf("collection %s: query source: %w", c.opts.Namespace, err)
	}
	if q.Limit > 0 && len(page.Items) > q.Limit {
		return Page[T]{}, fmt.Errorf("collection %s: query source returned %d records for a limit of %d", c.opts.Namespace, len(page.Items), q.Limit)
	}
	for _, facet := range q.Facets {
		if _, ok := page.Counts[facet]; !ok {
			return Page[T]{}, fmt.Errorf("collection %s: query source returned no counts for facet %q", c.opts.Namespace, facet)
		}
	}
	c.addTiming(ctx, "querysource", c.now().Sub(started), map[string]int64{"rows": int64(len(page.Items))})
	return page, nil
}

// sourceCounts is Counts answered by the QuerySource: the facet of index
// under every other filter of q.
func (c *Collection[T]) sourceCounts(ctx context.Context, q Query[T], index string) (map[string]int, error) {
	q.Filters = withoutFilter(q.Filters, index)
	q.Facets, q.Offset, q.Limit = append(slices.Clone(q.Facets), index), 0, 1
	page, err := c.querySource(ctx, q)
	if err != nil {
		return nil, err
	}
	return page.Counts[index], nil
}

func withoutFilter(filters map[string][]string, skip string) map[string][]string {
	out := make(map[string][]string, len(filters))
	for name, patterns := range filters {
		if name != skip {
			out[name] = patterns
		}
	}
	return out
}
