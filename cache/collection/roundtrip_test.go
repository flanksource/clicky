package collection

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

// tripStore counts the store calls a collection makes, as "<op> <key kind>",
// leaving out the changelog reads its follower polls with.
type tripStore struct {
	cache.ChangeStore
	mu    sync.Mutex
	calls map[string]int
	// beforeApply runs once, before the first Apply.
	beforeApply func()
}

func newTripStore(store cache.ChangeStore) *tripStore {
	return &tripStore{ChangeStore: store, calls: map[string]int{}}
}

func (s *tripStore) count(op, key string) {
	kind := key
	if _, rest, ok := strings.Cut(key, "}:"); ok {
		kind, _, _ = strings.Cut(rest, ":")
	}
	s.mu.Lock()
	s.calls[op+" "+kind]++
	s.mu.Unlock()
}

// trips is how many calls each op made since the last reset.
func (s *tripStore) trips() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.calls)
}

func (s *tripStore) total() int {
	n := 0
	for _, v := range s.trips() {
		n += v
	}
	return n
}

func (s *tripStore) reset() {
	s.mu.Lock()
	s.calls = map[string]int{}
	s.mu.Unlock()
}

func (s *tripStore) Get(ctx context.Context, key string) ([]byte, error) {
	s.count("GET", key)
	return s.ChangeStore.Get(ctx, key)
}

func (s *tripStore) MGet(ctx context.Context, keys iter.Seq[string]) iter.Seq2[cache.Entry, error] {
	first := true
	counted := func(yield func(string) bool) {
		for key := range keys {
			if first {
				s.count("MGET", key)
				first = false
			}
			if !yield(key) {
				return
			}
		}
	}
	return s.ChangeStore.MGet(ctx, counted)
}

func (s *tripStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	s.count("SET", key)
	return s.ChangeStore.Set(ctx, key, value, ttl)
}

func (s *tripStore) Expire(ctx context.Context, key string, ttl time.Duration) error {
	s.count("EXPIRE", key)
	return s.ChangeStore.Expire(ctx, key, ttl)
}

func (s *tripStore) ZAdd(ctx context.Context, key string, score float64, member string) error {
	s.count("ZADD", key)
	return s.ChangeStore.ZAdd(ctx, key, score, member)
}

func (s *tripStore) ZRem(ctx context.Context, key, member string) error {
	s.count("ZREM", key)
	return s.ChangeStore.ZRem(ctx, key, member)
}

func (s *tripStore) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	s.count("ZREVRANGE", key)
	return s.ChangeStore.ZRevRange(ctx, key, start, stop)
}

func (s *tripStore) ZRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) ([]string, error) {
	s.count("ZRANGEBYSCORE", key)
	return s.ChangeStore.ZRangeByScore(ctx, key, lower, upper)
}

func (s *tripStore) Apply(ctx context.Context, batch cache.ConditionalBatch) (bool, error) {
	s.count("APPLY", batch.Guards[0].Key)
	s.mu.Lock()
	hook := s.beforeApply
	s.beforeApply = nil
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return s.ChangeStore.(cache.ConditionalStore).Apply(ctx, batch)
}

func (s *tripStore) AppendChanges(ctx context.Context, batch cache.ChangeBatch) error {
	s.count("APPEND", batch.Key)
	return s.ChangeStore.AppendChanges(ctx, batch)
}

func (s *tripStore) ZAddGT(ctx context.Context, key string, members map[string]float64) error {
	s.count("ZADDGT", key)
	return s.ChangeStore.(cache.ScoreRaiser).ZAddGT(ctx, key, members)
}

func (s *tripStore) ZMScore(ctx context.Context, key string, members []string) (map[string]float64, error) {
	s.count("ZMSCORE", key)
	return s.ChangeStore.(cache.ScoreRaiser).ZMScore(ctx, key, members)
}

