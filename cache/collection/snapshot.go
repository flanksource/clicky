package collection

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/codec"
)

// SnapshotPolicy persists each loaded scope's index to L2, with the changelog
// cursor it reflects, so a process loading the scope replays the changes
// after it instead of reading every record. A snapshot is written after a
// rebuild, after Every changes or Interval with changes, and on Close, by
// whichever process holds the scope's writer lease.
type SnapshotPolicy struct {
	Every    int
	Interval time.Duration
	// Lease bounds one snapshot write; the default is 30 seconds.
	Lease time.Duration
}

func (p SnapshotPolicy) enabled() bool { return p.Every > 0 || p.Interval > 0 }

func (p SnapshotPolicy) validate() error {
	if p.Every < 0 || p.Interval < 0 || p.Lease < 0 {
		return fmt.Errorf("collection: snapshot every, interval and lease cannot be negative")
	}
	return nil
}

func (p SnapshotPolicy) lease() time.Duration {
	if p.Lease > 0 {
		return p.Lease
	}
	return 30 * time.Second
}

// snapshot is a scope's index as L2 keeps it. Schema is the index set's hash:
// a snapshot written under other index declarations is rebuilt, not read.
type snapshot struct {
	Schema  string            `json:"schema"`
	Cursor  string            `json:"cursor"`
	Members map[string]member `json:"members"`
}

func (c *Collection[T]) snapshotKey(scope, suffix string) string {
	return "{" + c.opts.Namespace + "}:idx:" + url.QueryEscape(scope) + suffix
}

func snapshotCodec() (codec.JSON[snapshot], error) {
	zstd, err := codec.NewZstd(maxDecodedPayload)
	return codec.JSON[snapshot]{Filter: zstd}, err
}

// readSnapshot returns the scope's snapshot when one exists under this index
// schema.
func (c *Collection[T]) readSnapshot(ctx context.Context, scope string) (snapshot, bool, error) {
	raw, err := c.store.Get(ctx, c.snapshotKey(scope, ""))
	if errors.Is(err, cache.ErrKeyNotFound) {
		return snapshot{}, false, nil
	}
	if err != nil {
		return snapshot{}, false, fmt.Errorf("collection %s: read snapshot of %q: %w", c.opts.Namespace, scope, err)
	}
	snapshots, err := snapshotCodec()
	if err != nil {
		return snapshot{}, false, err
	}
	snap, err := snapshots.Decode(raw)
	if err != nil {
		return snapshot{}, false, fmt.Errorf("collection %s: decode snapshot of %q: %w", c.opts.Namespace, scope, err)
	}
	return snap, snap.Schema == c.indexes.hash, nil
}

// persistSnapshot writes a loaded scope's index under the writer lease,
// unless L2 already holds one at or past this process's cursor.
func (c *Collection[T]) persistSnapshot(ctx context.Context, scope string) error {
	if c.writeBack != nil {
		// The index holds local writes; none may reach a snapshot before L2.
		if err := c.writeBack.Flush(ctx); err != nil {
			return fmt.Errorf("collection %s: flush before snapshot of %q: %w", c.opts.Namespace, scope, err)
		}
	}
	st := c.scope(scope)
	cursor := c.follower.position()
	st.mu.RLock()
	if !st.loaded {
		st.mu.RUnlock()
		return nil
	}
	snap := snapshot{Schema: c.indexes.hash, Cursor: cursor, Members: make(map[string]member, len(st.members))}
	for id, m := range st.members {
		snap.Members[id] = m
	}
	persisted := st.changed
	st.mu.RUnlock()
	// A write indexed before this copy was queued before it, so an empty queue
	// now means the copy holds nothing L2 has not accepted. Otherwise a failed
	// flush could leave a snapshot that omits what L2 still holds.
	if c.writeBack != nil && c.writeBack.Pending() > 0 {
		return nil
	}
	release, held, err := c.takeLease(ctx, c.snapshotKey(scope, ":writer"))
	if err != nil || !held {
		return err
	}
	defer release()
	if err := c.publishSnapshot(ctx, scope, snap); err != nil {
		return err
	}
	st.mu.Lock()
	st.changed = max(0, st.changed-persisted)
	st.mu.Unlock()
	return nil
}

