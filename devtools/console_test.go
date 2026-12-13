package devtools_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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

	It("counts the rows inside a paged result, including none", func() {
		type item struct{ ID string }
		mux := http.NewServeMux()
		for path, rows := range map[string][]item{"/three": {{"a"}, {"b"}, {"c"}}, "/none": nil} {
			mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
				_, _ = entity.ObserveOperation(r.Context(),
					func() entity.OperationEvent { return entity.OperationEvent{Entity: "items", Verb: "list"} },
					func() (any, error) { return entity.NewPagedResult(rows, 10, 0, int64(len(rows))), nil })
			})
		}
		console := devtools.New(nil)
		defer console.Close()
		console.RegisterRoutes(mux)
		handler := console.Middleware(mux)
		detail := func(path string) string {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("X-Debug-Level", "debug")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			w2 := httptest.NewRecorder()
			handler.ServeHTTP(w2, httptest.NewRequest("GET", "/api/v1/devtools/records/"+w.Header().Get("X-Debug-Id"), nil))
			return w2.Body.String()
		}
		Expect(detail("/three")).To(And(ContainSubstring(`"rows":3`), Not(ContainSubstring(`"rows":1`))))
		Expect(detail("/none")).To(And(ContainSubstring(`"rows":0`), Not(ContainSubstring(`"rows":1`))))
	})

	It("answers HEAD on the stream without opening it", func() {
		console := devtools.New(nil)
		defer console.Close()
		mux := http.NewServeMux()
		console.RegisterRoutes(mux)
		w := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			mux.ServeHTTP(w, httptest.NewRequest("HEAD", "/api/v1/devtools/stream", nil))
		}()
		Eventually(done).WithTimeout(3 * time.Second).Should(BeClosed())
		Expect(w.Header().Get("Content-Type")).To(Equal("text/event-stream"))
		Expect(w.Body.String()).To(BeEmpty())
	})

	It("releases a stream blocked on a stalled client when the console closes", func() {
		mux := http.NewServeMux()
		router := route.NewRouter(mux)
		router.RawFunc("GET /items", func(w http.ResponseWriter, r *http.Request) {}, route.Meta{Entity: "items", Verb: "list"})
		console := devtools.New(nil)
		defer console.Close()
		console.RegisterRoutes(mux)
		r := httptest.NewRequest("GET", "/items", nil)
		r.Header.Set("X-Debug-Level", "debug")
		console.Middleware(router).ServeHTTP(httptest.NewRecorder(), r)

		w := &stalledWriter{header: http.Header{}, released: make(chan struct{})}
		done := make(chan struct{})
		go func() {
			defer close(done)
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/devtools/stream", nil))
		}()
		Eventually(w.writes.Load).WithTimeout(3 * time.Second).Should(BeNumerically(">=", 2))
		console.Close()
		Eventually(done).WithTimeout(3 * time.Second).Should(BeClosed())
	})

	It("keeps the stream handler running until its cancellation deadline call finishes", func() {
		console := devtools.New(nil)
		defer console.Close()
		mux := http.NewServeMux()
		console.RegisterRoutes(mux)
		w := &gatedDeadlineWriter{header: http.Header{}, entered: make(chan struct{}), gate: make(chan struct{})}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/devtools/stream", nil).WithContext(ctx))
		}()
		Eventually(w.writes.Load).WithTimeout(3 * time.Second).Should(BeNumerically(">=", 1))
		cancel()
		Eventually(w.entered).WithTimeout(3 * time.Second).Should(BeClosed())
		Consistently(done).WithTimeout(200 * time.Millisecond).ShouldNot(BeClosed())
		close(w.gate)
		Eventually(done).WithTimeout(3 * time.Second).Should(BeClosed())
	})
})

// gatedDeadlineWriter holds an expiring SetWriteDeadline call open until gate
// closes, so a test can observe whether the handler outlives that call.
type gatedDeadlineWriter struct {
	header  http.Header
	writes  atomic.Int64
	entered chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func (w *gatedDeadlineWriter) Header() http.Header { return w.header }
func (w *gatedDeadlineWriter) WriteHeader(int)     {}
func (w *gatedDeadlineWriter) Flush()              {}
func (w *gatedDeadlineWriter) Write(b []byte) (int, error) {
	w.writes.Add(1)
	return len(b), nil
}

func (w *gatedDeadlineWriter) SetWriteDeadline(t time.Time) error {
	if !t.IsZero() && !t.After(time.Now()) {
		w.once.Do(func() { close(w.entered) })
		<-w.gate
	}
	return nil
}

// stalledWriter accepts the first write, then blocks every later one the way a
// client that stopped reading does, until a write deadline in the past is set.
type stalledWriter struct {
	header   http.Header
	writes   atomic.Int64
	released chan struct{}
	once     sync.Once
}

func (w *stalledWriter) Header() http.Header { return w.header }
func (w *stalledWriter) WriteHeader(int)     {}
func (w *stalledWriter) Flush()              {}
func (w *stalledWriter) Write(b []byte) (int, error) {
	if w.writes.Add(1) == 1 {
		return len(b), nil
	}
	<-w.released
	return 0, os.ErrDeadlineExceeded
}

func (w *stalledWriter) SetWriteDeadline(t time.Time) error {
	if !t.IsZero() && !t.After(time.Now()) {
		w.once.Do(func() { close(w.released) })
	}
	return nil
}
