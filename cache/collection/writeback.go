package collection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
)

const (
	defaultWriteBackQueue    = 1024
	defaultWriteBackInterval = 100 * time.Millisecond
	writeBackFlushAttempts   = 3
)

// WriteBack makes a collection's L2 writes asynchronous. A write commits to
// L1, the scope's index and the listeners at once, and to an in-process
// overlay that every L2 read consults; a background flusher then replays the
// pending writes against L2 in order, coalescing repeated writes to a record
// so only its latest state is sent.
//
// Across processes a flushed write is last-writer-wins: its guards are
// re-read from L2 at flush time rather than held from when it was made. That
// suits records whose truth lives elsewhere (a database the collection is a
// cache of); within this process writes stay atomic against the overlay.
// The changelog, and so Changes and other processes' followers, sees a write
// once it is flushed.
type WriteBack struct {
	// QueueSize is how many pending operations make a writer flush inline
	// before it returns (backpressure; nothing is dropped). Default 1024.
	QueueSize int
	// FlushInterval paces the background flusher. Default 100ms.
	FlushInterval time.Duration
}

func (w WriteBack) withDefaults() WriteBack {
	if w.QueueSize <= 0 {
		w.QueueSize = defaultWriteBackQueue
	}
	if w.FlushInterval <= 0 {
		w.FlushInterval = defaultWriteBackInterval
	}
	return w
}

// writeBackStore wraps the L2 store with the pending-write overlay.
type writeBackStore struct {
	remote  cache.ChangeStore
	opts    WriteBack
	onError func(error)

	mu      sync.Mutex
	seq     uint64
	values  map[string]pendingValue
	members map[string]map[string]pendingMember
	queue   []*pendingOp
	byKey   map[string]*pendingOp

	// flushing holds one token while a Flush owns the queue head; acquiring
	// it honours the caller's context.
	flushing chan struct{}
	cancel   context.CancelFunc
	done     chan struct{}
	// rebase gives a batch whose record L2 moved past it a revision of its own.
	rebase func(batch cache.ConditionalBatch, remote []cache.Guard) (cache.ConditionalBatch, error)
}

type pendingValue struct {
	value   []byte
	deleted bool
	seq     uint64
}

type pendingMember struct {
	score   float64
	removed bool
	seq     uint64
}

// pendingOp is one queued L2 operation. A later write with the same
// coalescing key replaces run and seq in place, keeping the queue position.
type pendingOp struct {
	coalesce string
	seq      uint64
	run      func(context.Context) error
	values   []string
	members  [][2]string
	// payload is the record batch an "apply" op writes, kept to coalesce events.
	payload cache.ConditionalBatch
}

func newWriteBackStore(remote cache.ChangeStore, opts WriteBack, onError func(error), rebase func(cache.ConditionalBatch, []cache.Guard) (cache.ConditionalBatch, error)) *writeBackStore {
	ctx, cancel := context.WithCancel(context.Background())
	s := &writeBackStore{
		remote: remote, opts: opts.withDefaults(), onError: onError, rebase: rebase, flushing: make(chan struct{}, 1),
		values: map[string]pendingValue{}, members: map[string]map[string]pendingMember{},
		byKey: map[string]*pendingOp{}, cancel: cancel, done: make(chan struct{}),
	}
	go s.run(ctx)
	return s
}

// store is the ChangeStore the collection uses: the overlay, also able to
// block on the changelog when the remote can.
func (s *writeBackStore) store() cache.ChangeStore {
	if watcher, ok := s.remote.(cache.ChangeWatcher); ok {
		return watchingWriteBack{writeBackStore: s, ChangeWatcher: watcher}
	}
	return s
}

type watchingWriteBack struct {
	*writeBackStore
	cache.ChangeWatcher
}

func (s *writeBackStore) run(ctx context.Context) {
	defer close(s.done)
	ticker := time.NewTicker(s.opts.FlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Flush(ctx); err != nil && ctx.Err() == nil {
				s.onError(err)
			}
		}
	}
}

