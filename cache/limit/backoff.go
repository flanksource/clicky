package limit

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/task"
)

// DefaultBackoff paces reads of a source that keeps failing.
var DefaultBackoff = task.RetryConfig{BaseDelay: 5 * time.Second, BackoffFactor: 2, MaxDelay: 5 * time.Minute, JitterFactor: 0.2}

// Backoff returns source middleware that defers scheduled reads after a failure,
// per record or per batch scope, and gives them the Scheduled priority. A read
// someone waits for always tries: only the rate limit stops it.
func Backoff(config task.RetryConfig) collection.SourceMiddleware {
	b := &backoff{config: config, now: time.Now, failed: map[string]failure{}}
	return b.run
}

type failure struct {
	count int
	until time.Time
}

type backoff struct {
	config task.RetryConfig
	now    func() time.Time
	mu     sync.Mutex
	failed map[string]failure
	swept  time.Time
}

func (b *backoff) run(ctx context.Context, call collection.SourceCall, next func(context.Context) error) error {
	scheduled := call.Reason == collection.LoadScheduled
	if scheduled {
		ctx = WithPriority(ctx, Scheduled)
	}
	key := call.Namespace + "\x00" + string(call.Op) + "\x00" + call.Scope
	if call.Op == collection.SourceOpOne {
		key += "\x00" + strings.Join(call.IDs, "\x00")
	}
	b.mu.Lock()
	last, now := b.failed[key], b.now()
	b.mu.Unlock()
	if scheduled && now.Before(last.until) {
		return &collection.RefreshDeferred{After: last.until.Sub(now)}
	}
	err := next(ctx)
	var deferred *collection.RefreshDeferred
	var blocked *ErrBlocked
	switch {
	case ctx.Err() != nil || errors.As(err, &deferred):
		return err
	case errors.As(err, &blocked):
		if scheduled {
			return &collection.RefreshDeferred{After: blocked.Until.Sub(b.now())}
		}
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil || errors.Is(err, collection.ErrNotFound) {
		delete(b.failed, key)
		return err
	}
	count := b.failed[key].count + 1
	b.failed[key] = failure{count: count, until: b.now().Add(b.config.Delay(count))}
	b.prune()
	return err
}

// prune forgets failures nobody retried long after their wait. The caller holds
// b.mu.
func (b *backoff) prune() {
	now := b.now()
	if len(b.failed) < 1024 || now.Sub(b.swept) < time.Minute {
		return
	}
	b.swept = now
	cutoff := now.Add(-b.config.MaxDelay)
	for key, f := range b.failed {
		if f.until.Before(cutoff) {
			delete(b.failed, key)
		}
	}
}
