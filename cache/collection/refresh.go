package collection

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache"
)

const (
	// refreshTick paces the refresh scheduler's look at the due queues.
	refreshTick = 250 * time.Millisecond
	// refreshLease is how long a process holds a scope's refresh lease
	// without renewing it.
	refreshLease = 30 * time.Second
	// refreshRetry postpones the due records of a scope another process
	// refreshes, or whose refresh failed.
	refreshRetry = time.Second
)

// Freshness is implemented by a record type whose records decide how long
// each may be served before it is re-read from its source: RefreshAfter is
// asked when the record is stored, and 0 marks it immutable (never
// refreshed, only expired). Options.RefreshAfter is the interval of a type
// that does not implement it.
type Freshness interface {
	RefreshAfter(now time.Time) time.Duration
}

// interval is how long value may be served from when it is stored at now.
func (c *Collection[T]) interval(value T, now time.Time) time.Duration {
	if f, ok := any(value).(Freshness); ok {
		return f.RefreshAfter(now)
	}
	if f, ok := any(&value).(Freshness); ok {
		return f.RefreshAfter(now)
	}
	return c.opts.RefreshAfter
}

func implementsFreshness[T any]() bool {
	var zero T
	_, value := any(zero).(Freshness)
	_, pointer := any(&zero).(Freshness)
	return value || pointer
}

// dueAfter is when value, stored at now, is due for a refresh; zero when it
// is immutable or the collection has no source to refresh it from.
func (c *Collection[T]) dueAfter(value T, now time.Time) time.Time {
	if c.source == nil {
		return time.Time{}
	}
	if d := c.interval(value, now); d > 0 {
		return now.Add(d)
	}
	return time.Time{}
}

// reschedule moves an unchanged L0 record's refresh to its next interval.
func (c *Collection[T]) reschedule(k Key, value T) {
	if w := c.warmScopeOf(k.Scope); w != nil {
		w.mu.Lock()
		if _, held := w.entries[k.ID]; held {
			w.due.set(k.ID, c.dueAfter(value, c.now()))
		}
		w.mu.Unlock()
	}
}

// scheduled reports whether the refresh scheduler owns k's refreshes.
func (c *Collection[T]) scheduled(k Key) bool {
	return c.source != nil && (c.source.many != nil || c.source.changed != nil) && c.inL0(k)
}

func (c *Collection[T]) refreshLeaseKey(scope string) string {
	return "{" + c.opts.Namespace + "}:refresh:" + url.QueryEscape(scope) + ":lease"
}

func (c *Collection[T]) watermarkKey(scope string) string {
	return "{" + c.opts.Namespace + "}:refresh:" + url.QueryEscape(scope) + ":watermark"
}

// refreshLoop runs the scopes' due refreshes until the collection closes.
func (c *Collection[T]) refreshLoop(ctx context.Context) {
	ticker := time.NewTicker(refreshTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		for _, scope := range c.warmScopes() {
			if err := errors.Join(c.refreshDue(ctx, scope), c.adaptWarm(ctx, scope)); err != nil && ctx.Err() == nil {
				c.opts.OnError(err)
			}
		}
	}
}

// refreshDue re-reads the scope's due L0 records, when this process holds
// the scope's refresh lease, by the cheaper of a selective read of the due
// ids and a full scan of what changed since the last one.
func (c *Collection[T]) refreshDue(ctx context.Context, scope string) error {
	w := c.warmScopeOf(scope)
	if w == nil {
		return nil
	}
	now := c.now()
	w.mu.Lock()
	ids := w.due.popDue(now)
	w.mu.Unlock()
	if len(ids) == 0 {
		return nil
	}
	held, err := c.holdLease(ctx, c.refreshLeaseKey(scope))
	if err != nil || !held {
		c.postpone(w, ids, now)
		w.mu.Lock()
		w.refresh = RefreshReport{Due: len(ids), At: now, Skipped: err == nil}
		w.mu.Unlock()
		return err
	}
	s := c.source
	path, selective, full := s.costs.choose(len(ids), s.many != nil, s.changed != nil)
	started := c.now()
	var changed int
	if path == PathFull {
		changed, err = c.refreshFull(ctx, scope, w)
	} else {
		changed, err = c.refreshSelective(ctx, scope, ids)
	}
	if err != nil {
		c.postpone(w, ids, now)
	}
	w.mu.Lock()
	w.refresh = RefreshReport{Mode: path, Selective: selective, Full: full, Due: len(ids), Changed: changed, At: now}
	w.mu.Unlock()
	c.addTiming(ctx, "refresh", c.now().Sub(started), map[string]int64{path: 1, "due": int64(len(ids)), "changed": int64(changed)})
	return err
}

