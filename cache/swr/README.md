# Clicky SWR cache

See [Stale-while-revalidate](https://flanksource.github.io/clicky/cache/swr/) in the cache guide for the key layout, the Lookup path and the freshness policy.

Use `github.com/flanksource/clicky/cache/swr` to share typed read snapshots across commands and servers. `swr.New[T]` keeps snapshots in Otter v2 and uses a `cache.ConditionalStore` for the shared tier. Clicky's `valkey.NewStore` implements that interface for Redis and Valkey. `cache.NewMemory` provides an in-process implementation.

Bind every `swr.Scope` to an authenticated tenant and an authority-specific group such as a source connection or credential fingerprint. `Lookup` reads at most `swr.BatchSize` requested IDs and returns their freshness and validation times. Callers use current source authorization to choose which results to serve. Heads and control keys share a Redis Cluster hash tag within a scope so their updates can be atomic. Heads contain publication IDs, source revisions, and deadlines. Payload keys contain a hashed identity, a hashed revision, and a random publication ID. Values are versioned JSON frames with optional Zstandard compression for sufficiently large and compressible records.

`CodecConfig.CompressAt` sets the compression threshold in bytes. `MaxStored` and `MaxDecoded` bound the frame and JSON payload sizes. Zero values select the default threshold of 64 KiB, stored limit of 1 MiB, and decoded limit of 4 MiB. `DisableCompression` writes plain JSON frames. A shared read decompresses and decodes the body once when it promotes a typed snapshot to Otter. Local weight uses the decoded JSON length as an estimate. On lookup, SWR copies exported maps, slices, and pointers so callers can modify their results independently. Use `Clone() T` on a snapshot type that needs to copy private mutable state.

Use `Revalidate` on a bounded set of IDs and return the source revision with every loader result. Unchanged revisions widen the refresh and stale intervals under the configured `Policy`. A changed revision resets those intervals. Use `Invalidate` to mark known changes stale or publish a tombstone after deletion, and pass guards with `Revalidate` when a background scheduler owns a distributed lease. A concurrent change supersedes an older publication. The caller owns worker lifetime, upstream queries, event handling, and the decision to serve stale data.

## Bulk preload on a tier miss

Pass `swr.Preload[T]` policies to `swr.New[T]`. For a memory miss, `On: swr.Memory` reads eligible shared records for all IDs returned by the policy. For a shared miss, `On: swr.Shared` calls `Load` for inventory records missing from the shared tier and publishes them using the normal revision guards. Live tombstones suppress source loads. Concurrent bulk loads for the same scope and tier share the in-flight request within a process.

Use the same inventory function for both tiers when a lookup for one repository should warm the tenant's other repositories. The application supplies the authorized inventory and SWR hashes the IDs for storage.

```go
repos, err := swr.New[Repository](config,
    swr.Preload[Repository]{On: swr.Memory, IDs: repositoryIDs},
    swr.Preload[Repository]{On: swr.Shared, IDs: repositoryIDs, Load: loadRepositories},
)
```

`repositoryIDs` accepts `(context.Context, swr.Scope)` and returns scoped IDs. `loadRepositories` accepts a map from ID to the last known revision and returns `map[string]swr.Loaded[Repository]`. Each load gets at most `swr.BatchSize` IDs. `Lookup` still returns only the requested IDs. Set the local weight budget to fit the portion of the inventory you want to retain.

## Queries and changes

Use `swr.Cache.Rows` as a `registry.NewResource` row source to expose an authorized inventory through the [cache registry](../README.md). Set `Config.ChangeLogLimit` to the number of events to retain per scope, and use `swr.Cache.Changes` to supply the resource's scoped feed. Valkey writes the changelog to a Redis Stream in the same atomic operation that publishes the head. `added` records the first publication, `updated` records a changed revision, and `removed` records an authoritative deletion.

On inventory scans and memory preloads, the Valkey adapter reads up to 1,000 revision heads per `MGET` for a scope. The reader checks those heads for revision, expiry, and deletion before using the typed values in memory. Bodies use the store's regular read batches.

The [runnable package example](example_test.go) loads a scoped snapshot and reads it back. Run it from this module with `gavel test . --framework go`.
