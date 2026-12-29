package collection

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache/collection/textindex"
)

type rule struct {
	Env   string `json:"env"`
	ID    string `json:"id"`
	Kind  string `json:"kind" index:"-"`
	Name  string `json:"name" search:"title"`
	Owner string `json:"owner" search:"text"`
}

// ruleSource is the system the rules are read from.
type ruleSource struct {
	mu    sync.Mutex
	rows  []rule
	err   error
	reads atomic.Int32
}

func (s *ruleSource) set(err error, rows ...rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows, s.err = rows, err
}

func (s *ruleSource) all(_ context.Context, scope string) ([]rule, error) {
	s.reads.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.rows), func(r rule) bool { return r.Env != scope }), s.err
}

func openRules(h *harness, opts ...func(*Options[rule])) *Collection[rule] {
	GinkgoHelper()
	o := Options[rule]{
		Namespace: "rules", ID: func(r rule) string { return r.ID }, Scope: func(r rule) string { return r.Env },
		Store: h.store, TTL: time.Hour, PollInterval: 10 * time.Millisecond, OnError: func(err error) { h.errors <- err },
	}
	for _, opt := range opts {
		opt(&o)
	}
	c, err := New(context.Background(), o)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func catalogOf(s *ruleSource) func(*Options[rule]) {
	return func(o *Options[rule]) { o.Prewarm, o.SourceAll = Prewarm{All: true}, s.all }
}

func namesOf(page Page[rule], err error) ([]string, error) {
	out := []string{}
	for _, r := range page.Items {
		out = append(out, r.Name)
	}
	return out, err
}

var catalogRules = []rule{
	{"dev", "1", "transaction", "ManageSchemeBilling", "Group Life"},
	{"dev", "2", "transaction", "SchemeInstall", "Group Life"},
	{"dev", "3", "plan", "Group Life", "Old Billing"},
	{"qa", "1", "transaction", "BillingRun", "Annuity"},
}

var _ = Describe("Text queries", func() {
	ctx := context.Background()

	Describe("over records this process holds", func() {
		var c *Collection[rule]
		BeforeEach(func() {
			c = openRules(newHarness())
			for _, r := range catalogRules {
				Expect(c.Put(ctx, r)).To(Succeed())
			}
		})

		It("combines the text with filters and pages by how well records match", func() {
			Expect(namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "%billing%"}))).To(Equal([]string{"ManageSchemeBilling", "Group Life"}))
			Expect(namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "%billing%", Filters: map[string][]string{"kind": {"!transaction"}}}))).To(Equal([]string{"Group Life"}))
			page, err := c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "%i%l%", Offset: 1, Limit: 1})
			Expect(err).NotTo(HaveOccurred())
			Expect([]any{len(page.Items), page.Total, page.HasMore}).To(Equal([]any{1, 3, true}))
		})

		It("orders matches of several scopes together", func() {
			Expect(namesOf(c.Query(ctx, Query[rule]{Text: "%billing%", Limit: 2}))).To(Equal([]string{"BillingRun", "ManageSchemeBilling"}))
		})

		It("matches misspelled words only when asked to", func() {
			Expect(namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "shceme"}))).To(BeEmpty())
			Expect(namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "shceme", Approximate: true}))).To(Equal([]string{"ManageSchemeBilling", "SchemeInstall"}))
		})

		It("matches nothing for a text too short to search", func() {
			Expect(namesOf(c.Query(ctx, Query[rule]{Text: "%"}))).To(BeEmpty())
		})

		It("refuses what it would otherwise ignore", func() {
			_, err := c.Query(ctx, Query[rule]{Text: "billing", Match: func(rule) bool { return true }})
			Expect(err).To(MatchError(ContainSubstring("takes Filters, not Match")))
			_, err = c.Counts(ctx, Query[rule]{Text: "billing"}, "kind")
			Expect(err).To(MatchError(ContainSubstring("Counts does not search text")))
			_, err = c.Query(ctx, Query[rule]{Text: "billing", Filters: map[string][]string{"color": {"red"}}})
			Expect(err).To(MatchError(ContainSubstring(`no index "color"`)))
		})
	})

	It("finds what another process wrote, and not what it deleted or dropped", func() {
		h := newHarness()
		writer, reader := openRules(h), openRules(h)
		search := func() ([]string, error) {
			return namesOf(reader.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "%install"}))
		}
		Expect(search()).To(BeEmpty())
		Expect(writer.Put(ctx, catalogRules[1])).To(Succeed())
		Eventually(search).Should(Equal([]string{"SchemeInstall"}))
		Expect(writer.Delete(ctx, Key{"dev", "2"})).To(Succeed())
		Eventually(search).Should(BeEmpty())
		Expect(writer.Put(ctx, catalogRules[1])).To(Succeed())
		Eventually(search).Should(HaveLen(1))
		Expect(writer.DropScope(ctx, "dev")).To(Succeed())
		Eventually(search).Should(BeEmpty())
	})

	It("asks the first adapter that supports the query", func() {
		c := openRules(newHarness(), func(o *Options[rule]) {
			o.Text.Adapters = []textindex.Adapter{
				textindex.AdapterFunc(func(string) (textindex.Searcher, error) { return wordsOnly{textindex.NewMatch()}, nil }),
			}
		})
		Expect(c.Put(ctx, catalogRules[0])).To(Succeed())
		Expect(namesOf(c.Query(ctx, Query[rule]{Text: "manage"}))).To(HaveLen(1))
		_, err := c.Query(ctx, Query[rule]{Text: "%billing"})
		Expect(err).To(MatchError(ContainSubstring("no text index supports")))
	})

	It("does not take what a read-through collection has read for the whole scope", func() {
		c := openRules(newHarness(), func(o *Options[rule]) {
			o.Source = func(context.Context, Key) (rule, error) { return catalogRules[0], nil }
		})
		Expect(c.Get(ctx, Key{"dev", "1"})).To(Equal(catalogRules[0]))
		page, err := c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "manage"})
		Expect(err).NotTo(HaveOccurred())
		Expect([]any{len(page.Items), page.Partial}).To(Equal([]any{1, true}))
	})

	It("stops asking an adapter that failed a change", func() {
		h := newHarness()
		c := openRules(h, func(o *Options[rule]) {
			o.Text.Adapters = []textindex.Adapter{
				textindex.AdapterFunc(func(string) (textindex.Searcher, error) { return failingPut{textindex.NewMatch()}, nil }), textindex.Match,
			}
		})
		Expect(namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "manage"}))).To(BeEmpty())
		Expect(c.Put(ctx, catalogRules[0])).To(Succeed())
		Expect(namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "manage"}))).To(HaveLen(1))
		Expect(<-h.errors).To(MatchError(ContainSubstring("disk full")))
	})

	Describe("over a scope held in part", func() {
		var (
			h     *harness
			clock *fakeClock
			db    *fakeDB[visit]
		)
		texts := func(o *Options[visit]) {
			o.Text.Fields = []TextField[visit]{{Name: "id", Title: true, Value: func(v visit) string { return v.ID }}}
		}
		BeforeEach(func() {
			h, clock = newHarness(), newFakeClock()
			db = visitDB(clock, visits(5)...)
			seed(h, clock, visits(5)...)
		})

		It("marks the page partial without an adapter that covers it", func() {
			c := openVisits(h, clock, prewarmed(Prewarm{Count: 2}, db), texts)
			page, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Text: "v0"})
			Expect(err).NotTo(HaveOccurred())
			Expect([]any{len(page.Items), page.Partial}).To(Equal([]any{2, true}))
		})

		It("reads what a source adapter finds, once, without ranking it as an access", func() {
			found := textindex.AdapterFunc(func(string) (textindex.Searcher, error) { return foundIDs{"v00", "gone", "v04"}, nil })
			empty := newHarness()
			c := openVisits(empty, clock, prewarmed(Prewarm{Count: 2}, db), texts, func(o *Options[visit]) {
				o.Text.Adapters = []textindex.Adapter{textindex.Match, found}
			})
			ask := func() []string {
				page, err := c.Query(ctx, Query[visit]{Scopes: []string{"dev"}, Text: "v0"})
				Expect(err).NotTo(HaveOccurred())
				Expect(page.Partial).To(BeFalse())
				return visitIDs(page.Items)
			}
			Expect(ask()).To(Equal([]string{"v00", "v04"}))
			Expect(ask()).To(Equal([]string{"v00", "v04"}))
			batches, _, _ := db.calls()
			Expect(slices.Concat(batches...)).To(HaveExactElements("v00", "gone", "v04", "gone"), "a stored record is not read again")
			Expect(c.Flush(ctx)).To(Succeed())
			scores, err := c.scores(ctx, "dev", []string{"v00"})
			Expect(err).NotTo(HaveOccurred())
			Expect(scores["v00"]).To(Equal(visits(1)[0].Updated.UnixMilli()), "ranked by its own update time")
		})
	})
})

