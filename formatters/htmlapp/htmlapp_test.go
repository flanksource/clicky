package htmlapp_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/formatters/htmlapp"
)

func TestHTMLApp(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "htmlapp Suite")
}

func base() htmlapp.Options {
	return htmlapp.Options{
		Title:  "Report <1>",
		Global: "__REPORT__",
		JS:     []byte(`console.log("app")`),
		CSS:    []byte(`body{margin:0}`),
		Data:   map[string]string{"note": "</script><script>alert(1)</script>\u2028&"},
	}
}

var _ = Describe("Render", func() {
	It("embeds assets, the assignment and an escaped title", func() {
		doc, err := htmlapp.Render(base())
		Expect(err).NotTo(HaveOccurred())
		s := string(doc)
		Expect(s).To(ContainSubstring("<title>Report &lt;1&gt;</title>"))
		Expect(s).To(ContainSubstring("<style>body{margin:0}</style>"))
		Expect(s).To(ContainSubstring(`<script>window.__REPORT__ = JSON.parse("{`))
		Expect(s).To(ContainSubstring(`<script type="module" id="module">console.log("app")</script>`))
		Expect(s).To(ContainSubstring("Unable to load"))
		Expect(s).NotTo(ContainSubstring("importmap"))
		Expect(bytes.Count(doc, []byte("</script"))).To(Equal(2))
	})

	It("emits a validated import map before the app", func() {
		o := base()
		o.ImportMap = json.RawMessage(` { "imports": {"react": "https://esm.sh/react"} } `)
		doc, err := htmlapp.Render(o)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(doc)).To(ContainSubstring(`<script type="importmap">{"imports":{"react":"https://esm.sh/react"}}</script>`))
	})

	It("rejects invalid inputs", func() {
		for name, mutate := range map[string]func(*htmlapp.Options){
			"empty global":      func(o *htmlapp.Options) { o.Global = "" },
			"bad global":        func(o *htmlapp.Options) { o.Global = "a;alert(1)" },
			"empty js":          func(o *htmlapp.Options) { o.JS = nil },
			"double escape":     func(o *htmlapp.Options) { o.JS = []byte(`const s = "<!--<script>";`) },
			"script in js":      func(o *htmlapp.Options) { o.JS = []byte("x='</SCRIPT>'") },
			"style in css":      func(o *htmlapp.Options) { o.CSS = []byte("</style>") },
			"bad import map":    func(o *htmlapp.Options) { o.ImportMap = json.RawMessage(`{`) },
			"null import map":   func(o *htmlapp.Options) { o.ImportMap = json.RawMessage("null") },
			"non-object import": func(o *htmlapp.Options) { o.ImportMap = json.RawMessage(`[1]`) },
			"unmarshalable":     func(o *htmlapp.Options) { o.Data = make(chan int) },
		} {
			o := base()
			mutate(&o)
			_, err := htmlapp.Render(o)
			Expect(err).To(HaveOccurred(), name)
		}
	})
})

