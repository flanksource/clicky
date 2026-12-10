package collection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
)

const changePage = 256

// follower tails the collection's changelog from where it was at New, so
// this process sees every write other processes make after that.
type follower struct {
	mu     sync.Mutex
	cursor string
	cancel context.CancelFunc
	done   chan struct{}
}

func (f *follower) position() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cursor
}

func (f *follower) advance(cursor string) {
	f.mu.Lock()
	f.cursor = cursor
	f.mu.Unlock()
}

func (f *follower) stop() {
	f.cancel()
	<-f.done
}

func startFollower[T any](ctx context.Context, c *Collection[T]) (*follower, error) {
	tail, err := c.tail(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	f := &follower{cursor: tail, cancel: cancel, done: make(chan struct{})}
	c.follower = f
	go func() {
		defer close(f.done)
		c.follow(ctx, f)
	}()
	return f, nil
}

// tail is the changelog's last cursor, "" when it is empty.
func (c *Collection[T]) tail(ctx context.Context) (string, error) {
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
		due := lastAged.Add(ageInterval)
		if interval := c.opts.Snapshot.Interval; interval > 0 && lastSnapshot.Add(interval).Before(due) {
			due = lastSnapshot.Add(interval)
		}
		entries, err := c.nextChanges(ctx, f.position(), min(defaultWatchBlock, time.Until(due)))
		if errors.Is(err, cache.ErrChangeCursorExpired) {
			err = c.resync(ctx, f)
		}
		if err == nil {
			err = c.applyChanges(ctx, f, entries)
		}
		// Maintenance runs whatever the changelog did, so a failing changelog
		// cannot starve aging and snapshots.
		if time.Since(lastAged) >= ageInterval {
			err, lastAged = errors.Join(err, c.ageOut(ctx)), time.Now()
		}
		err = errors.Join(err, c.persistDue(ctx, time.Since(lastSnapshot)))
		if c.opts.Snapshot.Interval > 0 && time.Since(lastSnapshot) >= c.opts.Snapshot.Interval {
			lastSnapshot = time.Now()
		}
		if err != nil && ctx.Err() == nil {
			c.opts.OnError(fmt.Errorf("collection %s: follow changelog: %w", c.opts.Namespace, err))
			sleep(ctx, c.opts.PollInterval)
		}
	}
}

// nextChanges blocks for up to block for the changes after cursor when the
// store can, and otherwise polls.
func (c *Collection[T]) nextChanges(ctx context.Context, cursor string, block time.Duration) ([]cache.ChangeEntry, error) {
	read := cache.ChangeRead{Key: c.changesKey(), After: cursor, Limit: changePage}
	if watcher, ok := c.store.(cache.ChangeWatcher); ok {
		return watcher.WatchChanges(ctx, read, block)
	}
	entries, err := c.store.ReadChanges(ctx, read)
	if err == nil && len(entries) == 0 {
		sleep(ctx, min(c.opts.PollInterval, max(block, 0)))
	}
	return entries, err
}

// applyChanges re-reads every changed record this process holds, or queues
// it for a scope being loaded, then moves the cursor past the batch.
func (c *Collection[T]) applyChanges(ctx context.Context, f *follower, entries []cache.ChangeEntry) error {
	for _, e := range entries {
		k, err := parseChangeKey(e.Change.Key)
		if err != nil {
			return err
		}
		if c.holds(ctx, k) {
			if err := c.refresh(ctx, k); err != nil {
				return err
			}
		}
		f.advance(e.Cursor)
	}
	return nil
}

// holds reports whether this process tracks k: its scope is loaded or
// loading, or L1 holds the record.
func (c *Collection[T]) holds(ctx context.Context, k Key) bool {
	st := c.scope(k.Scope)
	st.mu.Lock()
	tracked := st.loaded
	if st.loading {
		st.pending[k.ID] = struct{}{}
	}
	st.mu.Unlock()
	if tracked {
		return true
	}
	_, err := c.values.Get(ctx, c.key("r", k))
	return err == nil
}

// resync recovers from changes trimmed before this process read them:
// every index and L1 entry is dropped and the cursor restarts at the tail.
func (c *Collection[T]) resync(ctx context.Context, f *follower) error {
	tail, err := c.tail(ctx)
	if err != nil {
		return err
	}
	if err := c.unload(ctx); err != nil {
		return err
	}
	f.advance(tail)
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
