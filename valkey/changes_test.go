package valkey_test

import (
	"crypto/rand"
	"os"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/valkey"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	valkeygo "github.com/valkey-io/valkey-go"
)

var _ = Describe("Valkey changelog", func() {
	It("reports a trimmed origin when resuming an empty stream snapshot", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		store := valkey.NewStore(client).(cache.ChangeStore)
		const stream = "empty-snapshot"
		read := cache.ChangeRead{Key: stream, Limit: 3, FromEmpty: true}
		Expect(store.ReadChanges(ctx, read)).To(BeEmpty())
		batch := cache.ChangeBatch{Key: stream, Limit: 1, Events: []cache.Change{{Kind: cache.Added, Key: "first", At: base}}}
		Expect(store.AppendChanges(ctx, batch)).To(Succeed())
		page, err := store.ReadChanges(ctx, read)
		Expect(err).NotTo(HaveOccurred())
		Expect(page).To(HaveLen(1))
		Expect(page[0].Change.Key).To(Equal("first"))
		batch.Events[0].Key = "trimmed"
		Expect(store.AppendChanges(ctx, batch)).To(Succeed())
		_, err = store.ReadChanges(ctx, read)
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))
	})

	It("commits guarded changes atomically and replays them across store adapters", func(ctx SpecContext) {
		address := os.Getenv("CLICKY_TEST_REDIS_ADDRESS")
		if address == "" {
			client, server := newClient()
			DeferCleanup(server.Close)
			DeferCleanup(client.Close)
			address = server.Addr()
		}
		clientOptions := valkeygo.ClientOption{InitAddress: []string{address}, DisableCache: true}
		writerClient, err := valkeygo.NewClient(clientOptions)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(writerClient.Close)
		readerClient, err := valkeygo.NewClient(clientOptions)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(readerClient.Close)
		writer := valkey.NewStore(writerClient).(cache.ChangeStore)
		reader := valkey.NewStore(readerClient).(cache.ChangeLog)
		scope := "app:{cache-changes-test-" + rand.Text() + "}:"
		head, stream := scope+"head", scope+"changes"
		added := cache.Change{Kind: cache.Added, Key: "repo", Revision: "r1", At: base}
		Expect(writer.Set(ctx, head, []byte("old"), time.Minute)).To(Succeed())
		batch := cache.ConditionalBatch{
			Guards:  []cache.Guard{{Key: head, Value: []byte("other")}},
			Writes:  []cache.Write{{Key: head, Value: []byte("new"), TTL: time.Minute}},
			Changes: &cache.ChangeBatch{Key: stream, Limit: 2, Events: []cache.Change{added}},
		}
		Expect(writer.Apply(ctx, batch)).To(BeFalse())
		feed := cache.ChangeFeed{Store: reader, Key: stream}
		Expect(feed.Read(ctx, "", 10)).To(BeEmpty())
		batch.Guards[0].Value = []byte("old")
		Expect(writer.Apply(ctx, batch)).To(BeTrue())
		Expect(writer.Get(ctx, head)).To(Equal([]byte("new")))
		first, err := feed.Read(ctx, "", 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		Expect(first[0].Change).To(Equal(added))
		updated := cache.Change{Kind: cache.Updated, Key: "repo", Revision: "r2", At: base}
		removed := cache.Change{Kind: cache.Removed, Key: "repo", At: base}
		Expect(writer.AppendChanges(ctx, cache.ChangeBatch{Key: stream, Limit: 2, Events: []cache.Change{updated}})).To(Succeed())
		replay, err := feed.Read(ctx, first[0].Cursor, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay).To(HaveLen(1))
		Expect(replay[0].Change).To(Equal(updated))
		Expect(writer.AppendChanges(ctx, cache.ChangeBatch{Key: stream, Limit: 2, Events: []cache.Change{removed}})).To(Succeed())
		_, err = feed.Read(ctx, first[0].Cursor, 10)
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))

		wrongType := scope + "not-a-stream"
		Expect(writer.Set(ctx, wrongType, []byte("wrong type"), time.Minute)).To(Succeed())
		batch.Changes.Key = wrongType
		batch.Guards[0].Value, batch.Writes[0].Value = []byte("new"), []byte("unexpected")
		_, err = writer.Apply(ctx, batch)
		Expect(err).To(HaveOccurred())
		Expect(writer.Get(ctx, head)).To(Equal([]byte("new")))
	})
})
