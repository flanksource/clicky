package cache_test

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/sse"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Partition change feeds", func() {
	const (
		orgKey     = "{tenant}:organization:internal-stream"
		privateKey = "{tenant}:private:internal-stream"
	)
	var store cache.ChangeLog
	var org, private cache.ChangePartition
	var feed cache.ChangeFeed
	var appendChange func(SpecContext, string, string, int)

	BeforeEach(func() {
		store = cache.NewMemory().(cache.ChangeLog)
		org = cache.ChangePartition{Scope: "organization", Key: orgKey}
		private = cache.ChangePartition{Scope: "private", Key: privateKey}
		var err error
		feed, err = cache.NewPartitionChangeFeed(store, []cache.ChangePartition{private, org}, "")
		Expect(err).NotTo(HaveOccurred())
		appendChange = func(ctx SpecContext, stream, key string, limit int) {
			Expect(store.AppendChanges(ctx, cache.ChangeBatch{Key: stream, Limit: limit, Events: []cache.Change{
				{Kind: cache.Added, Key: key, At: time.Now()},
			}})).To(Succeed())
		}
	})

	It("captures both tails and resumes each from its last delivered record", func(ctx SpecContext) {
		appendChange(ctx, orgKey, "organization/before", 3)
		cursor, err := feed.SnapshotCursor(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(cursor).NotTo(BeEmpty())
		Expect(strings.Contains(cursor, orgKey) || strings.Contains(cursor, privateKey)).To(BeFalse())
		appendChange(ctx, orgKey, "organization/later", 3)
		appendChange(ctx, privateKey, "private/first", 3)
		first, _, err := feed.ReadPage(ctx, cursor, 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		second, _, err := feed.ReadPage(ctx, first[0].Cursor, 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(second).To(HaveLen(1))
		Expect([]string{first[0].Change.Key, second[0].Change.Key}).To(ConsistOf("organization/later", "private/first"))
	})

	It("resets only a trimmed partition and continues a retained partition", func(ctx SpecContext) {
		cursor, err := feed.SnapshotCursor(ctx)
		Expect(err).NotTo(HaveOccurred())
		appendChange(ctx, orgKey, "organization/earliest", 1)
		appendChange(ctx, orgKey, "organization/retained", 1)
		appendChange(ctx, privateKey, "private/first", 3)
		page, _, err := feed.ReadPage(ctx, cursor, 3)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(HaveLen(2))
		Expect(page[0].Reset).To(Equal(&cache.ChangeReset{Scope: &org.Scope, Reason: "expired"}))
		Expect(page[0].Change.Key).To(BeEmpty())
		Expect(page[1].Change.Key).To(Equal("private/first"))
	})

	It("resets a changed authorization set without exposing the former scope", func(ctx SpecContext) {
		cursor, err := feed.SnapshotCursor(ctx)
		Expect(err).NotTo(HaveOccurred())
		appendChange(ctx, privateKey, "private/hidden", 3)
		orgFeed, err := cache.NewPartitionChangeFeed(store, []cache.ChangePartition{org}, "")
		Expect(err).NotTo(HaveOccurred())
		page, next, err := orgFeed.ReadPage(ctx, cursor, 3)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(HaveLen(1))
		Expect(page[0].Reset).To(Equal(&cache.ChangeReset{Reason: "permissions"}))
		Expect(page[0].Change.Key).To(BeEmpty())
		appendChange(ctx, orgKey, "organization/new", 3)
		page, _, err = orgFeed.ReadPage(ctx, next, 3)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(HaveLen(1))
		Expect(page[0].Change.Key).To(Equal("organization/new"))
	})

	It("coalesces visibility resets within a page and rebinds an updated policy", func(ctx SpecContext) {
		feed.AllowPartition = func(context.Context, string, cache.Change) (bool, error) {
			return false, cache.ErrChangeVisibilityChanged
		}
		for _, key := range []string{"organization/one", "organization/two"} {
			appendChange(ctx, orgKey, key, 3)
		}
		page, next, err := feed.ReadPage(ctx, "", 4)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(HaveLen(1))
		Expect(page[0].Reset).To(Equal(&cache.ChangeReset{Scope: &org.Scope, Reason: "visibility"}))
		updated, err := cache.NewPartitionChangeFeed(store, []cache.ChangePartition{org, private}, "updated-policy")
		Expect(err).NotTo(HaveOccurred())
		page, _, err = updated.ReadPage(ctx, next, 4)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(HaveLen(1))
		Expect(page[0].Reset).To(Equal(&cache.ChangeReset{Reason: "permissions"}))
	})

	It("captures the composite HTTP cursor before rows and resumes over SSE", func(ctx SpecContext) {
		before := "organization/at-snapshot"
		later := "private/during-snapshot"
		appendChange(ctx, orgKey, before, 3)
		resources := &registry.Registry{}
		Expect(registry.NewResource[map[string]string]("todos").Rows(func(context.Context, registry.Request) (iter.Seq2[map[string]string, error], error) {
			appendChange(ctx, privateKey, later, 3)
			return func(yield func(map[string]string, error) bool) { yield(map[string]string{"key": before}, nil) }, nil
		}).Changes(func(context.Context) (cache.ChangeFeed, error) {
			return feed, nil
		}).RegisterIn(resources)).To(Succeed())
		router := route.NewRouter(nil)
		resources.RegisterRoutes(router, "/cache-data")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		list, err := server.Client().Get(server.URL + "/cache-data/todos")
		Expect(err).NotTo(HaveOccurred())
		Expect(list.StatusCode).To(Equal(http.StatusOK))
		Expect(list.Body.Close()).To(Succeed())
		cursor := list.Header.Get(registry.ChangeCursorHeader)
		Expect(cursor).NotTo(BeEmpty())
		url := server.URL + "/cache-data/todos/changes"
		head, err := server.Client().Head(url)
		Expect(err).NotTo(HaveOccurred())
		Expect(head.StatusCode).To(Equal(http.StatusOK))
		Expect(head.Body.Close()).To(Succeed())
		Expect(head.Header.Get(registry.ChangeCursorHeader)).NotTo(Equal(cursor))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Last-Event-ID", cursor)
		changes, err := server.Client().Do(req)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(changes.Body.Close)
		complete := errors.New("one change received")
		Expect(sse.Read(changes.Body, func(event sse.Event) error {
			Expect(event.Data).To(ContainSubstring(later))
			Expect(event.ID).NotTo(Equal(cursor))
			return complete
		})).To(MatchError(complete))
	}, SpecTimeout(5*time.Second))
})
