package collection

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flanksource/commons/collections"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

func TestCollection(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Collection Suite")
}

type run struct {
	ID          string    `json:"id"`
	Environment string    `json:"environment" index:"-"`
	Status      string    `json:"status" index:"-"`
	Labels      []string  `json:"labels" index:"-,multi"`
	StartedAt   time.Time `json:"startedAt" index:"-,sort"`
	Count       int       `json:"count"`
}

var epoch = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// runs is a fixture across three environments, statuses and label sets.
func runs() []run {
	statuses := []string{"passed", "failed", "running"}
	labels := [][]string{{"smoke"}, {"smoke", "gl"}, {"regression"}, nil}
	var out []run
	for i := range 24 {
		out = append(out, run{
			ID: fmt.Sprintf("r%02d", i), Environment: []string{"dev", "qa", "uat"}[i%3],
			Status: statuses[(i/3)%len(statuses)], Labels: labels[i%len(labels)], StartedAt: epoch.Add(time.Duration(i) * time.Minute),
		})
	}
	return out
}

type harness struct {
	store  cache.ChangeStore
	errors chan error
}

func newHarness() *harness {
	return &harness{store: cache.NewMemory().(cache.ChangeStore), errors: make(chan error, 64)}
}

// open is one process's collection over the shared store.
func (h *harness) open(opts ...func(*Options[run])) *Collection[run] {
	o := Options[run]{
		Namespace: "runs", ID: func(r run) string { return r.ID }, Scope: func(r run) string { return r.Environment },
		Store: h.store, TTL: time.Hour, PollInterval: 10 * time.Millisecond,
		OnError: func(err error) { h.errors <- err },
	}
	for _, opt := range opts {
		opt(&o)
	}
	c, err := New(context.Background(), o)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// rivalStore runs create once, just before the first read of key.
type rivalStore struct {
	cache.ChangeStore
	key    string
	create func()
}

func (s *rivalStore) Get(ctx context.Context, key string) ([]byte, error) {
	if create := s.create; key == s.key && create != nil {
		s.create = nil
		create()
	}
	return s.ChangeStore.Get(ctx, key)
}

func ids(rs []run) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

// oracle is what a query selects, by brute force over the records.
func oracle(all []run, filters map[string][]string) []string {
	field := map[string]func(run) []string{
		"environment": func(r run) []string { return []string{r.Environment} },
		"status":      func(r run) []string { return []string{r.Status} },
		"labels":      func(r run) []string { return r.Labels },
	}
	var out []run
	for _, r := range all {
		keep := true
		for name, patterns := range filters {
			keep = keep && matches(field[name](r), patterns)
		}
		if keep {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b run) int { return b.StartedAt.Compare(a.StartedAt) })
	return ids(out)
}

func matches(values, patterns []string) bool {
	var includes []string
	for _, p := range patterns {
		if rest, ok := strings.CutPrefix(p, "!"); ok {
			if slices.ContainsFunc(values, func(v string) bool { return collections.MatchItems(v, rest) }) {
				return false
			}
		} else {
			includes = append(includes, p)
		}
	}
	return len(includes) == 0 || slices.ContainsFunc(values, func(v string) bool { return collections.MatchItems(v, includes...) })
}

func put(c *Collection[run], rs ...run) {
	for _, r := range rs {
		Expect(c.Put(context.Background(), r)).To(Succeed())
	}
}

var _ = Describe("Collection", func() {
	ctx := context.Background()

	It("cannot replace another writer's record with a late seed and allows creation after removal", func() {
		h := newHarness()
		reader, seeder := h.open(), h.open()
		full := runs()[0]
		key := Key{Scope: full.Environment, ID: full.ID}
		stub := run{Environment: key.Scope, ID: key.ID}
		Expect(reader.Create(ctx, full)).To(BeTrue())
		revision, err := reader.revisionL2(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Expect(seeder.Create(ctx, stub)).To(BeFalse())
		Expect(seeder.Get(ctx, key)).To(Equal(full))
		Expect(seeder.revisionL2(ctx, key)).To(Equal(revision))
		Expect(reader.Delete(ctx, key)).To(Succeed())
		Expect(seeder.Create(ctx, stub)).To(BeTrue())
		Expect(seeder.Get(ctx, key)).To(Equal(stub))
	})

	It("writes through to L2 and reads a record back in a fresh process", func() {
		h := newHarness()
		put(h.open(), runs()[0])

		got, err := h.open().Get(ctx, Key{Scope: "dev", ID: "r00"})

		Expect(err).NotTo(HaveOccurred())
		Expect(got.ID).To(Equal("r00"))
		Expect(got.StartedAt.Equal(epoch)).To(BeTrue())
	})

	It("reports a missing record as ErrNotFound", func() {
		_, err := newHarness().open().Get(ctx, Key{Scope: "dev", ID: "nope"})
		Expect(err).To(MatchError(ErrNotFound))
	})

	DescribeTable("selects what a brute-force scan selects, newest first",
		func(filters map[string][]string) {
			c := newHarness().open()
			put(c, runs()...)

			page, err := c.Query(ctx, Query[run]{Filters: filters, Desc: true})

			Expect(err).NotTo(HaveOccurred())
			Expect(ids(page.Items)).To(Equal(oracle(runs(), filters)))
			Expect(page.Total).To(Equal(len(page.Items)))
		},
		Entry("no filter", nil),
		Entry("one value", map[string][]string{"status": {"failed"}}),
		Entry("an exclusion", map[string][]string{"status": {"!running"}}),
		Entry("a prefix wildcard, any case", map[string][]string{"environment": {"Q*"}}),
		Entry("a multi index includes on any element", map[string][]string{"labels": {"gl"}}),
		Entry("a multi index excludes on any element", map[string][]string{"labels": {"!smoke"}}),
		Entry("filters intersect", map[string][]string{"status": {"passed", "failed"}, "labels": {"smoke"}, "environment": {"!uat"}}),
	)

	It("pages the sorted matches and reports the total", func() {
		c := newHarness().open()
		put(c, runs()...)
		want := oracle(runs(), nil)

		page, err := c.Query(ctx, Query[run]{Desc: true, Offset: 5, Limit: 5})

		Expect(err).NotTo(HaveOccurred())
		Expect(ids(page.Items)).To(Equal(want[5:10]))
		Expect(page.Total).To(Equal(len(want)))
		Expect(page.HasMore).To(BeTrue())
	})

	It("applies a residual predicate to the indexed candidates only", func() {
		c := newHarness().open()
		put(c, runs()...)

		page, err := c.Query(ctx, Query[run]{Scopes: []string{"dev"}, Match: func(r run) bool { return r.Status == "passed" }})

		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveEach(And(HaveField("Environment", "dev"), HaveField("Status", "passed"))))
		Expect(page.Total).To(Equal(len(oracle(runs(), map[string][]string{"environment": {"dev"}, "status": {"passed"}}))))
	})

	It("counts a facet under every other filter", func() {
		c := newHarness().open()
		put(c, runs()...)

		counts, err := c.Counts(ctx, Query[run]{Filters: map[string][]string{"environment": {"dev"}, "status": {"failed"}}}, "status")

		Expect(err).NotTo(HaveOccurred())
		want := map[string]int{}
		for _, status := range []string{"passed", "failed", "running"} {
			if n := len(oracle(runs(), map[string][]string{"environment": {"dev"}, "status": {status}})); n > 0 {
				want[status] = n
			}
		}
		Expect(want).To(HaveLen(3), "the fixture spreads dev over every status")
		Expect(counts).To(Equal(want))
	})

	It("refuses a filter on an index it does not have", func() {
		_, err := newHarness().open().Query(ctx, Query[run]{Filters: map[string][]string{"count": {"1"}}})
		Expect(err).To(MatchError(ContainSubstring(`no index "count"`)))
	})

	It("re-files an updated record and drops a deleted one", func() {
		c := newHarness().open()
		put(c, runs()...)
		_, err := c.Query(ctx, Query[run]{})
		Expect(err).NotTo(HaveOccurred())

		_, err = c.Update(ctx, Key{Scope: "dev", ID: "r00"}, func(r *run) error { r.Status = "failed"; return nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(c.Delete(ctx, Key{Scope: "qa", ID: "r01"})).To(Succeed())

		page, err := c.Query(ctx, Query[run]{Filters: map[string][]string{"status": {"failed"}}})
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(page.Items)).To(ContainElement("r00"))
		_, err = c.Get(ctx, Key{Scope: "qa", ID: "r01"})
		Expect(err).To(MatchError(ErrNotFound))
	})

	It("loses no update when two processes update one record at once", func() {
		h := newHarness()
		a, b := h.open(), h.open()
		put(a, runs()[0])
		const each = 25
		var wg sync.WaitGroup
		for _, c := range []*Collection[run]{a, b} {
			wg.Go(func() {
				defer GinkgoRecover()
				for range each {
					_, err := c.Update(ctx, Key{Scope: "dev", ID: "r00"}, func(r *run) error { r.Count++; return nil })
					Expect(err).NotTo(HaveOccurred())
				}
			})
		}
		wg.Wait()

		got, err := h.open().Get(ctx, Key{Scope: "dev", ID: "r00"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Count).To(Equal(2 * each))
	})

	It("reads many records in one call across scopes, leaving out the missing ones", func() {
		h := newHarness()
		put(h.open(), runs()...)
		c := h.open()

		got, err := c.GetMany(ctx, Key{Scope: "dev", ID: "r00"}, Key{Scope: "qa", ID: "r01"}, Key{Scope: "dev", ID: "missing"})

		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(map[Key]run{
			{Scope: "dev", ID: "r00"}: runs()[0],
			{Scope: "qa", ID: "r01"}:  runs()[1],
		}))
	})

	It("refuses to update a missing record unless asked to create it", func() {
		c := newHarness().open()

		_, err := c.Update(ctx, Key{Scope: "dev", ID: "new"}, func(r *run) error { r.Count++; return nil })

		Expect(err).To(MatchError(ErrNotFound))
	})

	It("creates a missing record from the zero value with CreateMissing, losing no concurrent first update", func() {
		h := newHarness()
		a, b := h.open(), h.open()
		const each = 25
		var wg sync.WaitGroup
		for _, c := range []*Collection[run]{a, b} {
			wg.Go(func() {
				defer GinkgoRecover()
				for range each {
					_, err := c.Update(ctx, Key{Scope: "dev", ID: "new"}, func(r *run) error {
						r.ID, r.Environment = "new", "dev"
						r.Count++
						return nil
					}, CreateMissing())
					Expect(err).NotTo(HaveOccurred())
				}
			})
		}
		wg.Wait()

		got, err := h.open().Get(ctx, Key{Scope: "dev", ID: "new"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(run{ID: "new", Environment: "dev", Count: 2 * each}))
	})

	It("keeps a rival's record created while CreateMissing found none", func() {
		h := newHarness()
		rival := h.open()
		store := &rivalStore{ChangeStore: h.store, key: "{runs}:v:dev:new"}
		h.store = store
		c := h.open()
		count := func(r *run) error {
			r.ID, r.Environment = "new", "dev"
			r.Count++
			return nil
		}
		store.create = func() {
			_, err := rival.Update(ctx, Key{Scope: "dev", ID: "new"}, count, CreateMissing())
			Expect(err).NotTo(HaveOccurred())
		}

		got, err := c.Update(ctx, Key{Scope: "dev", ID: "new"}, count, CreateMissing())

		Expect(err).NotTo(HaveOccurred())
		Expect(store.create).To(BeNil(), "the rival wrote between the two reads")
		Expect(got).To(Equal(run{ID: "new", Environment: "dev", Count: 2}))
	})

	It("re-creates a deleted record with CreateMissing over its tombstone", func() {
		c := newHarness().open()
		put(c, runs()[0])
		Expect(c.Delete(ctx, Key{Scope: "dev", ID: "r00"})).To(Succeed())

		got, err := c.Update(ctx, Key{Scope: "dev", ID: "r00"}, func(r *run) error {
			r.ID, r.Environment, r.Count = "r00", "dev", 1
			return nil
		}, CreateMissing())

		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(run{ID: "r00", Environment: "dev", Count: 1}))
	})

	It("brings another process's index and listeners up to date through the changelog", func() {
		h := newHarness()
		a, b := h.open(), h.open()
		_, err := b.Query(ctx, Query[run]{Scopes: []string{"dev"}})
		Expect(err).NotTo(HaveOccurred())
		var mu sync.Mutex
		var heard []string
		b.Listen(func(change Change[run]) {
			mu.Lock()
			heard = append(heard, string(change.Kind)+":"+change.Key.ID)
			mu.Unlock()
		})

		put(a, run{ID: "x1", Environment: "dev", Status: "running", StartedAt: epoch})
		Expect(a.Delete(ctx, Key{Scope: "dev", ID: "x1"})).To(Succeed())
		put(a, run{ID: "x2", Environment: "dev", Status: "running", StartedAt: epoch})

		Eventually(func() []string {
			page, err := b.Query(ctx, Query[run]{Scopes: []string{"dev"}, Filters: map[string][]string{"status": {"running"}}})
			Expect(err).NotTo(HaveOccurred())
			return ids(page.Items)
		}).Should(Equal([]string{"x2"}))
		Eventually(func() []string {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(heard)
		}).Should(ContainElement("added:x2"))
		Consistently(h.errors).ShouldNot(Receive())
	})

	It("serves a stale-marked record from L2 on the next read", func() {
		h := newHarness()
		a, b := h.open(), h.open()
		put(a, runs()[0])
		_, err := b.Get(ctx, Key{Scope: "dev", ID: "r00"})
		Expect(err).NotTo(HaveOccurred())
		_, err = a.Update(ctx, Key{Scope: "dev", ID: "r00"}, func(r *run) error { r.Count = 7; return nil })
		Expect(err).NotTo(HaveOccurred())

		b.MarkStale(ctx, Key{Scope: "dev", ID: "r00"})
		got, err := b.Get(ctx, Key{Scope: "dev", ID: "r00"})

		Expect(err).NotTo(HaveOccurred())
		Expect(got.Count).To(Equal(7))
	})
})

var _ = Describe("Index snapshots", func() {
	ctx := context.Background()
	snapshots := func(o *Options[run]) { o.Snapshot = SnapshotPolicy{Every: 1000} }

	It("load from a snapshot plus the changes after it to what a rebuild yields", func() {
		h := newHarness()
		a := h.open(snapshots)
		put(a, runs()...)
		_, err := a.Query(ctx, Query[run]{})
		Expect(err).NotTo(HaveOccurred())
		Expect(a.Close(ctx)).To(Succeed())
		_, found, err := a.readSnapshot(ctx, "dev")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())

		after := h.open()
		_, err = after.Update(ctx, Key{Scope: "dev", ID: "r00"}, func(r *run) error { r.Status = "failed"; return nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(after.Delete(ctx, Key{Scope: "dev", ID: "r03"})).To(Succeed())

		filters := map[string][]string{"status": {"failed"}}
		fromSnapshot, err := h.open(snapshots).Query(ctx, Query[run]{Filters: filters, Desc: true})
		Expect(err).NotTo(HaveOccurred())
		rebuilt, err := h.open().Query(ctx, Query[run]{Filters: filters, Desc: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(fromSnapshot.Items)).To(Equal(ids(rebuilt.Items)))
		Expect(ids(fromSnapshot.Items)).To(ContainElement("r00"))
	})

	It("rebuilds instead of reading a snapshot written under other index declarations", func() {
		h := newHarness()
		a := h.open(snapshots)
		put(a, runs()...)
		_, err := a.Query(ctx, Query[run]{})
		Expect(err).NotTo(HaveOccurred())
		Expect(a.Close(ctx)).To(Succeed())

		extra := h.open(snapshots, func(o *Options[run]) {
			o.Indexes = []Index[run]{{Name: "parity", Version: "1", Values: func(r run) []string { return []string{fmt.Sprint(r.ID[len(r.ID)-1] % 2)} }}}
		})
		page, err := extra.Query(ctx, Query[run]{Filters: map[string][]string{"parity": {"0"}}})

		Expect(err).NotTo(HaveOccurred())
		Expect(page.Total).To(Equal(len(runs()) / 2))
	})

	It("lets one writer hold a scope's snapshot lease at a time", func() {
		h := newHarness()
		a, b := h.open(snapshots), h.open(snapshots)
		release, held, err := a.takeLease(ctx, a.snapshotKey("dev", ":writer"))
		Expect(err).NotTo(HaveOccurred())
		Expect(held).To(BeTrue())

		_, heldByB, err := b.takeLease(ctx, b.snapshotKey("dev", ":writer"))
		Expect(err).NotTo(HaveOccurred())
		Expect(heldByB).To(BeFalse())
		release()
		_, heldByB, err = b.takeLease(ctx, b.snapshotKey("dev", ":writer"))
		Expect(err).NotTo(HaveOccurred())
		Expect(heldByB).To(BeTrue())
	})

	It("rebuilds every index after the changelog trimmed events a process had not read", func() {
		h := newHarness()
		retention := func(o *Options[run]) { o.ChangeRetention = 2; o.PollInterval = time.Hour }
		a := h.open(retention)
		put(a, runs()[0])
		b := h.open(retention)
		_, err := b.Query(ctx, Query[run]{Scopes: []string{"dev"}})
		Expect(err).NotTo(HaveOccurred())
		put(a, runs()[3], runs()[6], runs()[9])

		entries, err := b.nextChanges(ctx, b.follower.position())
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))
		Expect(entries).To(BeEmpty())
		Expect(b.resync(ctx, b.follower)).To(Succeed())
		page, err := b.Query(ctx, Query[run]{Scopes: []string{"dev"}, Desc: true})

		Expect(err).NotTo(HaveOccurred())
		Expect(ids(page.Items)).To(Equal([]string{"r09", "r06", "r03", "r00"}))
		Expect(h.errors).To(Receive(MatchError(ContainSubstring("changelog trimmed"))))
	})
})

var _ = DescribeTable("index declarations are checked when the collection is built",
	func(build func() error, want string) {
		Expect(build()).To(MatchError(ContainSubstring(want)))
	},
	Entry("a sort index on a string", func() error {
		type bad struct {
			Name string `index:"-,sort"`
		}
		_, err := buildIndexes[bad](nil, nil)
		return err
	}, "must be one time.Time or number"),
	Entry("a multi index on a scalar", func() error {
		type bad struct {
			Name string `index:"-,multi"`
		}
		_, err := buildIndexes[bad](nil, nil)
		return err
	}, "needs a slice"),
	Entry("a name declared twice", func() error {
		_, err := buildIndexes[run]([]Index[run]{{Name: "status", Values: func(run) []string { return nil }}}, nil)
		return err
	}, `index "status" is unnamed or declared twice`),
	Entry("two sort orders", func() error {
		_, err := buildIndexes[run]([]Index[run]{{Name: "count", Sort: func(r run) float64 { return float64(r.Count) }}}, nil)
		return err
	}, "both declare the sort order"),
)
