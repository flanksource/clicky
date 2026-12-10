package collection

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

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
	// Since and Until bound the records' expiry anchor, or without one their
	// time sort index, to [Since, Until) at millisecond precision; a zero
	// value leaves that end open. A Since inside the anchor's L1 window is
	// answered from the indexes alone. An older or zero Since reads the
	// scopes' records from L2 (every retained record, for a zero Since),
	// without holding them in L1.
	Since time.Time
	Until time.Time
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

// candidate is one selected record: its filed member and, when an L2 read
// already decoded it, its value.
type candidate[T any] struct {
	key    Key
	member member
	value  *T
}

// Query returns the page of records q selects.
func (c *Collection[T]) Query(ctx context.Context, q Query[T]) (Page[T], error) {
	if q.Offset < 0 || q.Limit < 0 {
		return Page[T]{}, fmt.Errorf("collection %s: offset and limit cannot be negative", c.opts.Namespace)
	}
	candidates, err := c.candidates(ctx, q, "")
	if err != nil {
		return Page[T]{}, err
	}
	slices.SortFunc(candidates, func(a, b candidate[T]) int {
		order := cmp.Compare(a.member.Sort, b.member.Sort)
		if q.Desc {
			order = -order
		}
		return cmp.Or(order, cmp.Compare(a.key.Scope, b.key.Scope), cmp.Compare(a.key.ID, b.key.ID))
	})
	if q.Match == nil {
		return c.pageOf(ctx, candidates, q)
	}
	all, err := c.readValues(ctx, candidates)
	if err != nil {
		return Page[T]{}, err
	}
	matched := slices.DeleteFunc(all, func(v T) bool { return !q.Match(v) })
	items := window(matched, q.Offset, q.Limit)
	return Page[T]{Items: items, Total: len(matched), HasMore: q.Offset+len(items) < len(matched)}, nil
}

// pageOf reads the page of sorted candidates, scanning forward from the offset
// in batches of what the page still lacks. A candidate L2 no longer holds is
// pruned and read past, so a pruned record neither shortens the page nor counts
// towards Total and HasMore.
func (c *Collection[T]) pageOf(ctx context.Context, candidates []candidate[T], q Query[T]) (Page[T], error) {
	items := []T{}
	gone := 0
	for pos := min(q.Offset, len(candidates)); pos < len(candidates) && (q.Limit <= 0 || len(items) < q.Limit); {
		end := len(candidates)
		if q.Limit > 0 {
			end = min(pos+q.Limit-len(items), end)
		}
		slots, err := c.readSlots(ctx, candidates[pos:end])
		if err != nil {
			return Page[T]{}, err
		}
		for _, v := range slots {
			if v == nil {
				gone++
			} else {
				items = append(items, *v)
			}
		}
		pos = end
	}
	total := len(candidates) - gone
	return Page[T]{Items: items, Total: total, HasMore: q.Offset+len(items) < total}, nil
}

// Counts is the facet of index under q: how many records each of its values
// files, among the records every other filter of q selects.
func (c *Collection[T]) Counts(ctx context.Context, q Query[T], index string) (map[string]int, error) {
	if !c.indexes.has(index) {
		return nil, fmt.Errorf("collection %s: no index %q", c.opts.Namespace, index)
	}
	candidates, err := c.candidates(ctx, q, index)
	if err != nil {
		return nil, err
	}
	if q.Match != nil {
		slots, err := c.readSlots(ctx, candidates)
		if err != nil {
			return nil, err
		}
		var matched []candidate[T]
		for i, cand := range candidates {
			if slots[i] != nil && q.Match(*slots[i]) {
				matched = append(matched, cand)
			}
		}
		candidates = matched
	}
	counts := map[string]int{}
	for _, cand := range candidates {
		for _, value := range cand.member.Values[index] {
			counts[value]++
		}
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

// candidates are the records of q's scopes and time span that its filters
// select, ignoring the filter on skip.
func (c *Collection[T]) candidates(ctx context.Context, q Query[T], skip string) ([]candidate[T], error) {
	for name := range q.Filters {
		if !c.indexes.has(name) {
			return nil, fmt.Errorf("collection %s: no index %q to filter on", c.opts.Namespace, name)
		}
	}
	sp, err := c.span(q)
	if err != nil {
		return nil, err
	}
	scopes := q.Scopes
	if scopes == nil {
		if scopes, err = c.Scopes(ctx); err != nil {
			return nil, err
		}
	}
	var out []candidate[T]
	for _, scope := range scopes {
		var found []candidate[T]
		if sp.l2 {
			found, err = c.l2Candidates(ctx, scope, q.Filters, skip, sp)
		} else {
			found, err = c.residentCandidates(ctx, scope, q.Filters, skip, sp)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

func (c *Collection[T]) residentCandidates(ctx context.Context, scope string, filters map[string][]string, skip string, sp span) ([]candidate[T], error) {
	st, err := c.ensure(ctx, scope)
	if err != nil {
		return nil, err
	}
	st.mu.RLock()
	defer st.mu.RUnlock()
	var out []candidate[T]
	for _, id := range st.selected(filters, skip) {
		if m := st.members[id]; c.residentAt(m, sp.now) && sp.includes(m) {
			out = append(out, candidate[T]{key: Key{Scope: scope, ID: id}, member: m})
		}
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
		end = offset + min(limit, len(all)-offset)
	}
	return slices.Clone(all[offset:end])
}

// readValues reads candidates' values in order: the ones an L2 read decoded,
// then L1, and else in one L2 pass. A candidate L2 no longer holds is pruned
// from the index and left out.
func (c *Collection[T]) readValues(ctx context.Context, candidates []candidate[T]) ([]T, error) {
	values, err := c.readSlots(ctx, candidates)
	if err != nil {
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

// readSlots reads candidates' values as readValues does, aligned with
// candidates: a candidate L2 no longer holds has a nil slot.
func (c *Collection[T]) readSlots(ctx context.Context, candidates []candidate[T]) ([]*T, error) {
	values := make([]*T, len(candidates))
	var missing []int
	for i, cand := range candidates {
		if cand.value != nil {
			values[i] = cand.value
		} else if cached, err := c.values.Get(ctx, c.key("r", cand.key)); err == nil && !cached.stale.Load() {
			values[i] = &cached.value
		} else {
			missing = append(missing, i)
		}
	}
	if err := c.readMissing(ctx, candidates, missing, values); err != nil {
		return nil, err
	}
	return values, nil
}

func (c *Collection[T]) readMissing(ctx context.Context, candidates []candidate[T], missing []int, values []*T) error {
	if len(missing) == 0 {
		return nil
	}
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
		var record stored[T]
		if found.Found {
			if record, err = c.decode(k, found.Value); err != nil {
				return err
			}
		}
		if !record.found {
			if err := c.observe(ctx, k, stored[T]{}, false); err != nil {
				return err
			}
			continue
		}
		if _, err := c.hold(ctx, k, record); err != nil {
			return err
		}
		values[i] = &record.value
	}
	return nil
}
