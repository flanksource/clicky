package collection

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flanksource/clicky/cache"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Source middleware", func() {
	var (
		h     *harness
		first run
		key   Key
	)
	BeforeEach(func() {
		h = newHarness()
		first = runs()[0]
		key = Key{Scope: first.Environment, ID: first.ID}
	})

	It("wraps every source callback, outermost first", func(ctx SpecContext) {
		var calls []SourceCall
		var order []string
		layer := func(name string) SourceMiddleware {
			return func(ctx context.Context, call SourceCall, next func(context.Context) error) error {
				order = append(order, name)
				if name == "outer" {
					calls = append(calls, call)
				}
				return next(ctx)
			}
		}
		o := Options[run]{
			Namespace:     "runs",
			Middleware:    []SourceMiddleware{layer("outer"), layer("inner")},
			Source:        func(context.Context, Key) (run, error) { return first, nil },
			SourceMany:    func(context.Context, string, []string) ([]run, error) { return []run{first}, nil },
			SourceChanged: func(context.Context, string, time.Time) ([]run, error) { return []run{first}, nil },
			SourceAll:     func(context.Context, string) ([]run, error) { return []run{first}, nil },
			QuerySource:   func(context.Context, Query[run]) (Page[run], error) { return Page[run]{Total: 1}, nil },
		}.guardSources()

		Expect(o.Source(ctx, key)).To(Equal(first))
		Expect(o.SourceMany(ctx, "dev", []string{"a", "b"})).To(Equal([]run{first}))
		Expect(o.SourceChanged(ctx, "dev", time.Time{})).To(Equal([]run{first}))
		Expect(o.SourceAll(ctx, "dev")).To(Equal([]run{first}))
		Expect(o.QuerySource(ctx, Query[run]{Scopes: []string{"dev"}})).To(Equal(Page[run]{Total: 1}))
		Expect(calls).To(Equal([]SourceCall{
			{Namespace: "runs", Op: SourceOpOne, Scope: key.Scope, IDs: []string{key.ID}},
			{Namespace: "runs", Op: SourceOpMany, Scope: "dev", IDs: []string{"a", "b"}},
			{Namespace: "runs", Op: SourceOpChanged, Scope: "dev"},
			{Namespace: "runs", Op: SourceOpAll, Scope: "dev"},
			{Namespace: "runs", Op: SourceOpQuery, Scope: "dev"},
		}))
		Expect(order[:4]).To(Equal([]string{"outer", "inner", "outer", "inner"}))
	})

	It("rejects middleware that reports success without a successful read", func() {
		skip := Options[string]{Namespace: "skipped", Middleware: []SourceMiddleware{
			func(context.Context, SourceCall, func(context.Context) error) error { return nil }}}
		_, err := guarded(context.Background(), skip, SourceCall{Op: SourceOpAll}, func(context.Context) ([]string, error) { return []string{"a"}, nil })
		Expect(err).To(MatchError(ContainSubstring("did not succeed")))
	})

	It("keeps a refused read away from the source and reports why it ran", func(ctx SpecContext) {
		o := newOrigin(first)
		refused := errors.New("refused")
		var reasons []LoadReason
		c := h.open(withSource(o, 0), func(opts *Options[run]) {
			opts.Middleware = []SourceMiddleware{func(_ context.Context, call SourceCall, _ func(context.Context) error) error {
				reasons = append(reasons, call.Reason)
				return refused
			}}
		})
		_, err := c.Get(ctx, key)
		Expect(err).To(MatchError(refused))
		Expect(c.Refresh(ctx, key)).To(MatchError(refused))
		Expect(reasons).To(Equal([]LoadReason{LoadMissing, LoadRefresh}))
		Expect(o.reads.Load()).To(BeZero())
	})

	It("waits out a deferred background refresh instead of retrying on every read", func(ctx SpecContext) {
		o := newOrigin(first)
		var attempts atomic.Int32
		c := h.open(withSource(o, time.Millisecond), func(opts *Options[run]) {
			opts.Middleware = []SourceMiddleware{func(ctx context.Context, call SourceCall, next func(context.Context) error) error {
				if call.Reason != LoadScheduled {
					return next(ctx)
				}
				attempts.Add(1)
				return &RefreshDeferred{After: time.Minute}
			}}
		})
		Expect(c.Get(ctx, key)).To(Equal(first))
		Eventually(func() int32 { _, _ = c.Get(ctx, key); return attempts.Load() }).Should(Equal(int32(1)))
		Consistently(func() int32 { _, _ = c.Get(ctx, key); return attempts.Load() }, "100ms", "5ms").Should(Equal(int32(1)))
		Expect(h.errors).To(BeEmpty(), "a deferral is not a failure")
	})
})

type checkStore struct {
	cache.ChangeStore
	batches []int
	failure error
}

func (s *checkStore) SetBatch(ctx context.Context, writes []cache.Write) error {
	s.batches = append(s.batches, len(writes))
	return cache.SetAll(ctx, s.ChangeStore, writes)
}

