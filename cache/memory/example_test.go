package memory_test

import (
	"context"
	"fmt"
	"time"

	"github.com/flanksource/clicky/cache/memory"
	"github.com/maypok86/otter/v2"
)

func ExampleStore_Range() {
	ctx := context.Background()
	store, err := memory.New(memory.Options{MaxEntries: 10_000})
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"orders:003", "orders:001", "orders:002", "customers:001"} {
		if err := store.Set(ctx, key, []byte("ready"), time.Minute); err != nil {
			panic(err)
		}
	}
	for entry, err := range store.Range(ctx, memory.RangeRequest{
		Prefix: "orders:", Start: "orders:002", End: "orders:004",
	}) {
		if err != nil {
			panic(err)
		}
		fmt.Println(entry.Key, string(entry.Value))
	}
	// Output:
	// orders:002 ready
	// orders:003 ready
}

func ExampleCache_Range() {
	type Order struct {
		TotalCents int
	}
	ctx := context.Background()
	orders, err := memory.NewCache[Order](memory.Options{MaxEntries: 10_000})
	if err != nil {
		panic(err)
	}
	if err := orders.Set(ctx, "orders:001", Order{TotalCents: 1250}, time.Minute); err != nil {
		panic(err)
	}
	for entry, err := range orders.Range(ctx, memory.RangeRequest{Prefix: "orders:"}) {
		if err != nil {
			panic(err)
		}
		fmt.Println(entry.Key, entry.Value.TotalCents)
	}
	// Output:
	// orders:001 1250
}

type document struct{ body string }

func (d document) SizeBytes() int64 { return int64(len(d.body)) }

func ExampleEvictLargest() {
	ctx := context.Background()
	docs, err := memory.NewCache[document](memory.Options{
		MaxBytes: 15, EvictionPolicy: memory.EvictLargest,
	})
	if err != nil {
		panic(err)
	}
	for _, doc := range []struct{ key, body string }{
		{"doc:notes", "notes"}, {"doc:draft", "full draft"}, {"doc:plan", "plan"},
	} {
		if err := docs.Set(ctx, doc.key, document{body: doc.body}, time.Minute); err != nil {
			panic(err)
		}
	}
	for entry, err := range docs.Range(ctx, memory.RangeRequest{Prefix: "doc:"}) {
		if err != nil {
			panic(err)
		}
		fmt.Println(entry.Key, entry.Value.body)
	}
	// Output:
	// doc:notes notes
	// doc:plan plan
}

func ExampleCache_GetOrLoad() {
	ctx := context.Background()
	removed := make(chan otter.DeletionEvent[string, string], 1)
	docs, err := memory.NewCache(memory.Options{MaxEntries: 500}, otter.Options[string, string]{
		InitialCapacity:  20,
		ExpiryCalculator: otter.ExpiryWriting[string, string](time.Minute),
		OnDeletion:       func(event otter.DeletionEvent[string, string]) { removed <- event },
	})
	if err != nil {
		panic(err)
	}
	loader := otter.LoaderFunc[string, string](func(context.Context, string) (string, error) {
		return "reviewed", nil
	})
	value, err := docs.GetOrLoad(ctx, "doc:001", loader)
	if err != nil {
		panic(err)
	}
	fmt.Println(value)
	if err := docs.Del(ctx, "doc:001"); err != nil {
		panic(err)
	}
	event := <-removed
	fmt.Println(event.Key, event.Cause)
	// Output:
	// reviewed
	// doc:001 Invalidation
}
