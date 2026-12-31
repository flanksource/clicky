package limit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/task"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestLimit(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Rate limits")
}

type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// answer is one route's reply: its own counter, whatever its resource is called.
type answer struct {
	status, remaining int
	reset             time.Time
	header            map[string]string
	body              string
}

type expiryStore struct {
	cache.ChangeStore
	deadline time.Time
}

func (s *expiryStore) Apply(ctx context.Context, batch cache.ConditionalBatch) (bool, error) {
	for _, w := range batch.Writes {
		if !w.ExpireAt.IsZero() {
			s.deadline = w.ExpireAt
		} else if w.TTL > 0 {
			s.deadline = time.Now().Add(w.TTL)
		}
	}
	return s.ChangeStore.Apply(ctx, batch)
}

var _ = Describe("Limits", func() {
	var (
		at      *clock
		store   cache.ChangeStore
		mu      sync.Mutex
		answers map[string]answer
		hits    map[string]int
		server  *httptest.Server
	)
	open := func() *Limits {
		l, err := New(context.Background(), Options{Namespace: "limits", Store: store, clock: at.now,
			OnError: func(err error) { defer GinkgoRecover(); Fail(err.Error()) }})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(l.Close)
		return l
	}
	client := func(l *Limits) *http.Client {
		return &http.Client{Transport: &Transport{Next: http.DefaultTransport,
			Limits: func(context.Context) (*Limits, error) { return l, nil },
			Classify: func(r *http.Request) (Call, bool) {
				return Call{Principal: "user", Class: r.URL.Path, Priority: PriorityOf(r.Context())}, r.URL.Path != "/free"
			}}}
	}
	get := func(ctx context.Context, c *http.Client, path string) (int, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		Expect(err).NotTo(HaveOccurred())
		resp, err := c.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body), err
	}
	count := func(path string) int { mu.Lock(); defer mu.Unlock(); return hits[path] }
	set := func(path string, a answer) { mu.Lock(); defer mu.Unlock(); answers[path] = a }

	BeforeEach(func() {
		at = &clock{at: time.Now().UTC().Truncate(time.Second)}
		store = cache.NewMemory().(cache.ChangeStore)
		answers, hits = map[string]answer{}, map[string]int{}
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hits[r.URL.Path]++
			a := answers[r.URL.Path]
			mu.Unlock()
			if !a.reset.IsZero() {
				w.Header().Set("X-RateLimit-Resource", "core")
				w.Header().Set("X-RateLimit-Limit", "5000")
				w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(a.remaining))
				w.Header().Set("X-RateLimit-Used", strconv.Itoa(5000-a.remaining))
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(a.reset.Unix(), 10))
			}
			for k, v := range a.header {
				w.Header().Set(k, v)
			}
			if a.status != 0 {
				w.WriteHeader(a.status)
			}
			_, _ = io.WriteString(w, a.body)
		}))
		DeferCleanup(server.Close)
	})

	It("stops only the exhausted class when two counters share a resource name, until its reset", func(ctx SpecContext) {
		reset := at.now().Add(10 * time.Minute)
		set("/runs", answer{status: 403, reset: reset, body: "API rate limit exceeded"})
		set("/artifacts", answer{remaining: 4829, reset: reset.Add(36 * time.Minute)})
		c := client(open())

		status, body, err := get(ctx, c, "/runs")
		Expect(err).NotTo(HaveOccurred())
		Expect(status).To(Equal(403))
		Expect(body).To(Equal("API rate limit exceeded"))
		for range 5 {
			_, _, err = get(ctx, c, "/runs")
			var blocked *ErrBlocked
			Expect(errors.As(err, &blocked)).To(BeTrue(), "got %v", err)
			Expect(blocked.Until).To(BeTemporally("==", reset))
			_, _, err = get(ctx, c, "/artifacts")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(count("/runs")).To(Equal(1))
		Expect(count("/artifacts")).To(Equal(5))

		at.advance(10 * time.Minute)
		set("/runs", answer{remaining: 4999, reset: reset.Add(time.Hour)})
		_, _, err = get(ctx, c, "/runs")
		Expect(err).NotTo(HaveOccurred())
		Expect(count("/runs")).To(Equal(2))
	})

	It("honours a block another process learned", func(ctx SpecContext) {
		set("/runs", answer{status: 403, reset: at.now().Add(time.Hour)})
		a, b := client(open()), client(open())
		_, _, err := get(ctx, a, "/runs")
		Expect(err).NotTo(HaveOccurred())
		_, _, err = get(ctx, b, "/runs")
		var blocked *ErrBlocked
		Expect(errors.As(err, &blocked)).To(BeTrue(), "got %v", err)
		Expect(count("/runs")).To(Equal(1))
	})

	DescribeTable("leaves each priority its reserve", func(remaining int, p Priority, admitted bool) {
		ctx := context.Background()
		l := open()
		call := Call{Principal: "user", Class: "runs", Priority: p}
		Expect(l.Acquire(ctx, call)).To(Succeed())
		l.Observe(ctx, call, Observation{Counted: true, Limit: 5000, Remaining: remaining, Reset: at.now().Add(time.Hour)})
		if admitted {
			Expect(l.Acquire(ctx, call)).To(Succeed())
		} else {
			Expect(l.Acquire(ctx, call)).To(BeAssignableToTypeOf(&ErrBlocked{}))
		}
	},
		Entry("scheduled above 20%", 1001, Scheduled, true),
		Entry("scheduled at 20%", 1000, Scheduled, false),
		Entry("on demand below 20%", 900, OnDemand, true),
		Entry("on demand at 2%", 100, OnDemand, false),
		Entry("a write with little left", 1, Write, true),
	)

	It("counts requests in flight against the reserve", func(ctx SpecContext) {
		l := open()
		call := Call{Principal: "user", Class: "runs"}
		Expect(l.Acquire(ctx, call)).To(Succeed())
		l.Observe(ctx, call, Observation{Counted: true, Limit: 5000, Remaining: 102, Reset: at.now().Add(time.Hour)})
		Expect(l.Acquire(ctx, call)).To(Succeed())
		Expect(l.Acquire(ctx, call)).To(Succeed())
		Expect(l.Acquire(ctx, call)).To(BeAssignableToTypeOf(&ErrBlocked{}))
		l.Release(call)
		Expect(l.Acquire(ctx, call)).To(Succeed())
	})

	It("waits for Retry-After, and longer each time a refusal names no time", func(ctx SpecContext) {
		c := client(open())
		set("/later", answer{status: 429, header: map[string]string{"Retry-After": "30"}})
		_, _, _ = get(ctx, c, "/later")
		at.advance(29 * time.Second)
		_, _, err := get(ctx, c, "/later")
		Expect(err).To(HaveOccurred())
		at.advance(time.Second)
		_, _, err = get(ctx, c, "/later")
		Expect(err).NotTo(HaveOccurred())

		set("/secondary", answer{status: 403, body: "You have exceeded a secondary rate limit"})
		for _, wait := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
			_, body, err := get(ctx, c, "/secondary")
			Expect(err).NotTo(HaveOccurred())
			Expect(body).To(ContainSubstring("secondary"), "the peeked body stays readable")
			at.advance(wait - time.Second)
			_, _, err = get(ctx, c, "/secondary")
			Expect(err).To(HaveOccurred(), "still waiting %s", wait)
			at.advance(time.Second)
		}
		Expect(count("/secondary")).To(Equal(3))
	})

	It("does not block on a permission error or an unlimited request", func(ctx SpecContext) {
		c := client(open())
		set("/denied", answer{status: 403, remaining: 4000, reset: at.now().Add(time.Hour), body: "Resource not accessible"})
		set("/free", answer{status: 429})
		for range 2 {
			for _, path := range []string{"/denied", "/free"} {
				_, _, err := get(ctx, c, path)
				Expect(err).NotTo(HaveOccurred())
			}
		}
	})

	It("keeps a response whose counters are malformed, and still honours a 429", func(ctx SpecContext) {
		var reported []error
		l, err := New(ctx, Options{Namespace: "malformed", Store: store, clock: at.now, OnError: func(err error) { reported = append(reported, err) }})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(l.Close)
		malformed := map[string]string{"X-RateLimit-Remaining": "many"}
		set("/ok", answer{header: malformed, body: "data"})
		set("/busy", answer{status: 429, header: map[string]string{"X-RateLimit-Remaining": "many", "Retry-After": "30"}})
		c := client(l)

		status, body, err := get(ctx, c, "/ok")
		Expect(err).NotTo(HaveOccurred())
		Expect([]any{status, body}).To(Equal([]any{200, "data"}))
		_, _, err = get(ctx, c, "/busy")
		Expect(err).NotTo(HaveOccurred())
		_, _, err = get(ctx, c, "/busy")
		var blocked *ErrBlocked
		Expect(errors.As(err, &blocked)).To(BeTrue(), "got %v", err)
		Expect(blocked.Until).To(BeTemporally("==", at.now().Add(30*time.Second)))
		Expect(count("/busy")).To(Equal(1))
		Expect(reported).To(HaveLen(2))
		Expect(reported[0]).To(MatchError(ContainSubstring("X-RateLimit-Remaining")))
	})

	It("retains shared buckets through long blocks and resets", func(ctx SpecContext) {
		s := &expiryStore{ChangeStore: store}
		store = s
		l := open()
		call := Call{Principal: "user", Class: "runs"}
		Expect(l.Acquire(ctx, call)).To(Succeed())
		l.Observe(ctx, call, Observation{Refused: true, RetryAfter: 48 * time.Hour})
		Expect(s.deadline).To(BeTemporally(">=", at.now().Add(48*time.Hour)))
		call.Class = "jobs"
		Expect(l.Acquire(ctx, call)).To(Succeed())
		reset := at.now().Add(72 * time.Hour)
		l.Observe(ctx, call, Observation{Counted: true, Reset: reset})
		Expect(s.deadline).To(BeTemporally(">=", reset))
	})

	DescribeTable("replaces exhausted counters at rollover", func(window time.Duration) {
		now := at.now()
		old := Bucket{Limit: 100, Used: 100, Reset: now, ObservedAt: now.Add(-window)}
		fresh := Bucket{Limit: 100, Used: 1, Remaining: 99, Reset: now.Add(window), ObservedAt: now}
		Expect(old.merge(fresh)).To(Equal(fresh))
		Expect(fresh.merge(old)).To(Equal(fresh))
	}, Entry("one second", time.Second), Entry("one minute", time.Minute))

	It("backs off when a refusal names an expired reset", func() {
		now := at.now()
		for _, reset := range []time.Time{now, now.Add(-time.Second)} {
			until, failures := refusedUntil(Observation{Refused: true, Counted: true, Reset: reset}, 1, now)
			Expect(until).To(Equal(now.Add(2 * secondaryLimit)))
			Expect(failures).To(Equal(2))
		}
	})

	It("discards only expired counters across overlapping resets in any order", func(ctx SpecContext) {
		now := at.now()
		a := Bucket{Limit: 100, Reset: now.Add(10 * time.Second), ObservedAt: now.Add(9 * time.Second), Used: 100}
		b := Bucket{Limit: 100, Reset: now.Add(11 * time.Second), ObservedAt: now.Add(9500 * time.Millisecond), Remaining: 10, Used: 90}
		c := Bucket{Limit: 100, Reset: now.Add(12 * time.Second), ObservedAt: now.Add(10500 * time.Millisecond), Remaining: 99, Used: 1}
		l := open()
		for i, order := range [][]Bucket{{a, b, c}, {a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}} {
			for _, bucket := range order {
				bucket.Principal, bucket.Class = "user", strconv.Itoa(i)
				Expect(l.share(ctx, bucket)).To(Succeed())
			}
			got, err := l.rows.Get(ctx, collection.Key{ID: "user/" + strconv.Itoa(i)})
			Expect(err).NotTo(HaveOccurred())
			Expect([]int{got.Remaining, got.Used}).To(Equal([]int{10, 90}))
		}
	})

	It("merges observations the same way in either order", func() {
		now := at.now()
		old := Bucket{Limit: 5000, Remaining: 0, Used: 5000, Reset: now, BlockedUntil: now, ObservedAt: now}
		low := Bucket{Limit: 5000, Remaining: 10, Used: 4990, Reset: now.Add(time.Hour), ObservedAt: now.Add(time.Second)}
		high := Bucket{Limit: 5000, Remaining: 90, Used: 4910, Reset: now.Add(time.Hour + time.Second), ObservedAt: now.Add(2 * time.Second)}
		want := Bucket{Limit: 5000, Remaining: 10, Used: 4990, Reset: high.Reset, BlockedUntil: now, ObservedAt: high.ObservedAt}
		want.Counters = []Counter{{Reset: high.Reset, Remaining: 90, Used: 4910}, {Reset: low.Reset, Remaining: 10, Used: 4990}}
		Expect(old.merge(low).merge(high)).To(Equal(want))
		Expect(high.merge(low).merge(old)).To(Equal(want))
	})
})

