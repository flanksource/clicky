# Queryable caches

Use `memory.NewCache[T]` for an indexed, in-process cache. `memory.NewEncodedCache[T]` takes the same capacity settings and automatically marshals values to JSON. Pass `nil` for JSON alone, or create a filter with `codec.NewZstd(maxDecodedBytes)` to store compressed values. Byte limits measure the stored representation. Each read decodes its own copy of the value.

Import `github.com/flanksource/clicky/cache/registry` to expose named resources from typed Go caches and other row iterators. Register a source on a `registry.Registry` with `registry.RegisterRows`, derive its tenant and access rules from the authenticated request, and mount the registry with `RegisterRoutes`. Use `memory.Cache.Rows` with a scoped key range or [`swr.Cache.Rows`](swr/README.md) with a scoped ID list. The source must return only rows the caller may read. A source can return `fs.ErrPermission` to send HTTP 403.

The registry filters and orders ordinary structs and string-keyed maps using their Go fields and JSON tags. It applies pagination before projection and JSON-encodes the response. Raw JSON rows and custom row encodings use their JSON field representation.

The registry compiles PostgREST filter expressions to CEL and keeps up to 256 programs in a process-local cache. The same filter can be reused across projections, sort orders, and pages. Each request evaluates its filters against the authorized rows supplied by the resource.

```http
GET /cache-data/repos?name=ilike.web*&stars=gte.10&order=stars.desc,name.asc&select=name,stars&limit=25&offset=0
Prefer: count=exact
```

The [PostgREST-style syntax](https://docs.postgrest.org/en/stable/references/api/tables_views.html) supports top-level JSON fields, `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`, `is`, `like`, `ilike`, and negation. Use `and=(...)` or `or=(...)` for nested conditions. `select=alias:field` renames a projected field. `order` accepts multiple fields and `nullsfirst` or `nullslast`. The response is a JSON array. Use `limit` and `offset` to page through up to 1,000 rows per request. `Prefer: count=exact` includes the exact number of matching rows in `Content-Range`.

The registry also accepts Mission Control's `field.filter` shorthand. For text fields, `name.filter=api*,*worker,!legacy*` matches either positive pattern case-insensitively and applies the exclusion to both. A leading or trailing `*` enables suffix, prefix, or substring matching. `!` marks an exclusion. Use ordinary URL encoding for the query and encode a literal comma within a pattern before encoding the query.

On known timestamp fields such as `created_at`, `updated_at`, and `last_seen`, `.filter` accepts `go-datemath` expressions. Use `created_at.filter=%3Enow-7d` for timestamps newer than seven days ago. `<` and `=` select older or equal timestamps. A bare expression defaults to `<`. Repeated date filters are combined with AND. Relative bounds use one request-time `now`, with the same second precision as the PostgREST proxy, and compare timestamp instants.

## Subscribe to changes

Call `Registry.RegisterChanges` for a resource and supply a `ChangeFeed` bound to the authenticated scope. `ChangeFeed.Allow` can enforce additional per-record permissions. SWR can publish changes automatically. Other producers can call `ChangeLog.AppendChanges` with the same `cache.Change` type.

```js
const events = new EventSource('/cache-data/repos/changes');
for (const kind of ['added', 'updated', 'removed']) {
  events.addEventListener(kind, (event) => {
    const { key } = JSON.parse(event.data);
    refreshRepository(key);
  });
}
```

Each event includes a cursor, change kind, key, timestamp, and revision when available. A new connection starts at the earliest retained event. EventSource reconnects with `Last-Event-ID`. A server-rendered page that already has a cursor can pass it as `?after=<cursor>` to resume from that point. If the cursor has fallen outside retention, the endpoint returns HTTP 410 on connect or sends `reset` on an open stream. Refetch the resource and start a new subscription to recover.

The Valkey adapter uses Redis Streams to retain changes across Clicky processes. Configure Redis or Valkey persistence if the log must survive a database restart. `cache.NewMemory` implements the same contract with process-local retention.