// postpone puts ids back on the due queue after refreshRetry.
func (c *Collection[T]) postpone(w *warmScope[T], ids []string, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, id := range ids {
		if _, held := w.entries[id]; held {
			w.due.set(id, now.Add(refreshRetry))
		}
	}
}

// refreshSelective re-reads ids with SourceMany, Batch at a time: a changed
// record is stored, an unchanged one rescheduled, an unreturned one deleted.
func (c *Collection[T]) refreshSelective(ctx context.Context, scope string, ids []string) (int, error) {
	changed := 0
	for chunk := range slices.Chunk(ids, c.opts.Prewarm.Batch) {
		started := c.now()
		rows, err := c.source.many(ctx, scope, chunk)
		c.source.costs.observeMany(c.now().Sub(started), len(chunk))
		if err != nil {
			return changed, fmt.Errorf("collection %s: refresh %q with SourceMany: %w", c.opts.Namespace, scope, err)
		}
		seen, n, err := c.applyRefreshed(ctx, scope, rows)
		changed += n
		if err != nil {
			return changed, err
		}
		for _, id := range chunk {
			if !seen[id] {
				if err := c.Delete(ctx, Key{Scope: scope, ID: id}); err != nil {
					return changed, err
				}
				changed++
			}
		}
	}
	return changed, nil
}

// refreshFull scans what changed since the scope's watermark with
// SourceChanged, stores the changed records, and reschedules every other L0
// record: the scan proves it unchanged. The watermark moves to the scan's
// start and keeps the seed coverage it recorded: a refresh proves no window.
func (c *Collection[T]) refreshFull(ctx context.Context, scope string, w *warmScope[T]) (int, error) {
	mark, since, err := c.refreshSince(ctx, scope)
	if err != nil {
		return 0, err
	}
	started := c.now()
	rows, err := c.source.changed(ctx, scope, since)
	c.source.costs.observeScan(c.now().Sub(started))
	if err != nil {
		return 0, fmt.Errorf("collection %s: refresh %q with SourceChanged: %w", c.opts.Namespace, scope, err)
	}
	seen, changed, err := c.applyRefreshed(ctx, scope, rows)
	if err != nil {
		return changed, err
	}
	now := c.now()
	w.mu.Lock()
	for id, e := range w.entries {
		if !seen[id] {
			w.due.set(id, c.dueAfter(e.value, now))
		}
	}
	w.mu.Unlock()
	return changed, c.writeWatermark(ctx, scope, watermark{At: started.UnixMilli(), Seed: mark.Seed})
}

// applyRefreshed stores the rows that changed, in guarded batches, and
// reschedules the rest, returning the ids it saw and how many changed.
func (c *Collection[T]) applyRefreshed(ctx context.Context, scope string, rows []T) (map[string]bool, int, error) {
	seen := make(map[string]bool, len(rows))
	var changed []T
	for _, row := range rows {
		k, err := c.keyOf(row)
		if err != nil {
			return seen, 0, err
		}
		switch {
		case k.Scope != scope:
			return seen, 0, fmt.Errorf("collection %s: source returned %s/%s while refreshing %q", c.opts.Namespace, k.Scope, k.ID, scope)
		case seen[k.ID]:
			return seen, 0, fmt.Errorf("collection %s: source returned %s/%s twice while refreshing %q", c.opts.Namespace, k.Scope, k.ID, scope)
		}
		seen[k.ID] = true
		unchanged, err := c.holdsValue(ctx, k, row)
		if err != nil {
			return seen, 0, err
		}
		if unchanged {
			c.reschedule(k, row)
			continue
		}
		changed = append(changed, row)
	}
	return seen, len(changed), c.putMany(ctx, changed)
}

// holdLease renews this process's lease on key, or takes it when no process
// holds it; false when another process does.
func (c *Collection[T]) holdLease(ctx context.Context, key string) (bool, error) {
	token := []byte(c.loops.token)
	for _, guard := range []cache.Guard{{Key: key, Value: token}, {Key: key}} {
		ok, err := c.opts.Store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{guard},
			Writes: []cache.Write{{Key: key, Value: token, TTL: refreshLease}}})
		if err != nil {
			return false, fmt.Errorf("collection %s: refresh lease %s: %w", c.opts.Namespace, key, err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// releaseLeases frees the refresh leases this process holds.
func (c *Collection[T]) releaseLeases(ctx context.Context, scopes []string) error {
	token := []byte(c.loops.token)
	var errs []error
	for _, scope := range scopes {
		key := c.refreshLeaseKey(scope)
		_, err := c.opts.Store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{{Key: key, Value: token}},
			Writes: []cache.Write{{Key: key, Delete: true}}})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func leaseToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
