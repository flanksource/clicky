// Package limit keeps upstream rate limits in a clicky collection, so every
// process that shares the store stops calling an exhausted API together.
//
// Limits are learned from responses, per principal and class. A class is a
// group of requests the caller knows are counted together, such as one route.
// An upstream may report several independent counters under one resource name,
// so classes are never merged because their Resource matches.
package limit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/task"
)

const (
	bucketTTL      = 25 * time.Hour // outlives a daily limit
	shareTimeout   = 2 * time.Second
	writeInterval  = time.Second
	sameWindow     = 5 * time.Second
	secondaryLimit = time.Minute
)

// Priority decides how much of a budget a request may use up.
type Priority uint8

const (
	// OnDemand is a read someone waits for.
	OnDemand Priority = iota
	// Scheduled is background work; it leaves the most in reserve.
	Scheduled
	// Write is a requested mutation: only an actual block stops it.
	Write
)

// Call identifies what a request is counted against. Principal must not
// disclose the credential: use a hash.
type Call struct {
	Principal string
	Class     string
	Priority  Priority
}

// Bucket is what is known of one principal's limit for one class.
type Bucket struct {
	Principal    string    `json:"principal"`
	Class        string    `json:"class"`
	Resource     string    `json:"resource,omitempty"`
	Limit        int       `json:"limit"`
	Remaining    int       `json:"remaining"`
	Used         int       `json:"used"`
	Reset        time.Time `json:"reset,omitzero"`
	BlockedUntil time.Time `json:"blockedUntil,omitzero"`
	ObservedAt   time.Time `json:"observedAt,omitzero"`
	// Failures counts consecutive refusals that named no retry time.
	Failures int `json:"failures,omitempty"`
	// Counters preserves each contributing reset when reported windows overlap.
	Counters []Counter `json:"counters,omitempty"`
}

// Counter keeps the most conservative counts reported for one reset time.
type Counter struct {
	Reset     time.Time `json:"reset"`
	Remaining int       `json:"remaining"`
	Used      int       `json:"used"`
}

func (b Bucket) counters() []Counter {
	if len(b.Counters) != 0 {
		return b.Counters
	}
	return []Counter{{Reset: b.Reset, Remaining: b.Remaining, Used: b.Used}}
}

// ID names the bucket in its collection.
func (b Bucket) ID() string { return b.Principal + "/" + b.Class }

// Blocked reports whether the upstream refuses the class at now.
func (b Bucket) Blocked(now time.Time) bool { return now.Before(b.BlockedUntil) }

// merge combines two observations of a bucket, in any order. The later window's
// counters win, the lower remainder wins within a window, and a block stays
// until it lapses.
func (b Bucket) merge(o Bucket) Bucket {
	next, other := b, o
	if other.Reset.After(next.Reset) {
		next, other = other, next
	}
	if other.BlockedUntil.After(next.BlockedUntil) {
		next.BlockedUntil = other.BlockedUntil
	}
	latest := b
	if o.ObservedAt.After(b.ObservedAt) {
		latest = o
	}
	next.ObservedAt, next.Failures = latest.ObservedAt, latest.Failures
	if len(next.Counters) == 0 && len(other.Counters) == 0 && next.Reset.Equal(other.Reset) {
		next.Remaining, next.Used = min(next.Remaining, other.Remaining), max(next.Used, other.Used)
		return next
	}
	if len(next.Counters) == 0 && next.Reset.Sub(other.Reset) >= sameWindow {
		return next
	}
	next.mergeCounters(other)
	return next
}

func (b *Bucket) mergeCounters(other Bucket) {
	all := slices.Concat(b.counters(), other.counters())
	slices.SortFunc(all, func(a, b Counter) int { return b.Reset.Compare(a.Reset) })
	active := all[:0]
	for _, c := range all {
		if !c.Reset.Equal(b.Reset) && (!c.Reset.After(b.ObservedAt) || b.Reset.Sub(c.Reset) >= sameWindow) {
			break
		}
		if n := len(active); n > 0 && active[n-1].Reset.Equal(c.Reset) {
			active[n-1].Remaining = min(active[n-1].Remaining, c.Remaining)
			active[n-1].Used = max(active[n-1].Used, c.Used)
		} else {
			active = append(active, c)
		}
	}
	b.Remaining, b.Used = active[0].Remaining, active[0].Used
	b.Counters = nil
	if len(active) > 1 {
		b.Counters = active
		for _, c := range active[1:] {
			b.Remaining, b.Used = min(b.Remaining, c.Remaining), max(b.Used, c.Used)
		}
	}
}

