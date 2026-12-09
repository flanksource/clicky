package memory

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/maypok86/otter/v2"
	"github.com/maypok86/otter/v2/stats"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type testClock struct{ now atomic.Int64 }

func (c *testClock) NowNano() int64                    { return c.now.Load() }
func (*testClock) Tick(time.Duration) <-chan time.Time { return nil }

type advancingClock struct {
	testClock
	advanceAfterRead atomic.Int64
}

func (c *advancingClock) NowNano() int64 {
	advance := c.advanceAfterRead.Swap(0)
	return c.now.Add(advance) - advance
}

var _ = ginkgo.Describe("Otter options", func() {
	ctx := context.Background()

	ginkgo.It("reports ordered eviction, replacement, expiration and deletion to both listeners", func() {
		clock := new(testClock)
		clock.now.Store(time.Now().UnixNano())
		atomicEvents := make(chan otter.DeletionEvent[string, string], 4)
		events := make(chan otter.DeletionEvent[string, string], 4)
		recorder := stats.NewCounter()
		values, err := NewCache(Options{MaxBytes: 8}, otter.Options[string, string]{
			Clock: clock, StatsRecorder: recorder,
			OnAtomicDeletion: func(e otter.DeletionEvent[string, string]) { atomicEvents <- e },
			OnDeletion:       func(e otter.DeletionEvent[string, string]) { events <- e },
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:large", "large", 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:live", "live", 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:live", "new", time.Second)).To(Succeed())
		clock.now.Add(int64(2 * time.Second))
		Expect(values.Del(ctx, "doc:live")).To(Succeed())
		Expect(values.Set(ctx, "doc:drop", "x", 0)).To(Succeed())
		Expect(values.Del(ctx, "doc:drop")).To(Succeed())
		for _, want := range []otter.DeletionEvent[string, string]{
			{Key: "doc:large", Value: "large", Cause: otter.CauseOverflow},
			{Key: "doc:live", Value: "live", Cause: otter.CauseReplacement},
			{Key: "doc:live", Value: "new", Cause: otter.CauseExpiration},
			{Key: "doc:drop", Value: "x", Cause: otter.CauseInvalidation},
		} {
			Expect(atomicEvents).To(Receive(Equal(want)))
		}
		var delivered []otter.DeletionEvent[string, string]
		for range 4 {
			var event otter.DeletionEvent[string, string]
			Eventually(events).Should(Receive(&event))
			delivered = append(delivered, event)
		}
		Expect(delivered).To(ConsistOf(
			otter.DeletionEvent[string, string]{Key: "doc:large", Value: "large", Cause: otter.CauseOverflow},
			otter.DeletionEvent[string, string]{Key: "doc:live", Value: "live", Cause: otter.CauseReplacement},
			otter.DeletionEvent[string, string]{Key: "doc:live", Value: "new", Cause: otter.CauseExpiration},
			otter.DeletionEvent[string, string]{Key: "doc:drop", Value: "x", Cause: otter.CauseInvalidation},
		))
		Expect(recorder.Snapshot().Evictions).To(Equal(uint64(2)))
	})

	ginkgo.It("passes typed weights and native capacity to Otter", func() {
		values, err := NewCache(Options{}, otter.Options[string, string]{
			InitialCapacity: 8, MaximumWeight: 20,
			Weigher: func(_ string, value string) uint32 { return uint32(len(value)) },
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:a", "value", 0)).To(Succeed())
		entry, ok := values.values.GetEntryQuietly("doc:a")
		Expect(ok).To(BeTrue())
		Expect(entry.Weight).To(Equal(uint32(5)))
		Expect(values.values.GetMaximum()).To(Equal(uint64(20)))
	})

	ginkgo.It("rejects conflicting capacity settings and invalid native options", func() {
		_, err := NewCache(Options{MaxEntries: 2}, otter.Options[string, string]{MaximumSize: 3})
		Expect(err).To(MatchError(ContainSubstring("both set the entry limit")))
		_, err = NewCache(Options{}, otter.Options[string, string]{InitialCapacity: -1})
		Expect(err).To(MatchError(ContainSubstring("initial capacity")))
		_, err = NewCache(Options{MaxBytes: 5}, otter.Options[string, string]{
			RefreshCalculator: otter.RefreshWriting[string, string](time.Second),
		})
		Expect(err).To(MatchError(ContainSubstring("require Otter-managed capacity")))
	})

	ginkgo.It("honors configured access expiry with an ordered byte limit", func() {
		clock := new(testClock)
		clock.now.Store(time.Now().UnixNano())
		values, err := NewCache(Options{MaxBytes: 6, EvictionPolicy: EvictSmallest}, otter.Options[string, string]{
			Clock: clock, ExpiryCalculator: otter.ExpiryAccessing[string, string](time.Second),
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:large", "large", 0)).To(Succeed())
		Expect(values.Set(ctx, "doc:keep", "k", 0)).To(Succeed())
		clock.now.Add(int64(750 * time.Millisecond))
		Expect(values.Get(ctx, "doc:keep")).To(Equal("k"))
		clock.now.Add(int64(500 * time.Millisecond))
		Expect(values.Set(ctx, "doc:new", "new", 0)).To(Succeed())
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{
			{Key: "doc:keep", Value: "k", Found: true}, {Key: "doc:new", Value: "new", Found: true},
		}))
	})

	ginkgo.It("reclaims expired entries when a read has extended the earliest indexed deadline", func() {
		clock := new(testClock)
		clock.now.Store(time.Now().UnixNano())
		values, err := NewCache(Options{MaxBytes: 6, EvictionPolicy: EvictSmallest}, otter.Options[string, string]{Clock: clock})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:extended", "x", 30*time.Second)).To(Succeed())
		Expect(values.Set(ctx, "doc:expired", "large", 35*time.Second)).To(Succeed())
		clock.now.Add(int64(20 * time.Second))
		// Model the interval after Otter extends a deadline and before the read updates the capacity index.
		values.values.SetExpiresAfter("doc:extended", 25*time.Second)
		clock.now.Add(int64(16 * time.Second))
		Expect(values.Set(ctx, "doc:new", "new", 0)).To(Succeed())
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{
			{Key: "doc:extended", Value: "x", Found: true}, {Key: "doc:new", Value: "new", Found: true},
		}))
	})

	ginkgo.It("reclaims a key that expires between selecting and evicting a live victim", func() {
		clock := new(advancingClock)
		clock.now.Store(time.Now().UnixNano())
		const expiring, live = "small", "newvalue"
		values, err := NewCache(Options{MaxBytes: int64(len(expiring) + len(live)), EvictionPolicy: EvictLargest}, otter.Options[string, string]{
			Clock: clock, Executor: func(run func()) { run() },
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:expiring", expiring, 10*time.Second)).To(Succeed())
		Expect(values.Set(ctx, "doc:live", live, 0)).To(Succeed())
		unlock := values.capacity.lockWrites()
		defer unlock()
		values.capacity.mu.Lock()
		values.capacity.maxBytes = 10
		values.capacity.mu.Unlock()
		clock.now.Add(int64(9 * time.Second))
		clock.advanceAfterRead.Store(int64(2 * time.Second))
		values.trim()
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{{Key: "doc:live", Value: live, Found: true}}))
	})

	ginkgo.It("gives byte listeners independent copies and reports sorted-set deletions", func() {
		events := make(chan otter.DeletionEvent[string, []byte], 2)
		var submissions atomic.Int32
		values, err := New(Options{}, otter.Options[string, []byte]{
			Executor: func(run func()) {
				submissions.Add(1)
				run()
			},
			OnAtomicDeletion: func(e otter.DeletionEvent[string, []byte]) {
				if len(e.Value) > 0 {
					e.Value[0] = '!'
				}
			},
			OnDeletion: func(e otter.DeletionEvent[string, []byte]) { events <- e },
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:a", []byte("value"), 0)).To(Succeed())
		Expect(values.Del(ctx, "doc:a")).To(Succeed())
		Expect(events).To(Receive(Equal(otter.DeletionEvent[string, []byte]{
			Key: "doc:a", Value: []byte("value"), Cause: otter.CauseInvalidation,
		})))
		Expect(values.ZAdd(ctx, "doc:z", 1, "member")).To(Succeed())
		Expect(values.Del(ctx, "doc:z")).To(Succeed())
		Expect(events).To(Receive(Equal(otter.DeletionEvent[string, []byte]{
			Key: "doc:z", Cause: otter.CauseInvalidation,
		})))
		_, err = values.Get(ctx, "doc:a")
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
		Expect(submissions.Load()).To(BeNumerically(">=", 2))
	})

	ginkgo.It("indexes Otter loads and asynchronous replacements for prefix queries", func() {
		clock := new(testClock)
		clock.now.Store(time.Now().UnixNano())
		values, err := NewCache(Options{}, otter.Options[string, string]{
			Clock: clock, RefreshCalculator: otter.RefreshWriting[string, string](time.Second),
		})
		Expect(err).NotTo(HaveOccurred())
		var calls atomic.Int32
		loader := otter.LoaderFunc[string, string](func(context.Context, string) (string, error) {
			if calls.Add(1) == 1 {
				return "first", nil
			}
			return "second", nil
		})
		Expect(values.GetOrLoad(ctx, "doc:load", loader)).To(Equal("first"))
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{{Key: "doc:load", Value: "first", Found: true}}))
		clock.now.Add(int64(2 * time.Second))
		Expect(values.GetOrLoad(ctx, "doc:load", loader)).To(Equal("first"))
		Eventually(func() []Entry[string] { return collectEntries(ctx, values) }).Should(Equal([]Entry[string]{
			{Key: "doc:load", Value: "second", Found: true},
		}))
	})

	ginkgo.DescribeTable("keeps the explicit deadline when expiry changes during a reload",
		func(ttl time.Duration) {
			clock := new(testClock)
			clock.now.Store(time.Now().UnixNano())
			values, err := NewCache(Options{}, otter.Options[string, string]{
				Clock: clock, RefreshCalculator: otter.RefreshWriting[string, string](time.Second),
			})
			Expect(err).NotTo(HaveOccurred())
			const key = "doc:refresh"
			Expect(values.Set(ctx, key, "original", time.Minute)).To(Succeed())
			clock.now.Add(int64(2 * time.Second))
			started, released := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(released) })
			defer release()
			loader := otter.LoaderFunc[string, string](func(context.Context, string) (string, error) {
				close(started)
				<-released
				return "refreshed", nil
			})
			Expect(values.GetOrLoad(ctx, key, loader)).To(Equal("original"))
			Eventually(started).Should(BeClosed())
			Expect(values.Expire(ctx, key, ttl)).To(Succeed())
			before, live := values.values.GetEntryQuietly(key)
			Expect(live).To(BeTrue())
			clock.now.Add(int64(time.Second))
			release()
			Eventually(values.Get).WithArguments(ctx, key).Should(Equal("refreshed"))
			after, live := values.values.GetEntryQuietly(key)
			Expect(live).To(BeTrue())
			Expect(after.ExpiresAtNano).To(Equal(before.ExpiresAtNano))
		},
		ginkgo.Entry("persistence", time.Duration(0)),
		ginkgo.Entry("a finite deadline", 10*time.Second),
	)

	ginkgo.It("lets a bounded loader read a cached dependency while concurrent writes proceed", func() {
		values, err := NewCache[string](Options{MaxBytes: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:token", "key", 0)).To(Succeed())
		ctx, cancel := context.WithCancel(ctx)
		started, released := make(chan struct{}), make(chan struct{})
		release := sync.OnceFunc(func() { close(released) })
		defer release()
		defer cancel()
		loader := otter.LoaderFunc[string, string](func(ctx context.Context, _ string) (string, error) {
			close(started)
			<-released
			return values.GetOrLoad(ctx, "doc:token", nil)
		})
		loaded, written := make(chan error, 1), make(chan error, 1)
		go func() {
			_, err := values.GetOrLoad(ctx, "doc:load", loader)
			loaded <- err
		}()
		Eventually(started).Should(BeClosed())
		go func() { written <- values.Set(ctx, "doc:large", "large", 0) }()
		Eventually(written).Should(Receive(BeNil()))
		release()
		Eventually(loaded).Should(Receive(BeNil()))
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{
			{Key: "doc:load", Value: "key", Found: true}, {Key: "doc:token", Value: "key", Found: true},
		}))
	})

	ginkgo.It("enforces the byte limit on loaded values before returning", func() {
		values, err := NewCache[string](Options{MaxBytes: 6})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:large", "large", 0)).To(Succeed())
		loader := otter.LoaderFunc[string, string](func(context.Context, string) (string, error) { return "new", nil })
		Expect(values.GetOrLoad(ctx, "doc:load", loader)).To(Equal("new"))
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{{Key: "doc:load", Value: "new", Found: true}}))
	})

	ginkgo.It("reclaims an expired load before evicting a live value", func() {
		clock := new(testClock)
		clock.now.Store(time.Now().UnixNano())
		values, err := NewCache(Options{MaxBytes: 5, EvictionPolicy: EvictSmallest}, otter.Options[string, string]{
			Clock: clock, ExpiryCalculator: otter.ExpiryCreating[string, string](time.Second),
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "doc:keep", "key", time.Minute)).To(Succeed())
		unlock := sync.OnceFunc(values.capacity.lockWrites())
		defer unlock()
		loaded := make(chan error, 1)
		go func() {
			loader := otter.LoaderFunc[string, string](func(context.Context, string) (string, error) { return "new", nil })
			_, err := values.GetOrLoad(ctx, "doc:load", loader)
			loaded <- err
		}()
		Eventually(func() bool {
			_, live := values.values.GetEntryQuietly("doc:load")
			return live
		}).Should(BeTrue())
		clock.now.Add(int64(2 * time.Second))
		values.trim()
		unlock()
		Eventually(loaded).Should(Receive(BeNil()))
		Expect(collectEntries(ctx, values)).To(Equal([]Entry[string]{
			{Key: "doc:keep", Value: "key", Found: true},
		}))
	})
})
