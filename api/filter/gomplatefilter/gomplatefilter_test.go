package gomplatefilter_test

import (
	"testing"

	"github.com/flanksource/clicky/api/filter"
	"github.com/flanksource/clicky/api/filter/celfilter"
	"github.com/flanksource/clicky/api/filter/gomplatefilter"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("gomplatefilter", func() {
	rows := []map[string]any{{"Amount": int64(12)}, {"Amount": int64(5)}}
	const gomplateOnly = "text(Amount) == '12'"

	ginkgo.BeforeEach(gomplatefilter.Use)
	ginkgo.AfterEach(func() { filter.SetAdapter(nil) })

	ginkgo.DescribeTable("validates and evaluates CEL Script for each row", func(script string) {
		Expect(filter.Validate(script)).To(Succeed())
		filtered, err := filter.MapRows(rows, script)
		Expect(err).NotTo(HaveOccurred())
		Expect(filtered).To(Equal(rows[:1]))
	},
		ginkgo.Entry("local variable", "let value = Amount; return value > 10"),
		ginkgo.Entry("early return in a loop", `for candidate in ["12", "14"] {
			if text(Amount) == candidate { return true }
		}
		return false`),
	)

	ginkgo.It("rejects a local that shadows a column", func() {
		_, err := filter.MapRows(rows, "let Amount = 1; return true")
		Expect(err).To(MatchError(ContainSubstring("Amount is an input variable")))
	})

	ginkgo.It("rejects non-boolean script results", func() {
		_, err := filter.MapRows(rows, "return Amount")
		Expect(err).To(MatchError(ContainSubstring("expected bool")))
	})

	ginkgo.It("rejects malformed scripts before rows are available", func() {
		Expect(filter.Validate("let value = 1; return value >")).To(HaveOccurred())
	})

	ginkgo.It("adds gomplate CEL functions to filter expressions", func() {
		filtered, err := filter.MapRows(rows, gomplateOnly)
		Expect(err).NotTo(HaveOccurred())
		Expect(filtered).To(Equal(rows[:1]))
	})

	ginkgo.It("the plain CEL adapter rejects gomplate functions", func() {
		celfilter.Use()
		_, err := filter.MapRows(rows, gomplateOnly)
		Expect(err).To(MatchError(ContainSubstring("undeclared reference to 'text'")))
	})
})

func TestGomplateFilter(t *testing.T) {
	RegisterFailHandler(ginkgo.Fail)
	ginkgo.RunSpecs(t, "Gomplate Filter Suite")
}
