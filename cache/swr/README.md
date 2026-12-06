# Clicky SWR cache

Use `github.com/flanksource/clicky/cache/swr` to share typed read snapshots across commands and servers. `swr.New[T]` holds decoded snapshots in Otter v2 and uses a `cache.ConditionalStore` for the shared tier. Clicky's `valkey.NewStore` implements that interface for Redis and Valkey. `cache.NewMemory` implements it for unit tests.

Bind every `swr.Scope` to an authenticated tenant and an authority-specific group such as a source connection or credential fingerprint. `Lookup` reads at most `swr.BatchSize` requested IDs and returns their freshness and validation times. Callers use current source authorization to choose which results to serve. Heads and control keys share a Redis Cluster hash tag within a scope so their updates can be atomic. Heads contain publication IDs, source revisions, and deadlines. Payload keys contain a hashed identity, a hashed revision, and a random publication ID. Values are versioned JSON frames with optional Zstandard compression for sufficiently large and compressible records.

Use `Revalidate` on a bounded set of IDs and return the source revision with every loader result. Unchanged revisions widen the refresh and stale intervals under the configured `Policy`. A changed revision resets those intervals. Use `Invalidate` to mark known changes stale or publish a tombstone after deletion, and pass guards with `Revalidate` when a background scheduler owns a distributed lease. A concurrent change supersedes an older publication. The caller owns worker lifetime, upstream queries, event handling, and the decision to serve stale data.

The [runnable package example](example_test.go) loads a scoped snapshot and reads it back. Run it from this module with `gavel test . --framework go`.
