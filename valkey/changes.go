package valkey

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/valkey-io/valkey-go"

	"github.com/flanksource/clicky/cache"
)

var _ cache.ChangeStore = (*kvStore)(nil)

func (s *kvStore) AppendChanges(ctx context.Context, batch cache.ChangeBatch) (err error) {
	defer s.track(ctx).done(&err)
	if err = batch.Validate(); err != nil {
		return err
	}
	_, err = s.apply(ctx, cache.ConditionalBatch{Changes: &batch})
	return err
}

func (s *kvStore) ReadChanges(ctx context.Context, req cache.ChangeRead) (_ []cache.ChangeEntry, err error) {
	defer s.track(ctx).done(&err)
	if err = req.Validate(); err != nil {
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
	return decodeChanges(entries)
}

// WatchChanges reads like ReadChanges, which still reports a trimmed cursor,
// and when nothing follows the cursor blocks on XREAD for up to block. XREAD
// only wakes the watcher: the entries it returns are read again by ReadChanges
// from the original cursor, so a cursor trimmed during the wait is reported as
// expired instead of silently skipped.
func (s *kvStore) WatchChanges(ctx context.Context, req cache.ChangeRead, block time.Duration) ([]cache.ChangeEntry, error) {
	entries, err := s.ReadChanges(ctx, req)
	if err != nil || len(entries) != 0 || block <= 0 {
		return entries, err
	}
	block = max(block, time.Millisecond) // BLOCK 0 would wait without a server timeout
	after := req.After
	if after == "" {
		after = "0-0"
	}
	waitCtx, cancel := context.WithTimeout(ctx, block+s.opTimeout)
	defer cancel()
	streams, err := s.client.Do(waitCtx, s.client.B().Xread().Count(1).Block(block.Milliseconds()).
		Streams().Key(req.Key).Id(after).Build()).AsXRead()
	if valkey.IsValkeyNil(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(streams[req.Key]) == 0 {
		return nil, nil
	}
	return s.ReadChanges(ctx, req)
}

var _ cache.ChangeWatcher = (*kvStore)(nil)

func decodeChanges(entries []valkey.XRangeEntry) ([]cache.ChangeEntry, error) {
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
