package cache_test

import (
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/memory"
	"github.com/flanksource/clicky/route"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Cache resource registry", func() {
	It("queries only authorized rows with filters, sorting, projection and pagination", func(ctx SpecContext) {
		type repo struct {
			Name   string `json:"name"`
			Stars  int    `json:"stars"`
			Public bool   `json:"public"`
		}
		repos, err := memory.NewCache[repo](memory.Options{})
		Expect(err).NotTo(HaveOccurred())
		for key, value := range map[string]repo{
			"alpha:one": {Name: "svc,api", Stars: 20}, "alpha:two": {Name: "svc-web", Stars: 10, Public: true},
			"alpha:three": {Name: "svc-private", Stars: 30}, "beta:one": {Name: "svc-beta", Stars: 50, Public: true},
		} {
			Expect(repos.Set(ctx, key, value, time.Minute)).To(Succeed())
		}
		registry := &cache.Registry{}
		source := func(r *http.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(r.Context(), memory.RangeRequest{Prefix: "alpha:"}), nil
		}
		Expect(cache.RegisterRows(registry, "repos", source)).To(Succeed())
		Expect(cache.RegisterRows(registry, "repos", source)).NotTo(Succeed())
		router := route.NewRouter(nil)
		registry.RegisterRoutes(router, "/cache-data")
		params := url.Values{
			"name": {"ilike.SVC*"}, "or": {`(name.in.("svc,api"),public.is.true)`},
			"select": {"repo:name,stars"}, "order": {"stars.desc"}, "limit": {"1"}, "offset": {"1"},
		}
		req := httptest.NewRequest(http.MethodGet, "/cache-data/repos?"+params.Encode(), nil)
		req.Header.Set("Prefer", "count=exact")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		Expect(res.Code).To(Equal(http.StatusPartialContent))
		Expect(res.Header().Get("Content-Range")).To(Equal("1-1/2"))
		Expect(res.Body.String()).To(MatchJSON(`[{"repo":"svc-web","stars":10}]`))

		res = httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/cache-data/repos?stars=oops.10", nil))
		Expect(res.Code).To(Equal(http.StatusBadRequest))
	})
})
