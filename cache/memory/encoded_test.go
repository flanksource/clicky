package memory

import (
	"context"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache/codec"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Encoded memory cache", func() {
	ginkgo.It("round trips a payload at the minimum Zstandard size limit", func(ctx ginkgo.SpecContext) {
		const limit = 1024
		filter, err := codec.NewZstd(limit)
		Expect(err).NotTo(HaveOccurred())
		values, err := NewEncodedCache[string](Options{}, filter)
		Expect(err).NotTo(HaveOccurred())
		input := strings.Repeat("x", limit-len(`""`))
		Expect(values.Set(ctx, "repo", input, time.Minute)).To(Succeed())
		Expect(values.Get(ctx, "repo")).To(Equal(input))
	})

	ginkgo.It("accounts for compressed bytes and returns independent typed values from point and range reads", func() {
		type document struct {
			Body []string `json:"body"`
			Note string   `json:"-"`
		}
		ctx := context.Background()
		filter, err := codec.NewZstd(64 << 10)
		Expect(err).NotTo(HaveOccurred())
		values, err := NewEncodedCache[document](Options{MaxBytes: 512}, filter)
		Expect(err).NotTo(HaveOccurred())
		body := strings.Repeat("repository description ", 200)
		input := document{Body: []string{body}, Note: "exclude this"}
		Expect(values.Set(ctx, "tenant:repo", input, time.Minute)).To(Succeed())
		input.Body[0] = "mutated input"
		value, err := values.Get(ctx, "tenant:repo")
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(Equal(document{Body: []string{body}}))
		value.Body[0] = "mutated output"
		var found []document
		for row, err := range values.Rows(ctx, RangeRequest{Prefix: "tenant:"}) {
			Expect(err).NotTo(HaveOccurred())
			found = append(found, row)
		}
		Expect(found).To(Equal([]document{{Body: []string{body}}}))
	})
})