// close stops the background flusher and drains what is pending.
func (s *writeBackStore) close(ctx context.Context) error {
	s.cancel()
	select {
	case <-s.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.Flush(ctx)
}

// Pending is how many operations wait to be written to L2.
func (s *writeBackStore) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// Flush writes every pending operation to L2 in order. A failed operation
// stays at the head of the queue for the next flush.
func (s *writeBackStore) Flush(ctx context.Context) error {
	select {
	case s.flushing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.flushing }()
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			return nil
		}
		op := s.queue[0]
		seq, run := op.seq, op.run
		s.mu.Unlock()
		if err := run(ctx); err != nil {
			return fmt.Errorf("write-back flush %s: %w", op.coalesce, err)
		}
		s.mu.Lock()
		if op.seq == seq {
			s.queue = s.queue[1:]
			delete(s.byKey, op.coalesce)
			s.clearLocked(op)
		}
		s.mu.Unlock()
	}
}

// clearLocked drops the overlay entries op wrote unless a later write
// superseded them.
func (s *writeBackStore) clearLocked(op *pendingOp) {
	for _, key := range op.values {
		if p, ok := s.values[key]; ok && p.seq == op.seq {
			delete(s.values, key)
		}
	}
	for _, m := range op.members {
		set := s.members[m[0]]
		if p, ok := set[m[1]]; ok && p.seq == op.seq {
			delete(set, m[1])
			if len(set) == 0 {
				delete(s.members, m[0])
			}
		}
	}
}

// enqueueLocked queues op, or replaces the queued op with the same
// coalescing key in place. It reports whether the queue is full.
func (s *writeBackStore) enqueueLocked(op *pendingOp) bool {
	if queued, ok := s.byKey[op.coalesce]; ok {
		queued.seq, queued.run, queued.values, queued.members, queued.payload = op.seq, op.run, op.values, op.members, op.payload
	} else {
		s.queue = append(s.queue, op)
		s.byKey[op.coalesce] = op
	}
	return len(s.queue) >= s.opts.QueueSize
}

func (s *writeBackStore) backpressure(ctx context.Context, full bool) {
	if !full {
		return
	}
	if err := s.Flush(ctx); err != nil {
		s.onError(err)
	}
}

func (s *writeBackStore) nextSeqLocked() uint64 {
	s.seq++
	return s.seq
}

// viewLocked is key's value as this process sees it: pending, else L2.
func (s *writeBackStore) viewLocked(ctx context.Context, key string) ([]byte, bool, error) {
	if p, ok := s.values[key]; ok {
		return p.value, !p.deleted, nil
	}
	return s.remoteValue(ctx, key)
}

func (s *writeBackStore) remoteValue(ctx context.Context, key string) ([]byte, bool, error) {
	value, err := s.remote.Get(ctx, key)
	switch {
	case err == nil:
		return value, true, nil
	case errors.Is(err, cache.ErrKeyNotFound):
		return nil, false, nil
	default:
		return nil, false, err
	}
}

// Apply checks guards against the pending view and queues the writes. A
// batch without changes is not a record write (snapshot leases and cursors)
// and goes straight to L2 so its guards keep their cross-process meaning.
func (s *writeBackStore) Apply(ctx context.Context, batch cache.ConditionalBatch) (bool, error) {
	if batch.Changes == nil {
		return s.remote.Apply(ctx, batch)
	}
	if err := batch.Validate(); err != nil {
		return false, err
	}
	s.mu.Lock()
	for _, guard := range batch.Guards {
		current, found, err := s.viewLocked(ctx, guard.Key)
		if err != nil {
			s.mu.Unlock()
			return false, err
		}
		if found != (guard.Value != nil) || (found && !bytes.Equal(current, guard.Value)) {
			s.mu.Unlock()
			return false, nil
		}
	}
	seq := s.nextSeqLocked()
	op := &pendingOp{coalesce: "apply:" + batch.Writes[0].Key, seq: seq}
	for _, w := range batch.Writes {
		s.values[w.Key] = pendingValue{value: w.Value, deleted: w.Delete, seq: seq}
		op.values = append(op.values, w.Key)
	}
	for _, set := range batch.Sets {
		if s.members[set.Key] == nil {
			s.members[set.Key] = map[string]pendingMember{}
		}
		s.members[set.Key][set.Member] = pendingMember{score: set.Score, removed: set.Remove, seq: seq}
		op.members = append(op.members, [2]string{set.Key, set.Member})
	}
	if queued, ok := s.byKey[op.coalesce]; ok {
		batch = coalesceChanges(queued.payload, batch)
	}
	op.run = s.applyRemote(batch)
	op.payload = batch
	full := s.enqueueLocked(op)
	s.mu.Unlock()
	s.backpressure(ctx, full)
	return true, nil
}

