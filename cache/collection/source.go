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
	fetched sync.Map
	ctx     context.Context
	cancel  context.CancelFunc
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
	s.cancel()
	s.running.Wait()
}

// load reads k from the source and stores it, once however many readers miss
// it together.
func (c *Collection[T]) load(ctx context.Context, k Key) (T, error) {
	l1Key := c.key("r", k)
	loaded, err, _ := c.source.loads.Do(l1Key, func() (any, error) {
		value, err := c.source.read(ctx, k)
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
	c.source.fetched.Store(c.key("r", k), time.Now())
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
	_, err, _ := c.source.loads.Do("refresh:"+c.key("r", k), func() (any, error) {
		value, err := c.source.read(ctx, k)
		if errors.Is(err, ErrNotFound) {
			c.source.fetched.Delete(c.key("r", k))
			return nil, c.Delete(ctx, k)
		}
		if err != nil {
			return nil, fmt.Errorf("collection %s: refresh %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
		}
		unchanged, err := c.holdsValue(ctx, k, value)
		if err != nil || !unchanged {
			return nil, errors.Join(err, c.storeLoaded(ctx, k, value))
		}
		c.source.fetched.Store(c.key("r", k), time.Now())
		return nil, nil
	})
	return err
}

// holdsValue reports whether L1 already holds value for k, compared by its
// encoding.
func (c *Collection[T]) holdsValue(ctx context.Context, k Key, value T) (bool, error) {
	cached, err := c.values.Get(ctx, c.key("r", k))
	if err != nil || cached.stale.Load() {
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

// refreshAhead schedules a background Refresh of k when RefreshAfter has
// passed since the source last served it, or the source never has in this
// process; the caller keeps the value it already read.
func (c *Collection[T]) refreshAhead(k Key) {
	s := c.source
	if s == nil || s.after <= 0 || s.ctx.Err() != nil {
		return
	}
	l1Key := c.key("r", k)
	if at, ok := s.fetched.Load(l1Key); ok && time.Since(at.(time.Time)) < s.after {
		return
	}
	// Claim the window now so concurrent readers schedule one refresh.
	s.fetched.Store(l1Key, time.Now())
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		if err := c.refreshFromSource(s.ctx, k); err != nil && s.ctx.Err() == nil {
			s.fetched.Delete(l1Key)
			c.opts.OnError(err)
		}
	}()
}
