package collection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/flanksource/clicky/cache/collection/textindex"
)

// TextOptions declare what Query.Text searches and the adapters that search
// it. A scope's query goes to the first adapter that supports it and covers
// the scope: a textindex.Maintained one covers a scope this process holds
// completely, any other covers every scope. When none covers it, the first
// supporting one answers from the held records and the page is Partial.
type TextOptions[T any] struct {
	// Fields add derived texts to the ones `search:` tags declare.
	Fields []TextField[T]
	// Adapters default to textindex.Match. One that is not Maintained needs a
	// Source or SourceMany, which reads the records it finds.
	Adapters []textindex.Adapter
}

// TextField is one searched text of a record; see textindex.Field for Title
// and Whole. Change Version when Value would return a different text.
//
// A string-like struct field declares one with `search:"title"` or
// `search:"text"`.
type TextField[T any] struct {
	Name    string
	Version string
	Title   bool
	Whole   bool
	Value   func(T) string
}

const searchTag = "search"

func (s *indexSet[T]) declareText(options TextOptions[T]) error {
	s.text = append(s.text, options.Fields...)
	seen := map[string]bool{}
	for _, field := range s.text {
		if field.Name == "" || field.Value == nil || seen[field.Name] {
			return fmt.Errorf("collection: text field %q is unnamed, has no value or is declared twice", field.Name)
		}
		seen[field.Name] = true
	}
	if len(options.Adapters) != 0 && len(s.text) == 0 {
		return fmt.Errorf("collection: text adapters are declared but no text field")
	}
	s.adapters = options.Adapters
	if len(s.adapters) == 0 && len(s.text) != 0 {
		s.adapters = []textindex.Adapter{textindex.Match}
	}
	s.hash = s.schemaHash()
	return nil
}

func (s indexSet[T]) textOf(value T) []textindex.Field {
	if len(s.text) == 0 {
		return nil
	}
	out := make([]textindex.Field, 0, len(s.text))
	for _, field := range s.text {
		if text := field.Value(value); text != "" {
			out = append(out, textindex.Field{Name: field.Name, Text: text, Title: field.Title, Whole: field.Whole})
		}
	}
	return out
}

// scopeText is one scope's searchers, fed under its scopeState's lock. A
// Maintained searcher that failed a change no longer matches the scope and is
// not asked again until the scope reloads.
type scopeText struct {
	searchers []textindex.Searcher
	broken    []bool
	onError   func(error)
}

func (c *Collection[T]) openText(scope string) (*scopeText, error) {
	if len(c.indexes.adapters) == 0 {
		return nil, nil
	}
	out := &scopeText{onError: c.opts.OnError, broken: make([]bool, len(c.indexes.adapters))}
	for _, adapter := range c.indexes.adapters {
		searcher, err := adapter.Open(scope)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("collection %s: open text index of %q: %w", c.opts.Namespace, scope, err), out.close())
		}
		out.searchers = append(out.searchers, searcher)
	}
	return out, nil
}

func (t *scopeText) maintain(what string, change func(textindex.Maintained) error) {
	if t == nil {
		return
	}
	for i, searcher := range t.searchers {
		index, ok := searcher.(textindex.Maintained)
		if !ok || t.broken[i] {
			continue
		}
		if err := change(index); err != nil {
			t.broken[i] = true
			t.onError(fmt.Errorf("collection: text index %T: %s: %w", index, what, err))
		}
	}
}

func (t *scopeText) install(members map[string]member) {
	t.maintain("install", func(index textindex.Maintained) error {
		return index.Install(func(yield func(textindex.Doc) bool) {
			for id, m := range members {
				if !yield(textindex.Doc{ID: id, Fields: m.Text}) {
					return
				}
			}
		})
	})
}

func (t *scopeText) put(id string, m member) {
	t.maintain("put "+id, func(index textindex.Maintained) error { return index.Put(textindex.Doc{ID: id, Fields: m.Text}) })
}

func (t *scopeText) drop(id string) {
	t.maintain("delete "+id, func(index textindex.Maintained) error { return index.Delete(id) })
}