var _ = Describe("Extract", func() {
	It("round-trips data without evaluating JS", func() {
		o := base()
		doc, err := htmlapp.Render(o)
		Expect(err).NotTo(HaveOccurred())
		raw, err := htmlapp.Extract(doc, "__REPORT__")
		Expect(err).NotTo(HaveOccurred())
		var got map[string]string
		Expect(json.Unmarshal(raw, &got)).To(Succeed())
		Expect(got).To(Equal(o.Data))
	})

	It("ignores assignment-like text in CSS and the import map", func() {
		o := base()
		o.Data = map[string]int{"real": 1}
		o.CSS = []byte(`/* <script>window.__REPORT__ = JSON.parse("{\"fake\":9}"); */`)
		o.ImportMap = json.RawMessage(`{"imports":{"<script>window.__REPORT__ = ":"x"}}`)
		doc, err := htmlapp.Render(o)
		Expect(err).NotTo(HaveOccurred())
		raw, err := htmlapp.Extract(doc, "__REPORT__")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(Equal(`{"real":1}`))
	})

	It("keeps __proto__ as JSON data", func() {
		o := base()
		o.Data = json.RawMessage(`{"__proto__":{"admin":true}}`)
		doc, err := htmlapp.Render(o)
		Expect(err).NotTo(HaveOccurred())
		raw, err := htmlapp.Extract(doc, "__REPORT__")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(Equal(`{"__proto__":{"admin":true}}`))
	})

	It("fails on missing assignment or bad global", func() {
		doc, _ := htmlapp.Render(base())
		_, err := htmlapp.Extract(doc, "__OTHER__")
		Expect(err).To(HaveOccurred())
		_, err = htmlapp.Extract(doc, "bad name")
		Expect(err).To(HaveOccurred())
		_, err = htmlapp.Extract([]byte("<html>"), "__REPORT__")
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("versioned payloads", func() {
	It("builds an envelope with a derived revision and parses it back", func() {
		env, err := htmlapp.NewEnvelope(1, "specs", "", map[string]any{"reports": []int{1}})
		Expect(err).NotTo(HaveOccurred())
		raw, err := json.Marshal(env)
		Expect(err).NotTo(HaveOccurred())
		meta, err := htmlapp.ParseEnvelope(raw)
		Expect(err).NotTo(HaveOccurred())
		Expect(meta.Version).To(Equal(1))
		Expect(meta.Kind).To(Equal("specs"))
		Expect(meta.Revision).To(HaveLen(64))
		again, _ := htmlapp.NewEnvelope(1, "specs", "", map[string]any{"reports": []int{1}})
		Expect(again["revision"]).To(Equal(env["revision"]))
	})

	It("rejects reserved field names and incomplete envelopes", func() {
		_, err := htmlapp.NewEnvelope(1, "k", "", map[string]any{"kind": 1})
		Expect(err).To(HaveOccurred())
		_, err = htmlapp.NewEnvelope(0, "k", "", nil)
		Expect(err).To(HaveOccurred())
		_, err = htmlapp.ParseEnvelope(json.RawMessage(`{"version":1,"kind":"","revision":"x"}`))
		Expect(err).To(HaveOccurred())
	})

	It("treats only exact lowercase keys as metadata", func() {
		env, err := htmlapp.NewEnvelope(1, "sales", "r", map[string]any{"Version": "v1"})
		Expect(err).NotTo(HaveOccurred())
		raw, _ := json.Marshal(env)
		meta, err := htmlapp.ParseEnvelope(raw)
		Expect(err).NotTo(HaveOccurred())
		Expect(meta).To(Equal(htmlapp.Meta{Version: 1, Kind: "sales", Revision: "r"}))
	})

	It("composes saved reports by key without running their scripts", func() {
		a, _ := htmlapp.NewEnvelope(1, "specs", "r1", map[string]any{"reports": []int{1}})
		b, _ := htmlapp.NewEnvelope(1, "tests", "r2", map[string]any{"scripts": []int{2}})
		da, err := htmlapp.Render(htmlapp.Options{Global: "G", JS: []byte("1"), Data: a})
		Expect(err).NotTo(HaveOccurred())
		db, err := htmlapp.Render(htmlapp.Options{Global: "G", JS: []byte("1"), Data: b})
		Expect(err).NotTo(HaveOccurred())

		combined, err := htmlapp.Compose("G", map[string]htmlapp.Saved{
			"specs":   {Doc: da, Kind: "specs", Version: 1},
			"catalog": {Doc: db, Kind: "tests", Version: 1},
		})
		Expect(err).NotTo(HaveOccurred())
		var got map[string]htmlapp.Meta
		Expect(json.Unmarshal(combined, &got)).To(Succeed())
		Expect(got["specs"].Revision).To(Equal("r1"))
		Expect(got["catalog"].Revision).To(Equal("r2"))

		_, err = htmlapp.Compose("G", map[string]htmlapp.Saved{"specs": {Doc: da, Kind: "tests", Version: 1}})
		Expect(err).To(HaveOccurred())
		_, err = htmlapp.Compose("G", map[string]htmlapp.Saved{"specs": {Doc: da, Kind: "specs", Version: 2}})
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("Zip", func() {
	It("wraps the document in a single named entry", func() {
		doc, _ := htmlapp.Render(base())
		z, err := htmlapp.Zip("report.html", doc)
		Expect(err).NotTo(HaveOccurred())
		r, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
		Expect(err).NotTo(HaveOccurred())
		Expect(r.File).To(HaveLen(1))
		Expect(r.File[0].Name).To(Equal("report.html"))
		Expect(r.File[0].Modified.Year()).To(BeNumerically(">=", 1980))
		f, err := r.File[0].Open()
		Expect(err).NotTo(HaveOccurred())
		defer f.Close()
		body, err := io.ReadAll(f)
		Expect(err).NotTo(HaveOccurred())
		Expect(body).To(Equal(doc))
	})

	It("rejects unsafe names and empty documents", func() {
		for _, n := range []string{"", "../x.html", "a/b.html", `a\b.html`, ".", "C:file.html", "nul\x00.html"} {
			_, err := htmlapp.Zip(n, []byte("x"))
			Expect(err).To(HaveOccurred(), n)
		}
		_, err := htmlapp.Zip("a.html", nil)
		Expect(err).To(HaveOccurred())
	})
})
