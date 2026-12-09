package swr

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	"github.com/flanksource/clicky/cache"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type observedSnapshot struct {
	Lines []string `json:"lines"`
}

var snapshotDecodes atomic.Int64

func (v *observedSnapshot) UnmarshalJSON(raw []byte) error {
	snapshotDecodes.Add(1)
	type plain observedSnapshot
	return json.Unmarshal(raw, (*plain)(v))
}

var _ = Describe("Tiered observations", func() {
	var (
		ctx   context.Context
		now   time.Time
		store cache.ConditionalStore
		scope Scope
		cfg   Config
	)
	BeforeEach(func() {
		ctx = context.Background()
		now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		store = cache.NewMemory().(cache.ConditionalStore)
		scope = Scope{Prefix: "app:v1:t:alpha:issue", Group: "viewer"}
		cfg = Config{Shared: store, Now: func() time.Time { return now }, Policy: Policy{
			FreshFor: time.Minute, MaxFreshFor: time.Hour, StaleFor: 30 * 24 * time.Hour,
			MaxLocalAge: 2 * time.Hour, MaxSharedAge: 30 * 24 * time.Hour,
		}}
	})

	It("shares compressed content without re-promoting it beyond the in-memory deadline", func() {
		first, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		second, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		const id = "issue-one"
		content := strings.Repeat("sample verified Jira content\n", 5000)
		Expect(first.Revalidate(ctx, scope, Refresh[string]{IDs: []string{id}, Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) {
			return map[string]Loaded[string]{id: {Data: content, Revision: "1"}}, nil
		}})).To(Succeed())
		records, err := first.heads(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		key := scope.dataKey(id, records[id].head)
		encoded, err := store.Get(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Expect(encoded[4]).To(Equal(byte(1)))
		values, err := second.Lookup(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values[id].Data).To(Equal(content))
		Expect(values[id].State).To(Equal(Fresh))
		now = now.Add(2 * time.Hour)
		values, err = first.Lookup(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values[id].State).To(Equal(Stale))
		Expect(values[id].Data).To(Equal(content))
		_, local := first.local.GetIfPresent(key)
		Expect(local).To(BeFalse())
		other := Scope{Prefix: "app:v1:t:beta:issue", Group: scope.Group}
		values, err = first.Lookup(ctx, other, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(BeEmpty())
		now = now.Add(30*24*time.Hour - 2*time.Hour)
		values, err = second.Lookup(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(BeEmpty())
	})

	It("serves shared data until the exact fractional-millisecond deadline", func() {
		const id = "short-lived-issue"
		const content = "current contents"
		cfg.Policy.StaleFor = 500 * time.Microsecond
		writer, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		reader, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(writer.Revalidate(ctx, scope, Refresh[string]{IDs: []string{id}, Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) {
			return map[string]Loaded[string]{id: {Data: content, Revision: "1"}}, nil
		}})).To(Succeed())

		deadline := now.Add(cfg.Policy.FreshFor + cfg.Policy.StaleFor)
		now = deadline.Add(-time.Nanosecond)
		values, err := reader.Lookup(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values[id].Data).To(Equal(content))
		Expect(values[id].Tier).To(Equal("shared"))
		Expect(values[id].State).To(Equal(Stale))
		for _, instant := range []time.Time{deadline, deadline.Add(time.Nanosecond)} {
			now = instant
			values, err = reader.Lookup(ctx, scope, []string{id})
			Expect(err).NotTo(HaveOccurred())
			Expect(values).To(BeEmpty())
		}
	})

	It("decodes the shared body once and returns independent copies on local hits", func() {
		const id = "repository"
		content := strings.Repeat("repository description ", 5000)
		snapshotDecodes.Store(0)
		state, err := New[observedSnapshot](cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Revalidate(ctx, scope, Refresh[observedSnapshot]{IDs: []string{id}, Load: func(context.Context, map[string]string) (map[string]Loaded[observedSnapshot], error) {
			return map[string]Loaded[observedSnapshot]{id: {Data: observedSnapshot{Lines: []string{content}}, Revision: "1"}}, nil
		}})).To(Succeed())
		values, err := state.Lookup(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values[id].Tier).To(Equal(string(Shared)))
		values[id].Data.Lines[0] = "mutated caller copy"
		for range 2 {
			values, err = state.Lookup(ctx, scope, []string{id})
			Expect(err).NotTo(HaveOccurred())
			Expect(values[id].Tier).To(Equal(string(Memory)))
			Expect(values[id].Data.Lines).To(Equal([]string{content}))
			values[id].Data.Lines[0] = "mutated caller copy"
		}
		Expect(snapshotDecodes.Load()).To(Equal(int64(1)))
	})

	It("fences a refresh that observed the old head before deletion", func() {
		cfg.ChangeLogLimit = 10
		state, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		const id = "revoked-issue"
		Expect(state.Revalidate(ctx, scope, Refresh[string]{IDs: []string{id}, Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) {
			Expect(state.Invalidate(ctx, scope, Invalidation{IDs: []string{id}, Delete: true})).To(Succeed())
			return map[string]Loaded[string]{id: {Data: "old contents", Revision: "1"}}, nil
		}})).To(MatchError(ErrSuperseded))
		values, err := state.Lookup(ctx, scope, []string{id})
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(BeEmpty())
		feed, err := state.Changes(scope)
		Expect(err).NotTo(HaveOccurred())
		Expect(feed.Read(ctx, "", 10)).To(BeEmpty())
	})
})
