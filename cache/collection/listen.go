package collection

import (
	"sync"

	"github.com/flanksource/clicky/cache"
)

// Change is one record change this process observed: a local write or one
// the changelog delivered. Value is the zero value for a removal.
type Change[T any] struct {
	Kind     cache.ChangeKind
	Key      Key
	Value    T
	Revision uint64
}

type listeners[T any] struct {
	mu       sync.Mutex
	next     int
	byID     map[int]func(Change[T])
	queue    []Change[T]
	draining bool
}

// Listen calls fn for every change after L1 and the index hold it, one at a
// time in the order this process observed them, possibly on the goroutine of
// an earlier change's writer. fn must not wait for the collection's writes.
// The returned func stops the calls.
func (c *Collection[T]) Listen(fn func(Change[T])) (cancel func()) {
	l := &c.listeners
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byID == nil {
		l.byID = map[int]func(Change[T]){}
	}
	id := l.next
	l.next++
	l.byID[id] = fn
	return func() {
		l.mu.Lock()
		delete(l.byID, id)
		l.mu.Unlock()
	}
}

// enqueue fixes change's place in the delivery order without delivering, so a
// caller holding a lock can order its changes and deliver after releasing it.
func (l *listeners[T]) enqueue(change Change[T]) {
	l.mu.Lock()
	l.queue = append(l.queue, change)
	l.mu.Unlock()
}

// drain delivers the queue unless another goroutine already is, so listeners
// hear changes one at a time in order, while a slow listener never blocks the
// writers behind it.
func (l *listeners[T]) drain() {
	l.mu.Lock()
	if l.draining {
		l.mu.Unlock()
		return
	}
	l.draining = true
	l.mu.Unlock()
	for {
		l.mu.Lock()
		if len(l.queue) == 0 {
			l.draining = false
			l.mu.Unlock()
			return
		}
		next := l.queue[0]
		l.queue[0] = Change[T]{}
		l.queue = l.queue[1:]
		fns := make([]func(Change[T]), 0, len(l.byID))
		for _, fn := range l.byID {
			fns = append(fns, fn)
		}
		l.mu.Unlock()
		for _, fn := range fns {
			fn(next)
		}
	}
}

// Changes is the collection's changelog as a feed, for
// a registry resource's Changes and other cross-process readers; Resource
// binds it to a caller.
func (c *Collection[T]) Changes() cache.ChangeFeed {
	return cache.ChangeFeed{Store: c.store, Key: c.changesKey()}
}
