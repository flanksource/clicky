// Package htmlapp packages a precompiled JS/CSS application and its JSON data
// into one standalone HTML document, and reads the data back out of a saved
// document without evaluating any JavaScript.
//
// The data is published as `window.<Global> = <json>;` in its own classic
// script, ahead of the module script that holds the application.
package htmlapp

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"path"
	"regexp"
	"strings"
	"time"
)

// LoadError is shown in place of the application when its module script fails to load.
const LoadError = "Unable to load application modules. Check your network connection or use a bundled export."

var globalName = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// Options describes one HTML application.
type Options struct {
	// Title is the document title (escaped).
	Title string
	// Global is the window property that receives Data; it must be a plain JS identifier.
	Global string
	// JS is the precompiled ES module; CSS is the precompiled stylesheet (optional).
	JS, CSS []byte
	// ImportMap is an optional import map JSON object, for unbundled (ESM) builds.
	ImportMap json.RawMessage
	// Data is marshaled to JSON and assigned to the global.
	Data any
}

const (
	importMapOpen = `<script type="importmap">`
	bodyPrefix    = `</head><body><div id="app">Loading…</div><noscript>Enable JavaScript to view this page.</noscript><script>`
	parseOpen     = "JSON.parse("
)

func assignment(global string) string { return "window." + global + " = " }

func validateGlobal(global string) error {
	if !globalName.MatchString(global) {
		return fmt.Errorf("invalid global %q: expected a JavaScript identifier", global)
	}
	return nil
}

func containsFold(b []byte, needle string) bool {
	return strings.Contains(strings.ToLower(string(b)), needle)
}

func (o Options) validate() (importMap []byte, err error) {
	if err := validateGlobal(o.Global); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(o.JS)) == 0 {
		return nil, fmt.Errorf("application JS is empty")
	}
	if containsFold(o.JS, "</script") {
		return nil, fmt.Errorf("unsafe closing script tag in application JS")
	}
	if containsFold(o.JS, "<!--") && containsFold(o.JS, "<script") {
		return nil, fmt.Errorf("unsafe <!-- followed by <script in application JS: enters the HTML script double-escaped state")
	}
	if containsFold(o.CSS, "</style") {
		return nil, fmt.Errorf("unsafe closing style tag in application CSS")
	}
	if len(bytes.TrimSpace(o.ImportMap)) == 0 {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(o.ImportMap, &m); err != nil {
		return nil, fmt.Errorf("invalid import map: expected a JSON object: %w", err)
	}
	if m == nil {
		return nil, fmt.Errorf("invalid import map: expected a JSON object")
	}
	// Marshal compacts and escapes <, > and & so the map cannot close its script tag.
	return json.Marshal(m)
}

