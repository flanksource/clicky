---
title: Performance
description: Benchmark results for memory.Cache, collections, SWR and the registry, in process and against a loopback Redis, with what they imply and how to reproduce them.
---

These results come from the Go benchmarks that ship beside each package. Use them to judge orders of magnitude and the relative cost of choices, such as a filter against a predicate, or a snapshot against a rebuild. They are not a capacity plan: measure your own record sizes, cardinalities and network.

**Setup.** Apple M2 Pro, macOS, Go 1.27.4, `GOMAXPROCS=4`. Redis 8.8.0 ran on the same machine over loopback, with persistence off. The machine was shared and under load, so each figure is the median of 5 runs of `-benchtime=1s` , with the observed range where runs varied widely. Allocations are per operation. A dash means the benchmark does not report them.

## In-process cache

`memory.Cache` holding 10,000 keys of a 430-byte struct, across four tenant prefixes.

| Operation | Time | Allocs |
| --- | --- | --- |
| `Get` | 86 ns | 0 |
| `Get` from 4 goroutines, per operation | 25 ns | 0 |
| `Set`, unbounded | 546 ns | 2 |
| `Set`, `MaxEntries` 5,000 (admission policy evicting) | 1.5 µs | 3 |
| `Set`, `MaxBytes` 1 MiB (`EvictLargest` evicting) | 2.2 µs | 7 |
| `Range`, first 100 of a prefix's 2,500 keys | 6.5 µs | 0 |
| `EncodedCache.Get`, JSON | 1.8 µs | 6 |
| `EncodedCache.Get`, JSON + zstd | 4.2 µs | 7 |
| `memory.Store.Get`, 512 B (returns a copy) | 284 ns | 1 |

- Reads scale across goroutines. Under a byte limit, every write maintains the size and deadline B-trees, which roughly quadruples its cost.
- `Range` costs about 65ns per key visited, including the copy-on-write snapshot of the key index.
- An encoded cache pays a JSON decode on every read, and zstd more than doubles it. Reach for it when callers must not share a value, or when compression stretches a byte budget, not by default.

## Collections

10,000 records in four scopes of 2,500, with equality indexes on `status` and `labels` (multi) and a time sort index.

### In process

L2 is `cache.NewMemory()`, so these figures isolate the collection's own work.

| Operation | Time | Allocs |
| --- | --- | --- |
| `Get`, L1 hit | 0.20 µs | 1 |
| `Get`, L1 marked stale: L2 read and decode | 2.7 µs | 12 |
| `Put` | 4.6 µs | — |
| `Query` one scope, one filter, page of 50 | 373 µs | 141 |
| `Query` all scopes, one filter, page of 50 | 1.7 ms | 248 |
| `Query` all scopes, two filters (one with an exclusion), page of 50 | 1.9 ms | 353 |
| `Query` all scopes, no filter, page of 50 | 4.2 ms | 160 |
| `Query` all scopes, `Match` predicate, page of 50 | 6.4 ms | 10,110 |
| `Counts` of `status` under a `labels` filter | 1.4 ms | 279 |
| First query in a new process: load 4 scopes by reading every record | 36 ms | 200k |
| First query in a new process: load 4 scopes from snapshots | 47 ms | 273k |

### Over Valkey

The same collection over `valkey.NewStore` and a loopback Redis.

| Operation | Time | Allocs |
| --- | --- | --- |
| `Get`, L1 hit | 0.25 µs | 1 |
| `Get`, L2 read | 40 µs | 16 |
| `Put` (six round trips) | 289 µs (269–311) | 140 |
| `Query` all scopes, one filter, page of 50 | 1.8 ms | 254 |
| `New` and `Close`, with a 10,000-event changelog | 56 µs | 299 |
| First query in a new process: load 4 scopes by reading every record | 44 ms | 216k |
| First query in a new process: load 4 scopes from snapshots | 20 ms | 84k |

For reference, the store's own operations on the same server:

| `valkey.NewStore` operation | Time | Allocs |
| --- | --- | --- |
| `Get`, 512 B | 35 µs | 6 |
| `Set`, 512 B | 36 µs | 8 |
| `MGet`, 100 × 512 B | 85 µs | 123 |
| `Apply`: one guard, two writes, one changelog event | 51 µs | 28 |

What these imply:

