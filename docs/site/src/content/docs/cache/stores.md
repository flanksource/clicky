---
title: Stores and backends
description: The Store, ConditionalStore and ChangeStore contracts, the in-process and Valkey backends that implement them, and the keyspace browser.
---

Every shared cache in clicky is written against a few small interfaces in `github.com/flanksource/clicky/cache`. They model the subset of Redis that the caches need, so the same code runs on an in-process map in tests and on Redis or Valkey in production.

## Contracts

| Interface | Adds | Used by |
| --- | --- | --- |
| `Store` | `Set`, `Get`, `MGet`, `Del`, `Expire`, and the sorted-set commands `ZAdd`, `ZRem`, `ZRevRange`, `ZRangeByScore`, `ZRemRangeByScore`, `ZRemRangeByRank` | `prompt.Store`, `metrics.Timeseries`, collection membership sets |
| `ConditionalStore` | `Apply(ctx, ConditionalBatch) (bool, error)` | `swr.Cache` |
| `ChangeLog` | `AppendChanges`, `ReadChanges` | change feeds |
| `ChangeStore` | `ConditionalStore` and `ChangeLog` together | `collection.Collection` |
| `ChangeWatcher` (optional) | `WatchChanges`, a read that blocks until a change arrives | collection followers |
| `ChangeTailer` (optional) | `ChangeTail`, the cursor of the last retained event in one read | `collection.New` and resyncs |
| `ScoreRaiser` (optional) | `ZAddGT`, which only ever raises members' scores, and `ZMScore`, which reads many scores at once | [collection ranking](/cache/collection-prewarm/) |
| `ExpiryExtender` (optional) | `ExtendExpiry`, which moves many keys' expiry later in one round trip and never earlier | [`RetainFromRef`](/cache/collection-lifetimes/#retain-records-while-they-are-read) |
| `BatchSetter` (optional) | `SetBatch`, pipelined independent writes, used by `cache.SetAll` | bulk loads |

Keys are opaque and fully qualified: a store applies no namespacing. `Get` returns `cache.ErrKeyNotFound` for a missing or expired key, and every other error is transient, so callers never mistake a backend outage for a miss. `MGet` takes an `iter.Seq[string]` and yields one `cache.Entry` per key in order. A backend may read several keys per round trip, so a caller reading thousands of keys only holds one batch at a time.

### Guarded batches

`Apply` writes a batch only when every guard matches, and reports `false` when one does not:

```go
ok, err := store.Apply(ctx, cache.ConditionalBatch{
	Guards: []cache.Guard{{Key: "{runs}:v:prod:r42", Value: []byte("6")}}, // nil Value requires an absent key
	Writes: []cache.Write{
		{Key: "{runs}:v:prod:r42", Value: []byte("7"), TTL: time.Hour},
		{Key: "{runs}:r:prod:r42", Value: payload, ExpireAt: deadline}, // PXAT instead of a TTL
	},
	Changes: &cache.ChangeBatch{Key: "{runs}:changes", Limit: 10_000,
		Events: []cache.Change{{Kind: cache.Updated, Key: "prod/r42", Revision: "7", At: time.Now()}}},
})
```

