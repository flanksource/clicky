package collection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
)

const (
	// touchFlushInterval paces the coalesced flush of accesses to L2.
	touchFlushInterval = time.Second
	// touchedPerEvent bounds how many ids one touched changelog event names.
	touchedPerEvent = 128
	// scoreReadBatch bounds the members one ZMSCORE reads.
	scoreReadBatch = 1000
)

// Reference is a collection's ranking field: a record's last_ref is the later
// of this time and its last access. Build one with Ref or a `cache:"ref"` tag.
type Reference[T any] struct {
	name string
	at   func(T) time.Time
	path []int
}

// Ref ranks records by at, the record's updated-at time, and their last
// access.
func Ref[T any](at func(T) time.Time) *Reference[T] {
	return &Reference[T]{name: "func", at: at}
}

// touches coalesces this process's accesses until the next flush, by scope.
type touches struct {
	flushing sync.Mutex
	mu       sync.Mutex
	pending  map[string]map[string]float64
}

func newTouches() *touches { return &touches{pending: map[string]map[string]float64{}} }

// A cold scope must see local writes even between take and the L2 rank update.
func (t *touches) unflushed(scope string) map[string]float64 {
	t.flushing.Lock()
	defer t.flushing.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	return maps.Clone(t.pending[scope])
}

func (t *touches) record(k Key, at int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := t.pending[k.Scope]
	if ids == nil {
		ids = map[string]float64{}
		t.pending[k.Scope] = ids
	}
	ids[k.ID] = max(ids[k.ID], float64(at))
}

// at is k's access not yet flushed, in unix milliseconds; 0 without one.
func (t *touches) at(k Key) int64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return int64(t.pending[k.Scope][k.ID])
}

// dropScope drops scope's pending accesses: the scope is gone.
func (t *touches) dropScope(scope string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.pending, scope)
}

// forget drops k's pending access: it named no record.
func (t *touches) forget(k Key) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.pending[k.Scope], k.ID)
}

func (t *touches) take() map[string]map[string]float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	taken := t.pending
	t.pending = map[string]map[string]float64{}
	return taken
}

// restore puts back a flush that failed, so the next flush retries it.
func (t *touches) restore(scope string, ids map[string]float64) {
	for id, at := range ids {
		t.record(Key{Scope: scope, ID: id}, int64(at))
	}
}

func (c *Collection[T]) refKey(scope string) string {
	return c.scopeKey("ref", scope)
}

func (c *Collection[T]) now() time.Time { return c.opts.clock() }

// refAt is value's ref field in unix milliseconds; 0 without a ref.
func (c *Collection[T]) refAt(value T) int64 {
	if c.indexes.ref == nil {
		return 0
	}
	if at := c.indexes.ref.at(value); !at.IsZero() {
		return at.UnixMilli()
	}
	return 0
}

// Touch records an explicit viewer access. It updates any Freshness policy
// and raises last_ref for ranked collections. A touch in a prewarmed scope
// may read and promote a record to L0. It requires a ranking ref or a
// Freshness policy with a store that supports cache.ScoreRaiser.
func (c *Collection[T]) Touch(ctx context.Context, keys ...Key) error {
	if c.refs == nil && !c.tracksViews() {
		return fmt.Errorf("collection %s: Touch needs a ranking ref or a Freshness policy with cache.ScoreRaiser", c.opts.Namespace)
	}
	var errs []error
	now := c.now()
	for _, k := range keys {
		c.touch(k)
		if c.warmScopeOf(k.Scope) != nil && !c.inL0(k) {
			_, err := c.get(ctx, k)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					c.refs.forget(k)
				}
				errs = append(errs, err)
				continue
			}
		}
		if c.tracksViews() {
			at := now.UnixMilli()
			c.source.views.record(k, at)
			c.updateView(k, time.UnixMilli(at))
		}
	}
	return errors.Join(errs...)
}

func (c *Collection[T]) touchRead(k Key) {
	if !c.opts.Prewarm.ExplicitTouches {
		c.touch(k)
	}
}

// TouchWhere touches every record of scope the filters select, as Query
// selects them.
func (c *Collection[T]) TouchWhere(ctx context.Context, scope string, filters map[string][]string) error {
	if c.refs == nil && !c.tracksViews() {
		return fmt.Errorf("collection %s: TouchWhere needs a ranking ref or a Freshness policy with cache.ScoreRaiser", c.opts.Namespace)
	}
	page, err := c.Query(ctx, Query[T]{Scopes: []string{scope}, Filters: filters})
	if err != nil {
		return err
	}
	keys := make([]Key, 0, len(page.Items))
	for _, item := range page.Items {
		k, err := c.keyOf(item)
		if err != nil {
			return err
		}
		keys = append(keys, k)
	}
	return c.Touch(ctx, keys...)
}

