package swr

import (
	"context"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sync/atomic"
	"time"
)

var _ = Describe("Local snapshot pool", func() {
	It("drops group accounting only after the last snapshot is evicted", func() {
		pool := NewLocalPool(1024)
		first := &localSnapshot{key: localKey{"documents", "a"}, data: []byte("1")}
		second := &localSnapshot{key: localKey{"documents", "b"}, data: []byte("2")}
		pool.store(first, 0)
		pool.store(second, 0)
		pool.Resize(second.weight())
		Expect(pool.Bytes("documents")).To(Equal(second.weight()))
		pool.Resize(1)
		Expect(pool.sizes).To(BeEmpty())
		Expect(pool.Bytes("documents")).To(BeZero())
	})

	It("reports a background loader panic and releases the stale key for retry", func(ctx SpecContext) {
		now := time.Now()
		pool := NewLocalPool(1024)
		reported := make(chan error, 1)
		options := LocalOptions{
			Group:   "documents",
			Policy:  Policy{FreshFor: time.Second, MaxFreshFor: time.Minute, StaleFor: time.Hour, MaxLocalAge: time.Hour, MaxSharedAge: 2 * time.Hour},
			Now:     func() time.Time { return now },
			OnError: func(err error) { reported <- err },
		}
		_, err := LoadLocal(ctx, pool, options, "key", func(context.Context) (string, error) { return "old", nil })
		Expect(err).NotTo(HaveOccurred())
		now = now.Add(time.Minute)
		value, err := LoadLocal(ctx, pool, options, "key", func(context.Context) (string, error) { panic("refresh failed") })
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(Equal("old"))
		Eventually(reported).Should(Receive(MatchError(ContainSubstring("refresh failed"))))

		options.Force = true
		value, err = LoadLocal(ctx, pool, options, "key", func(context.Context) (string, error) { return "new", nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(Equal("new"))
	})

	It("shares spare capacity, enforces ceilings and revalidates stale hits once", func(ctx SpecContext) {
		now := time.Now()
		pool := NewLocalPool(1024)
		var calls atomic.Int32
		started, release := make(chan struct{}), make(chan struct{})
		options := LocalOptions{Group: "documents", Limit: 512, Policy: Policy{FreshFor: time.Second, MaxFreshFor: time.Minute, StaleFor: time.Hour, MaxLocalAge: time.Hour, MaxSharedAge: 2 * time.Hour}, Now: func() time.Time { return now }, OnError: func(err error) { GinkgoWriter.Println(err) }}
		load := func(context.Context) (string, error) {
			if calls.Add(1) == 2 {
				close(started)
				<-release
				return "new", nil
			}
			return "old", nil
		}
		get := func() string {
			v, err := LoadLocal(ctx, pool, options, "key", load)
			Expect(err).NotTo(HaveOccurred())
			return v
		}
		Expect(get()).To(Equal("old"))
		now = now.Add(time.Minute)
		Expect(get()).To(Equal("old"))
		Eventually(started).Should(BeClosed())
		Expect(get()).To(Equal("old"))
		close(release)
		Eventually(get).Should(Equal("new"))
		Expect(calls.Load()).To(Equal(int32(2)))
		for i := range 100 {
			_, err := LoadLocal(ctx, pool, options, string(rune('A'+i)), load)
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(pool.Bytes("documents")).To(BeNumerically("<=", 512))
	})

	It("stops serving a local snapshot once MaxLocalAge passes, even within ServeUntil", func(ctx SpecContext) {
		now := time.Now()
		pool := NewLocalPool(1024)
		values := []string{"old", "new"}
		var calls atomic.Int32
		load := func(context.Context) (string, error) { return values[calls.Add(1)-1], nil }
		options := LocalOptions{Group: "documents", Limit: 512, Policy: Policy{FreshFor: time.Second, MaxFreshFor: time.Minute, StaleFor: time.Hour, MaxLocalAge: 2 * time.Minute, MaxSharedAge: 2 * time.Hour}, Now: func() time.Time { return now }, OnError: func(err error) { GinkgoWriter.Println(err) }}
		value, err := LoadLocal(ctx, pool, options, "key", load)
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(Equal("old"))
		now = now.Add(10 * time.Minute)
		value, err = LoadLocal(ctx, pool, options, "key", load)
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(Equal("new"))
		Expect(calls.Load()).To(Equal(int32(2)))
	})

	It("releases a cold key when its loader panics", func(ctx SpecContext) {
		now := time.Now()
		pool := NewLocalPool(1024)
		options := LocalOptions{Group: "documents", Limit: 512, Policy: Policy{FreshFor: time.Second, MaxFreshFor: time.Minute, StaleFor: time.Hour, MaxLocalAge: time.Hour, MaxSharedAge: 2 * time.Hour}, Now: func() time.Time { return now }, OnError: func(err error) { GinkgoWriter.Println(err) }}
		Expect(func() {
			_, _ = LoadLocal(ctx, pool, options, "key", func(context.Context) (string, error) { panic("loader failed") })
		}).To(PanicWith("loader failed"))
		retryCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		value, err := LoadLocal(retryCtx, pool, options, "key", func(context.Context) (string, error) { return "recovered", nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(Equal("recovered"))
	})
})