func (t *scopeText) close() error {
	if t == nil {
		return nil
	}
	var errs []error
	for _, searcher := range t.searchers {
		if index, ok := searcher.(textindex.Maintained); ok {
			errs = append(errs, index.Close())
		}
	}
	return errors.Join(errs...)
}

// closeText releases a scope's searchers once the scope is forgotten.
func (st *scopeState) closeText() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	text := st.text
	st.text = nil
	return text.close()
}

// pick is the searcher for q and whether it covers the scope, complete being
// that this process holds all of it.
func (t *scopeText) pick(q textindex.Query, complete bool) (searcher textindex.Searcher, covers bool, err error) {
	for i, candidate := range t.searchers {
		_, maintained := candidate.(textindex.Maintained)
		switch {
		case t.broken[i] || !candidate.Supports(q):
		case !maintained || complete:
			return candidate, true, nil
		case searcher == nil:
			searcher = candidate
		}
	}
	if searcher == nil {
		return nil, false, errors.New("no text index supports the query")
	}
	return searcher, false, nil
}

// holdsScope reports that this process holds every record of a loaded scope.
// A collection that reads through to a source holds only what was read.
func (c *Collection[T]) holdsScope(scope string) bool {
	switch {
	case c.indexes.anchor != nil:
		return false
	case !c.opts.Prewarm.enabled():
		return !c.readsThrough()
	}
	w := c.warmScopeOf(scope)
	return w != nil && w.isKnown() && w.floor(c.opts.Prewarm, c.now()) == math.MinInt64
}

// searched is one scope's answer: its result and what gave it.
type searched struct {
	scope string
	textindex.Result
	by answer
}

// queryText answers a query with Text, best match first; see TextOptions.
func (c *Collection[T]) queryText(ctx context.Context, q Query[T], scopes []string) (Page[T], answer, error) {
	switch {
	case len(c.indexes.text) == 0:
		return Page[T]{}, answeredIndex, fmt.Errorf("collection %s: no text field is declared to search %q in", c.opts.Namespace, q.Text)
	case q.Match != nil || !q.Since.IsZero() || !q.Until.IsZero():
		return Page[T]{}, answeredIndex, fmt.Errorf("collection %s: a text query takes Filters, not Match, Since or Until", c.opts.Namespace)
	}
	for name := range q.Filters {
		if !c.indexes.has(name) {
			return Page[T]{}, answeredIndex, fmt.Errorf("collection %s: no index %q to filter on", c.opts.Namespace, name)
		}
	}
	text := textindex.Parse(q.Text)
	if text.IsZero() {
		return Page[T]{Items: []T{}}, answeredIndex, nil
	}
	if q.Approximate {
		text = text.Approximate()
	}
	ask := textindex.Query{Text: text, Filters: q.Filters}
	if q.Limit > 0 {
		ask.Limit = q.Offset + q.Limit
	}
	var page Page[T]
	by, more := answeredL0, false
	var found []T
	for _, scope := range scopes {
		result, err := c.searchScope(ctx, scope, ask)
		if err != nil {
			return Page[T]{}, answeredIndex, fmt.Errorf("collection %s: search %q: %w", c.opts.Namespace, scope, err)
		}
		page.Total, more = page.Total+result.Total, more || result.More
		page.Partial = page.Partial || result.by == answeredPartial
		by = max(by, result.by)
		ids := result.IDs
		if len(scopes) == 1 {
			ids = window(ids, q.Offset, q.Limit)
		}
		values, err := c.readFound(ctx, scope, ids)
		if err != nil {
			return Page[T]{}, answeredIndex, err
		}
		found = append(found, values...)
	}
	if len(scopes) != 1 {
		slices.SortStableFunc(found, func(a, b T) int { return text.Compare(c.docOf(a), c.docOf(b)) })
		found = window(found, q.Offset, q.Limit)
	}
	page.Items = found
	page.HasMore = more || (q.Limit > 0 && page.Total > q.Offset+q.Limit)
	return page, by, nil
}

func (c *Collection[T]) docOf(value T) textindex.Doc {
	return textindex.Doc{ID: c.opts.ID(value), Fields: c.indexes.textOf(value)}
}

