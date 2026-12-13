package collection

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

type seedLimitKey struct{}

// SeedLimit is how many rows a SourceChanged that seeds a scope's ranks
// should return: its Prewarm.Count highest-ranked rows inside Since, newest
// first by the ref (TOP / FETCH NEXT ordered by it, descending). An adaptive
// L0 seeds its upper bounds, Count inside Since, keeps its effective size and
// ranks the rest, so it grows from L2 and the ranks. ok is false
// for every other scan (a refresh since the scope's watermark, or a
// collection without a Count), which returns every row changed since.
//
// A seed that returns exactly the limit leaves L0 capped by count: rows
// ranked below its last one are answered by the QuerySource. Fewer rows are
// the whole window. A source that ignores the limit is still correct: only
// the rows inside the targets are stored.
func SeedLimit(ctx context.Context) (int, bool) {
	limit, ok := ctx.Value(seedLimitKey{}).(int)
	return limit, ok
}

func withSeedLimit(ctx context.Context, p Prewarm) context.Context {
	if p.Count <= 0 {
		return ctx
	}
	return context.WithValue(ctx, seedLimitKey{}, p.Count)
}

// sourceRow is one row a warm read returned: its key, value and rank.
type sourceRow[T any] struct {
	key   Key
	value T
	rank  int64
}

// storeRows stores the source rows that rank inside L0's targets in L2 and L0,
// batched, and ranks every row, so the scope's ranks cover what the source
// returned while L2 holds payloads only for L0. A held row the source returned
// unchanged only moves its refresh. A row left out of L0 that L2 already holds
// is rewritten, so L2 never serves an older version of it. It returns the ids
// the source returned.
func (r *warmRun[T]) storeRows(ctx context.Context, rows []T, path string) (map[string]bool, error) {
	seen, fresh, err := r.sourceRows(ctx, rows)
	if err != nil {
		return nil, err
	}
	inside, outside := r.partition(fresh)
	values := make([]T, len(inside))
	for i, row := range inside {
		values[i] = row.value
	}
	records, err := r.c.writeMany(ctx, values, batchOptions{skipMoved: true})
	if err != nil {
		return nil, err
	}
	for i, record := range records {
		if !record.found {
			continue
		}
		if err := r.load(ctx, inside[i].rank, record, path, false); err != nil {
			return nil, err
		}
	}
	return seen, r.rankOutside(ctx, outside)
}

// sourceRows checks rows belong to the scope, once each, and returns the
// changed ones highest-ranked first; unchanged held rows are rescheduled.
func (r *warmRun[T]) sourceRows(ctx context.Context, rows []T) (map[string]bool, []sourceRow[T], error) {
	c := r.c
	seen := make(map[string]bool, len(rows))
	fresh := make([]sourceRow[T], 0, len(rows))
	for _, row := range rows {
		k, err := c.keyOf(row)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case k.Scope != r.scope:
			return nil, nil, fmt.Errorf("collection %s: source returned %s/%s while warming %q", c.opts.Namespace, k.Scope, k.ID, r.scope)
		case seen[k.ID]:
			return nil, nil, fmt.Errorf("collection %s: source returned %s/%s twice while warming %q", c.opts.Namespace, k.Scope, k.ID, r.scope)
		}
		seen[k.ID] = true
		unchanged, err := c.holdsValue(ctx, k, row, compareValue{residentOnly: true})
		if err != nil {
			return nil, nil, err
		}
		if unchanged {
			c.reschedule(k)
			continue
		}
		fresh = append(fresh, sourceRow[T]{key: k, value: row, rank: c.rankOf(k, row)})
	}
	slices.SortFunc(fresh, func(a, b sourceRow[T]) int {
		return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(a.key.ID, b.key.ID))
	})
	return seen, fresh, nil
}

// partition splits rows, highest-ranked first, into those that enter L0
// together and those left out of it.
func (r *warmRun[T]) partition(rows []sourceRow[T]) (inside, outside []sourceRow[T]) {
	p, now := r.c.opts.Prewarm, r.c.now()
	for _, row := range rows {
		if r.w.admitsWith(row.rank, len(inside), p, now) {
			inside = append(inside, row)
		} else {
			outside = append(outside, row)
		}
	}
	return inside, outside
}

// rankOutside ranks the rows left out of L0 for the next flush, and rewrites
// the ones L2 already holds. A row inside Since that L0 had no room for caps
// it: L0 no longer holds every ranked record above its lowest.
func (r *warmRun[T]) rankOutside(ctx context.Context, rows []sourceRow[T]) error {
	if len(rows) == 0 {
		return nil
	}
	c := r.c
	floor := c.opts.Prewarm.sinceFloor(c.now())
	ids := make([]string, len(rows))
	r.w.mu.Lock()
	for i, row := range rows {
		ids[i] = row.key.ID
		c.refs.record(row.key, row.rank)
		delete(r.w.outstanding, row.key.ID)
		r.w.capped = r.w.capped || row.rank >= floor
	}
	r.w.mu.Unlock()
	return r.rewriteHeld(ctx, rows, ids)
}

// rewriteHeld writes the rows whose record L2's membership set names, so L2
// keeps their current version.
func (r *warmRun[T]) rewriteHeld(ctx context.Context, rows []sourceRow[T], ids []string) error {
	c := r.c
	held := map[string]bool{}
	for chunk := range slices.Chunk(ids, scoreReadBatch) {
		scores, err := c.raiser.ZMScore(ctx, c.membersKey(r.scope), chunk)
		if err != nil {
			return fmt.Errorf("collection %s: read members of %q: %w", c.opts.Namespace, r.scope, err)
		}
		for id := range scores {
			held[id] = true
		}
	}
	var values []T
	for _, row := range rows {
		if held[row.key.ID] {
			values = append(values, row.value)
		}
	}
	_, err := c.putMany(ctx, values, batchOptions{skipMoved: true})
	return err
}
