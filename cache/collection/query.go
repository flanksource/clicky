package collection

import (
	"cmp"
	"container/heap"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/flanksource/commons/collections"

	"github.com/flanksource/clicky/cache"
	rpchttp "github.com/flanksource/clicky/rpc/http"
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
	// Text searches the records' text fields (see TextOptions and
	// textindex.Text) and orders the page by how they match, not by the sort
	// index. A text too short to search matches nothing. It combines with
	// Scopes, Filters, Offset and Limit only. The Total of a page a database
	// answered is a lower bound while HasMore is set.
	Text string
	// Approximate also matches misspelled words of Text.
	Approximate bool
	Match       func(T) bool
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
	// Facets names the indexes whose counts a QuerySource must return in
	// Page.Counts; Counts sets it.
	Facets []string
	stored bool
}

// Page is one page of a query and the number of records that match it.
type Page[T any] struct {
	Items   []T
	Total   int
	HasMore bool
	// Counts is a QuerySource's facet counts, by index then value, for the
	// query's Facets.
	Counts map[string]map[string]int
	// Partial reports that L0 answered without holding every match: Total
	// counts only the held matches, and without a QuerySource Items may miss
	// records ranked below L0.
	Partial bool
}

// QuerySource answers a Query from the system the collection caches, with
// its Limit and Offset pushed down, for what L0 does not hold. It honours
// every field of q, Match included (free text a database matches its own
// way), and fills Page.Counts for q.Facets.
type QuerySource[T any] func(ctx context.Context, q Query[T]) (Page[T], error)

// candidate is one selected record: its filed member and, when an L2 read
// already decoded it, its value.
type candidate[T any] struct {
	key    Key
	member member
	value  *T
}

// Query returns the page of records q selects. In a prewarmed collection L0
// answers when it holds every record the page could contain; otherwise the
// QuerySource does, and without one L0 answers with Page.Partial set.
func (c *Collection[T]) Query(ctx context.Context, q Query[T]) (Page[T], error) {
	if q.Offset < 0 || q.Limit < 0 {
		return Page[T]{}, fmt.Errorf("collection %s: offset and limit cannot be negative", c.opts.Namespace)
	}
	scopes, err := c.queryScopes(ctx, q)
	if err != nil {
		return Page[T]{}, err
	}
	ask := c.answer
	if q.Text != "" {
		ask = c.queryText
	}
	page, by, err := ask(ctx, q, scopes)
	if err == nil {
		c.countQuery(scopes, by)
	}
	return page, err
}

// Stored queries the records currently held in L2 without reading the source.
func (c *Collection[T]) Stored(ctx context.Context, q Query[T]) (Page[T], error) {
	if q.Offset < 0 || q.Limit < 0 {
		return Page[T]{}, fmt.Errorf("collection %s: offset and limit cannot be negative", c.opts.Namespace)
	}
	if q.Text != "" {
		return Page[T]{}, fmt.Errorf("collection %s: Stored does not search text", c.opts.Namespace)
	}
	q.stored = true
	return c.residentQuery(ctx, q)
}

// answer is q's page over scopes and what answered it. The QuerySource gets
// q as the caller wrote it; the resident indexes read scopes.
func (c *Collection[T]) answer(ctx context.Context, q Query[T], scopes []string) (Page[T], answer, error) {
	stopCoverage := rpchttp.TrackUnmeasured(ctx, "cache.coverage")
	cover, err := c.coverage(ctx, q, scopes)
	stopCoverage()
	if err != nil {
		return Page[T]{}, answeredIndex, err
	}
	if cover.none && c.opts.QuerySource != nil {
		if err := c.observeDepth(ctx, scopes, cover, c.needed(q, nil), false); err != nil {
			return Page[T]{}, answeredSource, err
		}
		page, err := c.querySource(ctx, q)
		return page, answeredSource, err
	}
	resident := q
	resident.Scopes = scopes
	page, err := c.residentQuery(ctx, resident)
	if err != nil {
		return page, answeredIndex, err
	}
	inside := cover.all || (!cover.none && c.pageInside(page, q, cover.floor))
	if err := c.observeDepth(ctx, scopes, cover, c.needed(q, page.Items), inside); err != nil {
		return Page[T]{}, answeredIndex, err
	}
	switch {
	case cover.all && !c.opts.Prewarm.enabled():
		return page, answeredIndex, nil
	case cover.all:
		return page, answeredL0, nil
	case inside:
		page.Partial = true
		return page, answeredL0, nil
	case c.opts.QuerySource != nil:
		page, err = c.querySource(ctx, q)
		return page, answeredSource, err
	}
	page.Partial = true
	return page, answeredPartial, nil
}

