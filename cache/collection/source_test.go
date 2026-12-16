package collection

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

// origin is a system of record the collection caches: it counts its reads and
// can be made to block or fail.
type origin struct {
	mu     sync.Mutex
	rows   map[Key]run
	reads  atomic.Int32
	gate   chan struct{}
	failed error
}

func newOrigin(rows ...run) *origin {
	o := &origin{rows: map[Key]run{}}
	for _, r := range rows {
		o.set(r)
	}
	return o
}

func (o *origin) set(r run) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.rows[Key{Scope: r.Environment, ID: r.ID}] = r
}

func (o *origin) remove(k Key) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.rows, k)
}

func (o *origin) read(ctx context.Context, k Key) (run, error) {
	o.reads.Add(1)
	if o.gate != nil {
		<-o.gate
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.failed != nil {
		return run{}, o.failed
	}
	r, ok := o.rows[k]
	if !ok {
		return run{}, ErrNotFound
	}
	return r, nil
}

func withSource(o *origin, refreshAfter time.Duration) func(*Options[run]) {
	return func(opts *Options[run]) {
		opts.Source = o.read
		opts.RefreshAfter = refreshAfter
	}
}

func recordChanges(c *Collection[run]) func() []Change[run] {
	var mu sync.Mutex
	var seen []Change[run]
	c.Listen(func(change Change[run]) {
		mu.Lock()
		seen = append(seen, change)
		mu.Unlock()
	})
	return func() []Change[run] {
		mu.Lock()
		defer mu.Unlock()
		return append([]Change[run](nil), seen...)
	}
}

var _ = Describe("Source read-through", func() {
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

	It("reads L1, then L2, then the source, storing what the source returns", func() {
		o := newOrigin(first)
		c := h.open(withSource(o, 0))

		Expect(c.Get(context.Background(), key)).To(Equal(first))
		Expect(c.Get(context.Background(), key)).To(Equal(first))
		Expect(o.reads.Load()).To(Equal(int32(1)), "the second read is an L1 hit")

		other := h.open(withSource(o, 0))
		Expect(other.Get(context.Background(), key)).To(Equal(first))
		Expect(o.reads.Load()).To(Equal(int32(1)), "another process reads the stored record from L2")
	})

	It("reports a record the source does not have as not found", func() {
		c := h.open(withSource(newOrigin(), 0))
		_, err := c.Get(context.Background(), key)
		Expect(errors.Is(err, ErrNotFound)).To(BeTrue(), "got %v", err)
	})

	It("loads a record once however many readers miss it together", func() {
		o := newOrigin(first)
		o.gate = make(chan struct{})
		c := h.open(withSource(o, 0))
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer GinkgoRecover()
				Expect(c.Get(context.Background(), key)).To(Equal(first))
			}()
		}
		Eventually(o.reads.Load).Should(Equal(int32(1)))
		close(o.gate)
		wg.Wait()
		Expect(o.reads.Load()).To(Equal(int32(1)))
	})

	It("keeps an explicit refresh when an older cold read finishes later", func(ctx SpecContext) {
		entered, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		older := h.open(func(opts *Options[run]) {
			opts.Source = func(context.Context, Key) (run, error) {
				close(entered)
				<-release
				return first, nil
			}
		})
		latest := first
		latest.Status = "completed"
		writer := h.open(withSource(newOrigin(latest), 0))
		done := make(chan run, 1)
		go func() {
			defer GinkgoRecover()
			got, err := older.Get(ctx, key)
			Expect(err).NotTo(HaveOccurred())
			done <- got
		}()
		Eventually(entered).Should(BeClosed())
		Expect(writer.Refresh(ctx, key)).To(Succeed())
		release <- struct{}{}
		Eventually(done).Should(Receive(Equal(latest)))
		reader := h.open()
		Expect(reader.Get(ctx, key)).To(Equal(latest))
	})

	It("keeps the explicit result when an older selective response finishes later", func(ctx SpecContext) {
		entered, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		latest := first
		latest.Status = "completed"
		reader := h.open(func(opts *Options[run]) {
			opts.Prewarm = Prewarm{All: true, Batch: 8}
			opts.Source = func(ctx context.Context, _ Key) (run, error) {
				Expect(SourceReason(ctx)).To(Equal(LoadRefresh))
				return latest, nil
			}
			opts.SourceMany = func(ctx context.Context, _ string, _ []string) ([]run, error) {
				Expect(SourceReason(ctx)).To(Equal(LoadScheduled))
				close(entered)
				<-release
				return nil, nil
			}
		})
		Expect(reader.Put(ctx, first)).To(Succeed())
		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			_, err := reader.refreshSelective(ctx, key.Scope, []string{key.ID})
			done <- err
		}()
		Eventually(entered).Should(BeClosed())
		Expect(reader.Refresh(ctx, key)).To(Succeed())
		release <- struct{}{}
		Eventually(done).Should(Receive(Succeed()))
		Expect(reader.Get(ctx, key)).To(Equal(latest))
	})

	It("refreshes changed records, deletes gone ones and leaves unchanged ones silent", func() {
		o := newOrigin(first)
		c := h.open(withSource(o, 0))
		Expect(c.Get(context.Background(), key)).To(Equal(first))
		changes := recordChanges(c)

		Expect(c.Refresh(context.Background(), key)).To(Succeed())
		Expect(changes()).To(BeEmpty(), "an unchanged record emits nothing")

		updated := first
		updated.Status = "failed"
		o.set(updated)
		Expect(c.Refresh(context.Background(), key)).To(Succeed())
		Expect(c.Get(context.Background(), key)).To(Equal(updated))

		o.remove(key)
		Expect(c.Refresh(context.Background(), key)).To(Succeed())
		_, err := c.Get(context.Background(), key)
		Expect(errors.Is(err, ErrNotFound)).To(BeTrue(), "got %v", err)

		kinds := []cache.ChangeKind{}
		for _, change := range changes() {
			kinds = append(kinds, change.Kind)
		}
		Expect(kinds).To(Equal([]cache.ChangeKind{cache.Updated, cache.Removed}))
	})

	It("keeps an unchanged source refresh silent when only L2 holds the record", func() {
		ctx := context.Background()
		o := newOrigin(first)
		writer := h.open(withSource(o, 0))
		Expect(writer.Put(ctx, first)).To(Succeed())
		reader := h.open(withSource(o, 0))
		tail, err := reader.tail(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(reader.Refresh(ctx, key)).To(Succeed())
		Expect(reader.tail(ctx)).To(Equal(tail))
	})

	It("rejects a snapshot update after revalidating the record unchanged", func(ctx SpecContext) {
		c := h.open(withSource(newOrigin(first), 0))
		Expect(c.Put(ctx, first)).To(Succeed())
		changes := recordChanges(c)
		snapshot, update, err := c.UpdateSnapshot(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Expect(c.Refresh(ctx, key)).To(Succeed())
		snapshot.Status = "stale"
		Expect(update(snapshot)).To(BeFalse())
		Expect(c.Get(ctx, key)).To(Equal(first))
		Expect(changes()).To(BeEmpty())
	})

	It("serves the held record and refreshes it in the background after RefreshAfter", func() {
		o := newOrigin(first)
		c := h.open(withSource(o, 20*time.Millisecond))
		Expect(c.Get(context.Background(), key)).To(Equal(first))

		updated := first
		updated.Status = "failed"
		o.set(updated)
		time.Sleep(30 * time.Millisecond)
		Expect(c.Get(context.Background(), key)).To(Equal(first), "the read after RefreshAfter still serves what L1 holds")
		Eventually(func() (run, error) { return c.Get(context.Background(), key) }).Should(Equal(updated))
	})

	It("reports a failed background refresh and keeps serving", func() {
		o := newOrigin(first)
		c := h.open(withSource(o, time.Millisecond), nonBlockingErrors(h))
		Expect(c.Get(context.Background(), key)).To(Equal(first))
		o.mu.Lock()
		o.failed = errors.New("database unavailable")
		o.mu.Unlock()
		time.Sleep(5 * time.Millisecond)

		Expect(c.Get(context.Background(), key)).To(Equal(first))
		Eventually(h.errors).Should(Receive(MatchError(ContainSubstring("database unavailable"))))
	})

	It("rejects RefreshAfter without a Source", func() {
		_, err := New(context.Background(), Options[run]{Namespace: "runs", ID: func(r run) string { return r.ID },
			TTL: time.Hour, OnError: func(error) {}, RefreshAfter: time.Second})
		Expect(err).To(MatchError(ContainSubstring("requires a Source")))
	})
})