func (c *Collection[T]) publishSnapshot(ctx context.Context, scope string, snap snapshot) error {
	cursorKey := c.snapshotKey(scope, ":cursor")
	stored, err := c.store.Get(ctx, cursorKey)
	guard := cache.Guard{Key: cursorKey, Value: stored}
	switch {
	case errors.Is(err, cache.ErrKeyNotFound):
		guard.Value = nil
	case err != nil:
		return fmt.Errorf("collection %s: read snapshot cursor of %q: %w", c.opts.Namespace, scope, err)
	default:
		_, compatible, err := c.readSnapshot(ctx, scope)
		if err != nil {
			return err
		}
		past, err := cursorAtOrPast(string(stored), snap.Cursor)
		if err != nil {
			return err
		}
		// A snapshot under other index declarations is replaced whatever its cursor.
		if past && compatible {
			return nil
		}
	}
	snapshots, err := snapshotCodec()
	if err != nil {
		return err
	}
	payload, err := snapshots.Encode(snap)
	if err != nil {
		return fmt.Errorf("collection %s: encode snapshot of %q: %w", c.opts.Namespace, scope, err)
	}
	writes := []cache.Write{
		{Key: c.snapshotKey(scope, ""), Value: payload, TTL: c.opts.TTL},
		{Key: cursorKey, Value: []byte(snap.Cursor), TTL: c.opts.TTL},
	}
	if _, err := c.store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{guard}, Writes: writes}); err != nil {
		return fmt.Errorf("collection %s: write snapshot of %q: %w", c.opts.Namespace, scope, err)
	}
	return nil
}

// takeLease claims key for one snapshot write; held is false when another
// process holds it. release frees it only while this process still holds it.
func (c *Collection[T]) takeLease(ctx context.Context, key string) (func(), bool, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, false, err
	}
	token := []byte(hex.EncodeToString(raw[:]))
	ok, err := c.store.Apply(ctx, cache.ConditionalBatch{Guards: []cache.Guard{{Key: key}},
		Writes: []cache.Write{{Key: key, Value: token, TTL: c.opts.Snapshot.lease()}}})
	if err != nil || !ok {
		return nil, false, err
	}
	release := func() {
		_, err := c.store.Apply(context.WithoutCancel(ctx), cache.ConditionalBatch{Guards: []cache.Guard{{Key: key, Value: token}},
			Writes: []cache.Write{{Key: key, Delete: true}}})
		if err != nil {
			c.opts.OnError(fmt.Errorf("collection %s: release snapshot lease %s: %w", c.opts.Namespace, key, err))
		}
	}
	return release, true, nil
}

// cursorAtOrPast reports whether the stored snapshot cursor already covers
// cursor. Cursors are "<major>-<minor>" (cache.ChangeRead); the empty cursor
// (an empty changelog) precedes every other.
func cursorAtOrPast(stored, cursor string) (bool, error) {
	if cursor == "" {
		return true, nil
	}
	if stored == "" {
		return false, nil
	}
	s, err := parseCursor(stored)
	if err != nil {
		return false, err
	}
	c, err := parseCursor(cursor)
	if err != nil {
		return false, err
	}
	return s[0] > c[0] || (s[0] == c[0] && s[1] >= c[1]), nil
}

func parseCursor(cursor string) ([2]uint64, error) {
	head, tail, ok := strings.Cut(cursor, "-")
	major, err1 := strconv.ParseUint(head, 10, 64)
	minor, err2 := strconv.ParseUint(tail, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		return [2]uint64{}, fmt.Errorf("collection: changelog cursor %q is not <major>-<minor>", cursor)
	}
	return [2]uint64{major, minor}, nil
}

// persistDue writes the snapshots of the loaded scopes whose changes reached
// the policy's cadence.
func (c *Collection[T]) persistDue(ctx context.Context, sinceLast time.Duration) error {
	policy := c.opts.Snapshot
	if !policy.enabled() {
		return nil
	}
	var errs []error
	for _, scope := range c.loadedScopes() {
		st := c.scope(scope)
		st.mu.RLock()
		changed := st.changed
		st.mu.RUnlock()
		if (policy.Every > 0 && changed >= policy.Every) || (policy.Interval > 0 && changed > 0 && sinceLast >= policy.Interval) {
			errs = append(errs, c.persistSnapshot(ctx, scope))
		}
	}
	return errors.Join(errs...)
}