// applyRemote writes batch to L2 last-writer-wins: each guard is re-read
// from L2 so the batch applies over whatever another process wrote.
func (s *writeBackStore) applyRemote(batch cache.ConditionalBatch) func(context.Context) error {
	return func(ctx context.Context) error {
		for range writeBackFlushAttempts {
			guards := make([]cache.Guard, len(batch.Guards))
			for i, guard := range batch.Guards {
				current, found, err := s.remoteValue(ctx, guard.Key)
				if err != nil {
					return err
				}
				guards[i] = cache.Guard{Key: guard.Key}
				if found {
					guards[i].Value = current
				}
			}
			rebased, err := s.rebase(batch, guards)
			if err != nil {
				return err
			}
			ok, err := s.remote.Apply(ctx, cache.ConditionalBatch{Guards: guards, Writes: rebased.Writes, Sets: rebased.Sets, Changes: rebased.Changes})
			if err != nil || ok {
				return err
			}
		}
		return fmt.Errorf("L2 kept changing under %s", batch.Writes[0].Key)
	}
}

// coalesceChanges keeps next's writes and its last event, but a record L2
// never saw stays "added" when it is then updated.
func coalesceChanges(previous, next cache.ConditionalBatch) cache.ConditionalBatch {
	if previous.Changes == nil || next.Changes == nil || len(previous.Changes.Events) == 0 || len(next.Changes.Events) == 0 {
		return next
	}
	first, last := previous.Changes.Events[0], next.Changes.Events[len(next.Changes.Events)-1]
	if first.Kind == cache.Added && last.Kind == cache.Updated {
		last.Kind = cache.Added
	}
	changes := *next.Changes
	changes.Events = []cache.Change{last}
	next.Changes = &changes
	return next
}

func (s *writeBackStore) Get(ctx context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	p, ok := s.values[key]
	s.mu.Unlock()
	if !ok {
		return s.remote.Get(ctx, key)
	}
	if p.deleted {
		return nil, cache.ErrKeyNotFound
	}
	return p.value, nil
}

// MGet answers pending keys from the overlay and the rest from L2, in order.
func (s *writeBackStore) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	return func(yield func(cache.Entry, error) bool) {
		var all []string
		for key := range keys {
			all = append(all, key)
		}
		entries := make([]cache.Entry, len(all))
		var remote []int
		s.mu.Lock()
		for i, key := range all {
			if p, ok := s.values[key]; ok {
				entries[i] = cache.Entry{Key: key, Value: p.value, Found: !p.deleted}
			} else {
				remote = append(remote, i)
			}
		}
		s.mu.Unlock()
		remoteKeys := func(yield func(string) bool) {
			for _, i := range remote {
				if !yield(all[i]) {
					return
				}
			}
		}
		n := 0
		for entry, err := range s.remote.MGet(ctx, remoteKeys) {
			if err != nil {
				yield(cache.Entry{}, err)
				return
			}
			entries[remote[n]] = entry
			n++
		}
		for _, entry := range entries {
			if !yield(entry, nil) {
				return
			}
		}
	}
}

func (s *writeBackStore) ZAdd(ctx context.Context, key string, score float64, member string) error {
	s.queueMember(ctx, key, member, pendingMember{score: score}, func(ctx context.Context) error {
		return s.remote.ZAdd(ctx, key, score, member)
	})
	return nil
}

func (s *writeBackStore) ZRem(ctx context.Context, key, member string) error {
	s.queueMember(ctx, key, member, pendingMember{removed: true}, func(ctx context.Context) error {
		return s.remote.ZRem(ctx, key, member)
	})
	return nil
}

func (s *writeBackStore) queueMember(ctx context.Context, key, member string, pending pendingMember, run func(context.Context) error) {
	s.mu.Lock()
	pending.seq = s.nextSeqLocked()
	if s.members[key] == nil {
		s.members[key] = map[string]pendingMember{}
	}
	s.members[key][member] = pending
	full := s.enqueueLocked(&pendingOp{coalesce: "z:" + key + "\x00" + member, seq: pending.seq, run: run, members: [][2]string{{key, member}}})
	s.mu.Unlock()
	s.backpressure(ctx, full)
}

