package cache_test

import (
	"context"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache/memory"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
)

type benchRepo struct {
	Name      string    `json:"name"`
	Owner     string    `json:"owner"`
	Stars     int       `json:"stars"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

// BenchmarkRegistryQuery serves one HTTP page from a resource of 10,000 rows
// held in a memory.Cache: the registry compiles the filter to CEL (cached
// after the first request), evaluates it against every row, sorts the
// matches and projects the page.
func BenchmarkRegistryQuery(b *testing.B) {
	const rows = 10_000
	ctx := context.Background()
	repos, err := memory.NewCache[benchRepo](memory.Options{})
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	for i := range rows {
		repo := benchRepo{Name: fmt.Sprintf("svc-%05d", i), Owner: []string{"acme", "example", "tenant-x"}[i%3],
			Stars: i % 500, Active: i%5 != 0, CreatedAt: now.Add(-time.Duration(i) * time.Hour)}
		if err := repos.Set(ctx, repo.Name, repo, 0); err != nil {
			b.Fatal(err)
		}
	}
	resources := &registry.Registry{}
	if err := registry.NewResource[benchRepo]("repos").Rows(func(ctx context.Context, _ registry.Request) (iter.Seq2[benchRepo, error], error) {
		return repos.Rows(ctx, memory.RangeRequest{}), nil
	}).RegisterIn(resources); err != nil {
		b.Fatal(err)
	}
	router := route.NewRouter(nil)
	resources.RegisterRoutes(router, "/cache-data")
	for _, q := range []struct {
		name   string
		params url.Values
	}{
		{"page 25, no filter", url.Values{"limit": {"25"}}},
		{"eq + gte, order, page 25", url.Values{"owner": {"eq.acme"}, "stars": {"gte.250"}, "order": {"stars.desc,name.asc"}, "limit": {"25"}}},
		{"pattern + date shorthand, select, page 25", url.Values{"name.filter": {"svc-1*,!svc-19*"}, "created_at.filter": {">now-30d"}, "select": {"name,stars"}, "limit": {"25"}}},
	} {
		target := "/cache-data/repos?" + q.params.Encode()
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				res := httptest.NewRecorder()
				router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, target, nil))
				if res.Code != http.StatusOK {
					b.Fatalf("GET %s: %d %s", target, res.Code, res.Body.String())
				}
			}
		})
	}
}
