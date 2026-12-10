// Package collection is a typed, indexed record cache: an in-process L1
// (cache/memory) over a shared L2 cache.ChangeStore, written through on every
// change, kept current across processes by the L2 changelog, and queried
// through secondary indexes declared by `index:` struct tags or Options.Indexes.
//
// L2 is the source of truth. Every record lives under a scope (for example an
// environment) and an id. A write is one guarded L2 batch: the payload, the
// record's revision and a changelog event commit together, so concurrent
// writers in other processes never lose an update. Each process follows the
// changelog and re-reads changed records, so its L1 and indexes converge.
// Indexes are built per scope on first use, from a persisted index snapshot
// plus the changes after it when one matches, else from the scope's records.
//
// Every key of a collection carries the hash tag {namespace}, so one guarded
// batch never spans Redis cluster slots: a collection lives on one slot.
package collection

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/codec"
	"github.com/flanksource/clicky/cache/memory"
)

// ErrNotFound is returned for a record the collection does not hold.
var ErrNotFound = errors.New("collection: record not found")

// ErrConflict is returned when a write lost every retry to concurrent writers.
var ErrConflict = errors.New("collection: concurrent writers kept changing the record")

const (
	defaultChangeRetention = 10000
	defaultPollInterval    = 250 * time.Millisecond
	defaultWatchBlock      = 5 * time.Second
	writeAttempts          = 12
	maxDecodedPayload      = 64 << 20
)

// Codec serializes records for L2.
type Codec[T any] interface {
	Encode(T) ([]byte, error)
	Decode([]byte) (T, error)
}

// Options configure a Collection.
type Options[T any] struct {
	// Namespace prefixes, and hash-tags, every L2 key.
	Namespace string
	// ID identifies a record within its scope.
	ID func(T) string
	// Scope partitions records (for example by environment); nil puts every
	// record in the scope "".
	Scope func(T) string
	// Store is the shared L2. Nil keeps the collection in this process, on a
	// cache.NewMemory store.
	Store cache.ChangeStore
	// TTL bounds every L2 key's life; it must be positive, unless an expiry
	// anchor sets record lifetimes, which leaves it unset.
	TTL time.Duration
	// Expiry anchors each record's lifetime in L1 and L2 on one of its times;
	// a `cache:"ttl-l1=…,ttl-l2=…"` tag on a time.Time field is the tag form.
	Expiry *Anchor[T]
	// Codec serializes records; the default is JSON compressed with zstd.
	Codec Codec[T]
	// Indexes add derived indexes to the ones `index:` tags declare.
	Indexes []Index[T]
	// ChangeRetention is how many changelog events L2 keeps.
	ChangeRetention int
	// Memory bounds the L1 value cache.
	Memory memory.Options
	// Snapshot persists each scope's indexes; the zero value persists none.
	Snapshot SnapshotPolicy
	// PollInterval paces changelog reads when Store cannot block on them.
	PollInterval time.Duration
	// OnError receives the changelog follower's failures, which it retries.
	// It is required: a follower that fails silently serves stale data.
	OnError func(error)
	// Source makes Get read through to the system the collection caches when
	// neither L1 nor L2 holds a record; Refresh re-reads records from it.
	Source Source[T]
	// RefreshAfter, with a Source, serves a record read more than this long
	// after the source last returned it and refreshes it in the background.
	RefreshAfter time.Duration
	// WriteBack, when set, writes L2 asynchronously; see WriteBack.
	WriteBack *WriteBack
}

// Collection is safe for concurrent use. Close stops its changelog follower.
type Collection[T any] struct {
	opts      Options[T]
	store     cache.ChangeStore
	codec     Codec[T]
	indexes   indexSet[T]
	values    *memory.Cache[*entry[T]]
	mu        sync.Mutex
	scopes    map[string]*scopeState
	listeners listeners[T]
	publish   keyedLocks
	follower  *follower
	source    *sourcing[T]
	writeBack *writeBackStore
}

// entry is one record in L1. Freshness fields (validated/fresh/serve
// deadlines) belong here when a freshness option needs them.
type entry[T any] struct {
	value    T
	revision uint64
	stale    atomic.Bool
	size     int64
}

// SizeBytes is the record's encoded size, which Memory.MaxBytes bounds.
func (e *entry[T]) SizeBytes() int64 { return e.size }

