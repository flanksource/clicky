package valkey_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
)

type anchored struct {
	ID string    `json:"id"`
	At time.Time `json:"at" cache:"ttl-l1=1h,ttl-l2=3h"`
}

var _ = DescribeTable("an anchored record's payload and revision expire at anchor+ttl-l2 in L2",
	func(ctx SpecContext, writeBack *collection.WriteBack) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		c, err := collection.New(ctx, collection.Options[anchored]{
			Namespace: "anchored", ID: func(a anchored) string { return a.ID },
			Store: valkey.NewStore(client).(cache.ChangeStore), WriteBack: writeBack,
			OnError: func(err error) { GinkgoWriter.Println("collection:", err) },
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = c.Close(context.Background()) })
		at := time.Now().Add(-time.Hour)

		Expect(c.Put(ctx, anchored{ID: "a1", At: at})).To(Succeed())
		Expect(c.Flush(ctx)).To(Succeed())

		remaining := time.Until(at.Add(3 * time.Hour))
		for _, key := range []string{"{anchored}:r::a1", "{anchored}:v::a1"} {
			Expect(server.TTL(key)).To(BeNumerically("~", remaining, 5*time.Second), key)
		}
	},
	Entry("written through", nil),
	Entry("written back", &collection.WriteBack{}),
)
