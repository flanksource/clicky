# Standalone HTML applications

Install with `go get github.com/flanksource/clicky/formatters/htmlapp`. Run the [sales report example](example_test.go) from the Clicky checkout with `go test ./formatters/htmlapp -run '^Example$'`.

Pass `htmlapp.Options` to `HTMLReactFormatter.Format`, or call `htmlapp.Render` for the HTML bytes. Supply a trusted compiled ES module in `JS` and its stylesheet in `CSS`. The module mounts into `#app`. Set `Global` to a dedicated JavaScript identifier such as `__REPORT__` so the module can read the JSON payload from `window.__REPORT__`. Supply an import map for external dependencies. For offline use, bundle all dependencies and assets.

Use `NewEnvelope` to record the payload kind, version and revision. If the revision is empty the helper derives it from the JSON fields. `Extract` reads the data from saved HTML without executing scripts. `Compose` checks each input's kind and version and returns a keyed JSON object for a fresh render. The caller validates the domain data.

To distribute the HTML as one archive, pass the rendered bytes to `htmlapp.Zip("report.html", doc)`. The entry name must be a filename without directories.
