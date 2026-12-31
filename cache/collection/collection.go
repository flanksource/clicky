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
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/codec"
	"github.com/flanksource/clicky/cache/memory"
)

// ErrNotFound is returned for a record the collection does not hold.
var ErrNotFound = errors.New("collection: record not found")

// ErrConflict is returned when a write lost every retry to concurrent writers.
var ErrConflict = errors.New("collection: concurrent writers kept changing the record")

// ErrMoved is returned for a write to a record's former partition.
var ErrMoved = errors.New("collection: record moved to another partition")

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
	// Partitioned isolates each scope's keys and change feed. It requires
	// explicitly scoped caller access and synchronous writes.
	Partitioned bool
	// PartitionTenant returns the tenant that owns a partition. Moves must
	// stay within a tenant. Nil is appropriate for a single-tenant collection.
	PartitionTenant func(scope string) string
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
	// Equal compares source snapshots for change publication. Nil compares encoded values.
	Equal func(T, T) bool
	// Indexes add derived indexes to the ones `index:` tags declare.
	Indexes []Index[T]
	// Text declares what Query.Text searches, and how.
	Text TextOptions[T]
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
	// RefreshAfter is how long a record read from a source is served before it
	// is re-read, for a type that does not implement Freshness: past it a Get
	// serves the held record and refreshes it in the background (Source), and
	// the prewarm scheduler refreshes it (SourceMany/SourceChanged).
	RefreshAfter time.Duration
	// WriteBack, when set, writes L2 asynchronously; see WriteBack.
	WriteBack *WriteBack
	// Ref declares the record's updated-at time that ranks it, with its last
	// access, as last_ref; a `cache:"ref"` tag on a time.Time field is the tag
	// form. Declaring it requires a Store implementing cache.ScoreRaiser.
	Ref *Reference[T]
	// RetainFromRef keeps each record in L2 until TTL after its last_ref
	// rather than TTL after its last write, so a record read often outlives
	// TTL without being rewritten. A write expires its payload and revision
	// TTL after the later of now and its last_ref; each access flush then
	// moves the accessed records' payload and revision, and their scope's
	// membership and scope sets, out to TTL after the access, never in. It is
	// the ref's lifetime, not an expiry anchor: L1 keeps TTL and L0 keeps
	// answering pages. It requires a ref, a TTL, no expiry anchor and a Store
	// implementing cache.ExpiryExtender.
	RetainFromRef bool
	// Prewarm keeps each loaded scope's records in L0. Ranked modes require
	// Ref and SourceMany or SourceChanged. All loads a finite catalog from L2.
	Prewarm Prewarm
	// SourceMany reads the ids' current records in one batch; ids it does not
	// return are gone. It warms and selectively refreshes L0.
	SourceMany SourceMany[T]
	// SourceChanged reads every record of the scope changed since a
	// watermark in one scan. It warms and fully refreshes L0.
	SourceChanged SourceChanged[T]
	// SourceAll reads a whole scope. It populates and reconciles a finite
	// catalog kept with Prewarm.All.
	SourceAll SourceAll[T]
	// QuerySource answers a Query that L0 does not cover, with Limit and
	// Offset pushed down; its rows are returned, not stored. It requires
	// Prewarm.
	QuerySource QuerySource[T]
	// Middleware runs around every source callback, outermost first: rate
	// limits and backoff (cache/limit), tracing.
	Middleware []SourceMiddleware
	// ShareLoads makes processes that miss a record together read its source
	// once, under a lease in L2, and enables RefreshIfOlder. It requires a
	// Source that honors its context deadline (at most 28 seconds under
	// the lease). An explicit Refresh never waits for another process's load.
	ShareLoads bool

	// clock is the time source of ranking, prewarm and refresh scheduling;
	// specs replace it. manual stops the background access flush and refresh
	// scheduler, so specs flush and refresh themselves.
	clock  func() time.Time
	manual bool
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
	warm      map[string]*warmScope[T]
	listeners listeners[T]
	follower  *follower
	source    *sourcing[T]
	writeBack *writeBackStore
	refs      *touches
	raiser    cache.ScoreRaiser
	// extender moves accessed records' L2 expiry out; set by RetainFromRef.
	extender cache.ExpiryExtender
	// hits counts how each scope's reads were answered, by scope.
	hits  sync.Map
	loops background
}

// entry is one record in L1 and L0; size is its encoded payload size.
type entry[T any] struct {
	value    T
	revision uint64
	size     int64
	stale    bool
}

// SizeBytes makes entries memory.Sizable, so Options.Memory can bound L1 by
// bytes.
func (e *entry[T]) SizeBytes() int64 { return e.size }

