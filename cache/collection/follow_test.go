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

// stalledLog is an L2 whose changelog reads fail while stalled.
type stalledLog struct {
	cache.ChangeStore
	stalled atomic.Bool
}

func (s *stalledLog) ReadChanges(ctx context.Context, req cache.ChangeRead) ([]cache.ChangeEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.stalled.Load() {
		return nil, context.DeadlineExceeded
	}
	return s.ChangeStore.ReadChanges(ctx, req)
}

var _ = Describe("opening while the changelog cannot be read", func() {
	ctx := context.Background()
	var (
		h      *harness
		log    *stalledLog
		writer *Collection[run]
	)
	BeforeEach(func() {
		h = newHarness()
		log = &stalledLog{ChangeStore: h.store}
		log.stalled.Store(true)
		writer = h.open()
	})
	openStalled := func(opts ...func(*Options[run])) *Collection[run] {
		GinkgoHelper()
		return h.open(append(opts, nonBlockingErrors(h), func(o *Options[run]) { o.Store = log })...)
	}
	statuses := func(c *Collection[run]) func() (map[string]string, error) {
		return func() (map[string]string, error) {
			page, err := c.Query(ctx, Query[run]{Scopes: []string{"dev"}})
			out := map[string]string{}
			for _, r := range page.Items {
				out[r.ID] = r.Status
			}
			return out, err
		}
	}

	It("reports the failure, then follows every process's writes once the log answers", func() {
		first, second, third := runs()[0], runs()[3], runs()[6]
		put(writer, first)
		c := openStalled()
		Expect(h.errors).To(Receive(MatchError(And(ContainSubstring("read changelog tail"), ContainSubstring("deadline exceeded")))))
		Expect(statuses(c)()).To(Equal(map[string]string{"r00": first.Status}))

		By("reloading what changed before it knew the log's tail")
		first.Status = "changed"
		put(writer, first, second)
		log.stalled.Store(false)
		Eventually(statuses(c)).Should(Equal(map[string]string{"r00": "changed", "r03": second.Status}))

		By("following the writes after it")
		put(writer, third)
		Eventually(statuses(c)).Should(HaveKeyWithValue("r06", third.Status))
	})

	It("re-reads a partitioned record another process overwrote before it knew the log's tail", func() {
		partitioned := func(o *Options[run]) { o.Partitioned = true }
		other, c := h.open(partitioned), openStalled(partitioned)
		mine := runs()[0]
		put(c, mine)
		theirs := mine
		theirs.Status = "changed"
		put(other, theirs)

		log.stalled.Store(false)
		Eventually(func() (run, error) { return c.Get(ctx, Key{Scope: mine.Environment, ID: mine.ID}) }).Should(Equal(theirs))
	})

	It("writes no snapshot until it knows which changes one would cover", func() {
		put(writer, runs()[0])
		c := openStalled(func(o *Options[run]) { o.Snapshot = SnapshotPolicy{Every: 1} })
		Expect(statuses(c)()).To(HaveKey("r00"))
		_, err := h.store.Get(ctx, c.snapshotKey("dev", ""))
		Expect(err).To(MatchError(cache.ErrKeyNotFound))

		log.stalled.Store(false)
		Eventually(func() error {
			if _, err := statuses(c)(); err != nil {
				return err
			}
			_, err := h.store.Get(ctx, c.snapshotKey("dev", ""))
			return err
		}).Should(Succeed())
	})

	It("fails when the caller gave up", func() {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := New(cancelled, Options[run]{Namespace: "runs", ID: func(r run) string { return r.ID }, Store: log, TTL: time.Hour, OnError: func(error) {}})
		Expect(errors.Is(err, context.Canceled)).To(BeTrue(), "%v", err)
	})
})
