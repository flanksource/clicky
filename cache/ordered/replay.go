package ordered

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache"
)

func (m *Materializer[T]) reconcile(ctx context.Context, partition string, state *window[T], page *Page[T], updates []Record[T]) error {
	page.ChangeCursor = state.page.ChangeCursor
	now := time.Now()
	if !state.valid {
		return m.publish(ctx, partition, state, page, []cache.Change{{Kind: cache.Touched, Key: partition, At: now}})
	}
	if state.page.Generation != page.Generation {
		page.Reset = true
	} else {
		var err error
		page.Reset, err = m.missedRows(ctx, partition, state.page, *page)
		if err != nil {
			return err
		}
	}
	if state.page.Generation == page.Generation {
		page.Updates, page.Changes = m.diff(state.page.Rows, page.Rows, updates, now)
	}
	if len(page.Changes) > maxChangeBatch || len(page.Changes) > m.options.ChangeLimit {
		page.Reset = true
	}
	if page.Reset {
		page.Changes = []cache.Change{{Kind: cache.Dropped, Key: partition, Revision: page.Generation, At: now}}
	}
	return m.publish(ctx, partition, state, page, page.Changes)
}

const maxChangeBatch = 256

func (m *Materializer[T]) publish(ctx context.Context, partition string, state *window[T], page *Page[T], changes []cache.Change) error {
	if len(changes) == 0 {
		return ctx.Err()
	}
	if err := state.log.AppendChanges(ctx, cache.ChangeBatch{Key: partition, Limit: m.options.ChangeLimit, Events: changes}); err != nil {
		return err
	}
	// The retained change and its window are one publication, even if the
	// calling client disconnects just after the append commits.
	cursor, err := state.log.ChangeTail(context.WithoutCancel(ctx), partition)
	page.ChangeCursor = cursor
	return err
}

func (m *Materializer[T]) missedRows(ctx context.Context, partition string, previous, current Page[T]) (bool, error) {
	if len(previous.Rows) == 0 || len(current.Rows) < m.options.Lookback {
		return false, nil
	}
	last, first := previous.Rows[len(previous.Rows)-1].Cursor, current.Rows[0].Cursor
	if last.Compare(first) >= 0 {
		return false, nil
	}
	next, err := m.Read(ctx, ReadRequest{Partition: partition, Generation: current.Generation, After: &last, Limit: 1})
	if errors.Is(err, ErrPageCursorExpired) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return len(next.Rows) != 1 || next.Rows[0].Cursor != first, nil
}

func (m *Materializer[T]) diff(previous, current, supplemental []Record[T], now time.Time) ([]Record[T], []cache.Change) {
	if len(supplemental) == 0 && slices.EqualFunc(previous, current, m.equal) {
		return nil, nil
	}
	old := make(map[string]Record[T], len(previous))
	for _, row := range previous {
		old[row.Cursor.ID] = row
	}
	seen := make(map[string]Record[T], len(current)+len(supplemental))
	explicit := make(map[string]struct{}, len(supplemental))
	for _, row := range supplemental {
		seen[row.Cursor.ID] = row
		explicit[row.Cursor.ID] = struct{}{}
	}
	for _, row := range current {
		seen[row.Cursor.ID] = row
	}
	var changed []Record[T]
	var changes []cache.Change
	for id, row := range seen {
		prior, known := old[id]
		if known && m.equal(prior, row) {
			continue
		}
		if _, supplied := explicit[id]; !known && !supplied && m.olderThanWindow(previous, row.Cursor) {
			continue
		}
		changed = append(changed, row)
	}
	slices.SortFunc(changed, func(a, b Record[T]) int { return a.Cursor.Compare(b.Cursor) })
	for _, row := range changed {
		kind := cache.Added
		_, known := old[row.Cursor.ID]
		if known || m.olderThanWindow(previous, row.Cursor) {
			kind = cache.Updated
		}
		changes = append(changes, cache.Change{Kind: kind, Key: row.Cursor.ID, Revision: row.Revision, At: now})
	}
	for _, row := range previous {
		if _, present := seen[row.Cursor.ID]; !present && (len(current) < m.options.Lookback || current[0].Cursor.Compare(row.Cursor) <= 0) {
			changes = append(changes, cache.Change{Kind: cache.Removed, Key: row.Cursor.ID, At: now})
		}
	}
	return changed, changes
}

func (m *Materializer[T]) olderThanWindow(rows []Record[T], cursor Cursor) bool {
	return len(rows) >= m.options.Lookback && rows[0].Cursor.Compare(cursor) > 0
}

func (m *Materializer[T]) equal(a, b Record[T]) bool {
	if a.Cursor.ID != b.Cursor.ID || a.Revision != b.Revision {
		return false
	}
	return a.Revision != "" || m.options.Equal(a.Value, b.Value)
}
