package collection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flanksource/clicky/cache"
	"golang.org/x/sync/singleflight"
)

// Source reads a record's current state from the system the collection
// caches, such as a database. It returns ErrNotFound when the record is gone.
type Source[T any] func(ctx context.Context, k Key) (T, error)

// LoadReason distinguishes a read-through miss from a requested or scheduled refresh.
type LoadReason uint8

const (
	LoadMissing LoadReason = iota
	LoadRefresh
	LoadScheduled
)

type loadReasonKey struct{}

// SourceReason reports why the collection invoked its source.
func SourceReason(ctx context.Context) LoadReason {
	reason, _ := ctx.Value(loadReasonKey{}).(LoadReason)
	return reason
}

// sourcing is a collection's read-through state: its sources, deduplicated
// loads, when each record read through Get is next due for a refresh, the
// background refreshes those schedule, and the measured source costs.
type sourcing[T any] struct {
	read     Source[T]
	many     SourceMany[T]
	changed  SourceChanged[T]
	loads    singleflight.Group
	states   sync.Map
	adaptive bool
	views    *touches
	scores   cache.ScoreRaiser
	costs    costs
	ctx      context.Context
	cancel   context.CancelFunc
	running  sync.WaitGroup
}

func newSourcing[T any](opts Options[T]) *sourcing[T] {
	if opts.Source == nil && opts.SourceMany == nil && opts.SourceChanged == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &sourcing[T]{read: opts.Source, many: opts.SourceMany, changed: opts.SourceChanged, ctx: ctx, cancel: cancel, adaptive: implementsFreshness[T]()}
	if s.adaptive {
		if scores, ok := opts.Store.(cache.ScoreRaiser); ok {
			s.views, s.scores = newTouches(), scores
		}
	}
	return s
}

type refreshState struct {
	viewed    time.Time
	refreshed time.Time
	admitted  time.Time
	retryAt   time.Time
}

func (s refreshState) at(now time.Time) RefreshContext {
	return RefreshContext{Now: now, LastAccessedAt: s.viewed, LastRefreshedAt: s.refreshed}
}

type recordRefresh struct {
	mu sync.Mutex
	refreshState
	pending bool
}

func (s *sourcing[T]) state(k Key) *recordRefresh {
	if state, ok := s.states.Load(k); ok {
		return state.(*recordRefresh)
	}
	state, _ := s.states.LoadOrStore(k, &recordRefresh{})
	return state.(*recordRefresh)
}

func (s *sourcing[T]) stop() {
	if s == nil {
		return
	}
	s.cancel()
	s.running.Wait()
}

// readsThrough reports whether Get loads a record L2 lacks from a Source.
func (c *Collection[T]) readsThrough() bool { return c.source != nil && c.source.read != nil }

// A canceled leader cannot supply a result to live callers. Elect a new
// leader using a waiter's own context, including its authorization and source.
func (s *sourcing[T]) sharedLoad(ctx context.Context, key string, load func() (any, error)) (any, error) {
	type interrupted struct{ error }
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var leader atomic.Bool
		result := s.loads.DoChan(key, func() (any, error) {
			leader.Store(true)
			if err := ctx.Err(); err != nil {
				return nil, interrupted{err}
			}
			value, err := load()
			if err != nil && ctx.Err() != nil {
				return nil, interrupted{ctx.Err()}
			}
			return value, err
		})
		select {
		case <-ctx.Done():
			// Only the leader owns the load and its cleanup, including any lease.
			if leader.Load() {
				<-result
			}
			return nil, ctx.Err()
		case r := <-result:
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if _, retry := r.Err.(interrupted); !retry {
				return r.Val, r.Err
			}
		}
	}
}

