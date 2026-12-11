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

	DescribeTable("reports the lower bound every selected row has",
		func(ctx SpecContext, params url.Values, want time.Time) {
			now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
			q, err := parseAt(ctx, params, now)
			Expect(err).NotTo(HaveOccurred())
			Expect(q.Since("updatedAt")).To(BeTemporally("==", want))
		},
		Entry("none without a filter", url.Values{}, time.Time{}),
		Entry("a gte timestamp", url.Values{"updatedAt": {"gte.2026-12-02T09:00:00.000Z"}},
			time.Date(2026, time.December, 2, 9, 0, 0, 0, time.UTC)),
		Entry("the later of two bounds", url.Values{"updatedAt": {"gt.2026-12-01", "gte.2026-12-03T00:00:00+02:00"}},
			time.Date(2026, time.December, 2, 22, 0, 0, 0, time.UTC)),
		Entry("none for an upper bound", url.Values{"updatedAt": {"lt.2026-12-02T09:00:00Z"}}, time.Time{}),
		Entry("none for another field", url.Values{"createdAt": {"gte.2026-12-02T09:00:00Z"}}, time.Time{}),
		Entry("none under or", url.Values{"or": {"(updatedAt.gte.2026-12-02T09:00:00Z,name.eq.a)"}}, time.Time{}),
		Entry("one under and", url.Values{"and": {"(updatedAt.gte.2026-12-02T09:00:00Z,name.eq.a)"}},
			time.Date(2026, time.December, 2, 9, 0, 0, 0, time.UTC)),
		Entry("none under not", url.Values{"updatedAt": {"not.gte.2026-12-02T09:00:00Z"}}, time.Time{}),
		Entry("none for text", url.Values{"updatedAt": {"gte.soon"}}, time.Time{}),
	)

	It("reports date math bounds resolved at the request's clock", func(ctx SpecContext) {
		now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
		q, err := parseAt(ctx, url.Values{"updated_at.filter": {">now-7d"}}, now)
		Expect(err).NotTo(HaveOccurred())
		Expect(q.Since("updated_at")).To(BeTemporally("==", now.Add(-7*24*time.Hour)))
	})

	It("compares timestamps as instants whatever their zone and precision", func(ctx SpecContext) {
		type todo struct {
			Name      string    `json:"name"`
			UpdatedAt time.Time `json:"updatedAt"`
		}
		bound := time.Date(2026, time.December, 2, 9, 0, 0, 0, time.UTC)
		q, err := Parse(ctx, url.Values{"updatedAt": {"gte." + bound.Format("2006-01-02T15:04:05.000Z07:00")}, "select": {"name"}})
		Expect(err).NotTo(HaveOccurred())
		rows := func(yield func(todo, error) bool) {
			for _, row := range []todo{
				{Name: "after, in another zone", UpdatedAt: bound.Add(time.Minute).In(time.FixedZone("east", 3*3600))},
				{Name: "at the bound", UpdatedAt: bound},
				{Name: "before, in another zone", UpdatedAt: bound.Add(-time.Minute).In(time.FixedZone("west", -3*3600))},
			} {
				if !yield(row, nil) {
					return
				}
			}
		}
		page, err := Run(ctx, q, iter.Seq2[todo, error](rows))
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Rows).To(Equal([]any{map[string]any{"name": "after, in another zone"}, map[string]any{"name": "at the bound"}}))
	})

	It("rejects an invalid relative date", func(ctx SpecContext) {
		_, err := Parse(ctx, url.Values{"created_at.filter": {">now-7qq"}})
		Expect(err).To(MatchError(ContainSubstring("invalid date math")))
	})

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
