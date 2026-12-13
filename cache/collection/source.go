package collection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Source reads a record's current state from the system the collection
// caches, such as a database. It returns ErrNotFound when the record is gone.
type Source[T any] func(ctx context.Context, k Key) (T, error)

// sourcing is a collection's read-through state: its sources, deduplicated
// loads, when each record read through Get is next due for a refresh, the
// background refreshes those schedule, and the measured source costs.
type sourcing[T any] struct {
	read    Source[T]
	many    SourceMany[T]
	changed SourceChanged[T]
	loads   singleflight.Group
	due     sync.Map
	costs   costs
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup
}

func newSourcing[T any](opts Options[T]) *sourcing[T] {
	if opts.Source == nil && opts.SourceMany == nil && opts.SourceChanged == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &sourcing[T]{read: opts.Source, many: opts.SourceMany, changed: opts.SourceChanged, ctx: ctx, cancel: cancel}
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

// load reads k from the source and stores it, once however many readers miss
// it together.
func (c *Collection[T]) load(ctx context.Context, k Key) (T, error) {
	l1Key := c.key("r", k)
	loaded, err, _ := c.source.loads.Do(l1Key, func() (any, error) {
		stop := measure(ctx, "cache.source")
		value, err := c.source.read(ctx, k)
		stop()
		if err != nil {
			return nil, err
		}
		if err := c.storeLoaded(ctx, k, value); err != nil {
			return nil, err
		}
		return value, nil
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

func (c *Collection[T]) storeLoaded(ctx context.Context, k Key, value T) error {
	if loadedKey, err := c.keyOf(value); err != nil || loadedKey != k {
		return errors.Join(err, fmt.Errorf("source returned %s/%s for %s/%s", loadedKey.Scope, loadedKey.ID, k.Scope, k.ID))
	}
	if err := c.Put(ctx, value); err != nil {
		return err
	}
	c.markFetched(k, value)
	return nil
}

// markFetched records that the source just returned value: it is due again
// after its interval, and never when it is immutable.
func (c *Collection[T]) markFetched(k Key, value T) {
	due := c.dueAfter(value, c.now())
	if due.IsZero() {
		c.source.due.Store(c.key("r", k), time.Time{})
		return
	}
	c.source.due.Store(c.key("r", k), due)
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
		errs = append(errs, c.refreshFromSource(ctx, k))
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) refreshFromSource(ctx context.Context, k Key) error {
	_, err, _ := c.source.loads.Do("refresh:"+c.key("r", k), func() (any, error) {
		value, err := c.source.read(ctx, k)
		if errors.Is(err, ErrNotFound) {
			c.source.due.Delete(c.key("r", k))
			return nil, c.Delete(ctx, k)
		}
		if err != nil {
			return nil, fmt.Errorf("collection %s: refresh %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
		}
		unchanged, err := c.holdsValue(ctx, k, value)
		if err != nil || !unchanged {
			return nil, errors.Join(err, c.storeLoaded(ctx, k, value))
		}
		c.markFetched(k, value)
		return nil, nil
	})
	return err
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

// holdsValue reports whether L0 or L1 already holds value for k, compared by
// its encoding.
func (c *Collection[T]) holdsValue(ctx context.Context, k Key, value T) (bool, error) {
	cached, _, ok := c.heldEntry(ctx, k)
	if !ok || cached.stale {
		return false, nil
	}
	held, err := c.codec.Encode(cached.value)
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
	s, l1Key, now := c.source, c.key("r", k), c.now()
	if due, ok := s.due.Load(l1Key); ok && (due.(time.Time).IsZero() || now.Before(due.(time.Time))) {
		return
	}
	interval := c.interval(value, now)
	if interval <= 0 {
		return
	}
	// Claim the interval now so concurrent readers schedule one refresh.
	s.due.Store(l1Key, now.Add(interval))
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		if err := c.refreshFromSource(s.ctx, k); err != nil && s.ctx.Err() == nil {
			s.due.Delete(l1Key)
			c.opts.OnError(err)
		}
	}()
}