// New builds a collection and starts following its changelog from its tail.
// It fails on invalid options or an ended ctx. A tail that cannot be read yet
// is reported to OnError and retried; meanwhile reads and writes return the
// store's own errors, and what they load is read again once the tail is known.
func New[T any](ctx context.Context, opts Options[T]) (*Collection[T], error) {
	indexes, err := buildIndexes(opts.Indexes, opts.Expiry)
	if err == nil && opts.Ref != nil {
		err = indexes.declareRefs(opts.Ref)
	}
	if err == nil {
		err = indexes.declareText(opts.Text)
	}
	if err != nil {
		return nil, err
	}
	if err := opts.validate(indexes); err != nil {
		return nil, err
	}
	c := &Collection[T]{opts: opts.withDefaults().guardSources(), indexes: indexes, scopes: map[string]*scopeState{}, warm: map[string]*warmScope[T]{}}
	if indexes.anchor != nil {
		// Records expire by their anchor; the keys around them (scope and
		// membership sets, snapshots, tombstones) live for ttl-l2.
		c.opts.TTL = indexes.anchor.ttl.L2
	}
	if err := c.declareRanking(); err != nil {
		return nil, err
	}
	c.store = c.opts.Store
	if c.opts.WriteBack != nil {
		c.writeBack = newWriteBackStore(c.store, *c.opts.WriteBack, c.opts.OnError)
		c.store = c.writeBack.store()
	}
	c.source = newSourcing(c.opts)
	if c.codec = c.opts.Codec; c.codec == nil {
		if c.codec, err = defaultCodec[T](); err != nil {
			return nil, err
		}
	}
	if c.values, err = memory.NewCache[*entry[T]](c.opts.Memory); err != nil {
		return nil, err
	}
	if c.loops, err = newBackground(); err != nil {
		return nil, err
	}
	if c.follower, err = startFollower(ctx, c); err != nil {
		return nil, err
	}
	c.startLoops()
	return c, nil
}

// declareRanking checks the store can rank records when the collection
// declares a ref.
func (c *Collection[T]) declareRanking() error {
	if c.indexes.ref == nil {
		return nil
	}
	raiser, ok := c.opts.Store.(cache.ScoreRaiser)
	if !ok {
		return fmt.Errorf("collection %s: a ref needs a store that implements cache.ScoreRaiser; %T does not", c.opts.Namespace, c.opts.Store)
	}
	c.raiser, c.refs = raiser, newTouches()
	if !c.opts.RetainFromRef {
		return nil
	}
	if c.extender, ok = c.opts.Store.(cache.ExpiryExtender); !ok {
		return fmt.Errorf("collection %s: RetainFromRef needs a store that implements cache.ExpiryExtender; %T does not", c.opts.Namespace, c.opts.Store)
	}
	return nil
}

func (o Options[T]) validate(indexes indexSet[T]) error {
	anchored := indexes.anchor != nil
	switch {
	case strings.TrimSpace(o.Namespace) == "" || strings.ContainsAny(o.Namespace, "{}"):
		return fmt.Errorf("collection: a namespace without braces is required")
	case o.ID == nil:
		return fmt.Errorf("collection %s: an ID function is required", o.Namespace)
	case o.Partitioned && o.Scope == nil:
		return fmt.Errorf("collection %s: partitioned collections require a Scope function", o.Namespace)
	case o.Partitioned && o.WriteBack != nil:
		return fmt.Errorf("collection %s: partitioned collections require synchronous writes", o.Namespace)
	case !o.Partitioned && o.PartitionTenant != nil:
		return fmt.Errorf("collection %s: PartitionTenant requires a partitioned collection", o.Namespace)
	case !anchored && o.TTL <= 0:
		return fmt.Errorf("collection %s: a positive TTL, or an expiry anchor, is required", o.Namespace)
	case anchored && o.TTL != 0:
		return fmt.Errorf("collection %s: an expiry anchor sets record lifetimes; leave TTL unset", o.Namespace)
	case anchored && o.Prewarm.All:
		return fmt.Errorf("collection %s: prewarm All cannot be combined with an expiry anchor", o.Namespace)
	case o.OnError == nil:
		return fmt.Errorf("collection %s: an OnError handler is required", o.Namespace)
	case o.RetainFromRef && indexes.ref == nil:
		return fmt.Errorf("collection %s: RetainFromRef needs a ref (Options.Ref or a cache:\"ref\" tag)", o.Namespace)
	case o.RetainFromRef && anchored:
		return fmt.Errorf("collection %s: RetainFromRef retains records from their last_ref, which an expiry anchor would override", o.Namespace)
	case o.ChangeRetention < 0 || o.PollInterval < 0:
		return fmt.Errorf("collection %s: change retention and poll interval cannot be negative", o.Namespace)
	}
	if err := o.validateSources(); err != nil {
		return err
	}
	if err := o.validatePrewarm(indexes.ref != nil); err != nil {
		return err
	}
	return o.Snapshot.validate()
}

func (o Options[T]) validateSources() error {
	sourced := o.Source != nil || o.SourceMany != nil || o.SourceChanged != nil
	switch {
	case o.RefreshAfter < 0 || (o.RefreshAfter > 0 && !sourced):
		return fmt.Errorf("collection %s: RefreshAfter must be positive and requires a Source, SourceMany or SourceChanged", o.Namespace)
	case o.ShareLoads && (o.Source == nil || o.WriteBack != nil):
		return fmt.Errorf("collection %s: ShareLoads requires a Source and synchronous writes", o.Namespace)
	case implementsFreshness[T]() && !sourced:
		return fmt.Errorf("collection %s: %T decides its RefreshAfter, which requires a Source, SourceMany or SourceChanged", o.Namespace, *new(T))
	}
	return nil
}

