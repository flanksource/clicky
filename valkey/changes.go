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
	if req.FromEmpty && len(entries) > 0 && entries[0].FieldValues["origin"] != "1" {
		return nil, cache.ErrChangeCursorExpired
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
// returns only entries after the cursor, which was the tail, so a wait never
// skips an event. A cancelled ctx ends the wait at once: the blocked XREAD
// keeps its dedicated connection until the server answers, but the caller
// (a collection's Close) does not wait for it.
func (s *kvStore) WatchChanges(ctx context.Context, req cache.ChangeRead, block time.Duration) ([]cache.ChangeEntry, error) {
	entries, err := s.ReadChanges(ctx, req)
	if err != nil || len(entries) != 0 || block <= 0 {
		return entries, err
	}
	after := req.After
	if after == "" {
		after = "0-0"
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), block+s.opTimeout)
	type reply struct {
		streams map[string][]valkey.XRangeEntry
		err     error
	}
	done := make(chan reply, 1)
	go func() {
		defer cancel()
		streams, err := s.client.Do(readCtx, s.client.B().Xread().Count(int64(req.Limit)).Block(block.Milliseconds()).
			Streams().Key(req.Key).Id(after).Build()).AsXRead()
		done <- reply{streams: streams, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		if valkey.IsValkeyNil(r.err) {
			return nil, nil
		}
		if r.err != nil {
			return nil, r.err
		}
		if req.FromEmpty {
			return s.ReadChanges(ctx, req)
		}
		return decodeChanges(r.streams[req.Key])
	}
}

var _ cache.ChangeWatcher = (*kvStore)(nil)

var _ cache.ChangeTailer = (*kvStore)(nil)

// ChangeTail reads the last event's cursor in one XREVRANGE COUNT 1.
func (s *kvStore) ChangeTail(ctx context.Context, key string) (_ string, err error) {
	defer s.track(ctx).done(&err)
	ctx, cancel := s.ctx(ctx)
	defer cancel()
	entries, err := s.client.Do(ctx, s.client.B().Xrevrange().Key(key).End("+").Start("-").Count(1).Build()).AsXRange()
	if err != nil || len(entries) == 0 {
		return "", err
	}
	return entries[0].ID, nil
}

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
