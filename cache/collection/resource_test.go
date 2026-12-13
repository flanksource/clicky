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

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/rpc"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

var _ = Describe("Registry resource", func() {
	// The caller names its environment in a header; it may read only that one.
	const tenantHeader = "X-Test-Environment"
	callerScopes := func(ctx context.Context) ([]string, error) {
		r, ok := rpc.RequestFromContext(ctx)
		Expect(ok).To(BeTrue())
		return []string{r.Header.Get(tenantHeader)}, nil
	}
	var (
		c      *Collection[run]
		server *httptest.Server
	)
	BeforeEach(func() {
		c = newHarness().open()
		put(c, runs()...)
		resources := &registry.Registry{}
		Expect(registry.NewResource[run]("runs").From(c.Resource(ResourceOptions[run]{Scopes: callerScopes})).RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		server = httptest.NewServer(rpchttp.TimingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Debug-Id", "timing-test")
			router.ServeHTTP(w, r)
		})))
		DeferCleanup(server.Close)
	})
	get := func(ctx context.Context, path, environment string) *http.Response {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set(tenantHeader, environment)
		res, err := server.Client().Do(req)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(res.Body.Close)
		return res
	}

	It("lists only the caller's scopes, newest first, for the registry to filter", func(ctx SpecContext) {
		res := get(ctx, "/cache-data/runs?status=eq.failed&select=id", "qa")
		Expect(res.StatusCode).To(Equal(http.StatusOK))
		var got []run
		Expect(json.NewDecoder(res.Body).Decode(&got)).To(Succeed())
		Expect(ids(got)).To(Equal(oracle(runs(), map[string][]string{"environment": {"qa"}, "status": {"failed"}})))
	})

	It("accounts for L1 list and lookup work outside the cache hit", func(ctx SpecContext) {
		list := get(ctx, "/cache-data/runs?status=eq.failed&order=id.asc&select=id", "qa")
		Expect(list.StatusCode).To(Equal(http.StatusOK))
		timing := list.Header.Get("Server-Timing")
		By("listing timing: " + timing)
		for _, phase := range []string{"request.setup", "cache.l1", "cache.index", "cache.coverage", "cache.order", "cache.access", "query.parse", "query.rows", "query.evaluate", "changelog.cursor", "response.encode"} {
			Expect(timing).To(ContainSubstring(phase + ";dur="))
		}
		lookup := get(ctx, "/cache-data/runs/"+url.PathEscape(changeKey(Key{Scope: "dev", ID: "r00"})), "dev")
		Expect(lookup.StatusCode).To(Equal(http.StatusOK))
		timing = lookup.Header.Get("Server-Timing")
		By("lookup timing: " + timing)
		for _, phase := range []string{"request.setup", "cache.lookup", "cache.l1", "cache.record", "cache.access", "response.encode"} {
			Expect(timing).To(ContainSubstring(phase + ";dur="))
		}
	})

	DescribeTable("looks a record up by its change key, hiding other scopes",
		func(ctx SpecContext, key, environment string, status int) {
			Expect(get(ctx, "/cache-data/runs/"+url.PathEscape(key), environment).StatusCode).To(Equal(status))
		},
		Entry("a record in the caller's scope", changeKey(Key{Scope: "dev", ID: "r00"}), "dev", http.StatusOK),
		Entry("a record in another scope", changeKey(Key{Scope: "dev", ID: "r00"}), "qa", http.StatusNotFound),
		Entry("a record that does not exist", changeKey(Key{Scope: "dev", ID: "nope"}), "dev", http.StatusNotFound),
	)

	It("streams changes only to the caller's scopes", func(ctx SpecContext) {
		feed, err := c.Resource(ResourceOptions[run]{Scopes: func(context.Context) ([]string, error) { return []string{"qa"}, nil }}).Changes(ctx)
		Expect(err).NotTo(HaveOccurred())
		var scopes []string
		Eventually(func(g Gomega) {
			entries, err := feed.Read(ctx, "", 100)
			g.Expect(err).NotTo(HaveOccurred())
			scopes = scopes[:0]
			for _, e := range entries {
				k, err := parseChangeKey(e.Change.Key)
				g.Expect(err).NotTo(HaveOccurred())
				scopes = append(scopes, k.Scope)
			}
			g.Expect(scopes).To(HaveLen(len(oracle(runs(), map[string][]string{"environment": {"qa"}}))))
		}).WithTimeout(2 * time.Second).Should(Succeed())
		Expect(scopes).To(HaveEach("qa"))
	})

	It("streams a dropped scope as one removed change per record, and nothing for the scope itself", func(ctx SpecContext) {
		feed, err := c.Resource(ResourceOptions[run]{Scopes: func(context.Context) ([]string, error) { return []string{"dev"}, nil }}).Changes(ctx)
		Expect(err).NotTo(HaveOccurred())
		before, err := feed.Read(ctx, "", 256)
		Expect(err).NotTo(HaveOccurred())
		Expect(before).NotTo(BeEmpty())

		Expect(c.DropScope(ctx, "dev")).To(Succeed())

		after, err := feed.Read(ctx, before[len(before)-1].Cursor, 256)
		Expect(err).NotTo(HaveOccurred())
		var removed []string
		for _, e := range after {
			Expect(e.Change.Kind).To(Equal(cache.Removed))
			k, err := parseChangeKey(e.Change.Key)
			Expect(err).NotTo(HaveOccurred())
			Expect(k.Scope).To(Equal("dev"))
			removed = append(removed, k.ID)
		}
		Expect(removed).To(ConsistOf(oracle(runs(), map[string][]string{"environment": {"dev"}})))
	})
})
