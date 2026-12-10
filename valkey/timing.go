package valkey

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// WithServerTiming records every operation the store runs on the request's
// Server-Timing, as the metric name with ops, hits, misses and errors
// counters, when its context carries a collector (rpchttp.WithTimings).
// Hits and misses count the keys Get and MGet looked up. A blocking
// WatchChanges records its read, not the idle wait after it. Without a
// collector nothing is measured. It panics on a blank name.
func WithServerTiming(name string) StoreOption {
	if strings.TrimSpace(name) == "" {
		panic(fmt.Sprintf("valkey.WithServerTiming: a metric name is required, got %q", name))
	}
	return func(s *kvStore) { s.timing = name }
}

// opTimer measures one store operation; a nil timer measures nothing.
type opTimer struct {
	ctx     context.Context
	name    string
	started time.Time
	hits    int64
	misses  int64
	// away is the time spent in the consumer, which the operation does not own.
	away time.Duration
}

// outside runs fn, the consumer of a streamed result, without counting its
// duration towards the operation.
func (t *opTimer) outside(fn func() bool) bool {
	if t == nil {
		return fn()
	}
	start := time.Now()
	defer func() { t.away += time.Since(start) }()
	return fn()
}

// track starts timing an operation, or returns nil when the store records no
// timing or the request collects none.
func (s *kvStore) track(ctx context.Context) *opTimer {
	if s.timing == "" {
		return nil
	}
	if _, ok := rpchttp.TimingsFromContext(ctx); !ok {
		return nil
	}
	return &opTimer{ctx: ctx, name: s.timing, started: time.Now()}
}

// found counts one looked-up key as a hit or a miss.
func (t *opTimer) found(ok bool) {
	if t == nil {
		return
	}
	if ok {
		t.hits++
	} else {
		t.misses++
	}
}

// done records the operation; cache.ErrKeyNotFound is a miss, not an error.
func (t *opTimer) done(err *error) {
	if t == nil {
		return
	}
	failed := int64(0)
	switch {
	case *err == nil:
	case errors.Is(*err, cache.ErrKeyNotFound):
		t.misses++
	default:
		failed = 1
	}
	rpchttp.AddTiming(t.ctx, rpchttp.TimingMetric{Name: t.name, Duration: time.Since(t.started) - t.away, Counters: []rpchttp.TimingCounter{
		{Name: "ops", Value: 1}, {Name: "hits", Value: t.hits}, {Name: "misses", Value: t.misses}, {Name: "errors", Value: failed},
	}})
}
