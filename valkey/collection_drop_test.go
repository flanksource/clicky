package valkey_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/collection"
	"github.com/flanksource/clicky/valkey"
)

func openVisits(ctx context.Context, store cache.Store, namespace string, retain bool) *collection.Collection[visit] {
	c, err := collection.New(ctx, collection.Options[visit]{
		Namespace: namespace, ID: func(v visit) string { return v.ID }, Scope: func(v visit) string { return v.Team },
		Store: store.(cache.ChangeStore), TTL: time.Hour, RetainFromRef: retain,
		OnError: func(err error) { GinkgoWriter.Println("collection:", err) },
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(c.Close(context.Background())).To(Succeed()) })
	return c
}

var _ = Describe("Collection scope drop over valkey", func() {
	It("deletes the scope's keys in L2, and another process drops what it held", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		namespace := "drop-" + rand.Text()[:6]
		store := valkey.NewStore(client, valkey.WithOpTimeout(2*time.Second))
		a, b := openVisits(ctx, store, namespace, false), openVisits(ctx, store, namespace, false)
		for i := range 100 {
			Expect(a.Put(ctx, visit{ID: fmt.Sprintf("v%03d", i), Team: "red", Seen: time.Now()})).To(Succeed())
		}
		Expect(a.Put(ctx, visit{ID: "b1", Team: "blue", Seen: time.Now()})).To(Succeed())
		Expect(a.Flush(ctx)).To(Succeed())
		Expect(b.Query(ctx, collection.Query[visit]{Scopes: []string{"red"}})).To(HaveField("Total", 100))
		removed := make(chan collection.Key, 100)
		b.Listen(func(ch collection.Change[visit]) {
			if ch.Kind == cache.Removed {
				removed <- ch.Key
			}
		})

		Expect(a.DropScope(ctx, "red")).To(Succeed())

		var left []string
		for _, key := range server.Keys() {
			if strings.Contains(key, "red") && !strings.HasPrefix(key, "{"+namespace+"}:v:red:") {
				left = append(left, key)
			}
		}
		Expect(left).To(BeEmpty(), "only the revision tombstones remain")
		Expect(server.Exists("{" + namespace + "}:r:blue:b1")).To(BeTrue())
		Eventually(func() int { return len(removed) }, 5*time.Second).Should(Equal(100))
		Expect(b.Query(ctx, collection.Query[visit]{Scopes: []string{"red"}})).To(HaveField("Total", 0))
	})
})

var _ = Describe("Collection retention from last_ref over valkey", func() {
	It("moves an accessed record's expiry to TTL after the access, never earlier", func(ctx SpecContext) {
		client, server := newClient()
		DeferCleanup(server.Close)
		DeferCleanup(client.Close)
		namespace := "retain-" + rand.Text()[:6]
		c := openVisits(ctx, valkey.NewStore(client, valkey.WithOpTimeout(2*time.Second)), namespace, true)
		seen := time.Now().Add(-2 * time.Hour)
		Expect(c.Put(ctx, visit{ID: "hot", Team: "red", Seen: seen})).To(Succeed())
		Expect(c.Put(ctx, visit{ID: "cold", Team: "red", Seen: seen})).To(Succeed())
		Expect(c.Flush(ctx)).To(Succeed())
		server.FastForward(50 * time.Minute)

		Expect(c.Get(ctx, collection.Key{Scope: "red", ID: "hot"})).To(HaveField("ID", "hot"))
		Expect(c.Flush(ctx)).To(Succeed())

		key := func(kind, id string) string { return "{" + namespace + "}:" + kind + ":red:" + id }
		for _, k := range []string{key("r", "hot"), key("v", "hot"), "{" + namespace + "}:m:red"} {
			Expect(server.TTL(k)).To(BeNumerically("~", time.Hour, 5*time.Second), k)
		}
		Expect(server.TTL(key("r", "cold"))).To(BeNumerically("~", 10*time.Minute, 5*time.Second))
		server.FastForward(20 * time.Minute)
		Expect(server.Exists(key("r", "cold"))).To(BeFalse())
		Expect(server.Exists(key("r", "hot"))).To(BeTrue())
	})
})