func (s *writeBackStore) Expire(ctx context.Context, key string, ttl time.Duration) error {
	s.mu.Lock()
	full := s.enqueueLocked(&pendingOp{coalesce: "e:" + key, seq: s.nextSeqLocked(), run: func(ctx context.Context) error {
		return s.remote.Expire(ctx, key, ttl)
	}})
	s.mu.Unlock()
	s.backpressure(ctx, full)
	return nil
}

// ZRevRange merges pending members into a full-range read; any other range
// flushes first so ranks come from L2.
func (s *writeBackStore) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	if start != 0 || stop != -1 {
		if err := s.Flush(ctx); err != nil {
			return nil, err
		}
		return s.remote.ZRevRange(ctx, key, start, stop)
	}
	before := s.pendingMembers(key)
	members, err := s.remote.ZRevRange(ctx, key, start, stop)
	return s.mergeMembers(key, before, members, cache.NegInf, cache.PosInf), err
}

// ZRangeByScore reads L2 and applies the pending members to it, so a failing
// queued write never hides a record from a query.
func (s *writeBackStore) ZRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) ([]string, error) {
	before := s.pendingMembers(key)
	members, err := s.remote.ZRangeByScore(ctx, key, lower, upper)
	return s.mergeMembers(key, before, members, lower, upper), err
}

func (s *writeBackStore) pendingMembers(key string) map[string]pendingMember {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.members[key])
}

// mergeMembers applies pending members to what L2 returned for the bounds.
// before is the pending set captured before L2 was read: a write flushed in
// between is in neither the read nor the current overlay, but is in before. A
// current pending entry is newer than before's, and a pending score decides
// membership of the bounds over the score L2 still holds.
func (s *writeBackStore) mergeMembers(key string, before map[string]pendingMember, members []string, lower, upper cache.Bound) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := maps.Clone(before)
	if pending == nil {
		pending = map[string]pendingMember{}
	}
	maps.Copy(pending, s.members[key])
	if len(pending) == 0 {
		return members
	}
	out := make([]string, 0, len(members)+len(pending))
	for _, m := range members {
		if _, ok := pending[m]; !ok {
			out = append(out, m)
		}
	}
	for m, p := range pending {
		if !p.removed && within(p.score, lower, upper) {
			out = append(out, m)
		}
	}
	return out
}

func within(score float64, lower, upper cache.Bound) bool {
	above := lower.Inf < 0 || score > lower.Score || (lower.Inclusive && score == lower.Score)
	below := upper.Inf > 0 || score < upper.Score || (upper.Inclusive && score == upper.Score)
	return above && below
}

// The remaining commands are not on the collection's write path: they flush
// what is pending, then run against L2 directly.

func (s *writeBackStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := s.Flush(ctx); err != nil {
		return err
	}
	return s.remote.Set(ctx, key, value, ttl)
}

func (s *writeBackStore) Del(ctx context.Context, key string) error {
	if err := s.Flush(ctx); err != nil {
		return err
	}
	return s.remote.Del(ctx, key)
}

// ZRemRangeByScore prunes L2 now and turns the pending additions in the range
// into removals, so pruning does not wait on queued writes that may fail.
func (s *writeBackStore) ZRemRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) error {
	if err := s.remote.ZRemRangeByScore(ctx, key, lower, upper); err != nil {
		return err
	}
	for member, p := range s.pendingMembers(key) {
		if !p.removed && within(p.score, lower, upper) {
			if err := s.ZRem(ctx, key, member); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *writeBackStore) ZRemRangeByRank(ctx context.Context, key string, start, stop int64) error {
	if err := s.Flush(ctx); err != nil {
		return err
	}
	return s.remote.ZRemRangeByRank(ctx, key, start, stop)
}

func (s *writeBackStore) AppendChanges(ctx context.Context, batch cache.ChangeBatch) error {
	return s.remote.AppendChanges(ctx, batch)
}

func (s *writeBackStore) ReadChanges(ctx context.Context, read cache.ChangeRead) ([]cache.ChangeEntry, error) {
	return s.remote.ReadChanges(ctx, read)
}