func (c *Collection[T]) searchScope(ctx context.Context, scope string, q textindex.Query) (searched, error) {
	st, err := c.ensure(ctx, scope)
	if err != nil {
		return searched{}, err
	}
	complete := c.holdsScope(scope)
	st.mu.RLock()
	if st.text == nil {
		st.mu.RUnlock()
		return searched{}, errors.New("the scope was dropped while it was searched")
	}
	searcher, covers, err := st.text.pick(q, complete)
	if err != nil {
		st.mu.RUnlock()
		return searched{}, err
	}
	out := searched{scope: scope, by: answeredSource}
	if _, maintained := searcher.(textindex.Maintained); !maintained {
		st.mu.RUnlock()
		out.Result, err = searcher.Search(ctx, q)
		return out, err
	}
	defer st.mu.RUnlock()
	if len(q.Filters) != 0 {
		selected := st.selected(q.Filters, "")
		within := make(map[string]struct{}, len(selected))
		for _, id := range selected {
			within[id] = struct{}{}
		}
		q.Within = func(id string) bool { _, ok := within[id]; return ok }
	}
	switch {
	case !covers:
		out.by = answeredPartial
	case c.opts.Prewarm.enabled():
		out.by = answeredL0
	default:
		out.by = answeredIndex
	}
	out.Result, err = searcher.Search(ctx, q)
	return out, err
}

// readFound reads the records a search found, in its order: from the tiers,
// else from the source, which stores them. It is not an access: a search does
// not rank what it lists. A record gone since the search is left out.
func (c *Collection[T]) readFound(ctx context.Context, scope string, ids []string) ([]T, error) {
	candidates := make([]candidate[T], len(ids))
	for i, id := range ids {
		candidates[i].key = Key{Scope: scope, ID: id}
	}
	values, err := c.resolveValues(ctx, candidates)
	if err != nil {
		return nil, err
	}
	var missing []string
	for i, value := range values {
		if value == nil {
			missing = append(missing, ids[i])
		}
	}
	loaded, err := c.loadFound(ctx, scope, missing)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(ids))
	for i, value := range values {
		if value != nil {
			out = append(out, *value)
		} else if row, ok := loaded[ids[i]]; ok {
			out = append(out, row)
		}
	}
	return out, nil
}

func (c *Collection[T]) loadFound(ctx context.Context, scope string, ids []string) (map[string]T, error) {
	loaded := make(map[string]T, len(ids))
	switch {
	case len(ids) == 0 || c.source == nil:
		return loaded, nil
	case c.source.many == nil:
		for _, id := range ids {
			value, err := c.load(ctx, Key{Scope: scope, ID: id})
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			loaded[id] = value
		}
		return loaded, nil
	}
	for chunk := range slices.Chunk(ids, c.opts.Prewarm.Batch) {
		rows, err := c.loadMany(ctx, scope, chunk)
		if err != nil {
			return nil, err
		}
		maps.Copy(loaded, rows)
	}
	return loaded, nil
}

// loadMany reads ids with SourceMany and stores what it returns, unless a
// writer moved a record since its revision was read.
func (c *Collection[T]) loadMany(ctx context.Context, scope string, ids []string) (map[string]T, error) {
	keys := make([]Key, len(ids))
	for i, id := range ids {
		keys[i] = Key{Scope: scope, ID: id}
	}
	revisions, err := c.revisionsL2(ctx, keys)
	if err != nil {
		return nil, err
	}
	previous := make(map[string]uint64, len(ids))
	for i, id := range ids {
		previous[id] = revisions[i]
	}
	stop := measure(ctx, "cache.source")
	rows, err := c.source.many(context.WithValue(ctx, loadReasonKey{}, LoadMissing), scope, ids)
	stop()
	if err != nil {
		return nil, fmt.Errorf("collection %s: read %d found records of %q with SourceMany: %w", c.opts.Namespace, len(ids), scope, err)
	}
	if _, _, err := c.applyRefreshed(ctx, scope, rows, previous); err != nil {
		return nil, err
	}
	out := make(map[string]T, len(rows))
	for _, row := range rows {
		out[c.opts.ID(row)] = row
	}
	return out, nil
}
