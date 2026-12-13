package ordered

import (
	"context"
	"errors"
	"fmt"

	"github.com/flanksource/clicky/cache"
)

// Changes resolves a feed for exactly one partition. A retained cursor expires
// when that partition is evicted or its log moves past the cursor.
func (m *Materializer[T]) Changes(partition string) (cache.ChangeFeed, error) {
	if partition == "" {
		return cache.ChangeFeed{}, fmt.Errorf("ordered changes require a partition")
	}
	return cache.ChangeFeed{
		Store: feedReader[T]{materializer: m, partition: partition}, Key: partition,
		Allow: func(_ context.Context, change cache.Change) (bool, error) {
			return change.Kind != cache.Touched, nil
		},
	}, nil
}

type feedReader[T any] struct {
	materializer *Materializer[T]
	partition    string
}

func (f feedReader[T]) AppendChanges(_ context.Context, _ cache.ChangeBatch) error {
	return errors.ErrUnsupported
}

func (f feedReader[T]) ReadChanges(ctx context.Context, req cache.ChangeRead) ([]cache.ChangeEntry, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if req.Key != f.partition {
		return nil, fmt.Errorf("ordered change feed cannot read another partition")
	}
	f.materializer.mu.Lock()
	state := f.materializer.active[f.partition]
	f.materializer.mu.Unlock()
	if state != nil {
		state.mu.Lock()
		defer state.mu.Unlock()
		return state.log.ReadChanges(ctx, req)
	}
	if req.After != "" && req.After != "0-0" {
		return nil, cache.ErrChangeCursorExpired
	}
	return nil, ctx.Err()
}
