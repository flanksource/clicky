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
	dispatch sync.Mutex
	next     int
	byID     map[int]func(Change[T])
}

// Listen calls fn for every change after L1 and the index hold it, one at a
// time in the order this process observed them. fn must not call back into
// the collection's writes or wait for replication through Access or Resource.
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

func (l *listeners[T]) notify(change Change[T]) {
	l.dispatch.Lock()
	defer l.dispatch.Unlock()
	l.mu.Lock()
	fns := make([]func(Change[T]), 0, len(l.byID))
	for _, fn := range l.byID {
		fns = append(fns, fn)
	}
	l.mu.Unlock()
	for _, fn := range fns {
		fn(change)
	}
}

// Changes is the collection's changelog as a feed, for
// a registry resource's Changes and other cross-process readers; Resource
// binds it to a caller.
func (c *Collection[T]) Changes() cache.ChangeFeed {
	return cache.ChangeFeed{Store: c.store, Key: c.changesKey()}
}
