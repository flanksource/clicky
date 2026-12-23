package collection

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/flanksource/clicky/cache"
)

// SourceAll reads every record of scope from the system the collection
// caches. It populates a Prewarm.All scope the first time any process reads
// it, and Reconcile brings the scope to what it returns; other writes to the
// scope are lost to the next Reconcile.
type SourceAll[T any] func(ctx context.Context, scope string) ([]T, error)

// ReconcileReport is what a Reconcile did.
type ReconcileReport struct {
	// Records is how many the source returned.
	Records int `json:"records"`
	// Written is how many were new or changed, Deleted how many were gone.
	Written int `json:"written"`
	Deleted int `json:"deleted"`
}

const (
	leasePoll  = 50 * time.Millisecond
	leaseRenew = refreshLease / 3
)

// completeKey marks a scope SourceAll populated, possibly with no records. It
// expires no later than the first record written with it, so a scope whose
// records L2 reaped is populated again.
func (c *Collection[T]) completeKey(scope string) string {
	return c.scopeKey("refresh", scope) + ":complete"
}

func (c *Collection[T]) populateLeaseKey(scope string) string {
	return c.scopeKey("refresh", scope) + ":populate"
}

// Reconcile re-reads scope with SourceAll, stores the records that changed
// and deletes the ones it no longer returns, so every process and listener
// hears only real changes. When the source fails nothing changes. Concurrent
// calls run one after another across processes, each with its own read, so a
// source change made before the call is visible after it.
func (c *Collection[T]) Reconcile(ctx context.Context, scope string) (ReconcileReport, error) {
	if c.opts.SourceAll == nil {
		return ReconcileReport{}, fmt.Errorf("collection %s: Reconcile requires a SourceAll", c.opts.Namespace)
	}
	st, err := c.ensure(ctx, scope)
	if err != nil {
		return ReconcileReport{}, err
	}
	st.reconcile.Lock()
	defer st.reconcile.Unlock()
	var report ReconcileReport
	err = c.withPopulateLease(ctx, scope, nil, func(ctx context.Context) error {
		complete, err := c.isComplete(ctx, scope)
		if err != nil {
			return err
		}
		started := time.Now()
		rows, err := c.readAll(ctx, scope)
		if err != nil {
			return err
		}
		held, err := c.heldL2(ctx, scope)
		if err != nil {
			return err
		}
		changed := make([]T, 0, len(rows))
		for id, row := range rows {
			current, ok := held[id]
			delete(held, id)
			// Without the marker the held records may be about to expire.
			if ok && complete {
				same, err := c.sameValue(current.value, row)
				if err != nil {
					return err
				}
				if same {
					continue
				}
			}
			changed = append(changed, row)
		}
		report = ReconcileReport{Records: len(rows), Deleted: len(held)}
		if report.Written, err = c.putMany(ctx, changed, batchOptions{}); err != nil {
			return err
		}
		for id := range held {
			if err := c.Delete(ctx, Key{Scope: scope, ID: id}); err != nil {
				return err
			}
		}
		if complete {
			return nil
		}
		return c.markComplete(ctx, scope, started)
	})
	return report, err
}

// populate fills L2 with scope's records when no process has.
func (c *Collection[T]) populate(ctx context.Context, scope string) error {
	complete, err := c.isComplete(ctx, scope)
	if err != nil || complete {
		return err
	}
	populated := func(ctx context.Context) (bool, error) { return c.isComplete(ctx, scope) }
	return c.withPopulateLease(ctx, scope, populated, func(ctx context.Context) error {
		started := time.Now()
		rows, err := c.readAll(ctx, scope)
		if err != nil {
			return err
		}
		held, err := c.heldL2(ctx, scope)
		if err != nil {
			return err
		}
		values := make([]T, 0, len(rows))
		for id, row := range rows {
			delete(held, id)
			values = append(values, row)
		}
		if _, err := c.writeMany(ctx, values, batchOptions{}); err != nil {
			return err
		}
		for id := range held {
			if err := c.Delete(ctx, Key{Scope: scope, ID: id}); err != nil {
				return err
			}
		}
		return c.markComplete(ctx, scope, started)
	})
}

// readAll reads scope's records by id.
func (c *Collection[T]) readAll(ctx context.Context, scope string) (map[string]T, error) {
	stop := measure(ctx, "cache.source")
	rows, err := c.opts.SourceAll(ctx, scope)
	stop()
	if err != nil {
		return nil, fmt.Errorf("collection %s: read %q with SourceAll: %w", c.opts.Namespace, scope, err)
	}
	out := make(map[string]T, len(rows))
	for _, row := range rows {
		k, err := c.keyOf(row)
		if err != nil {
			return nil, err
		}
		if k.Scope != scope {
			return nil, fmt.Errorf("collection %s: SourceAll returned %s/%s for %q", c.opts.Namespace, k.Scope, k.ID, scope)
		}
		if _, twice := out[k.ID]; twice {
			return nil, fmt.Errorf("collection %s: SourceAll returned %s/%s twice", c.opts.Namespace, k.Scope, k.ID)
		}
		out[k.ID] = row
	}
	return out, nil
}

func (c *Collection[T]) heldL2(ctx context.Context, scope string) (map[string]stored[T], error) {
	ids, err := c.store.ZRevRange(ctx, c.membersKey(scope), 0, -1)
	if err != nil {
		return nil, fmt.Errorf("collection %s: list scope %q: %w", c.opts.Namespace, scope, err)
	}
	return c.readScope(ctx, scope, ids)
}

func (c *Collection[T]) isComplete(ctx context.Context, scope string) (bool, error) {
	_, err := c.store.Get(ctx, c.completeKey(scope))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("collection %s: read whether %q is populated: %w", c.opts.Namespace, scope, err)
	}
	return true, nil
}

func (c *Collection[T]) markComplete(ctx context.Context, scope string, started time.Time) error {
	ttl := c.opts.TTL - time.Since(started)
	if ttl <= 0 {
		return fmt.Errorf("collection %s: populating %q took longer than its TTL of %s", c.opts.Namespace, scope, c.opts.TTL)
	}
	if err := c.store.Set(ctx, c.completeKey(scope), []byte("1"), ttl); err != nil {
		return fmt.Errorf("collection %s: mark %q populated: %w", c.opts.Namespace, scope, err)
	}
	return nil
}

// withPopulateLease runs fn while this process holds scope's populate lease,
// renewing it, or returns once settled reports another holder did the work.
func (c *Collection[T]) withPopulateLease(ctx context.Context, scope string, settled func(context.Context) (bool, error), fn func(context.Context) error) error {
	key := c.populateLeaseKey(scope)
	for {
		held, err := c.holdLease(ctx, key)
		if err != nil {
			return err
		}
		if settled != nil {
			if done, err := settled(ctx); err != nil || done {
				if held {
					err = errors.Join(err, c.releaseLease(ctx, key))
				}
				return err
			}
		}
		if held {
			break
		}
		sleep(ctx, leasePoll)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	// Losing the lease only risks a second, identical read; see readAll.
	renewing, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(leaseRenew)
		defer ticker.Stop()
		for {
			select {
			case <-renewing.Done():
				return
			case <-ticker.C:
				if _, err := c.holdLease(renewing, key); err != nil && renewing.Err() == nil {
					c.opts.OnError(err)
				}
			}
		}
	}()
	err := fn(ctx)
	stop()
	<-done
	return errors.Join(err, c.releaseLease(context.WithoutCancel(ctx), key))
}
