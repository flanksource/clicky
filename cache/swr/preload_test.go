package swr

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"time"

	"github.com/flanksource/clicky/cache"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type metadataStore struct {
	cache.ConditionalStore
	reads []int
}

func (s *metadataStore) MGetMetadata(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	batch := slices.Collect(keys)
	s.reads = append(s.reads, len(batch))
	return s.MGet(ctx, slices.Values(batch))
}

var _ = Describe("Tier miss policies", func() {
	var cfg Config
	var scope Scope
	BeforeEach(func() {
		cfg = Config{Shared: cache.NewMemory().(cache.ConditionalStore), Policy: Policy{
			FreshFor: time.Minute, MaxFreshFor: time.Hour, MaxLocalAge: time.Hour, MaxSharedAge: time.Hour,
		}}
		scope = Scope{Prefix: "app:alpha:repos", Group: "connection"}
	})

	It("loads the scope in bounded source batches, then warms a separate reader from the shared tier", func(ctx SpecContext) {
		ids := make([]string, BatchSize+1)
		for i := range ids {
			ids[i] = fmt.Sprintf("repo-%d", i)
		}
		inventory := func(_ context.Context, s Scope) ([]string, error) {
			defer GinkgoRecover()
			Expect(s).To(Equal(scope))
			return ids, nil
		}
		var batches []int
		writer, err := New[string](cfg, Preload[string]{On: Shared, IDs: inventory,
			Load: func(_ context.Context, revisions map[string]string) (map[string]Loaded[string], error) {
				batches = append(batches, len(revisions))
				values := make(map[string]Loaded[string], len(revisions))
				for id := range revisions {
					values[id] = Loaded[string]{Data: id, Revision: "1"}
				}
				return values, nil
			}})
		Expect(err).NotTo(HaveOccurred())
		values, err := writer.Lookup(ctx, scope, ids[:1])
		Expect(err).NotTo(HaveOccurred())
		Expect(values[ids[0]].Data).To(Equal(ids[0]))
		Expect(batches).To(Equal([]int{BatchSize, 1}))

		reader, err := New[string](cfg, Preload[string]{On: Memory, IDs: inventory})
		Expect(err).NotTo(HaveOccurred())
		_, err = reader.Lookup(ctx, scope, ids[:1])
		Expect(err).NotTo(HaveOccurred())
		last := ids[len(ids)-1]
		values, err = reader.Lookup(ctx, scope, []string{last})
		Expect(err).NotTo(HaveOccurred())
		Expect(values[last].Data).To(Equal(last))
		Expect(values[last].Tier).To(Equal(string(Memory)))
	})

	It("honors tombstones and keeps the caller's inventory order when reading rows", func(ctx SpecContext) {
		ids := []string{"revoked", "visible"}
		writer, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(writer.Invalidate(ctx, scope, Invalidation{IDs: ids[:1], Delete: true})).To(Succeed())
		reader, err := New[string](cfg, Preload[string]{On: Shared,
			IDs: func(context.Context, Scope) ([]string, error) { return slices.Concat(ids, ids), nil },
			Load: func(_ context.Context, revisions map[string]string) (map[string]Loaded[string], error) {
				defer GinkgoRecover()
				Expect(revisions).To(Equal(map[string]string{"visible": ""}))
				return map[string]Loaded[string]{"visible": {Data: "repo", Revision: "1"}}, nil
			}})
		Expect(err).NotTo(HaveOccurred())
		var rows []string
		for row, err := range reader.Rows(ctx, scope, ids) {
			Expect(err).NotTo(HaveOccurred())
			rows = append(rows, row)
		}
		Expect(rows).To(Equal([]string{"repo"}))
	})

	It("batches revision reads across the inventory and observes a tombstone on the next scan", func(ctx SpecContext) {
		shared := &metadataStore{ConditionalStore: cfg.Shared}
		cfg.Shared = shared
		state, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		ids := make([]string, 2*BatchSize+1)
		for i := range ids {
			ids[i] = fmt.Sprintf("repo-%d", i)
		}
		visible := ids[len(ids)-2:]
		Expect(state.Revalidate(ctx, scope, Refresh[string]{IDs: visible, Load: func(_ context.Context, revisions map[string]string) (map[string]Loaded[string], error) {
			loaded := make(map[string]Loaded[string], len(revisions))
			for id := range revisions {
				loaded[id] = Loaded[string]{Data: id, Revision: "1"}
			}
			return loaded, nil
		}})).To(Succeed())
		Expect(state.Lookup(ctx, scope, visible)).To(HaveLen(len(visible)))
		readRows := func() []string {
			var rows []string
			for row, err := range state.Rows(ctx, scope, ids) {
				Expect(err).NotTo(HaveOccurred())
				rows = append(rows, row)
			}
			return rows
		}
		shared.reads = nil
		Expect(readRows()).To(Equal(visible))
		Expect(shared.reads).To(Equal([]int{len(ids)}))
		Expect(state.Invalidate(ctx, scope, Invalidation{IDs: visible[:1], Delete: true})).To(Succeed())
		shared.reads = nil
		Expect(readRows()).To(Equal(visible[1:]))
		Expect(shared.reads).To(Equal([]int{len(ids)}))
	})

	It("fills missing shared bodies even when those records still have local copies", func(ctx SpecContext) {
		const cached, requested = "locally-cached", "requested"
		state, err := New[string](cfg, Preload[string]{On: Shared,
			IDs: func(context.Context, Scope) ([]string, error) { return []string{cached, requested}, nil },
			Load: func(_ context.Context, revisions map[string]string) (map[string]Loaded[string], error) {
				defer GinkgoRecover()
				Expect(revisions).To(Equal(map[string]string{cached: "1", requested: ""}))
				return map[string]Loaded[string]{cached: {Data: cached, Revision: "1"}, requested: {Data: requested, Revision: "1"}}, nil
			}})
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Revalidate(ctx, scope, Refresh[string]{IDs: []string{cached}, Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) {
			return map[string]Loaded[string]{cached: {Data: cached, Revision: "1"}}, nil
		}})).To(Succeed())
		Expect(state.Lookup(ctx, scope, []string{cached})).To(HaveKey(cached))
		heads, err := state.heads(ctx, scope, []string{cached})
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Shared.Del(ctx, scope.dataKey(cached, heads[cached].head))).To(Succeed())
		Expect(state.Lookup(ctx, scope, []string{requested})).To(HaveKey(requested))
		other, err := New[string](cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(other.Lookup(ctx, scope, []string{cached})).To(HaveKey(cached))
	})

	It("warms an inventory once per row iteration when the source omits some records", func(ctx SpecContext) {
		ids := make([]string, BatchSize+1)
		for i := range ids {
			ids[i] = fmt.Sprintf("repo-%d", i)
		}
		var inventories int
		state, err := New[string](cfg, Preload[string]{On: Shared,
			IDs:  func(context.Context, Scope) ([]string, error) { inventories++; return ids, nil },
			Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) { return nil, nil },
		})
		Expect(err).NotTo(HaveOccurred())
		for _, err := range state.Rows(ctx, scope, ids) {
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(inventories).To(Equal(1))
	})

	It("lets a waiting lookup time out while another lookup is preloading", func(ctx SpecContext) {
		const id = "repo"
		started, release := make(chan struct{}), make(chan struct{})
		defer close(release)
		state, err := New[string](cfg, Preload[string]{On: Shared,
			IDs: func(context.Context, Scope) ([]string, error) { return []string{id}, nil },
			Load: func(context.Context, map[string]string) (map[string]Loaded[string], error) {
				close(started)
				<-release
				return nil, nil
			},
		})
		Expect(err).NotTo(HaveOccurred())
		go func() { _, _ = state.Lookup(ctx, scope, []string{id}) }()
		Eventually(started).Should(BeClosed())
		waiting, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := state.Lookup(waiting, scope, []string{id}); done <- err }()
		Eventually(done, time.Second).Should(Receive(MatchError(context.DeadlineExceeded)))
	})
})
