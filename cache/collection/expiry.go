package collection

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache"
)

// ErrExpired is returned for a write whose expiry anchor already puts the
// record past its L2 lifetime.
var ErrExpired = errors.New("collection: record is past its L2 lifetime")

// A time.Time field declares the collection's expiry anchor with
// `cache:"ttl-l1=<duration>,ttl-l2=<duration>"`; Options.Expiry is the
// builder form. A collection has at most one anchor.
const cacheTag = "cache"

// ageInterval paces the follower's sweep of records out of L1.
const ageInterval = time.Second

// TTL is how long a record lives in each tier, counted from its expiry anchor.
type TTL struct {
	// L1 is how long the record stays in this process's L1 and in its scope's
	// index; an older record is answered from L2 only.
	L1 time.Duration
	// L2 is how long L2 keeps the record, its revision and its membership.
	L2 time.Duration
}

// Anchor is a collection's expiry anchor: the record time both tiers count
// their TTL from. Build one with Expiry or a `cache:` tag.
type Anchor[T any] struct {
	name string
	at   func(T) time.Time
	ttl  TTL
}

// Expiry anchors record lifetimes on at: L2 drops a record at at+ttl.L2, and
// L1 and the indexes hold it while at+ttl.L1 is in the future.
func Expiry[T any](at func(T) time.Time, ttl TTL) *Anchor[T] {
	return &Anchor[T]{name: "func", at: at, ttl: ttl}
}

func (a *Anchor[T]) validate() error {
	switch {
	case a.at == nil:
		return fmt.Errorf("collection: expiry anchor %q has no time function", a.name)
	case a.ttl.L1 <= 0 || a.ttl.L2 <= 0:
		return fmt.Errorf("collection: expiry anchor %q needs positive ttl-l1 and ttl-l2, got %s and %s", a.name, a.ttl.L1, a.ttl.L2)
	case a.ttl.L1 > a.ttl.L2:
		return fmt.Errorf("collection: expiry anchor %q keeps records in L1 (%s) longer than in L2 (%s)", a.name, a.ttl.L1, a.ttl.L2)
	}
	return nil
}

// tagCache reads a `cache:` tag: "ref" declares the ranking field, and
// ttl-l1/ttl-l2 durations the expiry anchor; one field may declare both.
func tagCache[T any](field reflect.StructField, path []int, spec string) (*Anchor[T], *Reference[T], error) {
	if field.Type != timeType {
		return nil, nil, fmt.Errorf("collection: an expiry anchor or ref on field %s must be a time.Time, not %s", field.Name, field.Type)
	}
	at := func(value T) time.Time {
		if v := fieldAt(reflect.ValueOf(value), path); v.IsValid() {
			return v.Interface().(time.Time)
		}
		return time.Time{}
	}
	var anchor *Anchor[T]
	var ref *Reference[T]
	for option := range strings.SplitSeq(spec, ",") {
		if option == "ref" {
			ref = &Reference[T]{name: jsonName(field), at: at, path: path}
			continue
		}
		key, raw, _ := strings.Cut(option, "=")
		d, err := time.ParseDuration(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("collection: field %s cache tag %q: %w", field.Name, option, err)
		}
		if anchor == nil {
			anchor = &Anchor[T]{name: jsonName(field), at: at}
		}
		switch key {
		case "ttl-l1":
			anchor.ttl.L1 = d
		case "ttl-l2":
			anchor.ttl.L2 = d
		default:
			return nil, nil, fmt.Errorf("collection: field %s has unknown cache tag option %q", field.Name, key)
		}
	}
	return anchor, ref, nil
}

// expireAt is when L2 drops value: TTL after the later of now and its last_ref
// with RetainFromRef, zero without an anchor, and ErrExpired when an anchor's
// deadline has passed.
func (c *Collection[T]) expireAt(k Key, value T) (time.Time, error) {
	if c.opts.RetainFromRef {
		return time.UnixMilli(max(c.now().UnixMilli(), c.refAt(value), c.refs.at(k))).Add(c.opts.TTL), nil
	}
	a := c.indexes.anchor
	if a == nil {
		return time.Time{}, nil
	}
	at := a.at(value)
	if at.IsZero() {
		return time.Time{}, fmt.Errorf("collection %s: record %s/%s has a zero %s, its expiry anchor", c.opts.Namespace, k.Scope, k.ID, a.name)
	}
	deadline := at.Add(a.ttl.L2)
	if !deadline.After(time.Now()) {
		return time.Time{}, fmt.Errorf("%w: %s/%s expired at %s", ErrExpired, k.Scope, k.ID, deadline.Format(time.RFC3339))
	}
	return deadline, nil
}

