package swr

import (
	"fmt"
	"time"

	"github.com/flanksource/clicky/cache"
)

// Changes returns the feed for an authorized scope. Configure ChangeLogLimit
// to enable event recording. Valkey retains the feed across cache instances.
func (c *Cache[T]) Changes(scope Scope) (cache.ChangeFeed, error) {
	if err := scope.validate(); err != nil {
		return cache.ChangeFeed{}, err
	}
	if c.changeLog == nil {
		return cache.ChangeFeed{}, fmt.Errorf("cache change log is disabled")
	}
	return cache.ChangeFeed{Store: c.changeLog, Key: scope.ControlKey("changes")}, nil
}

func (c *Cache[T]) recordChange(batch *cache.ConditionalBatch, scope Scope, id string, prior, next head, at time.Time) {
	if c.changeLog == nil {
		return
	}
	existed := prior.Revision != "" && !prior.Deleted
	change := cache.Change{Key: id, At: at, Revision: next.Revision}
	switch {
	case existed && next.Deleted:
		change.Kind, change.Revision = cache.Removed, prior.Revision
	case !existed && !next.Deleted:
		change.Kind = cache.Added
	case !next.Deleted && next.Revision != prior.Revision:
		change.Kind = cache.Updated
	default:
		return
	}
	if batch.Changes == nil {
		batch.Changes = &cache.ChangeBatch{Key: scope.ControlKey("changes"), Limit: c.changeLimit}
	}
	batch.Changes.Events = append(batch.Changes.Events, change)
}
