# Clicky debug console

The `github.com/flanksource/clicky/devtools` package exposes a developer-only HTTP console for inspecting entity operations, cache metrics and change feeds. Run the console tests from the Clicky checkout to exercise the HTTP endpoints against an in-memory collection.

```sh
gavel test --no-remote --framework ginkgo ./devtools
```

## Trying the entity explorer

Run the entity explorer from the Clicky checkout with Clicky UI checked out alongside it. Until a package containing EntityConsole is released, link the built package locally.

```sh
pnpm --dir examples/enitity/webapp install --frozen-lockfile
pnpm --dir ../clicky-ui --filter @flanksource/clicky-ui build
ln -sfn "$(realpath ../clicky-ui/packages/ui)" examples/enitity/webapp/node_modules/@flanksource/clicky-ui
pnpm --dir examples/enitity/webapp build
go run ./examples/enitity serve-ui --host 127.0.0.1 --port 8080
```

Open [the explorer](http://127.0.0.1:8080/), click **Debug console** in the header and select **Team**. Open a team twice. Alternatively, run this request twice while the server is running.

```sh
curl -H 'X-Debug-Level: debug' http://127.0.0.1:8080/api/v1/team/core
```

- **Operations** streams completed entity calls. Expand a request for individual operation timings, row counts and failures. The server retains the last 200 captures in memory. Clearing captures affects all connected developers and leaves the cache intact.
- **Inspection** reads the entity catalog at `/api/entities`. Expand an entity to see its registered actions, parameter schemas and route metadata.
- **Cache** reads the registry when opened or refreshed. The first team lookup loads the source. A repeat lookup normally hits L1. This demo uses in-process L2 and leaves L0 prewarming off.
- **Events** follows the selected resource's retained and live changes. Search the last 500 entries by kind, key, revision or cursor. Pause freezes the display while events continue arriving. Clear events affects only this viewer.

In a Gavel workspace built with these Clicky and Clicky UI versions, run `gavel pr list --ui --addr 127.0.0.1` and use **Debug console** in the dashboard header. Hosted dashboards omit the console and its routes.

## Mounting the server

Register the console on the same mux as the Clicky router. Keep authentication and developer authorization outside this handler so they also cover the debug endpoints. Everyone with access can read and clear the shared captures. The console stores operation metadata without request parameters, raw URLs, bodies or error text.

```go
console := devtools.New(registry.Default)
defer console.Close()
console.RegisterRoutes(mux)
server := &http.Server{Addr: "127.0.0.1:8080", Handler: console.Middleware(mux)}
```

Call `console.Close()` before graceful HTTP shutdown to release open streams. Pass the same registry that receives `registry.NewResource[T](name).From(collection.Resource(opts)).RegisterIn(reg)`. The collection adapter honors authorized scopes and withholds aggregate metrics for row-filtered access. A custom source can supply its own `Inspect` callback.

Send `X-Debug-Level: debug` on an entity request to capture it. The response includes an `X-Debug-Id` header. Fetch the capture from `/api/v1/devtools/records/{id}`. The server keeps the last 200 captures in memory. Sending `DELETE /api/v1/devtools/records` clears this buffer for everyone.

Mount `DebugConsoleButton` and `EntityConsole` from `@flanksource/clicky-ui/devtools` in the same React app. Include `debugCaptureHeaders()` on entity requests. Under `/api/v1/devtools` the server exposes `/stream`, `/records`, `/records/{id}`, `/cache`, `/events` and `/events/{resource}?after={cursor}`. Register the routes on the same mux as the host SSE hub so subscriptions resolve.

## Reading timing bars

Hover over a bar to see the phase durations and counters. Operations use the request’s `Server-Timing` header, with extra precision for armed requests. L0, L1 and L2 record time spent at each cache level, including misses. SQL, database, Git, file and other phases appear when the provider reports them through `rpchttp.AddTiming` or `rpchttp.Track`. Other is elapsed time left over after the reported phases. When phases add up to more than the total, the bar scales them by their sum and the tooltip flags overlap.

Each Events bar measures delivery of the change. The changelog page read is shared by the page. Authorization and expansion are measured per change. Replaying history measures the current read and does not reconstruct the original write.

## Reading cache metrics

Open **Activity → Cache registry** in the local Gavel dashboard or **Debug console → Cache**. Both use the same snapshot.

To embed the table independently, import `CacheView` from `@flanksource/clicky-ui/devtools` and render `<CacheView enabled={visible} />` inside a React Query provider. The optional `enabled` flag defaults to true and controls automatic reads when the view is visible.

The registry selector includes both the application registry and `registry.Default`. When a name occurs in both, the default registration is listed as `default.name`. Refresh discovers new registrations. Caches without tier metrics or active scopes stay in the selector. Only resources with change feeds appear under Events.

Each row compares L0, L1 and L2 for one cache and scope. Each tier’s hit rate divides hits by completed Gets reaching that tier. Mean hit latency includes earlier misses and promotion. The overall bar shows how much each tier contributed to all Gets. The Queries bar separates L0, index, partial and source responses. Expand a row for exact counts, encoded bytes, source reads and misses. Counters belong to this process. Sizes count encoded payloads, excluding indexes and allocator overhead.

Inspection uses a quiet L1 scan and reads up to 512 L2 members per scope without populating upper tiers. Larger L2 scopes show lower bounds marked ≥. L2 inspection reads payloads from the configured store, so refreshing a large registry can incur network traffic.

List queries have separate counters from single-record Gets. A resource can use L0 for a list without recording a single-record hit. Change feeds may also perform reads for authorization. For example, Gavel checks added and updated TODOs by looking up the current row, so replaying that feed can increase Get counters.
