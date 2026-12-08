package memory

import (
	"context"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Typed memory cache", func() {
	ginkgo.It("returns typed values from bounded prefix queries and point reads", func() {
		type job struct {
			Name    string
			Attempt int
		}
		ctx := context.Background()
		jobs, err := NewCache[job](Options{})
		Expect(err).NotTo(HaveOccurred())

		build := job{Name: "build", Attempt: 1}
		test := job{Name: "test", Attempt: 2}
		Expect(jobs.Set(ctx, "jobs:002", test, time.Minute)).To(Succeed())
		Expect(jobs.Set(ctx, "jobs:001", build, time.Minute)).To(Succeed())
		Expect(jobs.Set(ctx, "archived:001", build, time.Minute)).To(Succeed())
		Expect(jobs.Get(ctx, "jobs:001")).To(Equal(build))

		var entries []Entry[job]
		for entry, err := range jobs.Range(ctx, RangeRequest{Prefix: "jobs:", Start: "jobs:002", End: "jobs:003"}) {
			Expect(err).NotTo(HaveOccurred())
			entries = append(entries, entry)
		}
		Expect(entries).To(Equal([]Entry[job]{{Key: "jobs:002", Value: test, Found: true}}))
	})

	ginkgo.It("distinguishes a cached nil from a missing key in batched reads", func() {
		ctx := context.Background()
		values, err := NewCache[*int](Options{})
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Set(ctx, "nil", nil, 0)).To(Succeed())
		value, err := values.Get(ctx, "nil")
		Expect(err).NotTo(HaveOccurred())
		Expect(value).To(BeNil())

		_, err = values.Get(ctx, "missing")
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
		var entries []Entry[*int]
		for entry, err := range values.MGet(ctx, slices.Values([]string{"missing", "nil"})) {
			Expect(err).NotTo(HaveOccurred())
			entries = append(entries, entry)
		}
		Expect(entries).To(Equal([]Entry[*int]{{Key: "missing"}, {Key: "nil", Found: true}}))
	})
})
