package collection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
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

	flushing sync.Mutex
	cancel   context.CancelFunc
	done     chan struct{}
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
	member   *[2]string
	// payload is the record batch an "apply" op writes, kept to coalesce events.
	payload cache.ConditionalBatch
}

func newWriteBackStore(remote cache.ChangeStore, opts WriteBack, onError func(error)) *writeBackStore {
	ctx, cancel := context.WithCancel(context.Background())
	s := &writeBackStore{
		remote: remote, opts: opts.withDefaults(), onError: onError,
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
	<-s.done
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
	s.flushing.Lock()
	defer s.flushing.Unlock()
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
	if op.member != nil {
		set := s.members[op.member[0]]
		if p, ok := set[op.member[1]]; ok && p.seq == op.seq {
			delete(set, op.member[1])
			if len(set) == 0 {
				delete(s.members, op.member[0])
			}
		}
	}
}

// enqueueLocked queues op, or replaces the queued op with the same
// coalescing key in place. It reports whether the queue is full.
func (s *writeBackStore) enqueueLocked(op *pendingOp) bool {
	if queued, ok := s.byKey[op.coalesce]; ok {
		queued.seq, queued.run, queued.values, queued.member, queued.payload = op.seq, op.run, op.values, op.member, op.payload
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
	records, err := recordBatches(batch)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	ok, err := s.guardsHoldLocked(ctx, batch.Guards)
	if err != nil || !ok {
		s.mu.Unlock()
		return false, err
	}
	// The sets are joined before the records' writes queue, as they reach L2
	// in that order.
	full := false
	for _, z := range batch.ZWrites {
		full = s.queueZWriteLocked(z) || full
	}
	for _, record := range records {
		full = s.queueRecordLocked(record) || full
	}
	s.mu.Unlock()
	s.backpressure(ctx, full)
	return true, nil
}

// recordBatches splits a collection's record batch into one batch per
// record, its guard, two writes and event, each queued and coalesced on its
// own; the batch's sorted-set writes are queued apart.
func recordBatches(batch cache.ConditionalBatch) ([]cache.ConditionalBatch, error) {
	n := len(batch.Guards)
	if len(batch.Writes) != 2*n || len(batch.Changes.Events) != n {
		return nil, fmt.Errorf("write-back: a record batch carries one guard, two writes and one change per record, not %d, %d and %d",
			n, len(batch.Writes), len(batch.Changes.Events))
	}
	out := make([]cache.ConditionalBatch, n)
	for i := range n {
		changes := *batch.Changes
		changes.Events = batch.Changes.Events[i : i+1]
		out[i] = cache.ConditionalBatch{Guards: batch.Guards[i : i+1], Writes: batch.Writes[2*i : 2*i+2], Changes: &changes}
	}
	return out, nil
}

// guardsHoldLocked checks guards against the pending view.
func (s *writeBackStore) guardsHoldLocked(ctx context.Context, guards []cache.Guard) (bool, error) {
	for _, guard := range guards {
		current, found, err := s.viewLocked(ctx, guard.Key)
		if err != nil {
			return false, err
		}
		if found != (guard.Value != nil) || (found && !bytes.Equal(current, guard.Value)) {
			return false, nil
		}
	}
	return true, nil
}

// queueRecordLocked queues one record's batch, coalesced with the record's
// queued batch. It reports whether the queue is full.
func (s *writeBackStore) queueRecordLocked(batch cache.ConditionalBatch) bool {
	seq := s.nextSeqLocked()
	op := &pendingOp{coalesce: "apply:" + batch.Writes[0].Key, seq: seq}
	for _, w := range batch.Writes {
		s.values[w.Key] = pendingValue{value: w.Value, deleted: w.Delete, seq: seq}
		op.values = append(op.values, w.Key)
	}
	if queued, ok := s.byKey[op.coalesce]; ok {
		batch = coalesceChanges(queued.payload, batch)
	}
	op.run = s.applyRemote(batch)
	op.payload = batch
	return s.enqueueLocked(op)
}

// queueZWriteLocked queues a sorted-set write as its members' ZADDs and the
// set's expiry. It reports whether the queue is full.
func (s *writeBackStore) queueZWriteLocked(z cache.ZWrite) bool {
	full := false
	for _, member := range slices.Sorted(maps.Keys(z.Members)) {
		score := z.Members[member]
		full = s.queueMemberLocked(z.Key, member, pendingMember{score: score}, func(ctx context.Context) error {
			return s.remote.ZAdd(ctx, z.Key, score, member)
		}) || full
	}
	if z.TTL > 0 {
		full = s.queueExpireLocked(z.Key, z.TTL) || full
	}
	return full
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
			ok, err := s.remote.Apply(ctx, cache.ConditionalBatch{Guards: guards, Writes: batch.Writes, Changes: batch.Changes})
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
	full := s.queueMemberLocked(key, member, pending, run)
	s.mu.Unlock()
	s.backpressure(ctx, full)
}

func (s *writeBackStore) queueMemberLocked(key, member string, pending pendingMember, run func(context.Context) error) bool {
	pending.seq = s.nextSeqLocked()
	if s.members[key] == nil {
		s.members[key] = map[string]pendingMember{}
	}
	s.members[key][member] = pending
	return s.enqueueLocked(&pendingOp{coalesce: "z:" + key + "\x00" + member, seq: pending.seq, run: run, member: &[2]string{key, member}})
}

func (s *writeBackStore) Expire(ctx context.Context, key string, ttl time.Duration) error {
	s.mu.Lock()
	full := s.queueExpireLocked(key, ttl)
	s.mu.Unlock()
	s.backpressure(ctx, full)
	return nil
}

func (s *writeBackStore) queueExpireLocked(key string, ttl time.Duration) bool {
	return s.enqueueLocked(&pendingOp{coalesce: "e:" + key, seq: s.nextSeqLocked(), run: func(ctx context.Context) error {
		return s.remote.Expire(ctx, key, ttl)
	}})
}

// ZRevRange merges pending members into a full-range read; any other range
// flushes first so ranks and scores come from L2.
func (s *writeBackStore) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	if start != 0 || stop != -1 {
		if err := s.Flush(ctx); err != nil {
			return nil, err
		}
		return s.remote.ZRevRange(ctx, key, start, stop)
	}
	members, err := s.remote.ZRevRange(ctx, key, start, stop)
	return s.mergeMembers(key, members), err
}

func (s *writeBackStore) ZRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) ([]string, error) {
	if lower.Inf != -1 || upper.Inf != 1 {
		if err := s.Flush(ctx); err != nil {
			return nil, err
		}
		return s.remote.ZRangeByScore(ctx, key, lower, upper)
	}
	members, err := s.remote.ZRangeByScore(ctx, key, lower, upper)
	return s.mergeMembers(key, members), err
}

func (s *writeBackStore) mergeMembers(key string, members []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.members[key]
	if len(pending) == 0 {
		return members
	}
	out := make([]string, 0, len(members)+len(pending))
	seen := make(map[string]struct{}, len(members))
	for _, m := range members {
		seen[m] = struct{}{}
		if p, ok := pending[m]; !ok || !p.removed {
			out = append(out, m)
		}
	}
	for m, p := range pending {
		if _, ok := seen[m]; !ok && !p.removed {
			out = append(out, m)
		}
	}
	return out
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

func (s *writeBackStore) ZRemRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) error {
	if err := s.Flush(ctx); err != nil {
		return err
	}
	return s.remote.ZRemRangeByScore(ctx, key, lower, upper)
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
