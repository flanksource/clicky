package cache_test

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/sse"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// untailedLog hides a store's ChangeTailer, leaving only ChangeLog.
type untailedLog struct{ cache.ChangeLog }

var _ = Describe("Registry change cursor", func() {
	DescribeTable("lists rows with the cursor to subscribe from, which delivers only later changes",
		func(ctx SpecContext, wrap func(cache.ChangeLog) cache.ChangeLog) {
			const key = "repos:changes"
			store := cache.NewMemory().(cache.ChangeLog)
			appendChange := func(id string) {
				Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: key, Limit: 1000, Events: []cache.Change{
					{Kind: cache.Added, Key: id, At: time.Now()},
				}})).To(Succeed())
			}
			for _, id := range []string{"seen-1", "seen-2", "seen-3"} {
				appendChange(id)
			}
			resources := &registry.Registry{}
			Expect(registry.NewResource[map[string]string]("repos").Rows(func(_ context.Context, _ registry.Request) (iter.Seq2[map[string]string, error], error) {
				return func(func(map[string]string, error) bool) {}, nil
			}).Changes(func(context.Context) (cache.ChangeFeed, error) {
				return cache.ChangeFeed{Store: wrap(store), Key: key}, nil
			}).RegisterIn(resources)).To(Succeed())
			router := route.NewRouter(nil)
			resources.RegisterRoutes(router, "/cache-data")
			server := httptest.NewServer(router)
			DeferCleanup(server.Close)

			rows, err := server.Client().Get(server.URL + "/cache-data/repos")
			Expect(err).NotTo(HaveOccurred())
			Expect(rows.Body.Close()).To(Succeed())
			cursor := rows.Header.Get(registry.ChangeCursorHeader)
			Expect(cursor).NotTo(BeEmpty())

			appendChange("after-rows")
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/cache-data/repos/changes?after="+cursor, nil)
			Expect(err).NotTo(HaveOccurred())
			response, err := server.Client().Do(request)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(response.Body.Close)
			first := errors.New("received the first change")
			var keys []string
			Expect(sse.Read(response.Body, func(event sse.Event) error {
				var change cache.Change
				Expect(json.Unmarshal([]byte(event.Data), &change)).To(Succeed())
				keys = append(keys, change.Key)
				return first
			})).To(MatchError(first))
			Expect(keys).To(Equal([]string{"after-rows"}))
		},
		Entry("a store that reads its tail", func(log cache.ChangeLog) cache.ChangeLog { return log }, SpecTimeout(5*time.Second)),
		Entry("a store that must be paged to its end", func(log cache.ChangeLog) cache.ChangeLog { return untailedLog{log} }, SpecTimeout(5*time.Second)),
	)
})
