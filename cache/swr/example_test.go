package swr_test

import (
	"context"
	"fmt"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/swr"
)

func ExampleCache() {
	ctx := context.Background()
	store := cache.NewMemory().(cache.ConditionalStore)
	snapshots, err := swr.New[string](swr.Config{Shared: store, Policy: swr.Policy{
		FreshFor: time.Minute, MaxFreshFor: time.Hour, StaleFor: 72 * time.Hour,
		MaxLocalAge: 2 * time.Hour, MaxSharedAge: 7 * 24 * time.Hour,
	}})
	if err != nil {
		panic(err)
	}
	scope := swr.Scope{Prefix: "example:state:v1:tenant-a:issue", Group: "connection-a"}
	ids := []string{"TASK-21"}
	err = snapshots.Revalidate(ctx, scope, swr.Refresh[string]{IDs: ids,
		Load: func(context.Context, map[string]string) (map[string]swr.Loaded[string], error) {
			return map[string]swr.Loaded[string]{"TASK-21": {Data: "Review roadmap", Revision: "3"}}, nil
		}})
	if err != nil {
		panic(err)
	}
	rows, err := snapshots.Lookup(ctx, scope, ids)
	if err != nil {
		panic(err)
	}
	fmt.Println(rows["TASK-21"].Data)
	// Output: Review roadmap
}