// queryScopes are the scopes q reads: its own, or every scope L2 knows.
func (c *Collection[T]) queryScopes(ctx context.Context, q Query[T]) ([]string, error) {
	if q.Scopes != nil {
		return q.Scopes, nil
	}
	return c.Scopes(ctx)
}

// residentQuery answers q from the resident indexes, or L2 for an anchored
// span past the L1 window.
func (c *Collection[T]) residentQuery(ctx context.Context, q Query[T]) (Page[T], error) {
	candidates, err := c.candidates(ctx, q, "")
	if err != nil {
		return Page[T]{}, err
	}
	order := func(a, b candidate[T]) int {
		by := cmp.Compare(a.member.Sort, b.member.Sort)
		if q.Desc {
			by = -by
		}
		return cmp.Or(by, cmp.Compare(a.key.Scope, b.key.Scope), cmp.Compare(a.key.ID, b.key.ID))
	}
	if q.Match == nil {
		stopOrder := rpchttp.TrackUnmeasured(ctx, "cache.order")
		page := window(firstSorted(candidates, q.Offset+q.Limit, q.Limit > 0, order), q.Offset, q.Limit)
		stopOrder()
		items, err := c.readValues(ctx, page)
		return Page[T]{Items: items, Total: len(candidates), HasMore: q.Offset+len(page) < len(candidates)}, err
	}
	values, err := c.resolveValues(ctx, candidates)
	if err != nil {
		return Page[T]{}, err
	}
	stopMatch := rpchttp.TrackUnmeasured(ctx, "cache.match")
	matched := make([]candidate[T], 0, len(candidates))
	for i, cand := range candidates {
		if values[i] != nil && q.Match(*values[i]) {
			cand.value = values[i]
			matched = append(matched, cand)
		}
	}
	stopMatch()
	stopOrder := rpchttp.TrackUnmeasured(ctx, "cache.order")
	page := window(firstSorted(matched, q.Offset+q.Limit, q.Limit > 0, order), q.Offset, q.Limit)
	stopOrder()
	items := make([]T, len(page))
	for i, cand := range page {
		items[i] = *cand.value
	}
	return Page[T]{Items: items, Total: len(matched), HasMore: q.Offset+len(items) < len(matched)}, nil
}

// Counts is the facet of index under q: how many records each of its values
// files, among the records every other filter of q selects.
func (c *Collection[T]) Counts(ctx context.Context, q Query[T], index string) (map[string]int, error) {
	if !c.indexes.has(index) {
		return nil, fmt.Errorf("collection %s: no index %q", c.opts.Namespace, index)
	}
	if q.Text != "" {
		return nil, fmt.Errorf("collection %s: Counts does not search text", c.opts.Namespace)
	}
	scopes, err := c.queryScopes(ctx, q)
	if err != nil {
		return nil, err
	}
	cover, err := c.coverage(ctx, q, scopes)
	if err != nil {
		return nil, err
	}
	if !cover.all && c.opts.QuerySource != nil {
		return c.sourceCounts(ctx, q, index)
	}
	resident := q
	resident.Scopes = scopes
	candidates, err := c.candidates(ctx, resident, index)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	if q.Match != nil {
		values, err := c.resolveValues(ctx, candidates)
		if err != nil {
			return nil, err
		}
		visible := candidates[:0]
		for i, candidate := range candidates {
			if values[i] != nil && q.Match(*values[i]) {
				visible = append(visible, candidate)
			}
		}
		candidates = visible
	}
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
			stop := measure(ctx, "cache.l2")
			found, err = c.l2Candidates(ctx, scope, q.Filters, skip, sp)
			stop()
		} else {
			stop := measure(ctx, "cache.index")
			found, err = c.residentCandidates(ctx, scope, q.Filters, skip, sp)
			stop()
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
	ids := st.selected(filters, skip)
	out := make([]candidate[T], 0, len(ids))
	for _, id := range ids {
		if m := st.members[id]; c.residentAt(m, sp.now) && sp.includes(m) {
			out = append(out, candidate[T]{key: Key{Scope: scope, ID: id}, member: m})
		}
	}
	return out, nil
}