`ZWrites` add members to sorted sets (`ZADD`, replacing a member's score) only when every guard holds, then expire each set after its `TTL` when it is positive. A collection uses them to commit a record's membership set and `{ns}:scopes` in the same batch as the record. A batch holds at most `cache.MaxConditionalOps` (256) guards, writes and sorted-set writes together, and up to 256 change events. Every write that sets a value needs exactly one of `TTL` or `ExpireAt`. On a Redis Cluster all keys of one batch must hash to the same slot, which is why the collection and SWR key layouts put a `{hash tag}` in every key they guard.

### Changelogs and feeds

A changelog is an ordered list of `cache.Change` values (`added`, `updated`, `removed`, `touched` or `dropped`, a key, an optional revision and a time), trimmed to the batch's `Limit`. A `touched` event records an access that changed no record: its key names a scope and up to 128 ids, `<scope>/<id>,<id>…`. A `dropped` event records records deleted together: `<scope>/<id>,<id>…` for a batch, or `<scope>/` for a whole scope. `ReadChanges` returns up to 256 entries after an exclusive cursor. A cursor older than the retained log returns `cache.ErrChangeCursorExpired`, and readers then rebuild from current state.

`cache.ChangeFeed` binds a log key to one caller. Its `Allow` function can drop individual changes, and `ReadPage` still advances the cursor past entries it filtered out, so a caller who may read nothing does not stall. Its `Expand` function, applied after `Allow`, replaces a change with any number of changes that keep its cursor, or with none to drop it. Because an expanded page can exceed its limit, `Read` stops once it has at least `limit` changes.

## Backends

### `cache.NewMemory()`

An in-process `ChangeStore` with no dependencies: strings, sorted sets and changelogs in maps behind one mutex. Expiry is applied lazily on access. Sorted sets are sorted on demand, which is cheap for the small key sets it is meant for.

Each `NewMemory` instance prefixes its cursors with a random value, so a cursor from another instance, or from before a restart, is reported as expired rather than silently misread. Use it as the default L2 for CLIs, tests and single-process servers. A collection created without `Options.Store` uses one.

### `memory.New()`

A `cache.Store` in process memory, from the [in-process cache](/cache/memory/). It adds ordered key ranges (`Range`) and entry and byte limits with eviction. It does not implement `ConditionalStore`, so it backs the domain stores, but not collections or SWR.

### `valkey.NewStore(client)`

A `cache.Store` over a [valkey-go](https://github.com/valkey-io/valkey-go) client that also implements `ConditionalStore`, `ChangeStore`, `ChangeWatcher`, `ChangeTailer`, `ScoreRaiser`, `ExpiryExtender` and `BatchSetter`. It lives in the separate module `github.com/flanksource/clicky/valkey`. The caller owns the client, so one connection pool can back the prompt store, metrics, collections and the browser at once.

```go
client, err := valkeygo.NewClient(valkeygo.ClientOption{InitAddress: []string{"valkey:6379"}})
if err != nil {
	return err
}
store := valkey.NewStore(client,
	valkey.WithOpTimeout(time.Second),     // budget of a small round trip; default 250ms
	valkey.WithServerTiming("cache"),      // record each op on the request's Server-Timing
).(cache.ChangeStore)
```

| Operation | Redis commands |
| --- | --- |
| `Apply` | one `EVALSHA` of a Lua script: check the guards, `XADD … MAXLEN =` the changelog events, then `SET … PX/PXAT` or `DEL` each write |
| `MGet` | `MGET` in batches of 100 keys. SWR's head reads use batches of 1,000 |
| `ReadChanges` | `XRANGE` over the stream |
| `WatchChanges` | `XREAD BLOCK`, when nothing follows the cursor. A cancelled context returns at once and leaves the read to finish on its own connection |
| `ChangeTail` | `XREVRANGE … COUNT 1` |
| `ZAddGT`, `ZMScore` | `ZADD GT`, `ZMSCORE` |
| `ExtendExpiry` | one pipelined `PEXPIREAT … GT` per key |

**Timeouts.** A small round trip gets the operation timeout (250ms by default). `Set` adds 2s per MB of payload. A batch read starts at the operation timeout plus 10ms per key and doubles its budget each time a batch times out. Payload-sized budgets are capped at 30s, so a wedged server still fails. A blocking `WatchChanges` gets its block time plus the operation timeout. Raise `WithOpTimeout` for callers that abort when a read fails, rather than treat it as a miss.

**Server-Timing.** With `WithServerTiming(name)`, each operation run under a request that collects timings (`rpchttp.WithTimings`) adds a `name` metric with `ops`, `hits`, `misses` and `errors` counters to the response's `Server-Timing` header.

## Keyspace browser

`cache.Browser` is a read and admin API over a whole keyspace: a prefix tree, key detail, search, stats and deletes. `valkey.NewBrowser(client, cfg)` implements it, and `cache.RegisterRoutes(router, browser, "/api/v1")` mounts it:

```text
GET    /api/v1/cache/tree?prefix=&max=
GET    /api/v1/cache/key?key=
GET    /api/v1/cache/search?q=&limit=
GET    /api/v1/cache/stats
DELETE /api/v1/cache/key?key=
DELETE /api/v1/cache/prefix?prefix=
```

Keys travel in query parameters because cache keys routinely contain `:` and `/`. The delete routes remove data, so mount them only behind authentication and authorization.
