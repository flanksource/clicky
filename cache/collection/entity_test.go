package collection

import (
	"context"
	"slices"
	"strconv"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/entity"
)

// runListOptions is an entity's list options over the run collection.
type runListOptions struct {
	Status      entity.MultiFilter `flag:"status"`
	Environment entity.MultiFilter `flag:"env" index:"environment"`
	Label       entity.MultiFilter `flag:"label" index:"labels"`
	Limit       int                `flag:"limit"`
	Offset      int                `flag:"offset"`
	entity.SortOptions
}

var _ = Describe("Entity binding", func() {
	ctx := context.Background()

	It("lists the page an index query selects, newest first by default", func() {
		c := newHarness().open()
		put(c, runs()...)
		list, err := List(c, Binding[run, runListOptions]{})
		Expect(err).NotTo(HaveOccurred())

		page, err := list(ctx, runListOptions{Status: entity.MultiFilter{"!running"}, Environment: entity.MultiFilter{"dev", "qa"}, Limit: 3, Offset: 1})

		Expect(err).NotTo(HaveOccurred())
		want := oracle(runs(), map[string][]string{"status": {"!running"}, "environment": {"dev", "qa"}})
		Expect(ids(page.Data)).To(Equal(want[1:4]))
		Expect(page.Page.Total).To(BeEquivalentTo(len(want)))
	})

	It("orders oldest first when the caller asks for ascending", func() {
		c := newHarness().open()
		put(c, runs()...)
		list, err := List(c, Binding[run, runListOptions]{})
		Expect(err).NotTo(HaveOccurred())

		page, err := list(ctx, runListOptions{SortOptions: entity.SortOptions{Direction: entity.SortDirectionAsc}, Limit: 2})

		Expect(err).NotTo(HaveOccurred())
		Expect(ids(page.Data)).To(Equal([]string{"r00", "r01"}))
	})

	It("reads only the scopes the binding authorizes", func() {
		c := newHarness().open()
		put(c, runs()...)
		list, err := List(c, Binding[run, runListOptions]{
			Scopes: func(context.Context, runListOptions) ([]string, error) { return []string{"uat"}, nil },
		})
		Expect(err).NotTo(HaveOccurred())

		page, err := list(ctx, runListOptions{Environment: entity.MultiFilter{"dev"}})

		Expect(err).NotTo(HaveOccurred())
		Expect(page.Data).To(BeEmpty())
	})

	It("offers each filter's values with their counts under the other filters", func() {
		c := newHarness().open()
		put(c, runs()...)
		filters, err := Filters(c, Binding[run, runListOptions]{})
		Expect(err).NotTo(HaveOccurred())
		i := slices.IndexFunc(filters, func(f entity.Filter[runListOptions]) bool { return f.Key() == "status" })
		Expect(i).To(BeNumerically(">=", 0))

		options, err := filters[i].(entity.FallibleFilter[runListOptions]).LookupOptions(ctx, runListOptions{Environment: entity.MultiFilter{"dev"}})

		Expect(err).NotTo(HaveOccurred())
		labels := map[string]string{}
		for value, label := range options {
			labels[value] = label.String()
		}
		Expect(labels).To(HaveLen(3))
		for value, label := range labels {
			n := len(oracle(runs(), map[string][]string{"environment": {"dev"}, "status": {value}}))
			Expect(label).To(Equal(value+" ("+strconv.Itoa(n)+")"), value)
		}
	})

	It("refuses a filter field that names no index", func() {
		type bad struct {
			Count entity.MultiFilter `flag:"count"`
		}
		_, err := List(newHarness().open(), Binding[run, bad]{})
		Expect(err).To(MatchError(ContainSubstring(`names no index ("count")`)))
	})
})
