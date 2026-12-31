package collection

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
)

const (
	loadLeaseTTL  = 30 * time.Second
	loadWaitFirst = 20 * time.Millisecond
	loadWaitMax   = 250 * time.Millisecond
	// A lease whose release takes longer is left to expire.
	loadReleaseTimeout = 2 * time.Second
)

// RefreshIfOlder re-reads each key whose record is absent, or was last confirmed
// against its source more than maxAge ago by any process sharing the store.
// Processes that ask together make one source read. It requires
// Options.ShareLoads.
func (c *Collection[T]) RefreshIfOlder(ctx context.Context, maxAge time.Duration, keys ...Key) error {
	if !c.readsThrough() || !c.opts.ShareLoads {
		return fmt.Errorf("collection %s: RefreshIfOlder requires a Source and ShareLoads", c.opts.Namespace)
	}
	var errs []error
	for _, k := range keys {
		errs = append(errs, c.refreshIfOlder(ctx, maxAge, k))
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) refreshIfOlder(ctx context.Context, maxAge time.Duration, k Key) error {
	asked := c.now()
	_, err := c.source.sharedLoad(ctx, fmt.Sprintf("older:%d:%s", maxAge, c.key("r", k)), func() (any, error) {
		return nil, c.leasedLoad(ctx, k, func(ctx context.Context) (bool, error) {
			checked, err := c.checkedAt(ctx, k)
			// A check that finished while this caller waited is always recent enough.
			if err != nil || checked.IsZero() || (checked.Before(asked) && asked.Sub(checked) >= maxAge) {
				return false, err
			}
			current, err := c.readL2(ctx, k)
			if err != nil || !current.found {
				return false, err
			}
			// A silent revalidation moves the revision only: not a change to announce.
			if same, err := c.holdsValue(ctx, k, current.value, compareValue{residentOnly: true}); same || err != nil {
				return err == nil, err
			}
			return true, c.observe(ctx, k, current, false)
		}, func(ctx context.Context) error { return c.refreshFromSource(ctx, k, LoadRefresh) })
	})
	return err
}

// leasedLoad runs load in the one process that holds k's load lease. The others
// wait until done reports the holder's result, or until its lease is free.
func (c *Collection[T]) leasedLoad(ctx context.Context, k Key, done func(context.Context) (bool, error), load func(context.Context) error) error {
	token, err := leaseToken()
	if err != nil {
		return err
	}
	lease := c.key("load-lease", k)
	wait := loadWaitFirst
	for {
		if ok, err := done(ctx); ok || err != nil {
			return err
		}
		// Count acquisition time against the lease and leave time to release it.
		deadline := time.Now().Add(loadLeaseTTL - loadReleaseTimeout)
		held, err := c.opts.Store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{{Key: lease}},
			Writes: []cache.Write{{Key: lease, Value: []byte(token), TTL: loadLeaseTTL}}})
		if err != nil {
			return fmt.Errorf("collection %s: load lease %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
		}
		if held {
			bounded, cancel := context.WithDeadline(ctx, deadline)
			defer cancel()
			return c.loadHolding(bounded, lease, token, done, load)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
			wait = min(wait*2, loadWaitMax)
		}
	}
}

func (c *Collection[T]) loadHolding(ctx context.Context, lease, token string, done func(context.Context) (bool, error), load func(context.Context) error) error {
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadReleaseTimeout)
		defer cancel()
		_, err := c.opts.Store.Apply(release, cache.ConditionalBatch{
			Guards: []cache.Guard{{Key: lease, Value: []byte(token)}}, Writes: []cache.Write{{Key: lease, Delete: true}}})
		if err != nil {
			c.opts.OnError(fmt.Errorf("collection %s: release %s: %w", c.opts.Namespace, lease, err))
		}
	}()
	// The previous holder may have finished between done and taking the lease.
	if ok, err := done(ctx); ok || err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return load(ctx)
}

// A failed marker write costs a future refresh but leaves the loaded value valid.
func (c *Collection[T]) markChecked(ctx context.Context, keys ...Key) {
	if !c.opts.ShareLoads || len(keys) == 0 {
		return
	}
	at := []byte(strconv.FormatInt(c.now().UnixMilli(), 10))
	if len(keys) == 1 {
		k := keys[0]
		if err := c.opts.Store.Set(ctx, c.key("checked", k), at, c.opts.TTL); err != nil {
			c.opts.OnError(fmt.Errorf("collection %s: record check of %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err))
		}
		return
	}
	for chunk := range slices.Chunk(keys, recordsPerBatch) {
		writes := make([]cache.Write, len(chunk))
		for i, k := range chunk {
			writes[i] = cache.Write{Key: c.key("checked", k), Value: at, TTL: c.opts.TTL}
		}
		if err := cache.SetAll(ctx, c.opts.Store, writes); err != nil {
			c.opts.OnError(fmt.Errorf("collection %s: record %d checks in %q: %w", c.opts.Namespace, len(chunk), chunk[0].Scope, err))
			return
		}
	}
}

func (c *Collection[T]) checkedAt(ctx context.Context, k Key) (time.Time, error) {
	raw, err := c.opts.Store.Get(ctx, c.key("checked", k))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("collection %s: read check of %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	at, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("collection %s: check of %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	return time.UnixMilli(at), nil
}
