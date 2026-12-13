package cache

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

var _ ChangeStore = (*memory)(nil)

type memoryChange struct {
	sequence uint64
	change   Change
	first    bool
}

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
	if err := m.checkChangeLog(batch.Key, now); err != nil {
		return err
	}
	m.appendValidatedChanges(batch)
	return nil
}

func (m *memory) checkChangeLog(key string, now time.Time) error {
	m.dropIfExpiredAt(key, now)
	if _, ok := m.strings[key]; ok || m.zsets[key] != nil {
		return fmt.Errorf("change log key %q holds a different type", key)
	}
	return nil
}

func (m *memory) appendValidatedChanges(batch ChangeBatch) {
	entries := m.changes[batch.Key]
	for _, change := range batch.Events {
		m.nextID++
		entries = append(entries, memoryChange{sequence: m.nextID, change: change, first: len(entries) == 0})
	}
	if excess := len(entries) - batch.Limit; excess > 0 {
		clear(entries[:excess])
		entries = entries[excess:]
	}
	m.changes[batch.Key] = entries
}

var _ ChangeTailer = (*memory)(nil)

func (m *memory) ChangeTail(ctx context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	m.dropIfExpired(key)
	if _, ok := m.strings[key]; ok || m.zsets[key] != nil {
		return "", fmt.Errorf("change log key %q holds a different type", key)
	}
	entries := m.changes[key]
	if len(entries) == 0 {
		return "", nil
	}
	return m.changePrefix + strconv.FormatUint(entries[len(entries)-1].sequence, 10), nil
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
	if req.FromEmpty && len(entries) > 0 && !entries[0].first {
		return nil, ErrChangeCursorExpired
	}
	if req.After != "" && req.After != "0-0" {
		sequence, current := strings.CutPrefix(req.After, m.changePrefix)
		if !current {
			return nil, ErrChangeCursorExpired
		}
		id, err := strconv.ParseUint(sequence, 10, 64)
		if err != nil {
			return nil, ErrInvalidChangeCursor
		}
		index, found := slices.BinarySearchFunc(entries, id, func(entry memoryChange, id uint64) int {
			return cmp.Compare(entry.sequence, id)
		})
		if !found {
			return nil, ErrChangeCursorExpired
		}
		entries = entries[index+1:]
	}
	result := make([]ChangeEntry, min(req.Limit, len(entries)))
	for i, entry := range entries[:len(result)] {
		result[i] = ChangeEntry{Cursor: m.changePrefix + strconv.FormatUint(entry.sequence, 10), Change: entry.change}
	}
	return result, nil
}
