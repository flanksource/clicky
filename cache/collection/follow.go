package collection

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

const changePage = 256
const replicationWait = 5 * time.Second

// follower tails the collection's changelog from where it was at New, so
// this process sees every write other processes make after that.
type follower struct {
	mu     sync.Mutex
	cursor string
	// positioned is false until the tail was read once: an empty cursor is
	// then unknown, not the start of an empty changelog.
	positioned bool
	advanced   chan struct{}
	failure    error
	cancel     context.CancelFunc
	done       chan struct{}
}

func (f *follower) position() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cursor
}

func (f *follower) isPositioned() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.positioned
}

func (f *follower) advance(cursor string) {
	f.mu.Lock()
	f.cursor, f.positioned = cursor, true
	f.failure = nil
	if f.advanced != nil {
		close(f.advanced)
		f.advanced = nil
	}
	f.mu.Unlock()
}

func (f *follower) watchPosition() (string, <-chan struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.advanced == nil {
		f.advanced = make(chan struct{})
	}
	return f.cursor, f.advanced, f.failure
}

func (f *follower) fail(err error) {
	f.mu.Lock()
	if f.advanced != nil {
		close(f.advanced)
		f.advanced = nil
	}
	f.failure = err
	f.mu.Unlock()
}

// awaitReplication brings this process through the changes already committed
// before a caller reads its authorized partitions.
func (c *Collection[T]) awaitReplication(ctx context.Context, scopes []string) error {
	if !c.opts.Partitioned || len(scopes) == 0 {
		return nil
	}
	defer rpchttp.TrackUnmeasured(ctx, "cache.replication")()
	ctx, cancel := context.WithTimeout(ctx, replicationWait)
	defer cancel()
	tail, err := c.tail(ctx)
	if err != nil || tail == "" {
		return err
	}
	for {
		position, advanced, failure := c.follower.watchPosition()
		if atOrAfter(position, tail) {
			return nil
		}
		if failure != nil {
			return fmt.Errorf("collection %s: replication failed", c.opts.Namespace)
		}
		select {
		case <-advanced:
		case <-ctx.Done():
			return ctx.Err()
		case <-c.follower.done:
			return fmt.Errorf("collection %s: replication stopped", c.opts.Namespace)
		}
	}
}

func atOrAfter(position, tail string) bool {
	if position == tail {
		return true
	}
	pm, ps, _ := strings.Cut(position, "-")
	tm, ts, _ := strings.Cut(tail, "-")
	// The storage cursor's decimal components are canonical, without leading zeroes.
	switch {
	case len(pm) != len(tm):
		return len(pm) > len(tm)
	case pm != tm:
		return pm > tm
	case len(ps) != len(ts):
		return len(ps) > len(ts)
	default:
		return ps >= ts
	}
}

func (f *follower) stop() {
	f.cancel()
	<-f.done
}

