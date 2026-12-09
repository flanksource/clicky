package cache

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"
)

var _ ChangeStore = (*memory)(nil)

func (m *memory) AppendChanges(ctx context.Context, batch ChangeBatch) error {
	if err := batch.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.appendChanges(batch, time.Now())
}

func (m *memory) appendChanges(batch ChangeBatch, now time.Time) error {
	m.dropIfExpiredAt(batch.Key, now)
	if _, ok := m.strings[batch.Key]; ok || m.zsets[batch.Key] != nil {
		return fmt.Errorf("change log key %q holds a different type", batch.Key)
	}
	entries := m.changes[batch.Key]
	for _, change := range batch.Events {
		m.nextID++
		entries = append(entries, ChangeEntry{Cursor: "0-" + strconv.FormatUint(m.nextID, 10), Change: change})
	}
	if excess := len(entries) - batch.Limit; excess > 0 {
		copy(entries, entries[excess:])
		clear(entries[batch.Limit:])
		entries = entries[:batch.Limit]
	}
	m.changes[batch.Key] = entries
	return nil
}

func (m *memory) ReadChanges(ctx context.Context, req ChangeRead) ([]ChangeEntry, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.dropIfExpired(req.Key)
	if _, ok := m.strings[req.Key]; ok || m.zsets[req.Key] != nil {
		return nil, fmt.Errorf("change log key %q holds a different type", req.Key)
	}
	entries := m.changes[req.Key]
	if req.After != "" && req.After != "0-0" {
		index := slices.IndexFunc(entries, func(entry ChangeEntry) bool { return entry.Cursor == req.After })
		if index < 0 {
			return nil, ErrChangeCursorExpired
		}
		entries = entries[index+1:]
	}
	return slices.Clone(entries[:min(req.Limit, len(entries))]), nil
}