- **L1 is the point.** An L1 hit is over 100× cheaper than one loopback round trip, and more across a real network. Size `Options.Memory` to keep the working set resident.
- **Queries scale with candidates, not with the page.** Naming one scope of four cut the query by 4×. A query with no filter sorted all 10,000 records and cost more than a filtered one. A `Match` predicate reads every candidate's value, so put a selective index filter in front of it.
- **Queries do not touch L2** once a scope is loaded. A query over Valkey cost about the same as in process.
- **Writes are round-trip bound.** A `Put` over Valkey is six sequential round trips, so its cost is set by network latency. Batch work into fewer, larger records, or use [write-back](/cache/collection-lifetimes/#write-back-to-l2) when another system holds the truth.
- **Snapshots pay off across a network.** Over loopback Redis, snapshots loaded twice as fast as reading every record. In process, decoding the snapshot cost more than reading the records.
- **Startup is one round trip.** `New` reads the changelog's last cursor with `XREVRANGE … COUNT 1`, so its cost does not grow with `ChangeRetention`, and `Close` returns without waiting for the follower's blocking read.
- **Bursts can outrun the changelog.** In process, where the follower polls every 250ms, a single writer at about 160,000 `Put`s per second trimmed the default 10,000-event changelog past the follower's cursor and forced [resyncs](/cache/collection-consistency/#resyncs). Size retention for your write rate.

### Ranking and prewarm

The same 10,000 records ranked by their update time, which is also the sort index, in process with `Prewarm{Count: 1000}`: each scope's L0 holds its newest 1,000 of 2,500.

| Operation | Time | Allocs |
| --- | --- | --- |
| `Prewarm` four scopes in a new process, from L2 | 16 ms | 79k |
| `Get`, L0 hit (also records the access) | 0.56 µs | < 1 |
| `Query` one scope, newest 50, covered by L0 | 103 µs | 82 |
| `Query` one scope, one filter, page of 50, from L0 (`Partial`) | 61 µs | 103 |

- **A capped L0 is cheaper to load and to query** than a full index: warming 4,000 records took less than half the time of loading all 10,000, and a query sorts only what L0 holds.
- **Coverage decides who answers.** The newest-first page on the ref field is exact. The filtered page is marked `Partial` because records below L0 may match, so give such queries a [`QuerySource`](/cache/collection-prewarm/#queries-l0-does-not-cover).

## Stale-while-revalidate

100 issue snapshots of about 600 bytes each, with an in-process shared store.

| Operation | Time | Allocs |
| --- | --- | --- |
| `Lookup` 100 ids from the local tier | 306 µs | 2,066 |
| `Lookup` 100 ids from the shared tier, in a process that has not read them | 606 µs | 3,183 |
| `Revalidate` 100 ids whose revision changed | 572 µs | 3,468 |

Every `Lookup` decodes each id's head and returns cloned values, which is about 3µs per id even when every body is local. Ask for the ids you will serve, not a whole inventory per request.

## HTTP resources

A registry resource over a `memory.Cache` of 10,000 rows, served through the router in process.

| Request | Time | Allocs |
| --- | --- | --- |
| `?limit=25` | 2.2 ms | 10,107 |
| `?owner=eq.acme&stars=gte.250&order=stars.desc,name.asc&limit=25` | 11 ms (6.9–16) | 73,109 |
| `?name.filter=svc-1*,!svc-19*&created_at.filter=>now-30d&select=name,stars&limit=25` | 3.4 ms | 19,349 |

Each request visits every row the resource yields, to count `Total`: about 0.2µs per row with no filter. Filters and ordering add to that, and the ordered two-filter query cost 5× the unfiltered one. Scope row sources to the caller, so a request sees hundreds or thousands of rows, not every row in the cache.

## Reproduce

The benchmarks are ordinary Go benchmarks, run through gavel:

| File | Covers |
| --- | --- |
| `cache/memory/bench_test.go` | `Cache`, `EncodedCache` and `Store` |
| `cache/collection/bench_test.go` | collections over `cache.NewMemory()` |
| `cache/collection/prewarm_bench_test.go` | ranked collections with prewarm |
| `cache/registry_bench_test.go` | registry queries |
| `cache/swr/bench_test.go` | SWR lookups and revalidation |
| `valkey/bench_test.go` | the Valkey store, and collections over it |

```bash
# In process. -p=1 runs one package at a time, so benchmarks do not compete for CPU.
gavel test go --bench . --focus '^$' --recursive=false \
  ./cache ./cache/memory ./cache/collection ./cache/swr -- -p=1 -count=5 -benchtime=1s -benchmem

# Against a real server. Without CLICKY_TEST_REDIS_ADDRESS the Valkey benchmarks use an in-process miniredis.
redis-server --port 6399 --save "" --appendonly no
CLICKY_TEST_REDIS_ADDRESS=127.0.0.1:6399 gavel test go --bench 'Benchmark(Store|Collection|CollectionLoad)$' --focus '^$' \
  --recursive=false ./valkey -- -count=5 -benchtime=1s -benchmem
```

gavel records every `-count` sample in its run snapshot under `.gavel/`.
