package query

import (
	"iter"
	"net/url"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestQuery(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Cache query")
}

var _ = Describe("Compiled cache filters", func() {
	It("reuses the CEL program across different projections, sort orders and pages", func(ctx SpecContext) {
		first, err := Parse(ctx, url.Values{"stars": {"gte.900"}, "select": {"id"}, "limit": {"1"}})
		Expect(err).NotTo(HaveOccurred())
		second, err := Parse(ctx, url.Values{"stars": {"gte.900"}, "order": {"stars.desc"}, "offset": {"1"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(first.filters).NotTo(BeNil())
		Expect(second.filters).To(BeIdenticalTo(first.filters))
	})

	It("reuses the compiled date filter and resolves the clock and offsets for each request", func(ctx SpecContext) {
		now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
		params := url.Values{"created_at.filter": {">now-7d", "<now"}, "select": {"name"}}
		first, err := parseAt(ctx, params, now)
		Expect(err).NotTo(HaveOccurred())
		second, err := parseAt(ctx, params, now.Add(time.Hour))
		Expect(err).NotTo(HaveOccurred())
		Expect(first.filters).NotTo(BeNil())
		Expect(second.filters).To(BeIdenticalTo(first.filters))
		rows := func(yield func(map[string]string, error) bool) {
			for _, row := range []map[string]string{
				{"name": "inside", "created_at": "2026-12-02T10:30:00-02:00"},
				{"name": "outside", "created_at": "2026-12-02T13:30:00+02:00"},
				{"name": "missing"},
			} {
				if !yield(row, nil) {
					return
				}
			}
		}
		firstPage, err := Run(ctx, first, iter.Seq2[map[string]string, error](rows))
		Expect(err).NotTo(HaveOccurred())
		Expect(firstPage).To(Equal(Result{Total: 1, Rows: []any{map[string]any{"name": "inside"}}}))
		secondPage, err := Run(ctx, second, iter.Seq2[map[string]string, error](rows))
		Expect(err).NotTo(HaveOccurred())
		Expect(secondPage).To(Equal(Result{Rows: []any{}}))
	})

	It("keeps literal punctuation and applies exclusions across repeated MatchItem parameters", func(ctx SpecContext) {
		q, err := Parse(ctx, url.Values{
			"name.filter": {"build*id,service%2Capi,worker_name", "wrap*,!*deprecated*"}, "select": {"name"},
		})
		Expect(err).NotTo(HaveOccurred())
		rows := func(yield func(map[string]string, error) bool) {
			for _, name := range []string{"build-id", "Build*ID", "service,api", "worker-name", "WORKER_NAME", "wrap-deprecated"} {
				if !yield(map[string]string{"name": name}, nil) {
					return
				}
			}
		}
		page, err := Run(ctx, q, iter.Seq2[map[string]string, error](rows))
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Rows).To(Equal([]any{map[string]any{"name": "Build*ID"}, map[string]any{"name": "service,api"}, map[string]any{"name": "WORKER_NAME"}}))
	})

	DescribeTable("rejects malformed shorthand operands", func(ctx SpecContext, params url.Values, message string) {
		_, err := Parse(ctx, params)
		Expect(err).To(MatchError(ContainSubstring(message)))
	},
		Entry("invalid URL escape", url.Values{"name.filter": {"%zz"}}, "invalid match pattern"),
		Entry("invalid relative date", url.Values{"created_at.filter": {">now-7qq"}}, "invalid date math"),
	)

	It("preserves null negation, exact decimal comparison and text comparison", func(ctx SpecContext) {
		type repo struct {
			Name  string  `json:"name"`
			Stars *uint64 `json:"stars"`
		}
		var boundary uint64 = 9007199254740993
		var higher uint64 = boundary + 1
		rows := func(yield func(repo, error) bool) {
			for _, value := range []repo{{"3", nil}, {"10", &higher}, {"2", &boundary}} {
				if !yield(value, nil) {
					return
				}
			}
		}
		q, err := Parse(ctx, url.Values{"not.or": {"(stars.gte.9007199254740993.5,name.lt.10)"}, "select": {"name"}})
		Expect(err).NotTo(HaveOccurred())
		result, err := Run(ctx, q, iter.Seq2[repo, error](rows))
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(Result{Total: 1, Rows: []any{map[string]any{"name": "2"}}}))
	})
})