// selected are the scope's ids every filter but skip selects. The caller
// holds st.mu.
func (st *scopeState) selected(filters map[string][]string, skip string) []string {
	var ids map[string]struct{}
	for index, patterns := range filters {
		if index == skip || len(patterns) == 0 {
			continue
		}
		matched := st.matching(index, patterns)
		if ids == nil {
			ids = matched
			continue
		}
		for id := range ids {
			if _, ok := matched[id]; !ok {
				delete(ids, id)
			}
		}
	}
	if ids == nil {
		return slices.Collect(maps.Keys(st.members))
	}
	return slices.Collect(maps.Keys(ids))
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

// firstSorted is all's first n elements by order, sorted, when bounded; else
// all of them sorted. A bounded selection keeps n in a max-heap, so a page
// of a large scope sorts only what it shows.
func firstSorted[E any](all []E, n int, bounded bool, order func(a, b E) int) []E {
	if !bounded || n >= len(all) {
		slices.SortFunc(all, order)
		return all
	}
	h := &boundedHeap[E]{order: order, items: make([]E, 0, n)}
	for _, e := range all {
		switch {
		case len(h.items) < n:
			heap.Push(h, e)
		case order(e, h.items[0]) < 0:
			h.items[0] = e
			heap.Fix(h, 0)
		}
	}
	slices.SortFunc(h.items, order)
	return h.items
}

// boundedHeap is a max-heap by order: its root is the last element kept.
type boundedHeap[E any] struct {
	order func(a, b E) int
	items []E
}

func (h *boundedHeap[E]) Len() int           { return len(h.items) }
func (h *boundedHeap[E]) Less(i, j int) bool { return h.order(h.items[i], h.items[j]) > 0 }
func (h *boundedHeap[E]) Swap(i, j int)      { h.items[i], h.items[j] = h.items[j], h.items[i] }
func (h *boundedHeap[E]) Push(x any)         { h.items = append(h.items, x.(E)) }
func (h *boundedHeap[E]) Pop() any {
	last := h.items[len(h.items)-1]
	h.items = h.items[:len(h.items)-1]
	return last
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

// readValues reads candidates' values in order: the ones an L2 read decoded,
// then L1, and else in one L2 pass. A candidate L2 no longer holds is pruned
// from the index and left out.
func (c *Collection[T]) readValues(ctx context.Context, candidates []candidate[T]) ([]T, error) {
	values, err := c.resolveValues(ctx, candidates)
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

// resolveValues is candidates' values in their order, nil for a candidate L2
// no longer holds: decoded ones, then L0's under one lock per scope, then
// L1's, and else one L2 pass.
func (c *Collection[T]) resolveValues(ctx context.Context, candidates []candidate[T]) ([]*T, error) {
	values := make([]*T, len(candidates))
	if c.opts.Prewarm.enabled() {
		stop := measure(ctx, "cache.l0")
		c.l0Values(candidates, values)
		stop()
	}
	var missing []int
	var stopL1 func()
	for i, cand := range candidates {
		switch {
		case values[i] != nil:
		case cand.value != nil:
			values[i] = cand.value
		default:
			if stopL1 == nil {
				stopL1 = measure(ctx, "cache.l1")
			}
			if cached, err := c.values.Get(ctx, c.key("r", cand.key)); err == nil && !cached.stale {
				values[i] = &cached.value
			} else {
				missing = append(missing, i)
			}
		}
	}
	if stopL1 != nil {
		stopL1()
	}
	return values, c.readMissing(ctx, candidates, missing, values)
}

// l0Values fills values with what L0 holds fresh for candidates, taking each
// scope's L0 lock once.
func (c *Collection[T]) l0Values(candidates []candidate[T], values []*T) {
	if !c.opts.Prewarm.enabled() {
		return
	}
	byScope := map[string][]int{}
	for i, cand := range candidates {
		if cand.value == nil {
			byScope[cand.key.Scope] = append(byScope[cand.key.Scope], i)
		}
	}
	for scope, at := range byScope {
		w := c.warmScopeOf(scope)
		if w == nil {
			continue
		}
		w.mu.Lock()
		for _, i := range at {
			if e, ok := w.entries[candidates[i].key.ID]; ok && !e.stale {
				values[i] = &e.value
			}
		}
		w.mu.Unlock()
	}
}

func (c *Collection[T]) readMissing(ctx context.Context, candidates []candidate[T], missing []int, values []*T) error {
	if len(missing) == 0 {
		return nil
	}
	defer measure(ctx, "cache.l2")()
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
		e, resident, err := c.hold(ctx, k, record)
		if err != nil {
			return err
		}
		if _, err := c.place(ctx, k, e, resident); err != nil {
			return err
		}
		values[i] = &record.value
	}
	return nil
}
