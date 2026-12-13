package collection

import (
	"context"
	"fmt"

	"github.com/flanksource/clicky/cache"
)

// Changes opens a feed bound to the caller's current resource permissions.
func (a Access[T]) Changes(ctx context.Context) (cache.ChangeFeed, error) {
	return a.c.resourceChanges(ctx, a.opts)
}

func (c *Collection[T]) resourceChanges(ctx context.Context, opts ResourceOptions[T]) (cache.ChangeFeed, error) {
	access, err := c.bindResource(ctx, opts, ResourceChanges)
	if err != nil {
		return cache.ChangeFeed{}, err
	}
	if !c.opts.Partitioned {
		return c.legacyResourceChanges(access), nil
	}
	if access.visible != nil && access.revision == "" {
		return cache.ChangeFeed{}, fmt.Errorf("collection %s: a partition feed with row visibility requires an authorization revision", c.opts.Namespace)
	}
	partitions := make([]cache.ChangePartition, 0, len(access.scopes))
	for _, scope := range access.scopes {
		partitions = append(partitions, cache.ChangePartition{Scope: scope, Key: c.partitionChangesKey(scope)})
	}
	authorization := fmt.Sprintf("%q:%q:%t", c.opts.Namespace, access.revision, access.visible != nil)
	feed, err := cache.NewPartitionChangeFeed(c.store, partitions, authorization)
	if err != nil {
		return cache.ChangeFeed{}, err
	}
	feed.AllowPartition = func(ctx context.Context, scope string, change cache.Change) (bool, error) {
		if change.Kind == cache.Touched {
			return false, nil
		}
		key, err := parseChangeKey(change.Key)
		if err != nil || key.Scope != scope {
			return false, fmt.Errorf("collection %s: invalid partition change key", c.opts.Namespace)
		}
		if change.Kind == cache.Dropped {
			return false, cache.ErrChangeVisibilityChanged
		}
		return c.allowVisibleChange(ctx, key, change.Kind, access.visible)
	}
	return feed, nil
}

func (c *Collection[T]) legacyResourceChanges(access resourceAccess[T]) cache.ChangeFeed {
	feed := c.Changes()
	feed.Allow = func(ctx context.Context, change cache.Change) (bool, error) {
		if change.Kind == cache.Touched {
			return false, nil
		}
		if access.scopes == nil && access.visible == nil {
			return true, nil
		}
		key, err := parseChangeKey(change.Key)
		if err != nil || !access.allows(key.Scope) {
			return false, err
		}
		return c.allowVisibleChange(ctx, key, change.Kind, access.visible)
	}
	feed.Expand = removedPerRecord
	return feed
}

func (c *Collection[T]) allowVisibleChange(ctx context.Context, key Key, kind cache.ChangeKind, visible func(T) bool) (bool, error) {
	if visible == nil {
		return true, nil
	}
	if kind == cache.Removed || kind == cache.Dropped {
		return false, cache.ErrChangeVisibilityChanged
	}
	record, err := c.readL2(ctx, key)
	if err != nil {
		return false, err
	}
	if record.found && visible(record.value) {
		return true, nil
	}
	if kind == cache.Updated {
		return false, cache.ErrChangeVisibilityChanged
	}
	return false, nil
}
