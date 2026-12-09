package cache_test

import (
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"time"

	"github.com/flanksource/clicky/cache/memory"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type unselectedField struct{}

func (unselectedField) MarshalJSON() ([]byte, error) {
	return nil, errors.New("unselected field was marshaled")
}

var _ = Describe("Cache resource registry", func() {
	It("combines MatchItem alternatives, exclusions and timestamp shorthand with native filters", func(ctx SpecContext) {
		type repo struct {
			Name      string    `json:"name"`
			CreatedAt time.Time `json:"created_at"`
			Active    bool      `json:"active"`
		}
		now := time.Now()
		recent, old := now.Add(-time.Hour), now.AddDate(0, 0, -14)
		repos, err := memory.NewCache[repo](memory.Options{})
		Expect(err).NotTo(HaveOccurred())
		for _, value := range []repo{
			{"Api-server", recent, true}, {"night-WORKER", recent, true}, {"legacy-worker", recent, true},
			{"api-archive", old, true}, {"api-disabled", recent, false}, {"web", recent, true},
		} {
			Expect(repos.Set(ctx, value.Name, value, time.Minute)).To(Succeed())
		}
		resources := &registry.Registry{}
		Expect(registry.RegisterRows(resources, "repos", func(r *http.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(r.Context(), memory.RangeRequest{}), nil
		})).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		params := url.Values{
			"name.filter": {"api*,*worker,!legacy*"}, "created_at.filter": {">now-7d"},
			"active": {"is.true"}, "select": {"name"}, "order": {"name.asc"},
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/cache-data/repos?"+params.Encode(), nil))
		Expect(res.Code).To(Equal(http.StatusOK), res.Body.String())
		Expect(res.Body.String()).To(MatchJSON(`[{"name":"Api-server"},{"name":"night-WORKER"}]`))
	})

	It("filters and projects typed rows without marshaling unselected fields", func(ctx SpecContext) {
		type repo struct {
			Name   string          `json:"name"`
			Stars  uint64          `json:"stars"`
			Active bool            `json:"active,omitempty"`
			Extra  unselectedField `json:"extra"`
		}
		const stars = 9007199254740993
		repos, err := memory.NewCache[repo](memory.Options{})
		Expect(err).NotTo(HaveOccurred())
		for _, value := range []repo{
			{Name: "smaller", Stars: stars - 1},
			{Name: "selected", Stars: stars},
			{Name: "active", Stars: stars + 1, Active: true},
		} {
			Expect(repos.Set(ctx, value.Name, value, time.Minute)).To(Succeed())
		}
		resources := &registry.Registry{}
		Expect(registry.RegisterRows(resources, "repos", func(r *http.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(r.Context(), memory.RangeRequest{}), nil
		})).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		res := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/cache-data/repos?stars=gte.9007199254740993&active=is.null&select=repo:name", nil)
		router.ServeHTTP(res, request)
		Expect(res.Code).To(Equal(http.StatusOK))
		Expect(res.Body.String()).To(MatchJSON(`[{"repo":"selected"}]`))
	})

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
		resources := &registry.Registry{}
		source := func(r *http.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(r.Context(), memory.RangeRequest{Prefix: "alpha:"}), nil
		}
		Expect(registry.RegisterRows(resources, "repos", source)).To(Succeed())
		Expect(registry.RegisterRows(resources, "repos", source)).NotTo(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		params := url.Values{
			"name": {"ilike.SVC*"}, "or": {`(name.in.("svc,api"),and(public.is.true,not.or(stars.lt.10,stars.gt.10)))`},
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
