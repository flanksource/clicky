package devtools_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/devtools"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/route"
	rpchttp "github.com/flanksource/clicky/rpc/http"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestConsole(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "Console") }

var _ = Describe("Clicky console", func() {
	It("includes server phases and both application and default caches", func() {
		type item struct{ ID string }
		old := registry.Default
		registry.Default = &registry.Registry{}
		DeferCleanup(func() { registry.Default = old })
		var reg registry.Registry
		for name, target := range map[string]*registry.Registry{"shared": registry.Default, "local": &reg} {
			c, err := collection.New(context.Background(), collection.Options[item]{Namespace: name, TTL: time.Hour, ID: func(i item) string { return i.ID }, OnError: func(err error) { GinkgoWriter.Println(err) }})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(c.Close)
			Expect(registry.NewResource[item](name).From(c.Resource(collection.ResourceOptions[item]{})).RegisterIn(target)).To(Succeed())
		}
		console := devtools.New(&reg)
		defer console.Close()
		mux := http.NewServeMux()
		console.RegisterRoutes(mux)
		router := route.NewRouter(mux)
		router.RawFunc("GET /items", func(w http.ResponseWriter, r *http.Request) {
			rpchttp.AddTiming(r.Context(), rpchttp.TimingMetric{Name: "db", Duration: 2 * time.Millisecond})
			w.WriteHeader(200)
		}, route.Meta{Entity: "items", Verb: "list"})
		handler := console.Middleware(router)
		call := func(path string) string {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("X-Debug-Level", "debug")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w.Body.String()
		}
		call("/items")
		Expect(call("/api/v1/devtools/records")).To(And(ContainSubstring("serverTiming"), ContainSubstring("db;dur=2"), ContainSubstring("total;dur=")))
		Expect(call("/api/v1/devtools/cache")).To(And(ContainSubstring("shared"), ContainSubstring("local")))
		Expect(call("/api/v1/devtools/events")).To(MatchJSON(`["local","shared"]`))
	})
	It("replays only authorized changes without exposing row values", func(ctx SpecContext) {
		type item struct{ ID, Scope, Value string }
		c, err := collection.New(ctx, collection.Options[item]{Namespace: "items", TTL: time.Hour, ID: func(i item) string { return i.ID }, Scope: func(i item) string { return i.Scope }, OnError: func(err error) { GinkgoWriter.Println(err) }})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(c.Close)
		var reg registry.Registry
		source := c.Resource(collection.ResourceOptions[item]{Scopes: func(context.Context) ([]string, error) { return []string{"visible"}, nil }})
		Expect(registry.NewResource[item]("items").From(source).RegisterIn(&reg)).To(Succeed())
		Expect(c.Put(ctx, item{"hidden", "other", "secret"})).To(Succeed())
		Expect(c.Put(ctx, item{"one", "visible", "secret"})).To(Succeed())
		console := devtools.New(&reg)
		defer console.Close()
		mux := http.NewServeMux()
		console.RegisterRoutes(mux)
		server := httptest.NewServer(console.Middleware(mux))
		defer server.Close()
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(server.URL + "/api/v1/devtools/events/items")
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			if scanner.Text() == "" {
				break
			}
			if strings.HasPrefix(scanner.Text(), "data:") {
				Expect(scanner.Text()).To(ContainSubstring("visible/one"))
				Expect(scanner.Text()).To(And(ContainSubstring("serverTiming"), ContainSubstring("changelog.read;dur=")))
				Expect(scanner.Text()).NotTo(ContainSubstring("secret"))
				return
			}
		}
		Fail("missing visible change")
	})

	It("leaves unarmed operations on the listener-free fast path", func() {
		console := devtools.New(nil)
		defer console.Close()
		built := false
		_, err := entity.ObserveOperation(context.Background(), func() entity.OperationEvent {
			built = true
			return entity.OperationEvent{}
		}, func() (any, error) { return nil, nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(built).To(BeFalse())
	})

	It("records only armed operations and never retains request values or error bodies", func() {
		mux := http.NewServeMux()
		router := route.NewRouter(mux)
		router.RawFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "secret", 404) }, route.Meta{Entity: "item", Verb: "get", IDParam: "id"})
		console := devtools.New(nil)
		defer console.Close()
		console.RegisterRoutes(mux)
		handler := console.Middleware(router)
		call := func(method, path, level string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, nil)
			r.Header.Set("X-Debug-Level", level)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w
		}
		Expect(call("GET", "/items/private", "").Header().Get("X-Debug-Id")).To(BeEmpty())
		Expect(call("GET", "/items/private", "invalid").Code).To(Equal(400))
		w := call("GET", "/items/private?token=secret", "debug")
		Expect(w.Code).To(Equal(404))
		id := w.Header().Get("X-Debug-Id")
		Expect(id).NotTo(BeEmpty())
		const root = "/api/v1/devtools/records"
		body := call("GET", root, "").Body.String()
		Expect(body).To(ContainSubstring(id))
		Expect(body).To(ContainSubstring("item.get"))
		Expect(body).NotTo(ContainSubstring("secret"))
		Expect(body).NotTo(ContainSubstring("private"))
		Expect(call("GET", root+"/1", "").Code).To(Equal(404))
		Expect(call("GET", root+"/"+id, "").Body.String()).To(ContainSubstring(`"status":404`))
		Expect(call("DELETE", root, "").Code).To(Equal(204))
		Expect(call("GET", root+"/"+id, "").Code).To(Equal(404))
	})
})
