package collection

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/flanksource/commons/collections"

	"github.com/flanksource/clicky/cache"
)

// Query selects records. Filters name equality indexes and hold
// collections.MatchItems patterns: a plain or wildcard pattern includes, a
// "!" pattern excludes, and a record filed under several values (a multi
// index) matches when none is excluded and, if any pattern includes, one is
// included. Match is a predicate for what no index covers; it is applied to
// the indexed candidates only.
type Query[T any] struct {
	// Scopes limits the scopes read; nil reads every scope L2 knows.
	Scopes  []string
	Filters map[string][]string
	Match   func(T) bool
	// Desc orders by the sort index high to low; ties order by scope and id.
	Desc   bool
	Offset int
	// Limit bounds the page; 0 returns every match.
	Limit int
}

// Page is one page of a query and the number of records that match it.
type Page[T any] struct {
	Items   []T
	Total   int
	HasMore bool
}

type candidate struct {
	key  Key
	sort float64
}

// Query returns the page of records q selects.
func (c *Collection[T]) Query(ctx context.Context, q Query[T]) (Page[T], error) {
	if q.Offset < 0 || q.Limit < 0 {
		return Page[T]{}, fmt.Errorf("collection %s: offset and limit cannot be negative", c.opts.Namespace)
	}
	candidates, err := c.candidates(ctx, q.Scopes, q.Filters, "")
	if err != nil {
		return Page[T]{}, err
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		order := cmp.Compare(a.sort, b.sort)
		if q.Desc {
			order = -order
		}
		return cmp.Or(order, cmp.Compare(a.key.Scope, b.key.Scope), cmp.Compare(a.key.ID, b.key.ID))
	})
	if q.Match == nil {
		page := window(candidates, q.Offset, q.Limit)
		items, err := c.readValues(ctx, page)
		return Page[T]{Items: items, Total: len(candidates), HasMore: q.Offset+len(page) < len(candidates)}, err
	}
	all, err := c.readValues(ctx, candidates)
	if err != nil {
		return Page[T]{}, err
	}
	matched := slices.DeleteFunc(all, func(v T) bool { return !q.Match(v) })
	items := window(matched, q.Offset, q.Limit)
	return Page[T]{Items: items, Total: len(matched), HasMore: q.Offset+len(items) < len(matched)}, nil
}

// Counts is the facet of index under q: how many records each of its values
// files, among the records every other filter of q selects.
func (c *Collection[T]) Counts(ctx context.Context, q Query[T], index string) (map[string]int, error) {
	if !c.indexes.has(index) {
		return nil, fmt.Errorf("collection %s: no index %q", c.opts.Namespace, index)
	}
	candidates, err := c.candidates(ctx, q.Scopes, q.Filters, index)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	byScope := map[string][]string{}
	for _, cand := range candidates {
		byScope[cand.key.Scope] = append(byScope[cand.key.Scope], cand.key.ID)
	}
	for scope, ids := range byScope {
		st := c.scope(scope)
		st.mu.RLock()
		for _, id := range ids {
			for _, value := range st.members[id].Values[index] {
				counts[value]++
			}
		}
		st.mu.RUnlock()
	}
	return counts, nil
}

// Scopes lists every scope L2 holds records under.
func (c *Collection[T]) Scopes(ctx context.Context) ([]string, error) {
	scopes, err := c.store.ZRangeByScore(ctx, c.scopesKey(), cache.Bound{Inf: -1}, cache.Bound{Inf: 1})
	if err != nil {
		return nil, fmt.Errorf("collection %s: list scopes: %w", c.opts.Namespace, err)
	}
	slices.Sort(scopes)
	return scopes, nil
}