func (o Options[T]) validatePrewarm(ranked bool) error {
	if err := o.Prewarm.validate(); err != nil {
		return fmt.Errorf("collection %s: %w", o.Namespace, err)
	}
	enabled := o.Prewarm.enabled()
	switch {
	case o.SourceAll != nil && !o.Prewarm.All:
		return fmt.Errorf("collection %s: SourceAll populates a complete scope, which needs Prewarm.All", o.Namespace)
	case o.Prewarm.All && o.QuerySource != nil:
		return fmt.Errorf("collection %s: prewarm All cannot be combined with QuerySource", o.Namespace)
	case enabled && !o.Prewarm.All && !ranked:
		return fmt.Errorf("collection %s: Prewarm ranks records by last_ref and needs a ref (Options.Ref or a cache:\"ref\" tag)", o.Namespace)
	case enabled && !o.Prewarm.All && o.SourceMany == nil && o.SourceChanged == nil:
		return fmt.Errorf("collection %s: Prewarm needs a SourceMany or SourceChanged to warm and refresh from", o.Namespace)
	case !enabled && (o.SourceMany != nil || o.SourceChanged != nil):
		return fmt.Errorf("collection %s: SourceMany and SourceChanged warm and refresh L0, which needs Prewarm", o.Namespace)
	case !enabled && o.QuerySource != nil:
		return fmt.Errorf("collection %s: QuerySource answers what L0 does not hold, which needs Prewarm", o.Namespace)
	}
	return nil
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
	if o.clock == nil {
		o.clock = time.Now
	}
	if o.Prewarm.enabled() {
		o.Prewarm = o.Prewarm.withDefaults()
	}
	return o
}

// background runs the collection's own goroutines: the access flush, the
// refresh scheduler and background warms. token names this process's
// refresh leases.
type background struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	token  string
}

func newBackground() (background, error) {
	token, err := leaseToken()
	if err != nil {
		return background{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	return background{ctx: ctx, cancel: cancel, token: token}, nil
}

func (c *Collection[T]) startLoops() {
	if c.opts.manual {
		return
	}
	if c.refs != nil || c.tracksViews() {
		c.loops.wg.Go(func() { c.touchLoop(c.loops.ctx) })
	}
	if c.schedulesL0() || c.opts.Prewarm.adaptive() {
		c.loops.wg.Go(func() { c.refreshLoop(c.loops.ctx) })
	}
}

func (c *Collection[T]) touchLoop(ctx context.Context) {
	ticker := time.NewTicker(touchFlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := c.flushTouches(ctx); err != nil && ctx.Err() == nil {
				c.opts.OnError(err)
			}
		}
	}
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
	return c.scopeKey(kind, k.Scope) + ":" + url.QueryEscape(k.ID)
}

func (c *Collection[T]) membersKey(scope string) string {
	return c.scopeKey("m", scope)
}

func (c *Collection[T]) scopeKey(kind, scope string) string {
	if c.opts.Partitioned {
		return "{" + c.opts.Namespace + "}:partition:" + url.QueryEscape(scope) + ":" + kind
	}
	return "{" + c.opts.Namespace + "}:" + kind + ":" + url.QueryEscape(scope)
}

func (c *Collection[T]) controlPrefix() string {
	if c.opts.Partitioned {
		return "{" + c.opts.Namespace + "}:partitioned:"
	}
	return "{" + c.opts.Namespace + "}:"
}

func (c *Collection[T]) scopesKey() string  { return c.controlPrefix() + "scopes" }
func (c *Collection[T]) changesKey() string { return c.controlPrefix() + "changes" }

func (c *Collection[T]) partitionChangesKey(scope string) string {
	return c.scopeKey("changes", scope)
}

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

// Close stops following the changelog, warming and refreshing, writes the
// accesses not yet flushed, releases its refresh leases, and persists the
// loaded scopes' snapshots when a snapshot policy is set.
func (c *Collection[T]) Close(ctx context.Context) error {
	c.source.stop()
	c.follower.stop()
	c.loops.cancel()
	c.loops.wg.Wait()
	errs := []error{c.flushTouches(ctx)}
	if c.schedulesL0() {
		errs = append(errs, c.releaseLeases(ctx, c.warmScopes()))
	}
	if c.opts.Snapshot.enabled() {
		for _, scope := range c.loadedScopes() {
			errs = append(errs, c.persistSnapshot(ctx, scope))
		}
	}
	if c.writeBack != nil {
		errs = append(errs, c.writeBack.close(ctx))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, st := range c.scopes {
		errs = append(errs, st.closeText())
	}
	return errors.Join(errs...)
}

// Flush writes every pending write-back operation and every coalesced access
// to L2 now. Without WriteBack every write is already in L2.
func (c *Collection[T]) Flush(ctx context.Context) error {
	if c.writeBack == nil {
		return c.flushTouches(ctx)
	}
	return errors.Join(c.flushTouches(ctx), c.writeBack.Flush(ctx))
}
