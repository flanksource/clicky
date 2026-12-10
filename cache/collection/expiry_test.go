package collection

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"slices"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

type job struct {
	ID          string    `json:"id"`
	Environment string    `json:"environment" index:"-"`
	Status      string    `json:"status" index:"-"`
	StartedAt   time.Time `json:"startedAt" index:"-,sort"`
}

type taggedJob struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"startedAt" index:"-,sort" cache:"ttl-l1=1h,ttl-l2=3h"`
}

func startedAt(j job) time.Time { return j.StartedAt }

var hourly = TTL{L1: time.Hour, L2: 3 * time.Hour}

// countingStore counts the L2 reads a collection makes, changelog reads aside.
type countingStore struct {
	cache.ChangeStore
	reads atomic.Int64
	mgets atomic.Int64
	lists atomic.Int64
}

func (s *countingStore) Get(ctx context.Context, key string) ([]byte, error) {
	s.reads.Add(1)
	return s.ChangeStore.Get(ctx, key)
}

func (s *countingStore) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	s.reads.Add(1)
	s.mgets.Add(1)
	return s.ChangeStore.MGet(ctx, keys)
}

func (s *countingStore) ZRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) ([]string, error) {
	s.reads.Add(1)
	s.lists.Add(1)
	return s.ChangeStore.ZRangeByScore(ctx, key, lower, upper)
}

func (s *countingStore) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	s.reads.Add(1)
	s.lists.Add(1)
	return s.ChangeStore.ZRevRange(ctx, key, start, stop)
}

// caughtUp waits until c's follower has read every change, so the reads it
// makes for this process's own writes are over.
func caughtUp(c *Collection[job]) {
	tail, err := c.tail(context.Background())
	Expect(err).NotTo(HaveOccurred())
	Eventually(c.follower.position).Should(Equal(tail))
}

func openJobs(store cache.ChangeStore, ttl TTL, opts ...func(*Options[job])) *Collection[job] {
	o := Options[job]{
		Namespace: "jobs", ID: func(j job) string { return j.ID }, Scope: func(j job) string { return j.Environment },
		Store: store, Expiry: Expiry(startedAt, ttl), PollInterval: 10 * time.Millisecond,
		OnError: func(err error) { GinkgoWriter.Println("collection:", err) },
	}
	for _, opt := range opts {
		opt(&o)
	}
	c, err := New(context.Background(), o)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func jobIDs(js []job) []string {
	out := make([]string, 0, len(js))
	for _, j := range js {
		out = append(out, j.ID)
	}
	return out
}

func queryIDs(c *Collection[job], q Query[job]) []string {
	page, err := c.Query(context.Background(), q)
	Expect(err).NotTo(HaveOccurred())
	return jobIDs(page.Items)
}

func memoryStore() cache.ChangeStore { return cache.NewMemory().(cache.ChangeStore) }

var _ = DescribeTable("expiry declarations are checked when the collection is built",
	func(build func() error, want string) {
		Expect(build()).To(MatchError(ContainSubstring(want)))
	},
	Entry("a tag and an option together", func() error {
		_, err := buildIndexes[taggedJob](nil, Expiry(func(j taggedJob) time.Time { return j.StartedAt }, hourly))
		return err
	}, "2 expiry anchors"),
	Entry("two anchor tags", func() error {
		type bad struct {
			A time.Time `cache:"ttl-l1=1h,ttl-l2=2h"`
			B time.Time `cache:"ttl-l1=1h,ttl-l2=2h"`
		}
		_, err := buildIndexes[bad](nil, nil)
		return err
	}, "2 expiry anchors"),
	Entry("an anchor on a field that is not a time.Time", func() error {
		type bad struct {
			Name string `cache:"ttl-l1=1h,ttl-l2=2h"`
		}
		_, err := buildIndexes[bad](nil, nil)
		return err
	}, "must be a time.Time"),
	Entry("a zero builder ttl", func() error {
		_, err := buildIndexes[job](nil, Expiry(startedAt, TTL{L2: time.Hour}))
		return err
	}, "needs positive ttl-l1 and ttl-l2"),
	Entry("a negative tag ttl", func() error {
		type bad struct {
			At time.Time `cache:"ttl-l1=-1h,ttl-l2=2h"`
		}
		_, err := buildIndexes[bad](nil, nil)
		return err
	}, "needs positive ttl-l1 and ttl-l2"),
	Entry("an L1 longer than L2", func() error {
		_, err := buildIndexes[job](nil, Expiry(startedAt, TTL{L1: 2 * time.Hour, L2: time.Hour}))
		return err
	}, "longer than in L2"),
	Entry("an unknown cache tag option", func() error {
		type bad struct {
			At time.Time `cache:"ttl-l1=1h,ttl-l3=2h"`
		}
		_, err := buildIndexes[bad](nil, nil)
		return err
	}, `unknown cache tag option "ttl-l3"`),
	Entry("a TTL beside an anchor", func() error {
		_, err := New(context.Background(), Options[job]{Namespace: "jobs", ID: func(j job) string { return j.ID },
			TTL: time.Hour, Expiry: Expiry(startedAt, hourly), OnError: func(error) {}})
		return err
	}, "leave TTL unset"),
)

var _ = Describe("Expiry anchors", func() {
	ctx := context.Background()

	It("give a record the same expiry in tag and builder form, and key the schema on the TTLs", func() {
		tagged, err := buildIndexes[taggedJob](nil, nil)
		Expect(err).NotTo(HaveOccurred())
		built, err := buildIndexes[job](nil, Expiry(startedAt, hourly))
		Expect(err).NotTo(HaveOccurred())
		longer, err := buildIndexes[job](nil, Expiry(startedAt, TTL{L1: time.Hour, L2: 4 * time.Hour}))
		Expect(err).NotTo(HaveOccurred())

		Expect(tagged.anchor.ttl).To(Equal(built.anchor.ttl))
		Expect(tagged.anchor.at(taggedJob{StartedAt: epoch})).To(Equal(built.anchor.at(job{StartedAt: epoch})))
		Expect(tagged.memberScore(taggedJob{StartedAt: epoch})).To(Equal(float64(epoch.UnixMilli())))
		Expect(longer.hash).NotTo(Equal(built.hash))
	})

	It("refuses a Put already past anchor+ttl-l2 and stores nothing", func() {
		c := openJobs(memoryStore(), hourly)
		late := job{ID: "late", Environment: "dev", StartedAt: time.Now().Add(-hourly.L2 - time.Minute)}

		Expect(c.Put(ctx, late)).To(MatchError(ErrExpired))
		_, err := c.Get(ctx, Key{Scope: "dev", ID: "late"})
		Expect(err).To(MatchError(ErrNotFound))
	})

	It("answers a record older than ttl-l1 from L2 without holding it in L1 or the index", func() {
		c := openJobs(memoryStore(), hourly)
		now := time.Now()
		put := func(js ...job) {
			for _, j := range js {
				Expect(c.Put(ctx, j)).To(Succeed())
			}
		}
		put(job{ID: "fresh", Environment: "dev", StartedAt: now.Add(-10 * time.Minute)},
			job{ID: "old", Environment: "dev", StartedAt: now.Add(-2 * time.Hour)})
		old := Key{Scope: "dev", ID: "old"}

		got, err := c.Get(ctx, old)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.ID).To(Equal("old"))
		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}, Since: now.Add(-30 * time.Minute), Desc: true})).To(Equal([]string{"fresh"}))
		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}, Since: now.Add(-150 * time.Minute), Desc: true})).To(Equal([]string{"fresh", "old"}))
		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}, Desc: true})).To(Equal([]string{"fresh", "old"}))

		_, l1Err := c.values.Get(ctx, c.key("r", old))
		Expect(l1Err).To(HaveOccurred(), "an L1-expired record is not re-admitted")
		_, indexed, loaded := c.indexedRevision(old)
		Expect([]bool{indexed, loaded}).To(Equal([]bool{false, true}))
	})

	It("ages a record out of L1 after ttl-l1, serves it from L2 until ttl-l2, then forgets it", func() {
		c := openJobs(memoryStore(), TTL{L1: 300 * time.Millisecond, L2: 3 * time.Second})
		anchor := time.Now().Truncate(time.Millisecond)
		k := Key{Scope: "dev", ID: "j"}
		Expect(c.Put(ctx, job{ID: "j", Environment: "dev", StartedAt: anchor})).To(Succeed())
		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}, Since: anchor})).To(Equal([]string{"j"}))

		Eventually(func() bool { _, indexed, _ := c.indexedRevision(k); return indexed }, 2*time.Second, 20*time.Millisecond).Should(BeFalse())
		_, err := c.Get(ctx, k)
		Expect(err).NotTo(HaveOccurred())
		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}, Since: anchor.Add(-time.Hour)})).To(Equal([]string{"j"}))

		Eventually(func() error { _, err := c.Get(ctx, k); return err }, 5*time.Second, 50*time.Millisecond).Should(MatchError(ErrNotFound))
		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}})).To(BeEmpty())
	})

	It("answers a range query and its counts as a full scan of the records would", func() {
		c := openJobs(memoryStore(), hourly)
		now := time.Now().Truncate(time.Millisecond)
		var all []job
		for i := range 24 {
			all = append(all, job{ID: fmt.Sprintf("j%02d", i), Environment: []string{"dev", "qa"}[i%2],
				Status: []string{"passed", "failed", "running"}[i%3], StartedAt: now.Add(-time.Duration(i) * 7 * time.Minute)})
		}
		for _, j := range all {
			Expect(c.Put(ctx, j)).To(Succeed())
		}
		queries := []Query[job]{
			{Since: now.Add(-30 * time.Minute)},
			{Since: now.Add(-30 * time.Minute), Until: now.Add(-10 * time.Minute)},
			{Since: now.Add(-45 * time.Minute), Filters: map[string][]string{"status": {"!failed"}}},
			{Since: now.Add(-2 * time.Hour)},
			{Since: now.Add(-2 * time.Hour), Until: now.Add(-90 * time.Minute), Filters: map[string][]string{"status": {"passed"}}},
			{Until: now.Add(-time.Hour)},
			{},
		}
		for _, q := range queries {
			want := rangeOracle(all, q)
			q.Desc = true
			Expect(queryIDs(c, q)).To(Equal(jobIDs(want)), "query %+v", q)
			q.Offset, q.Limit = 1, 2
			page, err := c.Query(ctx, q)
			Expect(err).NotTo(HaveOccurred())
			Expect(page.Total).To(Equal(len(want)))
			Expect(page.HasMore).To(Equal(len(want) > 3))
			Expect(jobIDs(page.Items)).To(Equal(jobIDs(want[min(1, len(want)):min(3, len(want))])), "the page skips one match and holds at most two")
			counts, err := c.Counts(ctx, q, "status")
			Expect(err).NotTo(HaveOccurred())
			Expect(counts).To(Equal(statusCounts(rangeOracle(all, Query[job]{Since: q.Since, Until: q.Until}))))
		}
	})

	It("answers a range inside ttl-l1 from the resident indexes with no L2 reads", func() {
		store := &countingStore{ChangeStore: memoryStore()}
		c := openJobs(store, hourly)
		now := time.Now()
		for i := range 6 {
			Expect(c.Put(ctx, job{ID: fmt.Sprintf("j%d", i), Environment: "dev", StartedAt: now.Add(-time.Duration(i) * 30 * time.Minute)})).To(Succeed())
		}
		resident := Query[job]{Scopes: []string{"dev"}, Since: now.Add(-40 * time.Minute), Desc: true}
		Expect(queryIDs(c, resident)).To(Equal([]string{"j0", "j1"}))
		caughtUp(c)
		store.reads.Store(0)

		Expect(queryIDs(c, resident)).To(Equal([]string{"j0", "j1"}))
		Expect(store.reads.Load()).To(BeZero())

		Expect(queryIDs(c, Query[job]{Scopes: []string{"dev"}, Since: now.Add(-100 * time.Minute), Desc: true})).To(Equal([]string{"j0", "j1", "j2", "j3"}))
		Expect(store.mgets.Load()).To(BeNumerically(">", 0))
	})

	It("installs a snapshot holding only the members still inside ttl-l1", func() {
		store := &countingStore{ChangeStore: memoryStore()}
		ttl := TTL{L1: 400 * time.Millisecond, L2: time.Hour}
		snapshots := func(o *Options[job]) { o.Snapshot = SnapshotPolicy{Every: 1} }
		writer := openJobs(store, ttl, snapshots)
		aging := time.Now()
		Expect(writer.Put(ctx, job{ID: "aging", Environment: "dev", StartedAt: aging})).To(Succeed())
		Expect(writer.Put(ctx, job{ID: "fresh", Environment: "dev", StartedAt: aging.Add(30 * time.Minute)})).To(Succeed())
		Expect(queryIDs(writer, Query[job]{Scopes: []string{"dev"}, Since: aging.Add(-100 * time.Millisecond)})).To(ConsistOf("aging", "fresh"))
		Expect(writer.Close(ctx)).To(Succeed())
		Eventually(func() bool { return time.Now().After(aging.Add(ttl.L1)) }).Should(BeTrue())

		reader := openJobs(store, ttl, snapshots)
		store.lists.Store(0)
		Expect(queryIDs(reader, Query[job]{Scopes: []string{"dev"}, Since: time.Now().Add(-100 * time.Millisecond)})).To(Equal([]string{"fresh"}))
		Expect(store.lists.Load()).To(BeZero(), "the scope loads from the snapshot, not a rebuild")
		_, indexed, _ := reader.indexedRevision(Key{Scope: "dev", ID: "aging"})
		Expect(indexed).To(BeFalse())
	})
})

// rangeOracle is what a range query selects, by brute force over the records.
func rangeOracle(all []job, q Query[job]) []job {
	var out []job
	for _, j := range all {
		at := j.StartedAt.UnixMilli()
		inRange := (q.Since.IsZero() || at >= q.Since.UnixMilli()) && (q.Until.IsZero() || at < q.Until.UnixMilli())
		if inRange && (q.Filters["status"] == nil || matches([]string{j.Status}, q.Filters["status"])) {
			out = append(out, j)
		}
	}
	slices.SortFunc(out, func(a, b job) int {
		return cmp.Or(b.StartedAt.Compare(a.StartedAt), cmp.Compare(a.Environment, b.Environment), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func statusCounts(js []job) map[string]int {
	out := map[string]int{}
	for _, j := range js {
		out[j.Status]++
	}
	return out
}