// touch records an access to k now, for the next flush and in the ranks this
// process holds.
func (c *Collection[T]) touch(k Key) {
	if c.refs == nil {
		return
	}
	at := c.now().UnixMilli()
	c.refs.record(k, at)
	c.raiseRank(k, at)
}

// raiseRank lifts k's last_ref in its loaded scope's index and L0.
func (c *Collection[T]) raiseRank(k Key, at int64) {
	if w := c.warmScopeOf(k.Scope); w != nil {
		w.raise(k.ID, at)
	}
	st := c.scope(k.Scope)
	st.mu.Lock()
	defer st.mu.Unlock()
	if m, ok := st.members[k.ID]; ok && st.loaded && at > m.LastRef {
		m.LastRef = at
		st.members[k.ID] = m
	}
}

// LastRef is k's last_ref as this process ranks it, when its scope is loaded
// and indexes it.
func (c *Collection[T]) LastRef(k Key) (time.Time, bool) {
	st := c.scope(k.Scope)
	st.mu.RLock()
	defer st.mu.RUnlock()
	m, ok := st.members[k.ID]
	if !st.loaded || !ok {
		return time.Time{}, false
	}
	return time.UnixMilli(m.LastRef), true
}

// PeekL0 reads a resident value without promoting or raising its rank.
func (c *Collection[T]) PeekL0(k Key) (T, bool) {
	var zero T
	if p := c.opts.Prewarm; p.ExplicitTouches && p.Since > 0 {
		if w := c.warmScopeOf(k.Scope); w != nil {
			w.mu.Lock()
			defer w.mu.Unlock()
			if e := w.entries[k.ID]; e != nil && !e.stale && w.ranks[k.ID] >= p.sinceFloor(c.now()) {
				return e.value, true
			}
		}
		return zero, false
	}
	if e, ok := c.l0Get(k); ok && !e.stale {
		return e.value, true
	}
	return zero, false
}

// flushTouches writes the coalesced accesses: per scope one ZADD GT on its
// ref set and the touched changelog events naming them.
func (c *Collection[T]) flushTouches(ctx context.Context) error {
	viewErr := c.flushViews(ctx)
	if c.refs == nil {
		return viewErr
	}
	c.refs.flushing.Lock()
	defer c.refs.flushing.Unlock()
	pending := c.refs.take()
	var errs []error
	for _, scope := range slices.Sorted(maps.Keys(pending)) {
		if err := c.flushScope(ctx, scope, pending[scope]); err != nil {
			c.refs.restore(scope, pending[scope])
			errs = append(errs, fmt.Errorf("collection %s: flush accesses of %q: %w", c.opts.Namespace, scope, err))
		}
	}
	return errors.Join(viewErr, errors.Join(errs...))
}

func (c *Collection[T]) flushScope(ctx context.Context, scope string, ids map[string]float64) error {
	key := c.refKey(scope)
	if err := c.raiser.ZAddGT(ctx, key, ids); err != nil {
		return err
	}
	if err := c.opts.Store.Expire(ctx, key, c.opts.TTL); err != nil {
		return err
	}
	if err := c.trimRefs(ctx, scope); err != nil {
		return err
	}
	if err := c.retain(ctx, scope, ids); err != nil {
		return err
	}
	events := touchedEvents(scope, slices.Sorted(maps.Keys(ids)), c.now())
	for chunk := range slices.Chunk(events, 256) {
		if err := c.opts.Store.AppendChanges(ctx, cache.ChangeBatch{Key: c.changesKey(), Limit: c.opts.ChangeRetention, Events: chunk}); err != nil {
			return err
		}
	}
	return nil
}