// Render returns the standalone HTML document.
func Render(opts Options) ([]byte, error) {
	importMap, err := opts.validate()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(opts.Data)
	if err != nil {
		return nil, fmt.Errorf("marshal data: %w", err)
	}
	// A JSON string literal is a valid JS string; JSON.parse keeps "__proto__" as an own property.
	literal, err := json.Marshal(string(data))
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="referrer" content="no-referrer"><title>%s</title><style>%s</style>`, html.EscapeString(opts.Title), opts.CSS)
	if importMap != nil {
		fmt.Fprintf(&b, importMapOpen+`%s</script>`, importMap)
	}
	b.WriteString(bodyPrefix + assignment(opts.Global) + parseOpen)
	b.Write(literal)
	fmt.Fprintf(&b, `);window.addEventListener("error",function(e){if(e.target===document.getElementById("module"))document.getElementById("app").textContent=%q},true)</script><script type="module" id="module">`, LoadError)
	b.Write(opts.JS)
	b.WriteString("</script></body></html>")
	return b.Bytes(), nil
}

// Extract returns the JSON assigned to window.<global> in a document produced by Render.
func Extract(doc []byte, global string) (json.RawMessage, error) {
	if err := validateGlobal(global); err != nil {
		return nil, err
	}
	// Render guarantees the CSS has no "</style" and the import map no "</script", so
	// the first of each closes Render's own element; the data script follows them.
	_, rest, found := bytes.Cut(doc, []byte("</style>"))
	if !found {
		return nil, fmt.Errorf("no window.%s assignment found: not a saved HTML application", global)
	}
	if bytes.HasPrefix(rest, []byte(importMapOpen)) {
		_, rest, found = bytes.Cut(rest, []byte("</script>"))
		if !found {
			return nil, fmt.Errorf("unterminated import map: not a saved HTML application")
		}
	}
	rest, found = bytes.CutPrefix(rest, []byte(bodyPrefix+assignment(global)+parseOpen))
	if !found {
		return nil, fmt.Errorf("no window.%s assignment found: not a saved HTML application", global)
	}
	var s string
	if err := json.NewDecoder(bytes.NewReader(rest)).Decode(&s); err != nil {
		return nil, fmt.Errorf("decode window.%s: %w", global, err)
	}
	if !json.Valid([]byte(s)) {
		return nil, fmt.Errorf("decode window.%s: payload is not valid JSON", global)
	}
	return json.RawMessage(s), nil
}

// Zip wraps doc in an archive holding a single entry called name.
func Zip(name string, doc []byte) ([]byte, error) {
	if name == "" || name == "." || name != path.Base(name) || strings.ContainsAny(name, "\\/:\x00") || name == ".." {
		return nil, fmt.Errorf("invalid archive entry name %q: expected a plain file name", name)
	}
	if len(doc) == 0 {
		return nil, fmt.Errorf("cannot zip an empty document")
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(doc); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Meta is the identity of a versioned payload.
type Meta struct {
	Version  int    `json:"version"`
	Kind     string `json:"kind"`
	Revision string `json:"revision"`
}

// NewEnvelope builds a versioned payload: version, kind and revision plus the
// caller's fields. An empty revision is the SHA-256 of the marshaled fields.
func NewEnvelope(version int, kind, revision string, fields map[string]any) (map[string]any, error) {
	if version < 1 || kind == "" {
		return nil, fmt.Errorf("envelope needs version >= 1 and a kind, got version %d kind %q", version, kind)
	}
	for _, k := range []string{"version", "kind", "revision"} {
		if _, ok := fields[k]; ok {
			return nil, fmt.Errorf("envelope field %q is reserved", k)
		}
	}
	if revision == "" {
		raw, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		revision = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	env := map[string]any{"version": version, "kind": kind, "revision": revision}
	for k, v := range fields {
		env[k] = v
	}
	return env, nil
}

// ParseEnvelope reads and checks the identity of a versioned payload.
func ParseEnvelope(raw json.RawMessage) (Meta, error) {
	var m Meta
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return m, fmt.Errorf("decode envelope: %w", err)
	}
	for key, dst := range map[string]any{"version": &m.Version, "kind": &m.Kind, "revision": &m.Revision} {
		v, ok := fields[key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(v, dst); err != nil {
			return m, fmt.Errorf("decode envelope %q: %w", key, err)
		}
	}
	if m.Version < 1 || m.Kind == "" || m.Revision == "" {
		return m, fmt.Errorf("incomplete envelope: version %d kind %q revision %q", m.Version, m.Kind, m.Revision)
	}
	return m, nil
}

// Saved is a previously saved document and the payload identity it must carry.
type Saved struct {
	Doc     []byte
	Kind    string
	Version int
}

// Compose reads the data of several saved documents (no scripts are run) and
// returns one JSON object keyed by the given names, ready to be used as Options.Data.
func Compose(global string, parts map[string]Saved) (json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(parts))
	for key, s := range parts {
		raw, err := Extract(s.Doc, global)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		meta, err := ParseEnvelope(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		if meta.Kind != s.Kind || meta.Version != s.Version {
			return nil, fmt.Errorf("%s: expected kind %q version %d, got kind %q version %d", key, s.Kind, s.Version, meta.Kind, meta.Version)
		}
		out[key] = raw
	}
	return json.Marshal(out)
}
