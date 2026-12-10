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

// sourcing is a collection's read-through state: deduplicated loads, when each
// record was last read from the source, and the background refreshes that
// RefreshAfter schedules.
type sourcing[T any] struct {
	read    Source[T]
	after   time.Duration
	loads   singleflight.Group
	locks   keyedLocks
	fetched sync.Map
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	closed  bool
	running sync.WaitGroup
}

func newSourcing[T any](read Source[T], after time.Duration) *sourcing[T] {
	if read == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &sourcing[T]{read: read, after: after, ctx: ctx, cancel: cancel}
}

func (s *sourcing[T]) stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.running.Wait()
}

// detached is a context for a shared source read: it keeps ctx's values but
// not its cancellation, so one caller giving up cannot fail the readers
// sharing the read; closing the collection still cancels it.
func (s *sourcing[T]) detached(ctx context.Context) (context.Context, context.CancelFunc) {
	shared, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(s.ctx, cancel)
	return shared, func() { stop(); cancel() }
}

// markFetched records that the source just served k; it is only read by
// refresh-ahead, so nothing is kept without a RefreshAfter.
func (s *sourcing[T]) markFetched(l1Key string) {
	if s.after > 0 {
		s.fetched.Store(l1Key, time.Now())
	}
}

// keyedLocks serializes work per key, with waits that honour cancellation.
type keyedLocks struct {
	mu    sync.Mutex
	locks map[string]*keyedLock
}

type keyedLock struct {
	held chan struct{}
	refs int
}

func (l *keyedLocks) lock(ctx context.Context, key string) (func(), error) {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[string]*keyedLock{}
	}
	entry := l.locks[key]
	if entry == nil {
		entry = &keyedLock{held: make(chan struct{}, 1)}
		l.locks[key] = entry
	}
	entry.refs++
	l.mu.Unlock()
	drop := func() {
		l.mu.Lock()
		if entry.refs--; entry.refs == 0 {
			delete(l.locks, key)
		}
		l.mu.Unlock()
	}
	select {
	case entry.held <- struct{}{}:
		return func() { <-entry.held; drop() }, nil
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
}

// shared runs fn once however many callers ask for key together, on a context
// that outlives any one caller; a caller that gives up stops waiting.
func shared[T, R any](ctx context.Context, c *sourcing[T], key string, fn func(ctx context.Context) (R, error)) (R, error) {
	done := c.loads.DoChan(key, func() (any, error) {
		sharedCtx, cancel := c.detached(ctx)
		defer cancel()
		result, err := fn(sharedCtx)
		return result, err
	})
	select {
	case res := <-done:
		result, _ := res.Val.(R)
		return result, res.Err
	case <-ctx.Done():
		var zero R
		return zero, ctx.Err()
	}
}

// load reads k from the source and stores it, once however many readers miss
// it together. A record another process or an earlier read stored while this
// one waited is returned as it is.
func (c *Collection[T]) load(ctx context.Context, k Key) (T, error) {
	loaded, err := shared(ctx, c.source, c.key("r", k), func(ctx context.Context) (T, error) {
		var zero T
		unlock, err := c.source.locks.lock(ctx, c.key("r", k))
		if err != nil {
			return zero, err
		}
		defer unlock()
		record, err := c.readL2(ctx, k)
		if err != nil {
			return zero, err
		}
		if record.found {
			return record.value, c.observe(ctx, k, record, false)
		}
		value, err := c.source.read(ctx, k)
		if err != nil {
			return zero, err
		}
		return value, c.storeLoaded(ctx, k, value)
	})
	if err != nil {
		var zero T
		if errors.Is(err, ErrNotFound) {
			return zero, fmt.Errorf("%w: %s/%s", ErrNotFound, k.Scope, k.ID)
		}
		return zero, fmt.Errorf("collection %s: load %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	return loaded, nil
}

func (c *Collection[T]) storeLoaded(ctx context.Context, k Key, value T) error {
	if loadedKey, err := c.keyOf(value); err != nil || loadedKey != k {
		return errors.Join(err, fmt.Errorf("source returned %s/%s for %s/%s", loadedKey.Scope, loadedKey.ID, k.Scope, k.ID))
	}
	if err := c.Put(ctx, value); err != nil {
		return err
	}
	c.source.markFetched(c.key("r", k))
	return nil
}

// Refresh re-reads keys from the source: a changed record is stored, a gone
// one deleted, and an unchanged one left as it is, so listeners and the
// changelog hear only real changes. It requires Options.Source.
func (c *Collection[T]) Refresh(ctx context.Context, keys ...Key) error {
	if c.source == nil {
		return fmt.Errorf("collection %s: Refresh requires a Source", c.opts.Namespace)
	}
	var errs []error
	for _, k := range keys {
		errs = append(errs, c.refreshFromSource(ctx, k))
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) refreshFromSource(ctx context.Context, k Key) error {
	l1Key := c.key("r", k)
	_, err := shared(ctx, c.source, "refresh:"+l1Key, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, c.refreshLocked(ctx, k)
	})
	return err
}

func (c *Collection[T]) refreshLocked(ctx context.Context, k Key) error {
	l1Key := c.key("r", k)
	unlock, err := c.source.locks.lock(ctx, l1Key)
	if err != nil {
		return err
	}
	defer unlock()
	value, err := c.source.read(ctx, k)
	if errors.Is(err, ErrNotFound) {
		c.source.fetched.Delete(l1Key)
		return c.Delete(ctx, k)
	}
	if err != nil {
		return fmt.Errorf("collection %s: refresh %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	current, err := c.readL2(ctx, k)
	if err != nil {
		return err
	}
	if current.found {
		unchanged, err := c.sameValue(current.value, value)
		if err != nil {
			return err
		}
		if unchanged {
			// L1 and the index may have lost the record while L2 kept it.
			c.source.markFetched(l1Key)
			return c.observe(ctx, k, current, false)
		}
	}
	return c.storeLoaded(ctx, k, value)
}

// sameValue compares two values by their encoding.
func (c *Collection[T]) sameValue(a, b T) (bool, error) {
	left, err := c.codec.Encode(a)
	if err != nil {
		return false, err
	}
	right, err := c.codec.Encode(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(left, right), nil
}

// refreshAhead schedules a background Refresh of k when RefreshAfter has
// passed since the source last served it, or the source never has in this
// process; the caller keeps the value it already read.
func (c *Collection[T]) refreshAhead(k Key) {
	s := c.source
	if s == nil || s.after <= 0 {
		return
	}
	l1Key := c.key("r", k)
	now := time.Now()
	// Claim the window atomically so concurrent readers schedule one refresh.
	for {
		at, ok := s.fetched.Load(l1Key)
		if !ok {
			if _, raced := s.fetched.LoadOrStore(l1Key, now); !raced {
				break
			}
			continue
		}
		if now.Sub(at.(time.Time)) < s.after {
			return
		}
		if s.fetched.CompareAndSwap(l1Key, at, now) {
			break
		}
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.running.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.running.Done()
		if err := c.refreshFromSource(s.ctx, k); err != nil && s.ctx.Err() == nil {
			s.fetched.Delete(l1Key)
			c.opts.OnError(err)
		}
	}()
}
