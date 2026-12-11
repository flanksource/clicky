package cache_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"iter"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/rpc"
	"github.com/flanksource/clicky/sse"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Cache change streams", func() {
	It("replays from Last-Event-ID across hidden pages, then delivers live additions and refuses another tenant", func(ctx SpecContext) {
		const hiddenChanges = 100 // One full SSE page contains only unauthorized events.
		store := cache.NewMemory().(cache.ChangeLog)
		feed := cache.ChangeFeed{Store: store, Key: "alpha:repos"}
		feed.Allow = func(_ context.Context, change cache.Change) (bool, error) {
			return change.Key != "hidden", nil
		}
		appendChange := func(key string) {
			Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: feed.Key, Limit: hiddenChanges + 3, Events: []cache.Change{
				{Kind: cache.Added, Key: key, At: time.Now()},
			}})).To(Succeed())
		}
		appendChange("existing")
		first, err := feed.Read(ctx, "", 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		for range hiddenChanges {
			appendChange("hidden")
		}
		appendChange("missed")

		resources := &registry.Registry{}
		Expect(registry.NewResource[map[string]string]("repos").Rows(func(_ context.Context, _ registry.Request) (iter.Seq2[map[string]string, error], error) {
			return func(func(map[string]string, error) bool) {}, nil
		}).Changes(func(ctx context.Context) (cache.ChangeFeed, error) {
			if r, ok := rpc.RequestFromContext(ctx); !ok || r.Header.Get("X-Test-Tenant") != "alpha" {
				return cache.ChangeFeed{}, fs.ErrPermission
			}
			return feed, nil
		}).RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/cache-data/repos/changes", nil)
		Expect(err).NotTo(HaveOccurred())
		request.Header.Set("Last-Event-ID", first[0].Cursor)
		response, err := server.Client().Do(request)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.StatusCode).To(Equal(http.StatusForbidden))
		Expect(response.Body.Close()).To(Succeed())

		request = request.Clone(ctx)
		request.Header.Set("X-Test-Tenant", "alpha")
		response, err = server.Client().Do(request)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(response.Body.Close)
		Expect(response.Header.Get("Content-Type")).To(Equal("text/event-stream"))
		finished := errors.New("received replay and live event")
		var keys []string
		Expect(sse.Read(response.Body, func(event sse.Event) error {
			Expect(event.Name).To(Equal(string(cache.Added)))
			Expect(event.ID).NotTo(Equal(first[0].Cursor))
			var change cache.Change
			Expect(json.Unmarshal([]byte(event.Data), &change)).To(Succeed())
			keys = append(keys, change.Key)
			if len(keys) == 1 {
				appendChange("live")
				return nil
			}
			return finished
		})).To(MatchError(finished))
		Expect(keys).To(Equal([]string{"missed", "live"}))
	}, SpecTimeout(5*time.Second))

	It("reports an expired cursor when the retention window has moved", func(ctx SpecContext) {
		store := cache.NewMemory().(cache.ChangeLog)
		feed := cache.ChangeFeed{Store: store, Key: "repos"}
		batch := cache.ChangeBatch{Key: "repos", Limit: 1, Events: []cache.Change{{Kind: cache.Added, Key: "one", At: time.Now()}}}
		Expect(store.AppendChanges(ctx, batch)).To(Succeed())
		first, err := feed.Read(ctx, "", 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		batch.Events[0].Key = "two"
		Expect(store.AppendChanges(ctx, batch)).To(Succeed())
		_, err = feed.Read(ctx, first[0].Cursor, 1)
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))

		restarted := cache.NewMemory().(cache.ChangeLog)
		Expect(restarted.AppendChanges(ctx, batch)).To(Succeed())
		_, err = restarted.ReadChanges(ctx, cache.ChangeRead{Key: feed.Key, After: first[0].Cursor, Limit: 1})
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))
	})
})
