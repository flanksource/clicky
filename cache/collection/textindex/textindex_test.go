package textindex_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache/collection/textindex"
	"github.com/flanksource/clicky/cache/collection/textindex/textindextest"
)

func TestTextIndex(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Text Index Suite")
}

func subjectOf(adapter textindex.Adapter) func() textindextest.Subject {
	return func() textindextest.Subject {
		searcher, err := adapter.Open("")
		Expect(err).NotTo(HaveOccurred())
		index := searcher.(textindex.Maintained)
		return textindextest.Subject{Searcher: index, Load: func(records []textindextest.Record) {
			Expect(index.Install(func(yield func(textindex.Doc) bool) {
				for _, r := range records {
					if !yield(r.Doc) {
						return
					}
				}
			})).To(Succeed())
		}}
	}
}

var _ = Describe("Match", func() { textindextest.Specs(subjectOf(textindex.Match)) })

var _ = DescribeTable("Parse",
	func(input, read string, segments []string) {
		text := textindex.Parse(input)
		Expect([]any{text.String(), text.Segments(), text.IsPattern(), text.IsZero()}).To(Equal([]any{read, segments, segments != nil, read == ""}))
	},
	Entry("words", "  New  Bus ", "New Bus", nil),
	Entry("one pattern, its spaces kept", "%New Bus%Rule", "%New Bus%Rule", []string{"new bus", "rule"}),
	Entry("repeated wildcards", "a%%b", "a%%b", []string{"a", "b"}),
	Entry("too short", "a", "", nil),
	Entry("wildcards alone", "%%", "", nil),
	Entry("one character and a wildcard", "%a", "", nil),
)

var _ = DescribeTable("Match on one title",
	func(text, title string, want, approximately bool) {
		doc := textindex.Doc{ID: "1", Fields: []textindex.Field{{Text: title, Title: true}}}
		parsed := textindex.Parse(text)
		Expect([]bool{parsed.Match(doc), parsed.Approximate().Match(doc)}).To(Equal([]bool{want, approximately}))
	},
	Entry("an acronym before a word", "xml rule", "AsXMLRule", true, true),
	Entry("a digit run", "50", "Rate50Table", true, true),
	Entry("a number without its padding", "123", "G0000123", true, true),
	Entry("a letter and a number without its padding", "g123", "G0000123", true, true),
	Entry("another number", "124", "G0000123", false, false),
	Entry("the start of a padded number", "0000", "G0000123", true, true),
	Entry("punctuation between words", "group - life", "Group Life", true, true),
	Entry("a letter missing", "enrolment", "SchemeEnrollment", false, true),
	Entry("two letters wrong in a long word", "withdrawls", "Withdrawal", false, true),
	Entry("letters wrong in a short word", "lief", "Life", false, true),
	Entry("a word too short to misspell", "pln", "Plan", false, false),
	Entry("no spelling for a pattern", "%shceme%", "Scheme", false, false),
)

var _ = It("reads a whole field as one word", func() {
	doc := textindex.Doc{ID: "1", Fields: []textindex.Field{{Text: "Group Life", Title: true}, {Text: "8f14e45f-ea1d", Whole: true}}}
	found := map[string]bool{}
	for _, text := range []string{"8f14e45f-ea1d", "8F14", "group 8f14", "%ea1d", "14", "ea1d"} {
		found[text] = textindex.Parse(text).Match(doc)
	}
	Expect(found).To(Equal(map[string]bool{"8f14e45f-ea1d": true, "8F14": true, "group 8f14": true, "%ea1d": true, "14": false, "ea1d": false}))
})

var _ = DescribeTable("Misspelled",
	func(typed, held string, want bool) { Expect(textindex.Misspelled(typed, held)).To(Equal(want)) },
	Entry("a letter missing", "comission", "commission", true),
	Entry("letters swapped", "ivnoice", "invoice", true),
	Entry("the word itself", "premium", "premium", true),
	Entry("another word", "premium", "invoice", false),
	Entry("a word too short to misspell", "txa", "tax", false),
	Entry("a number", "1234", "1235", false),
	Entry("nothing typed", "", "premium", false),
	Entry("nothing held", "premium", "", false),
)
