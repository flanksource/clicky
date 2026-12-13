package collection

import (
	"context"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Lookup without source", func() {
	It("reads held and remote values without invoking the loader on a miss", func(ctx SpecContext) {
		h := newHarness()
		first := runs()[0]
		key := Key{Scope: first.Environment, ID: first.ID}
		origin := newOrigin(first)
		c := h.open(withSource(origin, 0))
		_, found, err := c.Lookup(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeFalse())
		Expect(c.Put(ctx, first)).To(Succeed())
		for _, reader := range []*Collection[run]{c, h.open(withSource(origin, 0))} {
			got, ok, err := reader.Lookup(ctx, key)
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeTrue())
			Expect(got).To(Equal(first))
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, _, err = c.Lookup(canceled, key)
		Expect(err).To(MatchError(context.Canceled))
		Expect(origin.reads.Load()).To(BeZero())
	})
})
