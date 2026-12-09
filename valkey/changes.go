package valkey

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/flanksource/clicky/cache"
)

var _ cache.ChangeStore = (*kvStore)(nil)

func (s *kvStore) AppendChanges(ctx context.Context, batch cache.ChangeBatch) error {
	if err := batch.Validate(); err != nil {
		return err
	}
	_, err := s.apply(ctx, cache.ConditionalBatch{Changes: &batch})
	return err
}

func (s *kvStore) ReadChanges(ctx context.Context, req cache.ChangeRead) ([]cache.ChangeEntry, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	start, count := "-", req.Limit
	if req.After != "" && req.After != "0-0" {
		start, count = req.After, count+1
	}
	ctx, cancel := s.ctx(ctx)
	defer cancel()
	entries, err := s.client.Do(pipelineContext{ctx}, s.client.B().Xrange().Key(req.Key).
		Start(start).End("+").Count(int64(count)).Build()).AsXRange()
	if err != nil {
		return nil, err
	}
	if start != "-" {
		if len(entries) == 0 || entries[0].ID != req.After {
			return nil, cache.ErrChangeCursorExpired
		}
		entries = entries[1:]
	}
	result := make([]cache.ChangeEntry, 0, len(entries))
	for _, row := range entries {
		entry := cache.ChangeEntry{Cursor: row.ID}
		if err := json.Unmarshal([]byte(row.FieldValues["change"]), &entry.Change); err != nil {
			return nil, fmt.Errorf("decode cache change %s: %w", row.ID, err)
		}
		if err := entry.Change.Validate(); err != nil {
			return nil, fmt.Errorf("invalid cache change %s: %w", row.ID, err)
		}
		result = append(result, entry)
	}
	return result, nil
}
