package collection

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

// slowStore is an L2 whose record writes can be paused or failed, and which
// counts the batches it applies.
type slowStore struct {
	cache.ChangeStore
	applied atomic.Int32
	failing atomic.Bool
	paused  chan struct{}
}

func (s *slowStore) Apply(ctx context.Context, batch cache.ConditionalBatch) (bool, error) {
	if batch.Changes != nil {
		if s.paused != nil {
			<-s.paused
		}
		if s.failing.Load() {
			return false, errors.New("L2 unavailable")
		}
		s.applied.Add(1)
	}
	return s.ChangeStore.Apply(ctx, batch)
}

// nonBlockingErrors reports errors without stalling a flusher that keeps
// failing once the harness channel is full.
func nonBlockingErrors(h *harness) func(*Options[run]) {
	return func(opts *Options[run]) {
		opts.OnError = func(err error) {
			select {
			case h.errors <- err:
			default:
			}
		}
	}
}

func withWriteBack(queue int, interval time.Duration) func(*Options[run]) {
	return func(opts *Options[run]) {
		opts.WriteBack = &WriteBack{QueueSize: queue, FlushInterval: interval}
	}
}

func (h *harness) l2Record(k Key) (bool, error) {
	_, err := h.store.Get(context.Background(), "{runs}:r:"+k.Scope+":"+k.ID)
	if errors.Is(err, cache.ErrKeyNotFound) {
		return false, nil
	}
	return err == nil, err
}

var _ = Describe("WriteBack", func() {
	var (
		h      *harness
		remote *slowStore
		fixed  []run
	)
	BeforeEach(func() {
		h = newHarness()
		remote = &slowStore{ChangeStore: h.store}
		fixed = runs()
	})
	openWriteBack := func(opts ...func(*Options[run])) *Collection[run] {
		return h.open(append([]func(*Options[run]){func(o *Options[run]) { o.Store = remote }}, opts...)...)
	}

	It("serves a write from L1, queries and other reads before L2 holds it", func() {
		c := openWriteBack(withWriteBack(1024, time.Hour))
		Expect(c.Put(context.Background(), fixed[0])).To(Succeed())

		Expect(h.l2Record(Key{Scope: fixed[0].Environment, ID: fixed[0].ID})).To(BeFalse(), "not flushed yet")
		Expect(c.Evict(context.Background(), Key{Scope: fixed[0].Environment, ID: fixed[0].ID})).To(Succeed())
		Expect(c.Get(context.Background(), Key{Scope: fixed[0].Environment, ID: fixed[0].ID})).To(Equal(fixed[0]),
			"an evicted, unflushed record is read from the pending overlay")
		page, err := c.Query(context.Background(), Query[run]{Scopes: []string{fixed[0].Environment}})
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(page.Items)).To(Equal([]string{fixed[0].ID}), "a scope loaded before the flush sees the pending record")
	})

	It("flushes in the background, and a new process reads what was flushed", func() {
		c := openWriteBack(withWriteBack(1024, 5*time.Millisecond))
		k := Key{Scope: fixed[0].Environment, ID: fixed[0].ID}
		Expect(c.Put(context.Background(), fixed[0])).To(Succeed())
		Eventually(func() (bool, error) { return h.l2Record(k) }).Should(BeTrue())

		other := h.open()
		Expect(other.Get(context.Background(), k)).To(Equal(fixed[0]))
	})

	It("coalesces repeated writes to a record into one L2 write of its latest state", func() {
		c := openWriteBack(withWriteBack(1024, time.Hour))
		k := Key{Scope: fixed[0].Environment, ID: fixed[0].ID}
		for _, status := range []string{"running", "failed", "passed"} {
			r := fixed[0]
			r.Status = status
			Expect(c.Put(context.Background(), r)).To(Succeed())
		}
		Expect(c.Flush(context.Background())).To(Succeed())
		Expect(remote.applied.Load()).To(Equal(int32(1)))

		entries, err := h.store.ReadChanges(context.Background(), cache.ChangeRead{Key: "{runs}:changes", Limit: 10})
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(1))
		Expect(entries[0].Change.Kind).To(Equal(cache.Added), "L2 never saw the record, so its one event is an add")
		other := h.open()
		Expect(other.Get(context.Background(), k)).To(HaveField("Status", "passed"))
	})

	It("flushes inline once the queue is full", func() {
		c := openWriteBack(withWriteBack(2, time.Hour))
		for _, r := range fixed[:3] {
			Expect(c.Put(context.Background(), r)).To(Succeed())
		}
		Expect(remote.applied.Load()).To(BeNumerically(">=", 1))
	})

	It("keeps serving and retries when L2 fails, reporting the failure", func() {
		remote.failing.Store(true)
		c := openWriteBack(withWriteBack(1024, 5*time.Millisecond), nonBlockingErrors(h))
		k := Key{Scope: fixed[0].Environment, ID: fixed[0].ID}
		Expect(c.Put(context.Background(), fixed[0])).To(Succeed())
		Eventually(h.errors).Should(Receive(MatchError(ContainSubstring("L2 unavailable"))))
		Expect(c.Get(context.Background(), k)).To(Equal(fixed[0]))

		remote.failing.Store(false)
		Eventually(func() (bool, error) { return h.l2Record(k) }).Should(BeTrue())
	})

	It("drains pending writes on Close", func() {
		c, err := New(context.Background(), Options[run]{
			Namespace: "runs", ID: func(r run) string { return r.ID }, Scope: func(r run) string { return r.Environment },
			Store: remote, TTL: time.Hour, PollInterval: 10 * time.Millisecond, OnError: func(error) {},
			WriteBack: &WriteBack{FlushInterval: time.Hour},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(c.Put(context.Background(), fixed[0])).To(Succeed())
		Expect(c.Close(context.Background())).To(Succeed())
		Expect(h.l2Record(Key{Scope: fixed[0].Environment, ID: fixed[0].ID})).To(BeTrue())
	})

	It("does not tell listeners again when its own flush comes back through the changelog", func() {
		c := openWriteBack(withWriteBack(1024, 5*time.Millisecond))
		changes := recordChanges(c)
		Expect(c.Put(context.Background(), fixed[0])).To(Succeed())
		Eventually(func() (bool, error) { return h.l2Record(Key{Scope: fixed[0].Environment, ID: fixed[0].ID}) }).Should(BeTrue())
		Consistently(func() int { return len(changes()) }, 100*time.Millisecond).Should(Equal(1))
	})

	It("reads a source-loaded record back after restart without the source", func() {
		o := newOrigin(fixed[0])
		k := Key{Scope: fixed[0].Environment, ID: fixed[0].ID}
		c := openWriteBack(withWriteBack(1024, 5*time.Millisecond), withSource(o, 0))
		Expect(c.Get(context.Background(), k)).To(Equal(fixed[0]))
		Expect(c.Flush(context.Background())).To(Succeed())

		restarted := h.open(withSource(o, 0))
		Expect(restarted.Get(context.Background(), k)).To(Equal(fixed[0]))
		Expect(o.reads.Load()).To(Equal(int32(1)))
	})
})