func (s *checkStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if s.failure != nil && strings.Contains(key, ":checked:") {
		return s.failure
	}
	return s.ChangeStore.Set(ctx, key, value, ttl)
}

func (s *checkStore) Apply(ctx context.Context, batch cache.ConditionalBatch) (bool, error) {
	if s.failure != nil && batch.Writes[0].Delete && strings.Contains(batch.Writes[0].Key, ":load-lease:") {
		return false, s.failure
	}
	return s.ChangeStore.Apply(ctx, batch)
}

var _ = Describe("Shared loads", func() {
	var (
		h     *harness
		first run
		key   Key
	)
	shared := func(o *origin, more ...func(*Options[run])) []func(*Options[run]) {
		return append([]func(*Options[run]){withSource(o, 0), func(opts *Options[run]) { opts.ShareLoads = true }}, more...)
	}
	BeforeEach(func() {
		h = newHarness()
		first = runs()[0]
		key = Key{Scope: first.Environment, ID: first.ID}
	})

	It("reports marker and release failures without discarding the stored result", func(ctx SpecContext) {
		failure := errors.New("bookkeeping unavailable")
		h.store = &checkStore{ChangeStore: h.store, failure: failure}
		c := h.open(shared(newOrigin(first))...)
		Expect(c.Get(ctx, key)).To(Equal(first))
		Expect(h.errors).To(Receive(MatchError(failure)))
		Expect(h.errors).To(Receive(MatchError(failure)))
		Expect(c.Get(ctx, key)).To(Equal(first))
	})

	It("releases the lease when a nested refresh waiter is canceled", func(ctx SpecContext) {
		o := newOrigin(first)
		o.gate = make(chan struct{})
		c := h.open(shared(o)...)
		release := sync.OnceFunc(func() { close(o.gate) })
		defer release()
		leader := make(chan error, 1)
		go func() { leader <- c.Refresh(ctx, key) }()
		Eventually(o.reads.Load).Should(Equal(int32(1)))
		wait, cancel := context.WithCancel(ctx)
		defer cancel()
		result := make(chan error, 1)
		go func() { result <- c.RefreshIfOlder(wait, 0, key) }()
		lease := func() error {
			_, err := h.store.Get(ctx, c.key("load-lease", key))
			return err
		}
		Eventually(lease).Should(Succeed())
		cancel()
		Eventually(result).Should(Receive(MatchError(context.Canceled)))
		Eventually(lease).Should(MatchError(cache.ErrKeyNotFound))
		Expect(o.reads.Load()).To(Equal(int32(1)))
		release()
		Eventually(leader).Should(Receive(BeNil()))
	})

	It("pipelines bulk confirmations in bounded batches", func(ctx SpecContext) {
		store := &checkStore{ChangeStore: h.store}
		h.store = store
		c := h.open(shared(newOrigin(first))...)
		rows := make([]run, recordsPerBatch+1)
		for i := range rows {
			rows[i] = first
			rows[i].ID = strconv.Itoa(i)
		}
		_, _, err := c.applyRefreshed(ctx, key.Scope, rows, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(store.batches).To(Equal([]int{recordsPerBatch, 1}))
	})

	It("bounds missing and stale reads by the load lease", func(ctx SpecContext) {
		var deadlines []time.Time
		c := h.open(func(opts *Options[run]) {
			opts.ShareLoads = true
			opts.Source = func(ctx context.Context, _ Key) (run, error) {
				deadline, ok := ctx.Deadline()
				Expect(ok).To(BeTrue())
				deadlines = append(deadlines, deadline)
				return first, nil
			}
		})
		Expect(c.Get(ctx, key)).To(Equal(first))
		Expect(c.RefreshIfOlder(ctx, 0, key)).To(Succeed())
		Expect(deadlines).To(HaveLen(2))
		for _, deadline := range deadlines {
			Expect(deadline).To(BeTemporally("<", time.Now().Add(loadLeaseTTL)))
		}
	})

	DescribeTable("shares bulk confirmations", func(full bool) {
		ctx := context.Background()
		o := newOrigin(first)
		a := h.open(shared(o, func(opts *Options[run]) {
			opts.Prewarm = Prewarm{All: true}
			opts.SourceMany = func(context.Context, string, []string) ([]run, error) { return []run{first}, nil }
			opts.SourceChanged = func(context.Context, string, time.Time) ([]run, error) { return nil, nil }
		})...)
		Expect(a.Put(ctx, first)).To(Succeed())
		Expect(a.Prewarm(ctx, key.Scope)).To(Succeed())
		Expect(held(a, key.Scope)).To(ContainElement(key.ID))
		if full {
			_, err := a.refreshFull(ctx, key.Scope, a.warmScopeOf(key.Scope))
			Expect(err).NotTo(HaveOccurred())
		} else {
			_, err := a.refreshSelective(ctx, key.Scope, []string{key.ID})
			Expect(err).NotTo(HaveOccurred())
		}
		b := h.open(shared(o)...)
		Expect(b.RefreshIfOlder(ctx, time.Minute, key)).To(Succeed())
		Expect(o.reads.Load()).To(BeZero())
	}, Entry("SourceMany", false), Entry("unchanged after SourceChanged", true))

	It("does not confirm a bulk result that lost its revision guard", func(ctx SpecContext) {
		c := h.open(shared(newOrigin(first))...)
		Expect(c.Put(ctx, first)).To(Succeed())
		stale := first
		stale.Status = "cancelled"
		_, written, err := c.applyRefreshed(ctx, key.Scope, []run{stale}, map[string]uint64{key.ID: 0})
		Expect(err).NotTo(HaveOccurred())
		Expect(written).To(BeZero())
		Expect(c.checkedAt(ctx, key)).To(BeZero())
		Expect(c.Get(ctx, key)).To(Equal(first))
	})

	It("reads the source once for processes that miss a record together", func(ctx SpecContext) {
		o := newOrigin(first)
		o.gate = make(chan struct{})
		a, b := h.open(shared(o)...), h.open(shared(o)...)
		var wg sync.WaitGroup
		for _, c := range []*Collection[run]{a, b, a, b} {
			wg.Go(func() {
				defer GinkgoRecover()
				Expect(c.Get(ctx, key)).To(Equal(first))
			})
		}
		Eventually(o.reads.Load).Should(Equal(int32(1)))
		Consistently(o.reads.Load, "100ms").Should(Equal(int32(1)))
		close(o.gate)
		wg.Wait()
		Expect(o.reads.Load()).To(Equal(int32(1)))
	})

	It("lets a waiting process read the source after the holder fails", func(ctx SpecContext) {
		entered, release := make(chan struct{}), make(chan struct{})
		a := h.open(func(opts *Options[run]) {
			opts.ShareLoads = true
			opts.Source = func(context.Context, Key) (run, error) {
				close(entered)
				<-release
				return run{}, errors.New("unavailable")
			}
		})
		failed := make(chan error, 1)
		go func() { _, err := a.Get(ctx, key); failed <- err }()
		Eventually(entered).Should(BeClosed())
		got := make(chan run, 1)
		b := h.open(shared(newOrigin(first))...)
		go func() {
			defer GinkgoRecover()
			row, err := b.Get(ctx, key)
			Expect(err).NotTo(HaveOccurred())
			got <- row
		}()
		Consistently(got, "60ms").ShouldNot(Receive())
		close(release)
		Eventually(failed).Should(Receive(MatchError(ContainSubstring("unavailable"))))
		Eventually(got).Should(Receive(Equal(first)))
	})

	It("skips a refresh another process made within the allowed age", func(ctx SpecContext) {
		clock := newFakeClock()
		o := newOrigin(first)
		timed := func(opts *Options[run]) { opts.clock = clock.Now }
		a, b := h.open(shared(o, timed)...), h.open(shared(o, timed)...)
		Expect(a.Get(ctx, key)).To(Equal(first))
		updated := first
		updated.Status = "cancelled"
		o.set(updated)

		clock.Advance(4 * time.Second)
		Expect(b.RefreshIfOlder(ctx, 5*time.Second, key)).To(Succeed())
		Expect(o.reads.Load()).To(Equal(int32(1)))

		clock.Advance(2 * time.Second)
		Expect(b.RefreshIfOlder(ctx, 5*time.Second, key)).To(Succeed())
		Expect(b.Get(ctx, key)).To(Equal(updated))
		Expect(a.RefreshIfOlder(ctx, 5*time.Second, key)).To(Succeed())
		Expect(a.Get(ctx, key)).To(Equal(updated), "a skipped refresh still brings in the other process's result")
		Expect(o.reads.Load()).To(Equal(int32(2)))
	})

	It("counts an unchanged refresh as a check without announcing a change", func(ctx SpecContext) {
		clock := newFakeClock()
		o := newOrigin(first)
		c := h.open(shared(o, func(opts *Options[run]) { opts.clock = clock.Now })...)
		Expect(c.Get(ctx, key)).To(Equal(first))
		changes := recordChanges(c)
		clock.Advance(time.Minute)
		Expect(c.RefreshIfOlder(ctx, 5*time.Second, key)).To(Succeed())
		Expect(c.RefreshIfOlder(ctx, 5*time.Second, key)).To(Succeed())
		Expect(o.reads.Load()).To(Equal(int32(2)))
		Expect(changes()).To(BeEmpty())
	})

	It("reads again when the record is gone although it was checked recently", func(ctx SpecContext) {
		o := newOrigin(first)
		c := h.open(shared(o)...)
		Expect(c.Get(ctx, key)).To(Equal(first))
		Expect(c.Delete(ctx, key)).To(Succeed())
		Expect(c.RefreshIfOlder(ctx, time.Hour, key)).To(Succeed())
		Expect(o.reads.Load()).To(Equal(int32(2)))
	})

	It("rejects sharing without a source", func() {
		_, err := New(context.Background(), Options[run]{Namespace: "runs", ID: func(r run) string { return r.ID },
			TTL: time.Hour, OnError: func(error) {}, ShareLoads: true})
		Expect(err).To(MatchError(ContainSubstring("requires a Source")))
	})
})
