package rpchttp

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("HTTP server timing counters", func() {
	It("accounts for unmeasured phases separately from their timed calls", func() {
		ctx, timings := WithTimings(context.Background())
		AddTiming(ctx, TimingMetric{Name: "sql", Duration: time.Hour})
		TrackUnmeasured(ctx, "prepare")()
		elapsed, ok := timings.Duration("prepare")
		Expect(ok).To(BeTrue())
		Expect(elapsed).To(BeNumerically(">", 0))

		stop := TrackUnmeasured(ctx, "cursor")
		AddTiming(ctx, TimingMetric{Name: "redis", Duration: time.Hour})
		stop()
		Expect(timings.Metrics()).To(ContainElements(
			TimingMetric{Name: "cursor"}, TimingMetric{Name: "redis", Duration: time.Hour},
		))
	})

	It("aggregates duration and counters in first-seen order", func() {
		ctx, timings := WithTimings(context.Background())

		AddTiming(ctx, TimingMetric{
			Name: "sql", Duration: 2 * time.Millisecond,
			Counters: []TimingCounter{{Name: "queries", Value: 1}, {Name: "rows_returned", Value: 500}},
		})
		AddTiming(ctx, TimingMetric{
			Name: "redis", Duration: time.Millisecond,
			Counters: []TimingCounter{{Name: "ops", Value: 1}, {Name: "hits", Value: 1}},
		})
		AddTiming(ctx, TimingMetric{
			Name: "sql", Duration: 3 * time.Millisecond,
			Counters: []TimingCounter{{Name: "queries", Value: 1}, {Name: "rows_returned", Value: 1}},
		})

		Expect(timings.Header()).To(Equal(
			`sql;dur=5.0;desc="queries=2 rows_returned=501", redis;dur=1.0;desc="ops=1 hits=1"`,
		))
	})

	It("retains zero-valued seeded metrics", func() {
		ctx, timings := WithTimings(context.Background())

		AddTiming(ctx, TimingMetric{
			Name: "redis",
			Counters: []TimingCounter{
				{Name: "ops"}, {Name: "hits"}, {Name: "misses"}, {Name: "errors"},
			},
		})

		Expect(timings.Header()).To(Equal(
			`redis;dur=0.0;desc="ops=0 hits=0 misses=0 errors=0"`,
		))
	})

	It("reads accumulated metrics back in insertion order", func() {
		ctx, timings := WithTimings(context.Background())

		AddTiming(ctx, TimingMetric{
			Name: "sql", Duration: 2 * time.Millisecond,
			Counters: []TimingCounter{{Name: "queries", Value: 1}, {Name: "rows_returned", Value: 500}},
		})
		AddTiming(ctx, TimingMetric{Name: "formulas", Counters: []TimingCounter{{Name: "evaluated", Value: 3}}})
		AddTiming(ctx, TimingMetric{
			Name: "sql", Duration: 3 * time.Millisecond,
			Counters: []TimingCounter{{Name: "queries", Value: 1}},
		})

		Expect(timings.Metrics()).To(Equal([]TimingMetric{
			{
				Name:     "sql",
				Duration: 5 * time.Millisecond,
				Counters: []TimingCounter{{Name: "queries", Value: 2}, {Name: "rows_returned", Value: 500}},
			},
			{
				Name:     "formulas",
				Counters: []TimingCounter{{Name: "evaluated", Value: 3}},
			},
		}))
	})

	It("keeps the largest value of a max counter while summing the others", func() {
		ctx, timings := WithTimings(context.Background())
		const small, large = int64(40 << 20), int64(190 << 20)

		for _, rss := range []int64{small, large, small} {
			AddTiming(ctx, TimingMetric{Name: "git", Counters: []TimingCounter{
				{Name: "ops", Value: 1}, {Name: "max_rss_bytes", Value: rss, Aggregate: AggregateMax},
			}})
		}

		Expect(timings.Metrics()).To(Equal([]TimingMetric{{Name: "git", Counters: []TimingCounter{
			{Name: "ops", Value: 3}, {Name: "max_rss_bytes", Value: large, Aggregate: AggregateMax},
		}}}))
		Expect(timings.Header()).To(Equal(`git;dur=0.0;desc="ops=3 max_rss_bytes=199229440"`))
	})

	It("reports a single counter and duration by name", func() {
		ctx, timings := WithTimings(context.Background())

		AddTiming(ctx, TimingMetric{
			Name: "sql", Duration: 4 * time.Millisecond,
			Counters: []TimingCounter{{Name: "queries", Value: 7}},
		})

		queries, ok := timings.Counter("sql", "queries")
		Expect(ok).To(BeTrue())
		Expect(queries).To(Equal(int64(7)))

		elapsed, ok := timings.Duration("sql")
		Expect(ok).To(BeTrue())
		Expect(elapsed).To(Equal(4 * time.Millisecond))

		_, ok = timings.Counter("sql", "rows_returned")
		Expect(ok).To(BeFalse(), "a counter that was never recorded is absent, not zero")
		_, ok = timings.Counter("redis", "ops")
		Expect(ok).To(BeFalse())
		_, ok = timings.Duration("redis")
		Expect(ok).To(BeFalse())
	})
})
