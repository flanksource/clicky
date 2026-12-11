package collection

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
)

var _ = Describe("Registry resource of a prewarmed collection", func() {
	It("answers a request bounded inside L0 from it, and a wider one from the QuerySource", func(ctx SpecContext) {
		h, clock := newHarness(), newFakeClock()
		rows := visits(60)
		d := visitDB(clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Since: 30 * time.Minute}, d), func(o *Options[visit]) {
			o.SourceChanged, o.QuerySource = d.sourceChanged, d.querySource(visitIndex)
		})
		Expect(c.Prewarm(ctx, "dev")).To(Succeed())
		Eventually(func() bool { return c.Stats("dev").Warm.Warming }).Should(BeFalse(), "the background SourceChanged scan seeds the ranks L0 answers from")
		resources := &registry.Registry{}
		Expect(registry.NewResource[visit]("visits").From(c.Resource(ResourceOptions[visit]{Scopes: func(context.Context) ([]string, error) { return []string{"dev"}, nil }})).RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		list := func(since time.Time) []string {
			query := url.Values{"order": {"updated.desc"}}
			if !since.IsZero() {
				query.Set("updated", "gte."+since.Format(time.RFC3339))
			}
			res, err := server.Client().Get(server.URL + "/cache-data/visits?" + query.Encode())
			Expect(err).NotTo(HaveOccurred())
			defer res.Body.Close()
			Expect(res.StatusCode).To(Equal(http.StatusOK))
			var got []visit
			Expect(json.NewDecoder(res.Body).Decode(&got)).To(Succeed())
			return visitIDs(got)
		}
		queries := func() int { _, _, q := d.calls(); return len(q) }
		newest := func(n int) []string { return visitIDs(reverse(rows[len(rows)-n:])) }

		Expect(list(epoch.Add(40 * time.Minute))).To(Equal(newest(20)))
		Expect(queries()).To(BeZero(), "a bound inside the 30 minutes L0 holds reads no source")

		Expect(list(epoch.Add(10 * time.Minute))).To(Equal(newest(50)))
		Expect(queries()).To(Equal(1), "a bound below L0 reads the source")

		Expect(list(time.Time{})).To(Equal(newest(60)))
		Expect(queries()).To(Equal(2), "no bound reads the source")
	})
})

func reverse[T any](in []T) []T {
	out := make([]T, len(in))
	for i, v := range in {
		out[len(in)-1-i] = v
	}
	return out
}