// recordWrite sets key until expireAt, or for the collection's TTL without one.
func (c *Collection[T]) recordWrite(key string, value []byte, expireAt time.Time) cache.Write {
	if expireAt.IsZero() {
		return cache.Write{Key: key, Value: value, TTL: c.opts.TTL}
	}
	return cache.Write{Key: key, Value: value, ExpireAt: expireAt}
}

// setTTL is what a membership or scope set lives for after a write: the
// collection's TTL, or longer when the record outlives it.
func (c *Collection[T]) setTTL(expireAt time.Time) time.Duration {
	return max(c.opts.TTL, time.Until(expireAt))
}

// liveL2 reports whether L2 still keeps value.
func (c *Collection[T]) liveL2(value T) bool {
	a := c.indexes.anchor
	return a == nil || a.at(value).Add(a.ttl.L2).After(time.Now())
}

// hold puts a record in L1 for as long as it is resident, and drops it from
// L1 and reports false when it is not. It returns the entry, which L0 shares.
func (c *Collection[T]) hold(ctx context.Context, k Key, record stored[T]) (*entry[T], bool, error) {
	e := &entry[T]{value: record.value, revision: record.revision, size: record.size}
	ttl := c.opts.TTL
	if a := c.indexes.anchor; a != nil {
		ttl = time.Until(a.at(record.value).Add(a.ttl.L1))
	}
	l1Key := c.key("r", k)
	if ttl <= 0 {
		return e, false, c.values.Del(ctx, l1Key)
	}
	if err := c.values.Set(ctx, l1Key, e, ttl); err != nil {
		return e, false, fmt.Errorf("collection %s: cache %s/%s: %w", c.opts.Namespace, k.Scope, k.ID, err)
	}
	return e, true, nil
}

// residentAt reports whether a filed member is still resident at now: in its
// anchor's L1 window, or held in L0 (prewarmed). In a prewarmed scope only
// those two are indexed, so an indexed member past its anchor is in L0.
func (c *Collection[T]) residentAt(m member, now time.Time) bool {
	return c.opts.Prewarm.enabled() || c.anchorResident(m, now)
}

// anchorResident reports whether a filed member is in its anchor's L1 window;
// every member is without an anchor.
func (c *Collection[T]) anchorResident(m member, now time.Time) bool {
	a := c.indexes.anchor
	return a == nil || m.Anchor+a.ttl.L1.Milliseconds() > now.UnixMilli()
}

// residentFloor is the lowest membership score still in the L1 window.
func (c *Collection[T]) residentFloor(now time.Time) cache.Bound {
	return cache.Exclusive(float64(now.Add(-c.indexes.anchor.ttl.L1).UnixMilli()))
}

// pruneExpired drops the scope's members whose anchor is past L2; their
// payloads have expired with them.
func (c *Collection[T]) pruneExpired(ctx context.Context, scope string, now time.Time) error {
	ceiling := cache.Inclusive(float64(now.Add(-c.indexes.anchor.ttl.L2).UnixMilli()))
	if err := c.store.ZRemRangeByScore(ctx, c.membersKey(scope), cache.NegInf, ceiling); err != nil {
		return fmt.Errorf("collection %s: prune expired members of %q: %w", c.opts.Namespace, scope, err)
	}
	return nil
}

// ageOut drops the loaded scopes' members whose L1 window has passed, from
// the index and L1. Aging out is not a change: listeners are not told.
func (c *Collection[T]) ageOut(ctx context.Context) error {
	if c.indexes.anchor == nil {
		return nil
	}
	now := time.Now()
	var errs []error
	for _, scope := range c.loadedScopes() {
		w := c.warmScopeOf(scope)
		st := c.scope(scope)
		st.mu.Lock()
		var aged []string
		for id, m := range st.members {
			if !c.anchorResident(m, now) && (w == nil || !w.holds(id)) {
				aged = append(aged, id)
			}
		}
		for _, id := range aged {
			st.drop(id)
		}
		st.changed += len(aged)
		st.mu.Unlock()
		for _, id := range aged {
			errs = append(errs, c.values.Del(ctx, c.key("r", Key{Scope: scope, ID: id})))
		}
	}
	return errors.Join(errs...)
}

// residentMembers keeps the members still in their L1 window.
func (c *Collection[T]) residentMembers(members map[string]member) map[string]member {
	now := time.Now()
	for id, m := range members {
		if !c.anchorResident(m, now) {
			delete(members, id)
		}
	}
	return members
}
