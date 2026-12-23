# Contributing to clicky

This guide covers building, testing, and developing **clicky itself**. For using clicky as a
library in your own application, see [CLAUDE.md](CLAUDE.md) and [README.md](README.md).

## Workspace layout

- **Go 1.26+.**
- `go.work` stitches this repo together with **local sibling checkouts** of
  `flanksource/arch-unit`, `flanksource/commons`, and `flanksource/gavel`. Clone those next to
  clicky so the workspace resolves — edits to commons are then picked up directly, without a
  `go get`/version bump.
- The tree contains **6 separate Go modules**, each with its own `go.mod`:
  `.` (root), `valkey/`, `aichat/`, `examples/`, `examples/uber_demo/`, `examples/enitity/`.
  `examples/` holds `//go:build ignore` demos; `examples/uber_demo/` and `examples/enitity/` are standalone demo modules. All of them are tidied and tested separately — keep their `go.mod` tidy or CI's Test job fails.

## Commands

```bash
make build          # build ./clicky from ./cmd/clicky (NEVER run `go build` directly)
make test           # go test -v ./...   (ROOT module only — example modules are separate)
make lint           # golangci-lint v2.8.0 (pinned into .bin/) + go vet ./...
make lint-clicky-ui # run clicky-ui's custom oxlint rules against the entity demo webapp
make fmt            # gofmt -s -w . and `go mod tidy` across the root and every nested module
make check          # fmt + lint + test
make docs           # serve pkgsite Go docs locally on :8089
```

Run a single test (root module):
```bash
go test ./formatters/ -run TestReflect            # plain go test
ginkgo run --focus "detects bad api.Text" ./lint   # Ginkgo suites (preferred)
```

Integration tests are behind the `integration` build tag:
```bash
make test:openapi   # builds binary, starts server, runs ./rpc TestOpenAPIServe_E2E
go test -tags integration ./rpc/... -run TestOpenAPIServe_E2E
```

CI (`.github/workflows/gavel.yml`) runs tests and lint through the `flanksource/gavel` action, not
bare `go test`/`golangci-lint`.

## Conventions

- **Commits** use Conventional Commits with **sentence-case subjects**, lower-case scopes, no
  trailing period, and a ≤100-char header (enforced by `.commitlintrc.json`).
  E.g. `feat(exec): detect compiler activity during process startup`.
- **Tests** use **Ginkgo/Gomega** (`*_suite_test.go` register the suites). Colocate unit tests next
  to source; keep DB/integration tests behind the `integration` build tag.
- **Custom API linter** — `lint/` is a `go/analysis` analyzer (run as `clicky lint ./...`) that
  enforces clicky's render-code and entity-registration rules against consumers of the
  `github.com/flanksource/clicky` module (the clicky module itself is skipped). Diagnostics carry a
  severity: errors fail CI, warnings are advisory. The rules are documented under "Writing render
  code" in [CLAUDE.md](CLAUDE.md).
- **Generated artifacts** at the repo root (`out.*`, `*.pdf`, `*.html`, `react.html`, `*-demo`
  binaries) are gitignored scratch output — not source.
- **No embedded web UIs for tasks** — clicky ships no browser bundle. A web view of task state
  mounts `task.RegisterHandlers(router, prefix)` behind the shared `sse.Hub` (`sse/doc.go`) and
  renders it with clicky-ui (`TaskManager`, `useTaskRun`/`useTaskRuns` over `createEventHub`).

Task handlers require `*route.Router`; the SSE hub requires its underlying `*http.ServeMux`. Import `route`, `task`, and `sse` from `github.com/flanksource/clicky` and share the mux:

```go
mux := http.NewServeMux()
router := route.NewRouter(mux)
task.RegisterHandlers(router, "/api/v1")
hub := sse.NewHub(sse.HubOptions{Build: "dev"})
root := hub.Guard(mux)
hub.Register(mux, root)
log.Fatal(http.ListenAndServe("127.0.0.1:8080", root))
```

This example listens on loopback for local use. Network deployments must authenticate and authorize both the task API and hub routes, including relayed subscriptions. `hub.Guard` enforces stream transport policy; it does not authenticate callers.

## Known issues (from project memory)

- `gavel-action-lint-show-passed` — the gavel GitHub action can crash `gavel lint`; run lint as a
  raw step when that happens.
- `openapi-ansi-leak-bug` — `rpc/serve.go` must serve the `ExecutionResponse` envelope for
  json/yaml and not conflate render format with the HTTP wire format.
- `datafunc-wire-envelope` — the envelope substitution above is correct only for stdout-capture
  commands (payload in `metadata.Output`). Entity list/get go through `op.DataFunc` whose payload is in
  `data`, so gate the substitution on `!ExecutionResponse.DataIsStructured` (set true in the executor's
  DataFunc branch) — otherwise every `GET /api/v1/<entity>` returns an empty `{success,exit_code,cli}`
  envelope with no rows. Regression: `rpc/datafunc_wire_test.go`.
- `valkey-nested-module-pin` — `valkey/` is a **separate Go module** (own `go.mod`) tagged
  `valkey/vX.Y.Z` matching the parent version; the parent proxy zip intentionally contains no
  `valkey/`. Consumers require `clicky` and `clicky/valkey` as two lines; a `valkey` pseudo-version
  pointing at a commit predating an API breaks `GOWORK=off` (Docker/CI) builds with
  `undefined: clickyvalkey.X` even though a local `go.work` checkout compiles. Cut a real `valkey/vX`
  tag at the commit that has the API, then `GOWORK=off go get github.com/flanksource/clicky/valkey@vX`.
- `nested-module-release` — the release commit itself pins every nested module that requires clicky to the new version (`.releaserc.json` prepare → `bash .github/scripts/submodules.sh pin <version>`, which fails the release if a pinned module goes untidy), and the `release-submodules` job tags `aichat/vX`/`valkey/vX` on that same commit as `vX` — never on the branch tip, and never by moving an existing tag. `examples/*` modules take the pin but are never tagged, so never hand-bump an example's clicky pin. `@semantic-release/git` force-adds every modified or untracked file matching its `assets`, so keep those globs depth-limited (`*/go.mod`, `examples/*/go.mod`); `**/go.mod` would sweep in an ignored `node_modules` go.mod. `bash .github/scripts/submodules.sh tags <current-version>` is a read-only check of the committed pins, and `bash .github/scripts/submodules.sh check` runs the release's tidy check (PR CI runs it too; `make tidy` fixes what it reports).
- `tree-multiline-label-gutter` — lipgloss prefixes *every* physical line of a multi-line `TreeNode`
  label with the `│   ` gutter, so blank/ANSI-only separator lines render as empty `│`-gutter rows.
  Normalize labels in `api/meta.go normalizeTreeLabel` (drop blank lines, ANSI-aware strip) — not in
  `formatters/tree_formatter.go`, which is a separate renderer.
