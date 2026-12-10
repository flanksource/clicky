package cache

import (
	"context"
	"fmt"
)

// BatchSetter pipelines independent string writes on stores that support it.
type BatchSetter interface {
	SetBatch(context.Context, []Write) error
}

func SetAll(ctx context.Context, store Store, writes []Write) error {
	if len(writes) == 0 {
		return nil
	}
	for _, write := range writes {
		if write.Delete || write.Key == "" || write.TTL <= 0 || !write.ExpireAt.IsZero() {
			return fmt.Errorf("batch SET requires keys and a positive TTL (ExpireAt is for ConditionalBatch)")
		}
	}
	if batch, ok := store.(BatchSetter); ok {
		return batch.SetBatch(ctx, writes)
	}
	for _, write := range writes {
		if err := store.Set(ctx, write.Key, write.Value, write.TTL); err != nil {
			return err
		}
	}
	return nil
}
