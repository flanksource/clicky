# collection

See [Collections](https://flanksource.github.io/clicky/cache/collection/) in the cache guide for the key layout, index structures, write path and benchmarks.

`Collection[T]` is a typed, indexed object cache: an in-process L1 (`cache/memory`) over a shared L2 `cache.ChangeStore`, with secondary indexes, change listeners and a changelog. See the package documentation for the core write-through model.

## Read-through to a source

Set `Options.Source` when the collection caches records whose truth lives elsewhere, such as rows in a database. `Get` then reads L1, then L2, then the source, and stores what the source returns. Concurrent misses of one record share a single source read. A source returns `collection.ErrNotFound` for a record that no longer exists.

```go
sessions, err := collection.New(ctx, collection.Options[SessionRow]{
	Namespace: "app:sessions:v1",
	ID:        func(r SessionRow) string { return r.ID },
	TTL:       24 * time.Hour,
	OnError:   func(err error) { logger.Warnf("session cache: %v", err) },
	Source: func(ctx context.Context, k collection.Key) (SessionRow, error) {
		return db.SessionRow(ctx, k.ID) // collection.ErrNotFound when the row is gone
	},
	RefreshAfter: time.Minute,
})
```

Call `Refresh(ctx, keys...)` when the source tells you a record changed (for example from a PostgreSQL `NOTIFY`). It stores a changed record, deletes a record the source no longer has, and leaves an unchanged one alone, so listeners and the changelog only see real changes. With `RefreshAfter`, a read of a record the source served longer ago than that returns the held value at once and refreshes it in the background. A failed background refresh goes to `OnError`.

## Write-back to L2

Set `Options.WriteBack` to make L2 writes asynchronous. A write updates L1, the index and the listeners before it returns. The L2 write waits in an in-process overlay, which every L2 read checks first, until a background flusher sends it. Repeated writes to a record are coalesced, so L2 receives only its latest state.

```go
WriteBack: &collection.WriteBack{QueueSize: 1024, FlushInterval: 100 * time.Millisecond},
```

- When the queue reaches `QueueSize`, the writer flushes before it returns. Nothing is dropped.
- When L2 fails, the error goes to `OnError` and the operation stays queued. L1 keeps serving.
- `Flush` sends everything now, and `Close` drains the queue.
- Across processes a flushed write is last-writer-wins. Its guards are re-read from L2 at flush time, which suits records whose truth is the source. Within one process, writes stay atomic against the overlay.
- The changelog, and so `Changes()` and the followers in other processes, see a write once it is flushed.
