package collection

import (
	"context"
	"fmt"
	"time"

	"github.com/flanksource/clicky/cache"
)

// span is a query's time range over the expiry anchor (else the sort index)
// in unix milliseconds, [lo, hi), and the tier that answers it.
type span struct {
	now      time.Time
	byAnchor bool
	lo, hi   int64
	hasLo    bool
	hasHi    bool
	// l2 reads the scopes' records from L2 instead of the resident indexes.
	l2 bool
}

// span resolves q's Since/Until. A range needs an expiry anchor or a sort
// index; with an anchor, only a Since inside the L1 window stays resident.
func (c *Collection[T]) span(q Query[T]) (span, error) {
	sp := span{now: time.Now(), byAnchor: c.indexes.anchor != nil, hasLo: !q.Since.IsZero(), hasHi: !q.Until.IsZero()}
	sp.lo, sp.hi = q.Since.UnixMilli(), q.Until.UnixMilli()
	switch {
	case (sp.hasLo || sp.hasHi) && !sp.byAnchor && c.indexes.sort == nil:
		return span{}, fmt.Errorf("collection %s: Since and Until need an expiry anchor or a sort index", c.opts.Namespace)
	case sp.hasLo && sp.hasHi && sp.hi <= sp.lo:
		return span{}, fmt.Errorf("collection %s: Until (%s) must be after Since (%s)", c.opts.Namespace, q.Until.Format(time.RFC3339), q.Since.Format(time.RFC3339))
	}
	if a := c.indexes.anchor; a != nil {
		sp.l2 = !sp.hasLo || !q.Since.After(sp.now.Add(-a.ttl.L1))
	}
	sp.l2 = sp.l2 || q.stored
	return sp, nil
}

// includes reports whether a filed member falls inside the span.
func (sp span) includes(m member) bool {
	at := int64(m.Sort)
	if sp.byAnchor {
		at = m.Anchor
	}
	return (!sp.hasLo || at >= sp.lo) && (!sp.hasHi || at < sp.hi)
}

// bounds is the span as membership-set scores, which are anchors or sort scores.
func (sp span) bounds() (cache.Bound, cache.Bound) {
	lower, upper := cache.NegInf, cache.PosInf
	if sp.hasLo {
		lower = cache.Inclusive(float64(sp.lo))
	}
	if sp.hasHi {
		upper = cache.Exclusive(float64(sp.hi))
	}
	return lower, upper
}

// l2Candidates reads a scope's records in the span from L2 (the membership
// set by score, then one MGET pass) and selects them with the same
// filter semantics as the resident indexes, holding nothing in L1.
func (c *Collection[T]) l2Candidates(ctx context.Context, scope string, filters map[string][]string, skip string, sp span) ([]candidate[T], error) {
	if sp.byAnchor {
		if err := c.pruneExpired(ctx, scope, sp.now); err != nil {
			return nil, err
		}
	}
	lower, upper := sp.bounds()
	ids, err := c.store.ZRangeByScore(ctx, c.membersKey(scope), lower, upper)
	if err != nil {
		return nil, fmt.Errorf("collection %s: list scope %q: %w", c.opts.Namespace, scope, err)
	}
	records, err := c.readScope(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	members := make(map[string]member, len(records))
	for id, record := range records {
		if m := c.member(record.value, record.revision); sp.includes(m) {
			members[id] = m
		}
	}
	st := &scopeState{}
	st.install(members, nil)
	out := make([]candidate[T], 0, len(st.members))
	for _, id := range st.selected(filters, skip) {
		record := records[id]
		out = append(out, candidate[T]{key: Key{Scope: scope, ID: id}, member: st.members[id], value: &record.value})
	}
	return out, nil
}
