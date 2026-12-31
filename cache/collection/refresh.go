package collection

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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

// Freshness sets a record's automatic source refresh interval. An interval
// of zero disables automatic refresh until the policy is evaluated again.
// Options.RefreshAfter applies to types without a Freshness policy.
type Freshness interface {
	RefreshAfter(RefreshContext) time.Duration
}

// RefreshContext describes the time of evaluation, the last explicit Touch,
// and the last successful source refresh in this process. The latter two
// timestamps are zero until a view or source refresh is known, respectively.
type RefreshContext struct {
	Now             time.Time
	LastAccessedAt  time.Time
	LastRefreshedAt time.Time
}

// RefreshDeferred asks the scheduler to retry after After without treating
// the skipped attempt as a source read or failure.
type RefreshDeferred struct{ After time.Duration }

func (d *RefreshDeferred) Error() string { return fmt.Sprintf("refresh deferred for %s", d.After) }

func (c *Collection[T]) interval(value T, state RefreshContext) time.Duration {
	if f, ok := any(value).(Freshness); ok {
		return f.RefreshAfter(state)
	}
	if f, ok := any(&value).(Freshness); ok {
		return f.RefreshAfter(state)
	}
	return c.opts.RefreshAfter
}

func implementsFreshness[T any]() bool {
	var zero T
	_, value := any(zero).(Freshness)
	_, pointer := any(&zero).(Freshness)
	return value || pointer
}

func (c *Collection[T]) dueAfter(value T, state refreshState, now time.Time) time.Time {
	interval := c.interval(value, state.at(now))
	if interval <= 0 {
		return time.Time{}
	}
	if !state.refreshed.IsZero() {
		return state.refreshed.Add(interval)
	}
	if !state.admitted.IsZero() {
		return state.admitted.Add(interval)
	}
	return now
}

func (c *Collection[T]) schedulesL0() bool {
	return c.source != nil && (c.source.many != nil || c.source.changed != nil) && (c.source.adaptive || c.opts.RefreshAfter > 0)
}

func (c *Collection[T]) admitRefresh(w *warmScope[T], k Key, e *entry[T], dueNow bool, now time.Time) time.Time {
	state := c.source.state(k)
	state.mu.Lock()
	defer state.mu.Unlock()
	if !dueNow && state.admitted.IsZero() {
		state.admitted = now
	}
	due := c.dueAfter(e.value, state.refreshState, now)
	if dueNow && !due.IsZero() {
		return now
	}
	if held, ok := w.entries[k.ID]; ok && held.revision == e.revision {
		return w.due.at[k.ID]
	}
	return due
}

// reschedule records a successful source read and schedules its next refresh.
func (c *Collection[T]) reschedule(k Key) {
	if !c.source.adaptive && c.opts.RefreshAfter <= 0 {
		return
	}
	now := c.now()
	state := c.source.state(k)
	state.mu.Lock()
	if now.After(state.refreshed) {
		state.refreshed = now
		state.retryAt = time.Time{}
	}
	state.mu.Unlock()
	if w := c.warmScopeOf(k.Scope); w != nil {
		w.mu.Lock()
		if e, held := w.entries[k.ID]; held {
			state.mu.Lock()
			w.due.set(k.ID, c.dueAfter(e.value, state.refreshState, now))
			state.mu.Unlock()
		}
		w.mu.Unlock()
	}
}

// scheduled reports whether the refresh scheduler owns k's refreshes.
func (c *Collection[T]) scheduled(k Key) bool {
	return c.source != nil && (c.source.many != nil || c.source.changed != nil) && c.inL0(k)
}

func (c *Collection[T]) refreshLeaseKey(scope string) string {
	return c.scopeKey("refresh", scope) + ":lease"
}

func (c *Collection[T]) watermarkKey(scope string) string {
	return c.scopeKey("refresh", scope) + ":watermark"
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
	if w == nil || !c.schedulesL0() {
		return nil
	}
	now := c.now()
	w.mu.Lock()
	ids := w.due.popDue(now)
	if c.source.adaptive {
		ids = slices.DeleteFunc(ids, func(id string) bool {
			state := c.source.state(Key{Scope: scope, ID: id})
			state.mu.Lock()
			defer state.mu.Unlock()
			return c.interval(w.entries[id].value, state.at(now)) <= 0
		})
	}
	w.mu.Unlock()
	if len(ids) == 0 {
		return nil
	}
	held, err := c.holdLease(ctx, c.refreshLeaseKey(scope))
	if err != nil || !held {
		c.postpone(w, scope, ids, now, refreshRetry)
		w.mu.Lock()
		w.refresh = RefreshReport{Due: len(ids), At: now, Skipped: err == nil}
		w.mu.Unlock()
		return err
	}
	s := c.source
	path, selective, full := s.costs.choose(len(ids), s.many != nil, s.changed != nil)
	finish := measureWithCounters(ctx, "collection.refresh")
	var changed int
	if path == PathFull {
		changed, err = c.refreshFull(ctx, scope, w)
	} else {
		changed, err = c.refreshSelective(ctx, scope, ids)
	}
	var deferred *RefreshDeferred
	skipped := errors.As(err, &deferred)
	if skipped {
		c.postpone(w, scope, ids, now, max(deferred.After, refreshRetry))
		err = c.releaseLeases(ctx, []string{scope})
	} else if err != nil {
		c.postpone(w, scope, ids, now, refreshRetry)
	}
	w.mu.Lock()
	w.refresh = RefreshReport{Mode: path, Selective: selective, Full: full, Due: len(ids), Changed: changed, At: now, Skipped: skipped}
	w.mu.Unlock()
	finish(map[string]int64{path: 1, "due": int64(len(ids)), "changed": int64(changed)})
	return err
}