type wordsOnly struct{ *textindex.MatchIndex }

func (wordsOnly) Supports(q textindex.Query) bool { return !q.Text.IsPattern() }

type failingPut struct{ *textindex.MatchIndex }

func (failingPut) Put(textindex.Doc) error { return errors.New("disk full") }

type foundIDs []string

func (foundIDs) Supports(textindex.Query) bool { return true }
func (f foundIDs) Search(context.Context, textindex.Query) (textindex.Result, error) {
	return textindex.Result{IDs: f, Total: len(f)}, nil
}

var _ = Describe("A catalog SourceAll populates", func() {
	ctx := context.Background()
	var (
		h      *harness
		source *ruleSource
	)
	BeforeEach(func() {
		h, source = newHarness(), &ruleSource{}
		source.set(nil, catalogRules...)
	})
	names := func(c *Collection[rule]) ([]string, error) {
		out, err := namesOf(c.Query(ctx, Query[rule]{Scopes: []string{"dev"}}))
		slices.Sort(out)
		return out, err
	}

	It("is read once by processes that first read it together", func() {
		var wg sync.WaitGroup
		for range 4 {
			c := openRules(h, catalogOf(source))
			wg.Go(func() {
				defer GinkgoRecover()
				Expect(names(c)).To(HaveLen(3))
			})
		}
		wg.Wait()
		Expect(source.reads.Load()).To(Equal(int32(1)))
	})

	It("tells an empty scope from one never populated", func() {
		source.set(nil)
		Expect(names(openRules(h, catalogOf(source)))).To(BeEmpty())
		Expect(names(openRules(h, catalogOf(source)))).To(BeEmpty())
		Expect(source.reads.Load()).To(Equal(int32(1)))
	})

	It("fails the read when the source fails, and populates on the next", func() {
		c := openRules(h, catalogOf(source))
		source.set(errors.New("database offline"), catalogRules...)
		_, err := names(c)
		Expect(err).To(MatchError(ContainSubstring("database offline")))
		source.set(nil, catalogRules...)
		Expect(names(c)).To(HaveLen(3))
	})

	It("publishes a catalog write once when the follower observes it first", func() {
		writer := openRules(h, catalogOf(source))
		Expect(names(writer)).To(HaveLen(3))
		caughtUp(writer)
		var changed []string
		writer.Listen(func(change Change[rule]) {
			changed = append(changed, string(change.Kind)+" "+change.Key.ID)
		})

		// Pause between the batch commit and putMany's local observation.
		added := rule{"dev", "4", "plan", "Credit Life", ""}
		records, err := writer.writeMany(ctx, []rule{added}, batchOptions{})
		Expect(err).NotTo(HaveOccurred())
		caughtUp(writer)
		Expect(writer.observe(ctx, Key{Scope: added.Env, ID: added.ID}, records[0], true)).To(Succeed())
		Expect(changed).To(Equal([]string{"added 4"}))
	})

	It("reconciles only what changed, in every process", func() {
		writer, reader := openRules(h, catalogOf(source)), openRules(h, catalogOf(source))
		Expect(names(reader)).To(HaveLen(3))
		Expect(names(writer)).To(HaveLen(3))
		var mu sync.Mutex
		var changed []string
		writer.Listen(func(change Change[rule]) {
			mu.Lock()
			defer mu.Unlock()
			changed = append(changed, string(change.Kind)+" "+change.Key.ID)
		})
		renamed := catalogRules[1]
		renamed.Name = "PolicyInstall"
		source.set(nil, catalogRules[0], renamed, rule{"dev", "4", "plan", "Credit Life", ""}, catalogRules[3])

		Expect(writer.Reconcile(ctx, "dev")).To(Equal(ReconcileReport{Records: 3, Written: 2, Deleted: 1}))
		caughtUp(writer)
		mu.Lock()
		observed := slices.Clone(changed)
		mu.Unlock()
		Expect(observed).To(ConsistOf("updated 2", "added 4", "removed 3"))
		want := []string{"Credit Life", "ManageSchemeBilling", "PolicyInstall"}
		Expect(names(writer)).To(Equal(want))
		Eventually(func() ([]string, error) { return names(reader) }).Should(Equal(want))
		Expect(namesOf(reader.Query(ctx, Query[rule]{Scopes: []string{"dev"}, Text: "%install"}))).To(Equal([]string{"PolicyInstall"}))
		Expect(writer.Reconcile(ctx, "dev")).To(Equal(ReconcileReport{Records: 3}))
	})

	It("changes nothing when the source fails", func() {
		c := openRules(h, catalogOf(source))
		Expect(names(c)).To(HaveLen(3))
		source.set(errors.New("database offline"))
		_, err := c.Reconcile(ctx, "dev")
		Expect(err).To(MatchError(ContainSubstring("database offline")))
		Expect(names(c)).To(HaveLen(3))
	})

	It("writes every record again once the scope is about to expire", func() {
		c := openRules(h, catalogOf(source))
		Expect(names(c)).To(HaveLen(3))
		Expect(h.store.Del(ctx, c.completeKey("dev"))).To(Succeed())
		Expect(c.Reconcile(ctx, "dev")).To(Equal(ReconcileReport{Records: 3, Written: 3}))
		Expect(c.isComplete(ctx, "dev")).To(BeTrue())
	})

	It("is populated again after it is dropped", func() {
		c := openRules(h, catalogOf(source))
		Expect(names(c)).To(HaveLen(3))
		Expect(c.DropScope(ctx, "dev")).To(Succeed())
		Expect(names(c)).To(HaveLen(3))
		Expect(source.reads.Load()).To(Equal(int32(2)))
	})

	It("is looked up by the exact value of an index", func() {
		c := openRules(h, catalogOf(source), func(o *Options[rule]) {
			o.Indexes = []Index[rule]{{Name: "name", Version: "1", Values: func(r rule) []string { return []string{r.Name} }}}
		})
		odd := rule{"dev", "0", "transaction", "Fee, 50* Adjustment", ""}
		source.set(nil, append(slices.Clone(catalogRules), odd)...)
		Expect(c.ByIndex(ctx, "dev", "name", odd.Name)).To(Equal([]rule{odd}), "a value is no pattern")
		Expect(c.ByIndex(ctx, "dev", "name", "SchemeInstall")).To(Equal([]rule{catalogRules[1]}))
		Expect(c.ByIndex(ctx, "dev", "name", "schemeinstall")).To(BeEmpty())
		Expect(c.DropScope(ctx, "dev")).To(Succeed())
		Expect(c.ByIndex(ctx, "dev", "name", "SchemeInstall")).To(HaveLen(1), "a dropped scope is read again")
		_, err := c.ByIndex(ctx, "dev", "owner", "Group Life")
		Expect(err).To(MatchError(ContainSubstring(`no index "owner"`)))
	})

	It("is not looked up by index where only some records are held", func() {
		c := openRules(h, func(o *Options[rule]) {
			o.Source = func(context.Context, Key) (rule, error) { return catalogRules[0], nil }
		})
		Expect(c.Get(ctx, Key{"dev", "1"})).To(Equal(catalogRules[0]))
		_, err := c.ByIndex(ctx, "dev", "kind", "transaction")
		Expect(err).To(MatchError(ContainSubstring("does not hold every record")))
	})

	It("needs a complete prewarm", func() {
		_, err := New(ctx, Options[rule]{Namespace: "rules", ID: func(r rule) string { return r.ID }, TTL: time.Hour, OnError: func(error) {}, SourceAll: source.all})
		Expect(err).To(MatchError(ContainSubstring("needs Prewarm.All")))
	})
})
