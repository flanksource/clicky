// Package textindextest checks a textindex adapter against the contract.
package textindextest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	. "github.com/onsi/ginkgo/v2" //nolint:revive,staticcheck // ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive,staticcheck // gomega DSL

	"github.com/flanksource/clicky/cache/collection/textindex"
)

// Record is a doc as the subject's scope holds it, filed under Kind by the
// filter named "kind".
type Record struct {
	textindex.Doc
	Kind string
}

// Subject is one scope's searcher and how a spec replaces the scope's records:
// Install for a Maintained searcher, the source's rows for any other.
type Subject struct {
	textindex.Searcher
	Load func(records []Record)
}

func record(kind, id, title, subtitle string) Record {
	return Record{Kind: kind, Doc: textindex.Doc{ID: id, Fields: []textindex.Field{
		{Name: "title", Text: title, Title: true}, {Name: "subtitle", Text: subtitle},
	}}}
}

var records = []Record{
	record("transaction", "t1", "ManageSchemeBilling", "Group Life"),
	record("transaction", "t2", "SchemeInstall", "Group Life"),
	record("plan", "p1", "Group Life", "Term cover"),
	record("plan", "p2", "Credit Life", "ManageSchemeBilling cover"),
	record("rule", "r1", "Rate_Table 50 [A]", "billing run"),
	record("rule", "r2", "RateXTable", "50 percent"),
}

// Specs declares the contract's specs over the subjects open returns, each a
// new scope with no records. A query the subject does not support is skipped.
func Specs(open func() Subject) {
	var subject Subject
	BeforeEach(func() {
		subject = open()
		subject.Load(records)
	})

	search := func(q textindex.Query) textindex.Result {
		GinkgoHelper()
		if !subject.Supports(q) {
			Skip("the adapter does not support this query")
		}
		result, err := subject.Search(context.Background(), q)
		Expect(err).NotTo(HaveOccurred())
		return result
	}
	ids := func(text string) []string {
		GinkgoHelper()
		return search(textindex.Query{Text: textindex.Parse(text)}).IDs
	}
	ofKind := func(q textindex.Query, kind string) textindex.Query {
		q.Filters = map[string][]string{"kind": {kind}}
		q.Within = func(id string) bool {
			return slices.ContainsFunc(records, func(r Record) bool { return r.ID == id && r.Kind == kind })
		}
		return q
	}

	DescribeTable("matches, title matches first, then by title and id",
		func(text string, want ...string) {
			if len(want) == 0 {
				Expect(ids(text)).To(BeEmpty())
				return
			}
			Expect(ids(text)).To(Equal(want))
		},
		Entry("a word a title begins with, then one within a title, in any case", "SCHEME", "t2", "t1", "p2"),
		Entry("a word prefix in a title above one in another field", "manage", "t1", "p2"),
		Entry("words over several fields", "group term", "p1"),
		Entry("every word in the title above words over fields", "group life", "p1", "t1", "t2"),
		Entry("a word within a name written as one", "billing", "t1", "p2", "r1"),
		Entry("words of a name in another order", "billing manage", "t1", "p2"),
		Entry("a name typed without its breaks", "schemebill", "t1", "p2"),
		Entry("a name typed with breaks of its own", "Manage-Scheme", "t1", "p2"),
		Entry("no text that starts within a word", "illing"),
		Entry("no misspelled word", "manage shceme"),
		Entry("a pattern anywhere in a field", "%billing%", "t1", "p2", "r1"),
		Entry("a pattern with a gap", "scheme%bill", "t1", "p2"),
		Entry("a pattern in order only", "bill%scheme"),
		Entry("a pattern within one field", "group%term"),
		Entry("a pattern with a space", "%dit life%", "p2"),
		Entry("an underscore in a pattern as itself", "%rate_table%", "r1"),
		Entry("a bracket in a pattern as itself", "%[a]%", "r1"),
		Entry("punctuation in a word as a break", "rate_", "r1", "r2"),
		Entry("nothing", "%unknown%"),
	)

	It("keeps the records the filters select", func() {
		Expect(search(ofKind(textindex.Query{Text: textindex.Parse("group life")}, "transaction")).IDs).To(Equal([]string{"t1", "t2"}))
	})

	It("keeps the records the filters select for a pattern", func() {
		Expect(search(ofKind(textindex.Query{Text: textindex.Parse("%billing%")}, "plan")).IDs).To(Equal([]string{"p2"}))
	})

	It("matches a misspelled word when asked for an approximate match", func() {
		Expect(search(textindex.Query{Text: textindex.Parse("manag shceme").Approximate()}).IDs).To(Equal([]string{"t1", "p2"}))
	})

	It("returns the first matches up to the limit and says there are more", func() {
		result := search(textindex.Query{Text: textindex.Parse("%group life%"), Limit: 2})
		Expect([]any{result.IDs, result.More}).To(Equal([]any{[]string{"p1", "t1"}, true}))
		Expect(result.Total).To(Equal(3))
	})

	It("says there are no more when the limit holds every match", func() {
		result := search(textindex.Query{Text: textindex.Parse("%group life%"), Limit: 3})
		Expect([]any{len(result.IDs), result.Total, result.More}).To(Equal([]any{3, 3, false}))
	})

	It("answers from the records loaded last", func() {
		subject.Load([]Record{record("plan", "p9", "Scheme Plan", "")})
		Expect(ids("%scheme%")).To(Equal([]string{"p9"}))
	})

	It("keeps scopes apart", func() {
		other := open()
		other.Load([]Record{record("plan", "p9", "Scheme Plan", "")})
		Expect(ids("%scheme%")).To(Equal([]string{"t1", "t2", "p2"}))
	})

	It("stops when the caller has gone", func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := subject.Search(ctx, textindex.Query{Text: textindex.Parse("%scheme%")})
		Expect(err).To(HaveOccurred())
	})

	Context("when maintained", func() {
		var index textindex.Maintained
		BeforeEach(func() {
			var ok bool
			if index, ok = subject.Searcher.(textindex.Maintained); !ok {
				Skip("the adapter is not maintained")
			}
		})

		It("finds a record by its new text only", func() {
			Expect(index.Put(record("transaction", "t2", "PolicyInstall", "Group Life").Doc)).To(Succeed())
			Expect([][]string{ids("schemeinstall"), ids("policy")}).To(Equal([][]string{{}, {"t2"}}))
		})

		It("forgets a deleted record, and an unknown one without error", func() {
			Expect(index.Delete("t2")).To(Succeed())
			Expect(index.Delete("unknown")).To(Succeed())
			Expect(ids("schemeinstall")).To(BeEmpty())
		})

		It("is searched while it changes", func() {
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Go(func() {
					defer GinkgoRecover()
					id := fmt.Sprintf("n%d", i)
					for range 50 {
						Expect(index.Put(record("plan", id, "Scheme "+id, "").Doc)).To(Succeed())
						_, err := index.Search(context.Background(), textindex.Query{Text: textindex.Parse("scheme")})
						Expect(err).NotTo(HaveOccurred())
						Expect(index.Delete(id)).To(Succeed())
					}
				})
			}
			wg.Wait()
			Expect(ids("scheme")).To(Equal([]string{"t2", "t1", "p2"}))
		})
	})
}
