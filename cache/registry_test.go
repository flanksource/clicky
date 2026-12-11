package cache_test

import (
	"context"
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
		Expect(registry.NewResource[repo]("repos").Rows(func(ctx context.Context, _ registry.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(ctx, memory.RangeRequest{}), nil
		}).RegisterIn(resources)).To(Succeed())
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

	DescribeTable("preserves punctuation in HTTP MatchItem patterns", func(rawFilter, expected string) {
		rows := []map[string]string{
			{"name": "C++"}, {"name": "C"}, {"name": "100%"}, {"name": "literal%2B%25%zz"},
			{"name": "service,api"}, {"name": "service"}, {"name": "api"},
		}
		resources := &registry.Registry{}
		Expect(registry.NewResource[map[string]string]("repos").Rows(func(ctx context.Context, _ registry.Request) (iter.Seq2[map[string]string, error], error) {
			return func(yield func(map[string]string, error) bool) {
				for _, row := range rows {
					if !yield(row, nil) {
						return
					}
				}
			}, nil
		}).RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/cache-data/repos?name.filter="+rawFilter, nil))
		Expect(res.Code).To(Equal(http.StatusOK), "%s", res.Body.String())
		Expect(res.Body.String()).To(MatchJSON(expected))
	},
		Entry("encoded plus signs", "C%2B%2B", `[{"name":"C++"}]`),
		Entry("an encoded percent sign", "100%25", `[{"name":"100%"}]`),
		Entry("literal percent sequences", "literal%252B%2525%25zz", `[{"name":"literal%2B%25%zz"}]`),
		Entry("an escaped comma", "service%252Capi", `[{"name":"service,api"}]`),
		Entry("a lowercase escaped comma in an exclusion", "service%2Capi%2C!service%252capi", `[{"name":"service"},{"name":"api"}]`),
	)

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
		Expect(registry.NewResource[repo]("repos").Rows(func(ctx context.Context, _ registry.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(ctx, memory.RangeRequest{}), nil
		}).RegisterIn(resources)).To(Succeed())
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
		builder := registry.NewResource[repo]("repos").Rows(func(ctx context.Context, _ registry.Request) (iter.Seq2[repo, error], error) {
			return repos.Rows(ctx, memory.RangeRequest{Prefix: "alpha:"}), nil
		})
		Expect(builder.RegisterIn(resources)).To(Succeed())
		Expect(builder.RegisterIn(resources)).To(MatchError(ContainSubstring("already registered")))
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

		res = httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/cache-data/repos?name.filter=%zz", nil))
		Expect(res.Code).To(Equal(http.StatusBadRequest))
	})
})