// payloads are the ids whose payload L2 holds in scope.
func payloads(store cache.Store, scope string, ids []string) []string {
	var out []string
	for _, id := range ids {
		if _, err := store.Get(context.Background(), "{visits}:r:"+scope+":"+id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func manyVisits(n int, at time.Time) []visit {
	out := make([]visit, n)
	for i := range n {
		out[i] = visit{ID: fmt.Sprintf("v%04d", i), Team: "dev", Status: []string{"open", "shut"}[i%2], Updated: at.Add(time.Duration(i) * time.Second)}
	}
	return out
}

var _ = Describe("Write round trips", func() {
	ctx := context.Background()

	It("commits a Put in one revision read and one guarded batch", func() {
		h, clock := newHarness(), newFakeClock()
		trips := newTripStore(h.store)
		h.store = trips
		c := openVisits(h, clock)

		Expect(c.Put(ctx, visits(1)[0])).To(Succeed())

		Consistently(trips.trips, 100*time.Millisecond).Should(Equal(map[string]int{"GET v": 1, "APPLY v": 1}),
			"the follower does not re-read a write this process made")
	})

	It("stores N records in ceil(N/batch) guarded batches, each after one revision read", func() {
		h, clock := newHarness(), newFakeClock()
		trips := newTripStore(h.store)
		h.store = trips
		c := openVisits(h, clock)
		rows := manyVisits(200, epoch)

		Expect(c.Warm(ctx, func(yield func(visit, error) bool) {
			for _, r := range rows {
				if !yield(r, nil) {
					return
				}
			}
		})).To(Succeed())

		batches := (len(rows) + recordsPerBatch - 1) / recordsPerBatch
		Consistently(trips.trips, 100*time.Millisecond).Should(Equal(map[string]int{"MGET v": batches, "APPLY v": batches}))
		Expect(c.Get(ctx, Key{Scope: "dev", ID: "v0199"})).To(HaveField("ID", "v0199"))
		Expect(c.Scopes(ctx)).To(Equal([]string{"dev"}))
		Expect(c.revisionL2(ctx, Key{Scope: "dev", ID: "v0000"})).To(Equal(uint64(1)))
	})

	It("queues a batch through WriteBack record by record, and flushes every record, member and change", func() {
		h, clock := newHarness(), newFakeClock()
		c := openVisits(h, clock, func(o *Options[visit]) { o.WriteBack = &WriteBack{QueueSize: 10000, FlushInterval: time.Hour} })
		reader := openVisits(h, clock)
		rows := manyVisits(200, epoch)
		Expect(c.Warm(ctx, func(yield func(visit, error) bool) {
			for _, r := range rows {
				if !yield(r, nil) {
					return
				}
			}
		})).To(Succeed())
		Expect(c.Flush(ctx)).To(Succeed())

		page, err := reader.Query(ctx, Query[visit]{Scopes: []string{"dev"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(len(rows)))
		changed, err := reader.changedSince(ctx, "dev", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(changed).To(HaveLen(len(rows)), "a change per record")
	})

	It("writes a batch a concurrent writer conflicts with again record by record, losing no write", func() {
		h, clock := newHarness(), newFakeClock()
		trips := newTripStore(h.store)
		a := openVisits(h, clock)
		h.store = trips
		b := openVisits(h, clock)
		rows := manyVisits(3, epoch)
		racing := rows[1]
		racing.Status = "racing"
		trips.beforeApply = func() { Expect(a.Put(ctx, rows[1])).To(Succeed()) }

		records, err := b.writeMany(ctx, []visit{rows[0], racing, rows[2]}, batchOptions{})

		Expect(err).NotTo(HaveOccurred())
		Expect(records[1].revision).To(Equal(uint64(2)), "the record is written over the concurrent write")
		got, err := b.readL2(ctx, Key{Scope: "dev", ID: "v0001"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got.value.Status).To(Equal("racing"))
		Expect(b.revisionL2(ctx, Key{Scope: "dev", ID: "v0000"})).To(Equal(uint64(1)))
	})
})