// ErrBlocked is returned instead of sending a request the limit forbids.
type ErrBlocked struct {
	Bucket Bucket
	Until  time.Time
}

func (e *ErrBlocked) Error() string {
	return fmt.Sprintf("rate limit for %s reached (%d of %d left), retry after %s",
		e.Bucket.Class, e.Bucket.Remaining, e.Bucket.Limit, e.Until.Format(time.RFC3339))
}

// Reserve is the fraction of a budget each priority leaves unused.
type Reserve struct{ OnDemand, Scheduled float64 }

// DefaultReserve keeps background work from using what on-demand reads need.
var DefaultReserve = Reserve{OnDemand: 0.02, Scheduled: 0.2}

func (r Reserve) of(p Priority) float64 {
	switch p {
	case Scheduled:
		return r.Scheduled
	case OnDemand:
		return r.OnDemand
	default:
		return 0
	}
}

// Options configure Limits.
type Options struct {
	// Namespace prefixes the buckets' keys in Store.
	Namespace string
	// Store is shared by the processes that share the limits; nil keeps them in
	// this process.
	Store cache.ChangeStore
	// Reserve defaults to DefaultReserve.
	Reserve *Reserve
	// OnError receives counter parsing and bucket sharing failures.
	OnError func(error)

	clock func() time.Time
}

// Limits tracks buckets. Reads are answered from this process; writes go to the
// shared store at once when a bucket runs out, and otherwise at most once a
// second.
type Limits struct {
	rows    *collection.Collection[Bucket]
	reserve Reserve
	onError func(error)
	now     func() time.Time
	mu      sync.Mutex
	local   map[string]*tracked
}

type tracked struct {
	bucket   Bucket
	inflight int
	written  time.Time
}

// New opens the shared buckets.
func New(ctx context.Context, opts Options) (*Limits, error) {
	if opts.OnError == nil {
		return nil, errors.New("limit: an OnError handler is required")
	}
	l := &Limits{reserve: DefaultReserve, onError: opts.OnError, now: opts.clock, local: map[string]*tracked{}}
	if opts.Reserve != nil {
		l.reserve = *opts.Reserve
	}
	if l.now == nil {
		l.now = time.Now
	}
	rows, err := collection.New(ctx, collection.Options[Bucket]{
		Namespace: opts.Namespace, Store: opts.Store, ID: Bucket.ID, OnError: opts.OnError,
		Expiry: collection.Expiry(func(b Bucket) time.Time {
			at := b.ObservedAt
			if b.Reset.After(at) {
				at = b.Reset
			}
			if b.BlockedUntil.After(at) {
				at = b.BlockedUntil
			}
			return at
		}, collection.TTL{L1: bucketTTL, L2: bucketTTL}),
	})
	if err != nil {
		return nil, fmt.Errorf("limit: %w", err)
	}
	l.rows = rows
	return l, nil
}

// Close releases the collection. The caller owns the store.
func (l *Limits) Close(ctx context.Context) error { return l.rows.Close(ctx) }

// Buckets lists the known limits of every process sharing the store.
func (l *Limits) Buckets(ctx context.Context) ([]Bucket, error) {
	page, err := l.rows.Query(ctx, collection.Query[Bucket]{})
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := make(map[string]bool, len(page.Items))
	for i, b := range page.Items {
		seen[b.ID()] = true
		if t, ok := l.local[b.ID()]; ok {
			page.Items[i] = t.bucket.merge(b)
		}
	}
	for id, t := range l.local {
		if !seen[id] && !t.bucket.ObservedAt.IsZero() {
			page.Items = append(page.Items, t.bucket)
		}
	}
	return page.Items, nil
}

