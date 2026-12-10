package collection

import (
	"context"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

type badKind string

func (k *badKind) MarshalText() ([]byte, error) { return nil, errors.New("cannot render") }

type typed struct {
	ID   string  `json:"id"`
	Kind badKind `json:"kind" index:"-"`
}

var _ = Describe("a record whose index value cannot be filed", func() {
	It("fails the write before it commits to L2", func(ctx SpecContext) {
		store := cache.NewMemory().(cache.ChangeStore)
		c, err := New(ctx, Options[typed]{
			Namespace: "typed", ID: func(r typed) string { return r.ID }, Store: store, TTL: time.Hour,
			Scope: func(typed) string { return "s" }, OnError: func(err error) { GinkgoWriter.Println(err) },
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = c.Close(context.Background()) })

		Expect(c.Put(ctx, typed{ID: "a", Kind: "x"})).To(MatchError(ContainSubstring("cannot render")))
		Expect(c.Get(ctx, Key{Scope: "s", ID: "a"})).Error().To(MatchError(ErrNotFound))
	})
})
