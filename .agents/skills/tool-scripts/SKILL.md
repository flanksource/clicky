---
name: tool-scripts
description: Enable and write CEL Scripts for Clicky MCP and chat tools, including the celscript argument, celscript_help, celscript_eval, the WithScripts and Scripts options, tool eligibility, and exact totals over long lists. Use when a model must total, count, group or filter a list tool's rows, when exposing a CLI's commands as tools, or when a celscript call fails.
---

# CEL Scripts for tools

A list tool shows a model at most 25 rows. With scripts on, the model sends a `celscript` argument, the script reads every matching row in the process, and only its value goes back to the model, as `{result, notice?}`.

Scripts are off by default. They need Clicky v1.21.132 or later.

## Turn it on

Create one engine per surface:

```go
import "github.com/flanksource/clicky/celscript"

// MCP server
mcp.NewMcpServer(root).WithScripts(celscript.New(celscript.Options{}))

// Chat tools
aichat.NewCobraToolProvider(aichat.CobraToolProviderOptions{
    Root:    root,
    Scripts: celscript.New(celscript.Options{}),
})
```

- Read-only tools that return structured data gain the `celscript` argument. The surface also gains the read-only `celscript_help` and `celscript_eval` tools.
- `celscript.Options` adds the host's own functions (`CelEnvs`, `Functions`) and sets `Timeout` (30 s) and `MaxOutputBytes` (64 KiB).
- `MCPToolHints.CELScript` overrides eligibility for one command. Opting in a command that only prints is an error.
- Import `celscript` only in binaries that enable scripts: it compiles gomplate's dependency tree.

## Write a script

| Tool | Variable |
|---|---|
| List | `rows`, an iterator over every matching row. It is read once, and has no size or index. |
| Any other | `result`, the value the tool returns |

Count and total in one loop:

```celscript
let n = 0
let total = 0.0
for r in rows {
  n += 1
  total += r.amount
}
return {"n": n, "total": total}
```

Group, then round once at the end:

```celscript
let totals = {}
for r in rows {
  totals[r.currency] = totals[?r.currency].orValue(0.0) + double(r.amount)
}
let rounded = {}
for c, total in totals {
  rounded[c] = math.round(total * 100.0) / 100.0
}
return rounded
```

- Use the tool's own filters first, so the script reads fewer rows.
- Field names are those of the tool's JSON output. An unknown field is an error; read one that can be absent with `r.?field.orValue(default)`.
- An int and a double do not add: write `0.0`, `double(n)` or `int(x)`.
- Decimal types often serialise as strings. Convert with `double(...)`, and round the total, because sums of doubles drift.
- Never add different currencies together.
- Dates are strings: use `timestamp(r.date)`.
- Every path must end in `return` or an expression. A `return` only inside a loop does not compile.
- `limit` caps the rows a script reads. When `notice` is present, the script did not see every row; pass that on with the answer.

## Verify

1. Assert which tools take `celscript`, and that no write tool does.
2. Run a script through the real tool handler over more than 25 rows of the host's own data, and compare the total with a known value. Sample data in `celscript_eval` does not show how the host serialises amounts and dates.
3. If the host's prompt shows an example script, run that exact text in a test.
4. Check that the host's permission policy lets `celscript_help` and `celscript_eval` run without approval. Their tool group is `celscript`.
5. A scriptable tool's output schema becomes `anyOf` its normal output or `{result, notice?}`. Update any test that expects the plain schema.

A `go.work` that uses a local Clicky checkout hides the released version. If `clicky/celscript` is not found, build with `GOWORK=off`.
