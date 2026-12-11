package cache_test

import (
	"context"
	"fmt"
	"io/fs"
	"iter"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type service struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var _ = Describe("Cache resource builder", func() {
	services := []service{{"a", "api"}, {"w", "web"}}
	rows := func(context.Context, registry.Request) (iter.Seq2[service, error], error) {
		return func(yield func(service, error) bool) {
			for _, s := range services {
				if !yield(s, nil) {
					return
				}
			}
		}, nil
	}
	lookup := func(_ context.Context, id string) (service, error) {
		if i := slices.IndexFunc(services, func(s service) bool { return s.ID == id }); i >= 0 {
			return services[i], nil
		}
		return service{}, fmt.Errorf("service %q: %w", id, fs.ErrNotExist)
	}
	get := func(router *route.Router, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		return res
	}

	DescribeTable("refuses an invalid resource at Build",
		func(b *registry.ResourceBuilder[service], reason string) {
			_, err := b.Build()
			Expect(err).To(MatchError(ContainSubstring(reason)))
		},
		Entry("a name with a slash", registry.NewResource[service]("a/b").Rows(rows), "must match"),
		Entry("an empty name", registry.NewResource[service]("").Rows(rows), "must match"),
		Entry("no rows", registry.NewResource[service]("services").Lookup(lookup), "has no rows"),
	)

	It("registers into Default, describes the resource, and refuses a duplicate", func() {
		name := "builder-default-services"
		Expect(registry.NewResource[service](name).Rows(rows).Lookup(lookup).Register()).To(Succeed())
		info, ok := registry.GetResource(name)
		Expect(ok).To(BeTrue())
		Expect(info).To(Equal(registry.ResourceInfo{Name: name, Type: reflect.TypeFor[service](), Lookup: true}))
		Expect(registry.GetResources()).To(ContainElement(info))
		Expect(registry.NewResource[service](name).Rows(rows).Register()).To(MatchError(ContainSubstring("already registered")))
	})

	It("serves rows, a looked-up row, and 404 for a missing row or an unserved operation", func() {
		resources := &registry.Registry{}
		Expect(registry.NewResource[service]("services").Rows(rows).Lookup(lookup).RegisterIn(resources)).To(Succeed())
		Expect(registry.NewResource[service]("plain").Rows(rows).RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")

		res := get(router, "/cache-data/services?order=name.desc")
		Expect(res.Code).To(Equal(http.StatusOK))
		Expect(res.Body.String()).To(MatchJSON(`[{"id":"w","name":"web"},{"id":"a","name":"api"}]`))

		res = get(router, "/cache-data/services/w")
		Expect(res.Code).To(Equal(http.StatusOK), res.Body.String())
		Expect(res.Body.String()).To(MatchJSON(`{"id":"w","name":"web"}`))

		Expect(get(router, "/cache-data/services/missing").Code).To(Equal(http.StatusNotFound))
		Expect(get(router, "/cache-data/plain/a").Code).To(Equal(http.StatusNotFound), "a resource without a lookup")
		Expect(get(router, "/cache-data/plain/changes").Code).To(Equal(http.StatusNotFound), "a resource without changes")
		Expect(get(router, "/cache-data/unknown").Code).To(Equal(http.StatusNotFound))
	})

	It("answers 404 when a source reports the resource does not exist for the caller", func() {
		resources := &registry.Registry{}
		Expect(registry.NewResource[service]("services").
			Rows(func(context.Context, registry.Request) (iter.Seq2[service, error], error) { return nil, fs.ErrNotExist }).
			Changes(func(context.Context) (cache.ChangeFeed, error) { return cache.ChangeFeed{}, fs.ErrNotExist }).
			RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		Expect(get(router, "/cache-data/services").Code).To(Equal(http.StatusNotFound))
		Expect(get(router, "/cache-data/services/changes").Code).To(Equal(http.StatusNotFound))
	})

	It("sets every operation a Source supplies", func() {
		resources := &registry.Registry{}
		Expect(registry.NewResource[service]("services").From(registry.Source[service]{Rows: rows, Lookup: lookup}).RegisterIn(resources)).To(Succeed())
		Expect(resources.Resources()).To(Equal([]registry.ResourceInfo{{Name: "services", Type: reflect.TypeFor[service](), Lookup: true}}))
	})
})
