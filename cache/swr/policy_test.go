package swr

import (
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestCache(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Clicky SWR")
}

var _ = Describe("Adaptive expiry", func() {
	It("extends validated quiet revisions and resets when their revision changes", func() {
		now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
		policy := Policy{
			FreshFor: time.Minute, MaxFreshFor: time.Hour, StaleFor: 72 * time.Hour,
			MaxLocalAge: 2 * time.Hour, MaxSharedAge: 30 * 24 * time.Hour,
			Bands: []Band{{QuietFor: time.Hour, Multiplier: 4, StaleFor: 7 * 24 * time.Hour}},
		}
		initial := policy.observe(now, observation{}, false)
		first := policy.observe(now.Add(time.Hour), initial, true)
		second := policy.observe(now.Add(2*time.Hour), first, true)
		changed := policy.observe(now.Add(3*time.Hour), second, false)
		Expect([]time.Duration{initial.FreshUntil.Sub(now), first.FreshUntil.Sub(first.ValidatedAt),
			second.FreshUntil.Sub(second.ValidatedAt), changed.FreshUntil.Sub(changed.ValidatedAt)}).
			To(Equal([]time.Duration{time.Minute, time.Minute, 4 * time.Minute, time.Minute}))
	})
})