// startFollower follows from the changelog's tail. A store that cannot answer
// now is reported to OnError and retried by follow, as any later failure is;
// only a caller that gave up is an error.
func startFollower[T any](ctx context.Context, c *Collection[T]) (*follower, error) {
	tail, err := c.tail(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		c.opts.OnError(err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	f := &follower{cursor: tail, positioned: err == nil, cancel: cancel, done: make(chan struct{})}
	c.follower = f
	go func() {
		defer close(f.done)
		c.follow(ctx, f)
	}()
	return f, nil
}

// tail is the changelog's last cursor, "" when it is empty: one read on a
// store that is a cache.ChangeTailer, else a pass over the whole log.
func (c *Collection[T]) tail(ctx context.Context) (string, error) {
	if tailer, ok := c.opts.Store.(cache.ChangeTailer); ok {
		cursor, err := tailer.ChangeTail(ctx, c.changesKey())
		if err != nil {
			return "", fmt.Errorf("collection %s: read changelog tail: %w", c.opts.Namespace, err)
		}
		return cursor, nil
	}
	cursor := ""
	for {
		entries, err := c.store.ReadChanges(ctx, cache.ChangeRead{Key: c.changesKey(), After: cursor, Limit: changePage})
		if err != nil {
			return "", fmt.Errorf("collection %s: read changelog tail: %w", c.opts.Namespace, err)
		}
		if len(entries) == 0 {
			return cursor, nil
		}
		cursor = entries[len(entries)-1].Cursor
	}
}

func (c *Collection[T]) follow(ctx context.Context, f *follower) {
	lastSnapshot, lastAged := time.Now(), time.Now()
	for ctx.Err() == nil {
		var entries []cache.ChangeEntry
		var err error
		if !f.isPositioned() {
			err = c.reposition(ctx, f)
		}
		if err == nil {
			entries, err = c.nextChanges(ctx, f.position())
		}
		if errors.Is(err, cache.ErrChangeCursorExpired) {
			err = c.resync(ctx, f)
		}
		if err == nil {
			err = c.applyChanges(ctx, f, entries)
		}
		if err == nil && time.Since(lastAged) >= ageInterval {
			err, lastAged = errors.Join(c.ageOut(ctx), c.ageOutWarm(ctx)), time.Now()
		}
		if err == nil {
			err = c.persistDue(ctx, time.Since(lastSnapshot))
			if c.opts.Snapshot.Interval > 0 && time.Since(lastSnapshot) >= c.opts.Snapshot.Interval {
				lastSnapshot = time.Now()
			}
		}
		if err != nil && ctx.Err() == nil {
			if c.opts.Partitioned {
				f.fail(err)
			}
			c.opts.OnError(fmt.Errorf("collection %s: follow changelog: %w", c.opts.Namespace, err))
			sleep(ctx, c.opts.PollInterval)
		}
	}
}

// nextChanges blocks for the changes after cursor when the store can, and
// otherwise polls.
func (c *Collection[T]) nextChanges(ctx context.Context, cursor string) ([]cache.ChangeEntry, error) {
	read := cache.ChangeRead{Key: c.changesKey(), After: cursor, Limit: changePage}
	if watcher, ok := c.store.(cache.ChangeWatcher); ok {
		return watcher.WatchChanges(ctx, read, defaultWatchBlock)
	}
	entries, err := c.store.ReadChanges(ctx, read)
	if err == nil && len(entries) == 0 {
		sleep(ctx, c.opts.PollInterval)
	}
	return entries, err
}

// applyChanges re-reads every changed record this process holds, or queues
// it for a scope being loaded, then moves the cursor past the batch.
func (c *Collection[T]) applyChanges(ctx context.Context, f *follower, entries []cache.ChangeEntry) error {
	for _, e := range entries {
		if err := c.applyChange(ctx, e.Change); err != nil {
			return err
		}
		f.advance(e.Cursor)
	}
	return nil
}

func (c *Collection[T]) applyChange(ctx context.Context, change cache.Change) error {
	switch change.Kind {
	case cache.Touched:
		if change.Viewed {
			if !c.tracksViews() {
				return nil
			}
			scope, ids, err := parseIDs(change.Key)
			if err != nil {
				return err
			}
			ids = slices.DeleteFunc(ids, func(id string) bool {
				_, held := c.source.states.Load(Key{Scope: scope, ID: id})
				return !held
			})
			return c.loadViews(ctx, scope, ids)
		}
		return c.applyTouched(ctx, change.Key)
	case cache.Dropped:
		return c.applyDropped(ctx, change.Key)
	}
	k, err := parseChangeKey(change.Key)
	if err != nil {
		return err
	}
	reusedRevision := c.opts.Prewarm.All && (change.Kind == cache.Added || change.Kind == cache.Removed)
	if c.holds(ctx, k, change.Revision) && (reusedRevision || !c.holdsRevision(ctx, k, change.Revision)) {
		return c.refresh(ctx, k)
	}
	return nil
}

// holdsRevision reports whether this process already holds k at revision, as
// after its own write: L2 never commits one revision of a record twice, so
// re-reading it would read what is held.
func (c *Collection[T]) holdsRevision(ctx context.Context, k Key, revision string) bool {
	held, known := c.heldRevision(ctx, k)
	return known && revision != "" && strconv.FormatUint(held, 10) == revision
}

// applyTouched re-ranks the ids a touched event names; a collection without a
// ref ranks nothing.
func (c *Collection[T]) applyTouched(ctx context.Context, key string) error {
	if c.refs == nil {
		return nil
	}
	scope, ids, err := parseIDs(key)
	if err != nil {
		return err
	}
	return c.rerank(ctx, scope, ids)
}

// applyDropped applies a DropScope: a batch's ids are re-read where this
// process holds them, and the event naming the scope alone unloads it.
func (c *Collection[T]) applyDropped(ctx context.Context, key string) error {
	scope, ids, err := parseIDs(key)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return c.unloadScope(ctx, scope)
	}
	c.markDropping(scope)
	return c.refreshHeld(ctx, scope, ids)
}

// holds reports whether this process tracks k: its scope is loaded or
// loading, or L1 holds the record. A loading scope queues k with the
// revision the change names ("" when none), so the replay can skip it.
func (c *Collection[T]) holds(ctx context.Context, k Key, revision string) bool {
	st := c.scope(k.Scope)
	st.mu.Lock()
	tracked := st.loaded
	if queued, ok := st.pending[k.ID]; st.loading && (!ok || queued != "") {
		st.pending[k.ID] = revision
	}
	st.mu.Unlock()
	if tracked {
		return true
	}
	_, err := c.values.Get(ctx, c.key("r", k))
	return err == nil
}

// reposition starts the cursor at the changelog's tail and drops every index
// and L1 entry, which may miss changes made before it.
func (c *Collection[T]) reposition(ctx context.Context, f *follower) error {
	tail, err := c.tail(ctx)
	if err != nil {
		return err
	}
	if err := c.unload(ctx); err != nil {
		return err
	}
	f.advance(tail)
	return nil
}

// resync recovers from changes trimmed before this process read them.
func (c *Collection[T]) resync(ctx context.Context, f *follower) error {
	if err := c.reposition(ctx, f); err != nil {
		return err
	}
	c.opts.OnError(fmt.Errorf("collection %s: changelog trimmed past this process's cursor; indexes reload from L2", c.opts.Namespace))
	return nil
}

func sleep(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
