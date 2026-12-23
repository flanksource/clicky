package textindex

import (
	"cmp"
	"context"
	"iter"
	"maps"
	"slices"
	"sync"
)

// Match answers every query by scanning the held docs.
var Match Adapter = AdapterFunc(func(string) (Searcher, error) { return NewMatch(), nil })

// MatchIndex is the Match searcher of one scope.
type MatchIndex struct {
	mu   sync.RWMutex
	docs map[string]prepared
}

func NewMatch() *MatchIndex { return &MatchIndex{docs: map[string]prepared{}} }

func (m *MatchIndex) Supports(Query) bool { return true }

func (m *MatchIndex) Search(ctx context.Context, q Query) (Result, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return rank(ctx, q, maps.Values(m.docs))
}

func (m *MatchIndex) Install(docs iter.Seq[Doc]) error {
	held := map[string]prepared{}
	for doc := range docs {
		held[doc.ID] = prepare(doc)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.docs = held
	return nil
}

func (m *MatchIndex) Put(doc Doc) error {
	entry := prepare(doc)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.docs[doc.ID] = entry
	return nil
}

func (m *MatchIndex) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.docs, id)
	return nil
}

func (m *MatchIndex) Close() error { return nil }

// rank keeps the docs q selects, in order, up to its limit.
func rank(ctx context.Context, q Query, docs iter.Seq[prepared]) (Result, error) {
	type hit struct {
		tier int
		doc  prepared
	}
	m := newMatcher(q.Text)
	var hits []hit
	for doc := range docs {
		if q.Within != nil && !q.Within(doc.id) {
			continue
		}
		if tier := m.tier(doc); tier != tierNone {
			hits = append(hits, hit{tier: tier, doc: doc})
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	slices.SortFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(a.tier, b.tier), cmp.Compare(a.doc.title, b.doc.title), cmp.Compare(a.doc.id, b.doc.id))
	})
	out := Result{Total: len(hits), More: q.Limit > 0 && len(hits) > q.Limit}
	if out.More {
		hits = hits[:q.Limit]
	}
	out.IDs = make([]string, len(hits))
	for i, h := range hits {
		out.IDs[i] = h.doc.id
	}
	return out, nil
}
