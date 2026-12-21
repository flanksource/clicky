package htmlapp_test

import (
	"fmt"

	"github.com/flanksource/clicky/formatters/htmlapp"
)

// Render a report, then read its data back from the saved document.
func Example() {
	payload, err := htmlapp.NewEnvelope(1, "sales", "rev-1", map[string]any{"rows": []int{1, 2, 3}})
	if err != nil {
		panic(err)
	}
	doc, err := htmlapp.Render(htmlapp.Options{
		Title:  "Sales",
		Global: "__REPORT__",
		JS:     []byte(`document.getElementById("app").textContent = JSON.stringify(window.__REPORT__)`),
		CSS:    []byte(`body{font-family:sans-serif}`),
		Data:   payload,
	})
	if err != nil {
		panic(err)
	}
	raw, err := htmlapp.Extract(doc, "__REPORT__")
	if err != nil {
		panic(err)
	}
	meta, err := htmlapp.ParseEnvelope(raw)
	if err != nil {
		panic(err)
	}
	fmt.Println(meta.Kind, meta.Version, meta.Revision)
	// Output: sales 1 rev-1
}
