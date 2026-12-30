package api

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Markdown colour attributes", func() {
	It("preserves Tailwind theme apostrophes in MDX source", func() {
		value := Text{}.Append("Alert", "text-[var(--x,theme('colors.red.500'))]")
		Expect(RenderMarkdown(value, MarkdownOptions{Dialect: DialectMDX})).To(Equal(
			`<span className="text-[var(--x,theme('colors.red.500'))]">Alert</span>`))
	})

	It("escapes ampersands and double quotes in both span attributes", func() {
		value := Text{}.Append("Alert", `text-[var("--x&y")]`)
		Expect(RenderMarkdown(value, MarkdownOptions{Dialect: DialectMDX})).To(Equal(
			`<span className="text-[var(&#34;--x&amp;y&#34;)]">Alert</span>`))
		Expect(value.Markdown()).To(Equal(
			`<span style="color: var(&#34;--x&amp;y&#34;)">Alert</span>`))
	})
})