// postpone puts ids back on the due queue after refreshRetry.
func (c *Collection[T]) postpone(w *warmScope[T], scope string, ids []string, now time.Time, delay time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, id := range ids {
		if _, held := w.entries[id]; held && !w.due.at[id].After(now) {
			state := c.source.state(Key{Scope: scope, ID: id})
			state.mu.Lock()
			state.retryAt = now.Add(delay)
			w.due.set(id, state.retryAt)
			state.mu.Unlock()
		}
	}
}

// refreshSelective re-reads ids with SourceMany, Batch at a time: a changed
// record is stored, an unchanged one rescheduled, an unreturned one deleted.
func (c *Collection[T]) refreshSelective(ctx context.Context, scope string, ids []string) (int, error) {
	ctx = context.WithValue(ctx, loadReasonKey{}, LoadScheduled)
	changed := 0
	for chunk := range slices.Chunk(ids, c.opts.Prewarm.Batch) {
		keys := make([]Key, len(chunk))
		for i, id := range chunk {
			keys[i] = Key{Scope: scope, ID: id}
		}
		revisions, err := c.revisionsL2(ctx, keys)
		if err != nil {
			return changed, err
		}
		previous := make(map[string]uint64, len(chunk))
		for i, id := range chunk {
			previous[id] = revisions[i]
		}
		started := c.now()
		rows, err := c.source.many(ctx, scope, chunk)
		c.source.costs.observeMany(c.now().Sub(started), len(chunk))
		if err != nil {
			return changed, fmt.Errorf("collection %s: refresh %q with SourceMany: %w", c.opts.Namespace, scope, err)
		}
		seen, n, err := c.applyRefreshed(ctx, scope, rows, previous)
		changed += n
		if err != nil {
			return changed, err
		}
		for _, id := range chunk {
			if !seen[id] {
				deleted, err := c.deleteRefreshed(ctx, Key{Scope: scope, ID: id}, previous[id], false)
				if err != nil && !errors.Is(err, ErrMoved) {
					return changed, err
				}
				if deleted {
					changed++
				} else {
					c.reschedule(Key{Scope: scope, ID: id})
				}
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
	rows, err := c.source.changed(context.WithValue(ctx, loadReasonKey{}, LoadScheduled), scope, since)
	c.source.costs.observeScan(c.now().Sub(started))
	if err != nil {
		return 0, fmt.Errorf("collection %s: refresh %q with SourceChanged: %w", c.opts.Namespace, scope, err)
	}
	seen, changed, err := c.applyRefreshed(ctx, scope, rows, nil)
	if err != nil {
		return changed, err
	}
	w.mu.Lock()
	var unchanged []string
	for id := range w.entries {
		if !seen[id] {
			unchanged = append(unchanged, id)
		}
	}
	w.mu.Unlock()
	for _, id := range unchanged {
		k := Key{Scope: scope, ID: id}
		c.reschedule(k)
		if err := c.markChecked(ctx, k); err != nil {
			return changed, err
		}
	}
	return changed, c.writeWatermark(ctx, scope, watermark{At: started.UnixMilli(), Seed: mark.Seed})
}

// applyRefreshed stores the rows that changed, in guarded batches, and
// reschedules the rest, returning the ids it saw and how many changed.
func (c *Collection[T]) applyRefreshed(ctx context.Context, scope string, rows []T, previous map[string]uint64) (map[string]bool, int, error) {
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
		if _, requested := previous[k.ID]; previous != nil && !requested {
			return seen, 0, fmt.Errorf("collection %s: source returned unrequested %s/%s", c.opts.Namespace, k.Scope, k.ID)
		}
		seen[k.ID] = true
		unchanged, err := c.holdsValue(ctx, k, row, compareValue{})
		if err != nil {
			return seen, 0, err
		}
		if unchanged {
			continue
		}
		changed = append(changed, row)
	}
	if err := ctx.Err(); err != nil {
		return seen, 0, err
	}
	skipped := make(map[Key]bool)
	written, err := c.putMany(ctx, changed, batchOptions{skipMoved: true, previous: previous, skipped: skipped})
	if err != nil {
		return seen, written, err
	}
	for id := range seen {
		k := Key{Scope: scope, ID: id}
		c.reschedule(k)
		if !skipped[k] {
			if err := c.markChecked(ctx, k); err != nil {
				return seen, written, err
			}
		}
	}
	return seen, written, nil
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
	var errs []error
	for _, scope := range scopes {
		errs = append(errs, c.releaseLease(ctx, c.refreshLeaseKey(scope)))
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) releaseLease(ctx context.Context, key string) error {
	_, err := c.opts.Store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{{Key: key, Value: []byte(c.loops.token)}},
		Writes: []cache.Write{{Key: key, Delete: true}}})
	return err
}

func leaseToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