// load reads k from the source and stores it, once however many readers miss
// it together.
func (c *Collection[T]) load(ctx context.Context, k Key) (T, error) {
	l1Key := c.key("r", k)
	loaded, err := c.source.sharedLoad(ctx, l1Key, func() (any, error) {
		if !c.opts.ShareLoads {
			return c.loadMissing(ctx, k)
		}
		var loaded any
		err := c.leasedLoad(ctx, k, func(ctx context.Context) (bool, error) {
			current, err := c.readL2(ctx, k)
			if err != nil || !current.found {
				return false, err
			}
			loaded = current.value
			return true, c.observe(ctx, k, current, false)
		}, func(ctx context.Context) (err error) {
			loaded, err = c.loadMissing(ctx, k)
			return err
		})
		return loaded, err
	})
	if err != nil {
		var zero T
		if errors.Is(err, ErrNotFound) {
			return zero, fmt.Errorf("%w: %s/%s", ErrNotFound, k.Scope, k.ID)
		}
		return zero, fmt.Errorf("collection %s: load %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	return loaded.(T), nil
}

// loadMissing reads k from the source and stores it, unless L2 gained it first.
func (c *Collection[T]) loadMissing(ctx context.Context, k Key) (any, error) {
	previous, err := c.revisionL2(ctx, k)
	if err != nil {
		return nil, err
	}
	current, err := c.readL2(ctx, k)
	if err != nil {
		return nil, err
	}
	if current.found {
		return current.value, c.observe(ctx, k, current, false)
	}
	stop := measure(ctx, "cache.source")
	value, err := c.source.read(context.WithValue(ctx, loadReasonKey{}, LoadMissing), k)
	stop()
	if err != nil {
		return nil, err
	}
	if ok, err := c.storeLoaded(ctx, k, value, previous, false); err != nil {
		return nil, err
	} else if !ok {
		current, err := c.readL2(ctx, k)
		if err != nil {
			return nil, err
		}
		if !current.found {
			return nil, ErrNotFound
		}
		return current.value, c.observe(ctx, k, current, false)
	}
	c.markChecked(ctx, k)
	return value, nil
}

func (c *Collection[T]) storeLoaded(ctx context.Context, k Key, value T, previous uint64, silent bool) (bool, error) {
	if loadedKey, err := c.keyOf(value); err != nil || loadedKey != k {
		return false, errors.Join(err, fmt.Errorf("source returned %s/%s for %s/%s", loadedKey.Scope, loadedKey.ID, k.Scope, k.ID))
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	out, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: previous, silent: silent})
	if err != nil || !out.ok {
		return out.ok, err
	}
	c.rankWritten(k, value)
	if silent {
		c.reschedule(k)
		return true, nil
	}
	err = c.observe(ctx, k, stored[T]{value: value, revision: out.revision, size: out.size, found: true}, true)
	c.reschedule(k)
	return true, err
}

// Refresh re-reads keys from the source: a changed record is stored, a gone
// one deleted, and an unchanged one left as it is, so listeners and the
// changelog hear only real changes. It requires Options.Source.
func (c *Collection[T]) Refresh(ctx context.Context, keys ...Key) error {
	if !c.readsThrough() {
		return fmt.Errorf("collection %s: Refresh requires a Source", c.opts.Namespace)
	}
	var errs []error
	for _, k := range keys {
		errs = append(errs, c.refreshFromSource(ctx, k, LoadRefresh))
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) refreshFromSource(ctx context.Context, k Key, reason LoadReason) error {
	ctx = context.WithValue(ctx, loadReasonKey{}, reason)
	_, err := c.source.sharedLoad(ctx, fmt.Sprintf("refresh:%d:%s", reason, c.key("r", k)), func() (any, error) {
		return nil, c.retry(ctx, k, func() (bool, error) {
			written, err := c.readRefreshed(ctx, k, reason)
			if errors.Is(err, ErrMoved) {
				return true, nil
			}
			return written || reason == LoadScheduled, err
		})
	})
	return err
}

func (c *Collection[T]) readRefreshed(ctx context.Context, k Key, reason LoadReason) (bool, error) {
	previous, err := c.revisionL2(ctx, k)
	if err != nil {
		return false, err
	}
	value, err := c.source.read(ctx, k)
	if errors.Is(err, ErrNotFound) {
		return c.deleteRefreshed(ctx, k, previous, reason == LoadRefresh)
	}
	if err != nil {
		return false, fmt.Errorf("collection %s: refresh %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	current, err := c.readL2(ctx, k)
	if err != nil {
		return false, err
	}
	unchanged, err := c.sameValue(current.value, value)
	if err != nil {
		return false, err
	}
	unchanged = current.found && unchanged
	if unchanged && reason != LoadRefresh {
		c.reschedule(k)
		c.markChecked(ctx, k)
		return true, nil
	}
	ok, err := c.storeLoaded(ctx, k, value, previous, unchanged)
	if err != nil || !ok {
		return ok, err
	}
	c.markChecked(ctx, k)
	return true, nil
}

func (c *Collection[T]) deleteRefreshed(ctx context.Context, k Key, previous uint64, fenceAbsent bool) (bool, error) {
	current, err := c.readL2(ctx, k)
	if err != nil {
		return false, err
	}
	if !current.found && !fenceAbsent && !c.opts.Prewarm.All {
		return true, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	silent := !current.found && !c.opts.Prewarm.All
	out, err := c.writeL2(ctx, mutation[T]{key: k, previous: previous, silent: silent})
	if err != nil || !out.ok {
		return out.ok, err
	}
	return true, c.observe(ctx, k, stored[T]{}, true)
}

// heldEntry is the entry this process serves for k, and the tier holding it:
// L0's, else L1's.
func (c *Collection[T]) heldEntry(ctx context.Context, k Key) (*entry[T], tier, bool) {
	if c.opts.Prewarm.enabled() {
		stop := measure(ctx, "cache.l0")
		e, ok := c.l0Get(k)
		stop()
		if ok {
			return e, tierL0, true
		}
	}
	defer measure(ctx, "cache.l1")()
	if e, err := c.values.Get(ctx, c.key("r", k)); err == nil {
		return e, tierL1, true
	}
	return nil, tierMiss, false
}

type compareValue struct{ residentOnly bool }

// holdsValue compares value's encoding with what the collection already has.
// Warm admission checks only resident values so it still loads cold rows.
func (c *Collection[T]) holdsValue(ctx context.Context, k Key, value T, opts compareValue) (bool, error) {
	var current T
	cached, _, ok := c.heldEntry(ctx, k)
	if ok && !cached.stale {
		current = cached.value
	} else {
		if opts.residentOnly {
			return false, nil
		}
		record, err := c.readL2(ctx, k)
		if err != nil || !record.found {
			return false, err
		}
		current = record.value
	}
	return c.sameValue(current, value)
}

func (c *Collection[T]) sameValue(current, value T) (bool, error) {
	if c.opts.Equal != nil {
		return c.opts.Equal(current, value), nil
	}
	held, err := c.codec.Encode(current)
	if err != nil {
		return false, err
	}
	next, err := c.codec.Encode(value)
	if err != nil {
		return false, err
	}
	return bytes.Equal(held, next), nil
}

// refreshAhead schedules a background Refresh of k, served as value, once it
// is due: past its interval since the source last returned it, or at once
// when this process never read it from the source. An immutable record (a
// zero interval) and a record the refresh scheduler owns are left alone; the
// caller keeps the value it already read.
func (c *Collection[T]) refreshAhead(k Key, value T) {
	if !c.readsThrough() || c.source.ctx.Err() != nil || c.scheduled(k) {
		return
	}
	s, now := c.source, c.now()
	state := s.state(k)
	state.mu.Lock()
	due := c.dueAfter(value, state.refreshState, now)
	if state.pending || due.IsZero() || now.Before(due) || now.Before(state.retryAt) {
		state.mu.Unlock()
		return
	}
	state.pending = true
	state.mu.Unlock()
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		err := c.refreshFromSource(s.ctx, k, LoadScheduled)
		var deferred *RefreshDeferred
		skipped := errors.As(err, &deferred)
		state.mu.Lock()
		state.pending = false
		if skipped {
			state.retryAt = c.now().Add(max(deferred.After, refreshRetry))
		} else if err != nil {
			state.retryAt = c.now().Add(refreshRetry)
		}
		state.mu.Unlock()
		if err != nil && !skipped && s.ctx.Err() == nil {
			c.opts.OnError(err)
		}
	}()
}