// retain moves the accessed records' payload and revision, and the scope's
// membership and scope sets, out to TTL after each access, in one round trip;
// it does nothing without RetainFromRef. An access older than the key's
// expiry (a write's ref field) leaves it as it is.
func (c *Collection[T]) retain(ctx context.Context, scope string, ids map[string]float64) error {
	if c.extender == nil {
		return nil
	}
	deadlines := make(map[string]time.Time, 2*len(ids)+2)
	var latest float64
	for id, at := range ids {
		k, deadline := Key{Scope: scope, ID: id}, time.UnixMilli(int64(at)).Add(c.opts.TTL)
		deadlines[c.key("r", k)], deadlines[c.key("v", k)] = deadline, deadline
		latest = max(latest, at)
	}
	sets := time.UnixMilli(int64(latest)).Add(c.opts.TTL)
	deadlines[c.membersKey(scope)], deadlines[c.scopesKey()] = sets, sets
	if err := c.extender.ExtendExpiry(ctx, deadlines); err != nil {
		return fmt.Errorf("retain accessed records: %w", err)
	}
	return nil
}

// trimRefs keeps a prewarmed scope's ref set to 4×Count by rank and to Since
// by score.
func (c *Collection[T]) trimRefs(ctx context.Context, scope string) error {
	p := c.opts.Prewarm
	key := c.refKey(scope)
	if p.Count > 0 {
		if err := c.opts.Store.ZRemRangeByRank(ctx, key, 0, -int64(4*p.Count)-1); err != nil {
			return err
		}
	}
	if p.Since > 0 {
		return c.opts.Store.ZRemRangeByScore(ctx, key, cache.NegInf, cache.Exclusive(float64(c.now().Add(-p.Since).UnixMilli())))
	}
	return nil
}

// touchedEvents name the touched ids, touchedPerEvent ids an event.
func touchedEvents(scope string, ids []string, at time.Time) []cache.Change {
	var out []cache.Change
	for chunk := range slices.Chunk(ids, touchedPerEvent) {
		out = append(out, idsEvent(cache.Touched, scope, chunk, at))
	}
	return out
}

// idsEvent names scope's ids as "<scope>/<id>,<id>…", each part
// query-escaped; without ids it names the scope alone, "<scope>/".
func idsEvent(kind cache.ChangeKind, scope string, ids []string, at time.Time) cache.Change {
	escaped := make([]string, len(ids))
	for i, id := range ids {
		escaped[i] = url.QueryEscape(id)
	}
	return cache.Change{Kind: kind, Key: url.QueryEscape(scope) + "/" + strings.Join(escaped, ","), At: at}
}

// parseIDs reads an idsEvent key; a key naming the scope alone has no ids.
func parseIDs(raw string) (string, []string, error) {
	scope, list, ok := strings.Cut(raw, "/")
	if !ok {
		return "", nil, fmt.Errorf("collection: change %q names no scope", raw)
	}
	s, err := url.QueryUnescape(scope)
	if err != nil {
		return "", nil, fmt.Errorf("collection: change %q: %w", raw, err)
	}
	if list == "" {
		return s, nil, nil
	}
	var ids []string
	for part := range strings.SplitSeq(list, ",") {
		id, err := url.QueryUnescape(part)
		if err != nil {
			return "", nil, fmt.Errorf("collection: change %q: %w", raw, err)
		}
		ids = append(ids, id)
	}
	return s, ids, nil
}

// rerank applies another process's touches: it re-reads the touched ids'
// scores and lifts their ranks, and in a prewarmed scope reads the ones that
// now rank inside L0's targets from L2.
func (c *Collection[T]) rerank(ctx context.Context, scope string, ids []string) error {
	st := c.scope(scope)
	st.mu.RLock()
	loaded := st.loaded
	st.mu.RUnlock()
	if !loaded {
		return nil
	}
	scores, err := c.scores(ctx, scope, ids)
	if err != nil {
		return err
	}
	var enter []string
	w := c.warmScopeOf(scope)
	for _, id := range ids {
		at, ok := scores[id]
		if !ok {
			continue
		}
		c.raiseRank(Key{Scope: scope, ID: id}, at)
		if w != nil && !w.holds(id) && w.admits(at, c.opts.Prewarm, c.now()) {
			enter = append(enter, id)
		}
	}
	return c.warmFromL2(ctx, scope, enter, scores)
}

// scores reads ids' last_ref from the scope's ref set, in unix milliseconds.
func (c *Collection[T]) scores(ctx context.Context, scope string, ids []string) (map[string]int64, error) {
	out := make(map[string]int64, len(ids))
	for chunk := range slices.Chunk(ids, scoreReadBatch) {
		scores, err := c.raiser.ZMScore(ctx, c.refKey(scope), chunk)
		if err != nil {
			return nil, fmt.Errorf("collection %s: read ranks of %q: %w", c.opts.Namespace, scope, err)
		}
		for id, score := range scores {
			out[id] = int64(score)
		}
	}
	return out, nil
}