// New builds a collection and starts following its changelog from its tail.
func New[T any](ctx context.Context, opts Options[T]) (_ *Collection[T], err error) {
	indexes, err := buildIndexes(opts.Indexes, opts.Expiry)
	if err != nil {
		return nil, err
	}
	if err := opts.validate(indexes.anchor != nil); err != nil {
		return nil, err
	}
	c := &Collection[T]{opts: opts.withDefaults(), indexes: indexes, scopes: map[string]*scopeState{}}
	if indexes.anchor != nil {
		// Records expire by their anchor; the keys around them (scope and
		// membership sets, snapshots, tombstones) live for ttl-l2.
		c.opts.TTL = indexes.anchor.ttl.L2
	}
	c.store = c.opts.Store
	if c.opts.WriteBack != nil {
		c.writeBack = newWriteBackStore(c.store, *c.opts.WriteBack, c.opts.OnError, c.rebaseBatch)
		c.store = c.writeBack.store()
	}
	c.source = newSourcing(c.opts.Source, c.opts.RefreshAfter)
	defer func() {
		if err != nil {
			c.source.stop()
			if c.writeBack != nil {
				err = errors.Join(err, c.writeBack.close(ctx))
			}
		}
	}()
	if c.codec = c.opts.Codec; c.codec == nil {
		if c.codec, err = defaultCodec[T](); err != nil {
			return nil, err
		}
	}
	if c.values, err = memory.NewCache[*entry[T]](c.opts.Memory); err != nil {
		return nil, err
	}
	if c.follower, err = startFollower(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (o Options[T]) validate(anchored bool) error {
	switch {
	case strings.TrimSpace(o.Namespace) == "" || strings.ContainsAny(o.Namespace, "{}"):
		return fmt.Errorf("collection: a namespace without braces is required")
	case o.ID == nil:
		return fmt.Errorf("collection %s: an ID function is required", o.Namespace)
	case !anchored && o.TTL <= 0:
		return fmt.Errorf("collection %s: a positive TTL, or an expiry anchor, is required", o.Namespace)
	case anchored && o.TTL != 0:
		return fmt.Errorf("collection %s: an expiry anchor sets record lifetimes; leave TTL unset", o.Namespace)
	case o.OnError == nil:
		return fmt.Errorf("collection %s: an OnError handler is required", o.Namespace)
	case o.ChangeRetention < 0 || o.PollInterval < 0:
		return fmt.Errorf("collection %s: change retention and poll interval cannot be negative", o.Namespace)
	case o.RefreshAfter < 0 || (o.RefreshAfter > 0 && o.Source == nil):
		return fmt.Errorf("collection %s: RefreshAfter must be positive and requires a Source", o.Namespace)
	}
	return o.Snapshot.validate()
}

func (o Options[T]) withDefaults() Options[T] {
	if o.Scope == nil {
		o.Scope = func(T) string { return "" }
	}
	if o.Store == nil {
		o.Store = cache.NewMemory().(cache.ChangeStore)
	}
	if o.ChangeRetention == 0 {
		o.ChangeRetention = defaultChangeRetention
	}
	if o.PollInterval == 0 {
		o.PollInterval = defaultPollInterval
	}
	return o
}

func defaultCodec[T any]() (Codec[T], error) {
	zstd, err := codec.NewZstd(maxDecodedPayload)
	if err != nil {
		return nil, err
	}
	return codec.JSON[T]{Filter: zstd}, nil
}

// Key names a record.
type Key struct {
	Scope string
	ID    string
}

func (c *Collection[T]) key(kind string, k Key) string {
	return "{" + c.opts.Namespace + "}:" + kind + ":" + url.QueryEscape(k.Scope) + ":" + url.QueryEscape(k.ID)
}

func (c *Collection[T]) membersKey(scope string) string {
	return "{" + c.opts.Namespace + "}:m:" + url.QueryEscape(scope)
}

func (c *Collection[T]) scopesKey() string  { return "{" + c.opts.Namespace + "}:scopes" }
func (c *Collection[T]) changesKey() string { return "{" + c.opts.Namespace + "}:changes" }

func changeKey(k Key) string { return url.QueryEscape(k.Scope) + "/" + url.QueryEscape(k.ID) }

func parseChangeKey(raw string) (Key, error) {
	scope, id, ok := strings.Cut(raw, "/")
	if !ok {
		return Key{}, fmt.Errorf("collection: change key %q names no record", raw)
	}
	s, err := url.QueryUnescape(scope)
	if err != nil {
		return Key{}, fmt.Errorf("collection: change key %q: %w", raw, err)
	}
	i, err := url.QueryUnescape(id)
	if err != nil {
		return Key{}, fmt.Errorf("collection: change key %q: %w", raw, err)
	}
	return Key{Scope: s, ID: i}, nil
}

func (c *Collection[T]) keyOf(value T) (Key, error) {
	k := Key{Scope: c.opts.Scope(value), ID: c.opts.ID(value)}
	if k.ID == "" {
		return Key{}, fmt.Errorf("collection %s: record has an empty id", c.opts.Namespace)
	}
	return k, nil
}

// Close stops following the changelog and persists the loaded scopes'
// snapshots when a snapshot policy is set.
func (c *Collection[T]) Close(ctx context.Context) error {
	c.source.stop()
	c.follower.stop()
	var errs []error
	if c.opts.Snapshot.enabled() {
		for _, scope := range c.loadedScopes() {
			errs = append(errs, c.persistSnapshot(ctx, scope))
		}
	}
	if c.writeBack != nil {
		errs = append(errs, c.writeBack.close(ctx))
	}
	return errors.Join(errs...)
}

// Flush writes every pending write-back operation to L2 now. Without
// WriteBack every write is already in L2 and Flush does nothing.
func (c *Collection[T]) Flush(ctx context.Context) error {
	if c.writeBack == nil {
		return nil
	}
	return c.writeBack.Flush(ctx)
}