// candidates are the records of scopes that filters select, ignoring the
// filter on skip.
func (c *Collection[T]) candidates(ctx context.Context, scopes []string, filters map[string][]string, skip string) ([]candidate, error) {
	for name := range filters {
		if !c.indexes.has(name) {
			return nil, fmt.Errorf("collection %s: no index %q to filter on", c.opts.Namespace, name)
		}
	}
	if scopes == nil {
		var err error
		if scopes, err = c.Scopes(ctx); err != nil {
			return nil, err
		}
	}
	var out []candidate
	for _, scope := range scopes {
		st, err := c.ensure(ctx, scope)
		if err != nil {
			return nil, err
		}
		st.mu.RLock()
		for _, id := range st.selected(filters, skip) {
			out = append(out, candidate{key: Key{Scope: scope, ID: id}, sort: st.members[id].Sort})
		}
		st.mu.RUnlock()
	}
	return out, nil
}

// selected are the scope's ids every filter but skip selects. The caller
// holds st.mu.
func (st *scopeState) selected(filters map[string][]string, skip string) []string {
	ids := make(map[string]struct{}, len(st.members))
	for id := range st.members {
		ids[id] = struct{}{}
	}
	for index, patterns := range filters {
		if index == skip || len(patterns) == 0 {
			continue
		}
		matched := st.matching(index, patterns)
		for id := range ids {
			if _, ok := matched[id]; !ok {
				delete(ids, id)
			}
		}
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	return out
}

func (st *scopeState) matching(index string, patterns []string) map[string]struct{} {
	var includes, excludes []string
	for _, pattern := range patterns {
		if rest, ok := strings.CutPrefix(pattern, "!"); ok {
			excludes = append(excludes, rest)
		} else {
			includes = append(includes, pattern)
		}
	}
	matched := map[string]struct{}{}
	if len(includes) == 0 {
		for id := range st.members {
			matched[id] = struct{}{}
		}
	}
	excluded := map[string]struct{}{}
	for value, ids := range st.postings[index] {
		target := matched
		switch {
		case len(excludes) != 0 && collections.MatchItems(value, excludes...):
			target = excluded
		case len(includes) == 0 || !collections.MatchItems(value, includes...):
			continue
		}
		for id := range ids {
			target[id] = struct{}{}
		}
	}
	for id := range excluded {
		delete(matched, id)
	}
	return matched
}

func window[E any](all []E, offset, limit int) []E {
	if offset >= len(all) {
		return []E{}
	}
	end := len(all)
	if limit > 0 {
		end = min(end, offset+limit)
	}
	return slices.Clone(all[offset:end])
}

// readValues reads candidates' values in order, from L1 and else in one L2 pass.
// A candidate L2 no longer holds is pruned from the index and left out.
func (c *Collection[T]) readValues(ctx context.Context, candidates []candidate) ([]T, error) {
	values := make([]*T, len(candidates))
	var missing []int
	for i, cand := range candidates {
		if cached, err := c.values.Get(ctx, c.key("r", cand.key)); err == nil && !cached.stale {
			values[i] = &cached.value
		} else {
			missing = append(missing, i)
		}
	}
	if err := c.readMissing(ctx, candidates, missing, values); err != nil {
		return nil, err
	}
	out := make([]T, 0, len(values))
	for _, v := range values {
		if v != nil {
			out = append(out, *v)
		}
	}
	return out, nil
}

func (c *Collection[T]) readMissing(ctx context.Context, candidates []candidate, missing []int, values []*T) error {
	keys := func(yield func(string) bool) {
		for _, i := range missing {
			if !yield(c.key("r", candidates[i].key)) {
				return
			}
		}
	}
	n := 0
	for found, err := range c.store.MGet(ctx, keys) {
		if err != nil {
			return fmt.Errorf("collection %s: read records: %w", c.opts.Namespace, err)
		}
		i := missing[n]
		n++
		k := candidates[i].key
		if !found.Found {
			if err := c.observe(ctx, k, stored[T]{}, false); err != nil {
				return err
			}
			continue
		}
		record, err := c.decode(k, found.Value)
		if err != nil {
			return err
		}
		if err := c.values.Set(ctx, c.key("r", k), &entry[T]{value: record.value, revision: record.revision}, c.opts.TTL); err != nil {
			return err
		}
		values[i] = &record.value
	}
	return nil
}
