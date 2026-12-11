package valkey_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
)

// sighting ranks and sorts by Seen, so L0 answers newest-first pages.
type sighting struct {
	ID   string    `json:"id"`
	Team string    `json:"team"`
	Seen time.Time `json:"seen" index:"-,sort" cache:"ref"`
}

// sightingDB is the system of record: seeds honour SeedLimit, newest first.
type sightingDB struct {
	mu     sync.Mutex
	rows   []sighting
	limits []int
}

func (d *sightingDB) changed(ctx context.Context, _ string, since time.Time) ([]sighting, error) {
	limit, limited := collection.SeedLimit(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.limits = append(d.limits, limit)
	var out []sighting
	for _, row := range d.rows {
		if !row.Seen.Before(since) && (!limited || len(out) < limit) {
			out = append(out, row)
		}
	}
	return out, nil
}

func (d *sightingDB) query(_ context.Context, q collection.Query[sighting]) (collection.Page[sighting], error) {
	var all []sighting
	for _, row := range d.rows {
		if q.Since.IsZero() || !row.Seen.Before(q.Since) {
			all = append(all, row)
		}
	}
	end := min(len(all), q.Offset+q.Limit)
	return collection.Page[sighting]{Items: all[q.Offset:end], Total: len(all), HasMore: end < len(all)}, nil
}

func (d *sightingDB) seen() []int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.limits)
}

func openSightings(ctx context.Context, store cache.Store, namespace string, d *sightingDB, p collection.Prewarm) *collection.Collection[sighting] {
	c, err := collection.New(ctx, collection.Options[sighting]{
		Namespace: namespace, ID: func(s sighting) string { return s.ID }, Scope: func(s sighting) string { return s.Team },
		Store: store.(cache.ChangeStore), TTL: time.Hour, Prewarm: p, SourceChanged: d.changed, QuerySource: d.query,
		OnError: func(err error) { GinkgoWriter.Println("collection:", err) },
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(c.Close(context.Background())).To(Succeed()) })
	return c
}

func warmed(ctx context.Context, c *collection.Collection[sighting]) {
	Expect(c.Prewarm(ctx, "red")).To(Succeed())
	Eventually(func() bool { return c.Stats("red").Warm.Warming }, 5*time.Second).Should(BeFalse())
}

var _ = Describe("Collection seed coverage over valkey", func() {
	const day = 24 * time.Hour

	It("reseeds a window wider than the recorded seed proved, and treats a watermark without coverage as proving none", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		namespace := "seed-" + rand.Text()[:6]
		store := valkey.NewStore(client, valkey.WithOpTimeout(2*time.Second))
		now := time.Now()
		d := &sightingDB{}
		for i := range 70 {
			d.rows = append(d.rows, sighting{ID: fmt.Sprintf("s%02d", i), Team: "red", Seen: now.Add(-30*time.Minute - time.Duration(i)*2*time.Hour)})
		}
		lastDay, lastMonth := collection.Prewarm{Count: 50, Since: day}, collection.Prewarm{MinCount: 20, Count: 50, MinSince: day, Since: 30 * day}
		q := collection.Query[sighting]{Scopes: []string{"red"}, Desc: true, Limit: 15, Since: now.Add(-7 * day)}
		want := make([]string, 15)
		for i := range want {
			want[i] = d.rows[i].ID
		}
		warmed(ctx, openSightings(ctx, store, namespace, d, lastDay))

		reader := openSightings(ctx, store, namespace, d, lastMonth)
		Expect(reader.Prewarm(ctx, "red")).To(Succeed())
		page, err := reader.Query(ctx, q)
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(page.Items)).To(Equal(want), "a page past the one-day seed is whole")
		warmed(ctx, reader)
		Expect(d.seen()).To(Equal([]int{50, 50}))

		key := "{" + namespace + "}:refresh:red:watermark"
		raw, err := server.Get(key)
		Expect(err).NotTo(HaveOccurred())
		var mark struct {
			Seed struct {
				Limit  int  `json:"limit"`
				Capped bool `json:"capped"`
			} `json:"seed"`
		}
		Expect(json.Unmarshal([]byte(raw), &mark)).To(Succeed())
		Expect([]any{mark.Seed.Limit, mark.Seed.Capped}).To(Equal([]any{50, true}), "the month seed returned its full limit")

		Expect(server.Set(key, strconv.FormatInt(now.UnixMilli(), 10))).To(Succeed())
		warmed(ctx, openSightings(ctx, store, namespace, d, lastMonth))
		Expect(d.seen()).To(Equal([]int{50, 50, 50}), "a bare scan start proves no window")
	})
})

func ids(rows []sighting) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.ID
	}
	return out
}