var _ = Describe("Backoff", func() {
	var (
		at    *clock
		b     *backoff
		calls int
		fail  error
	)
	run := func(reason collection.LoadReason) error {
		return b.run(context.Background(), collection.SourceCall{Namespace: "runs", Op: collection.SourceOpOne, IDs: []string{"1"}, Reason: reason},
			func(ctx context.Context) error {
				calls++
				if reason == collection.LoadScheduled {
					Expect(PriorityOf(WithPriority(ctx, OnDemand))).To(Equal(Scheduled))
				}
				return fail
			})
	}
	BeforeEach(func() {
		at = &clock{at: time.Date(2026, 12, 31, 8, 40, 0, 0, time.UTC)}
		calls, fail = 0, errors.New("unavailable")
		b = &backoff{config: task.RetryConfig{BaseDelay: time.Second, BackoffFactor: 2, MaxDelay: 3 * time.Second}, now: at.now, failed: map[string]failure{}}
	})

	It("spaces failures out up to the cap and starts over after a success", func() {
		for _, wait := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 3 * time.Second} {
			Expect(run(collection.LoadScheduled)).To(MatchError(fail))
			Expect(run(collection.LoadScheduled)).To(Equal(&collection.RefreshDeferred{After: wait}))
			at.advance(wait)
		}
		Expect(calls).To(Equal(4))
		failure := fail
		fail = nil
		Expect(run(collection.LoadScheduled)).To(Succeed())
		fail = failure
		Expect(run(collection.LoadScheduled)).To(MatchError(fail))
		Expect(run(collection.LoadScheduled)).To(Equal(&collection.RefreshDeferred{After: time.Second}))
	})

	It("lets a read someone waits for through", func() {
		Expect(run(collection.LoadScheduled)).To(MatchError(fail))
		Expect(run(collection.LoadMissing)).To(MatchError(fail))
		Expect(run(collection.LoadRefresh)).To(MatchError(fail))
		Expect(calls).To(Equal(3))
	})

	It("defers scheduled work to a rate limit's reset without counting a failure", func() {
		fail = &ErrBlocked{Until: at.now().Add(time.Hour)}
		Expect(run(collection.LoadScheduled)).To(Equal(&collection.RefreshDeferred{After: time.Hour}))
		Expect(b.failed).To(BeEmpty())
	})

	It("does not treat a missing record as a failure", func() {
		fail = collection.ErrNotFound
		Expect(run(collection.LoadMissing)).To(MatchError(collection.ErrNotFound))
		Expect(run(collection.LoadMissing)).To(MatchError(collection.ErrNotFound))
		Expect(calls).To(Equal(2))
	})
})