// Acquire admits a request or returns *ErrBlocked. An admitted request must end
// with Observe or Release.
func (l *Limits) Acquire(ctx context.Context, call Call) error {
	if call.Principal == "" || call.Class == "" {
		return fmt.Errorf("limit: a request needs a principal and a class, got %q", call.Class)
	}
	id := Bucket{Principal: call.Principal, Class: call.Class}.ID()
	shared, found, err := l.rows.Lookup(ctx, collection.Key{ID: id})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l.onError(fmt.Errorf("limit: read %s: %w", call.Class, err))
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.track(call)
	if found {
		t.bucket = t.bucket.merge(shared)
	}
	now := l.now()
	if t.bucket.Blocked(now) {
		return &ErrBlocked{Bucket: t.bucket, Until: t.bucket.BlockedUntil}
	}
	if l.short(t, call.Priority, now) {
		return &ErrBlocked{Bucket: t.bucket, Until: t.bucket.Reset}
	}
	t.inflight++
	return nil
}

// short reports whether the budget left is what p must leave in reserve.
func (l *Limits) short(t *tracked, p Priority, now time.Time) bool {
	b := t.bucket
	if p == Write || b.Limit <= 0 || !now.Before(b.Reset) {
		return false
	}
	return b.Remaining-t.inflight <= int(l.reserve.of(p)*float64(b.Limit))
}

func (l *Limits) track(call Call) *tracked {
	b := Bucket{Principal: call.Principal, Class: call.Class}
	t, ok := l.local[b.ID()]
	if !ok {
		t = &tracked{bucket: b}
		l.local[b.ID()] = t
	}
	return t
}

// Release ends an admitted request that produced no response.
func (l *Limits) Release(call Call) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.track(call).inflight--
}

// Observe ends an admitted request with what its response said.
func (l *Limits) Observe(ctx context.Context, call Call, seen Observation) {
	l.mu.Lock()
	t := l.track(call)
	t.inflight--
	now, before := l.now(), t.bucket
	next := Bucket{Principal: call.Principal, Class: call.Class, ObservedAt: now}
	if seen.Counted {
		next.Resource, next.Limit, next.Remaining, next.Used, next.Reset = seen.Resource, seen.Limit, seen.Remaining, seen.Used, seen.Reset
	} else {
		next.Resource, next.Limit, next.Remaining, next.Used, next.Reset = before.Resource, before.Limit, before.Remaining, before.Used, before.Reset
		next.Counters = before.Counters
	}
	if seen.Refused {
		next.BlockedUntil, next.Failures = refusedUntil(seen, before.Failures, now)
	}
	t.bucket = before.merge(next)
	urgent := before.ObservedAt.IsZero() || t.bucket.BlockedUntil.After(before.BlockedUntil) ||
		l.short(t, Scheduled, now) != l.short(&tracked{bucket: before, inflight: t.inflight}, Scheduled, now)
	write := urgent || now.Sub(t.written) >= writeInterval
	if write {
		t.written = now
	}
	out := t.bucket
	l.mu.Unlock()
	if !write {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shareTimeout)
	defer cancel()
	if err := l.share(ctx, out); err != nil {
		l.onError(fmt.Errorf("limit: share %s: %w", call.Class, err))
	}
}

// refusedUntil is when a refused class may be tried again, and how many
// refusals in a row have named no time.
func refusedUntil(seen Observation, failures int, now time.Time) (time.Time, int) {
	switch {
	case seen.RetryAfter > 0:
		return now.Add(seen.RetryAfter), 0
	case seen.Counted && seen.Remaining == 0 && seen.Reset.After(now):
		return seen.Reset, 0
	}
	failures++
	wait := task.RetryConfig{BaseDelay: secondaryLimit, BackoffFactor: 2, MaxDelay: 15 * time.Minute}
	return now.Add(wait.Delay(failures)), failures
}

func (l *Limits) share(ctx context.Context, b Bucket) error {
	for {
		if created, err := l.rows.Create(ctx, b); created || err != nil {
			return err
		}
		_, err := l.rows.Update(ctx, collection.Key{ID: b.ID()}, func(held *Bucket) error {
			*held = held.merge(b)
			return nil
		})
		if !errors.Is(err, collection.ErrNotFound) {
			return err
		}
	}
}
