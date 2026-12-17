package api

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/api/tailwind"
)

var _ = Describe("Tailwind to LaTeX", func() {
	DescribeTable("converts a style",
		func(classes, text, expected string) {
			latex, ok := tailwind.ParseStyle(classes).Latex(text)
			Expect(ok).To(BeTrue())
			Expect(latex).To(Equal(expected))
		},
		Entry("colour", "text-red-600", "slow", `\color{#dc2626}{\textsf{slow}}`),
		Entry("bold colour", "font-bold text-green-700", "✓ Verified", `\color{#15803d}{\textbf{✓ Verified}}`),
		Entry("italic", "italic", "maybe", `\textit{maybe}`),
		Entry("bold wins over italic", "font-bold italic", "x", `\textbf{x}`),
		Entry("underline", "underline text-blue-600", "link", `\color{#2563eb}{\underline{\textsf{link}}}`),
		Entry("transform", "uppercase", "ok", `\textsf{OK}`),
		Entry("tilde, which is a space in LaTeX", "", "~4", `\textsf{∼4}`),
		Entry("a class without a LaTeX form is ignored", "text-red-600 px-2", "x", `\color{#dc2626}{\textsf{x}}`),
	)

	DescribeTable("refuses what it cannot show faithfully",
		func(classes, text string) {
			_, ok := tailwind.ParseStyle(classes).Latex(text)
			Expect(ok).To(BeFalse())
		},
		Entry("blank text", "text-red-600", "  "),
		Entry("background", "text-white bg-red-600", "x"),
		Entry("strikethrough", "line-through text-red-600", "x"),
		Entry("percent starts a LaTeX comment", "text-red-600", "75%"),
		Entry("underscore", "text-red-600", "due_day"),
		Entry("dollar", "text-red-600", "$5"),
		Entry("backslash", "text-red-600", `a\b`),
		Entry("braces", "text-red-600", "{x}"),
		Entry("Markdown emphasis", "text-red-600", "a*b"),
		Entry("table separator", "text-red-600", "a|b"),
		Entry("HTML", "text-red-600", "<b>"),
		Entry("newline", "text-red-600", "a\nb"),
	)
})

var _ = Describe("coloured text on GitHub", func() {
	red := func(content string) Text { return Text{Content: content, Style: "text-red-600"} }
	const slow = `$\color{#dc2626}{\textsf{slow}}$`

	It("becomes math, with surrounding space outside it", func() {
		Expect(RenderMarkdown(red(" slow "), gitHub)).To(Equal(" " + slow + " "))
		Expect(RenderMarkdown(Text{}.Append("was ").Add(red("slow")).Append(", now fast"), gitHub)).To(Equal("was " + slow + ", now fast"))
	})

	It("stays CSS or plain where math is not needed", func() {
		Expect(RenderMarkdown(red("slow"), azureDevOps)).To(Equal(`<span style="color: #dc2626">slow</span>`))
		Expect(RenderMarkdown(red("slow"), MarkdownOptions{})).To(Equal(`<span style="color: #dc2626">slow</span>`))
		Expect(RenderMarkdown(red("slow"), MarkdownOptions{Platform: MarkdownPlatformGitHub, NoColor: true})).To(Equal("slow"))
	})

	DescribeTable("falls back to ordinary Markdown",
		func(text Textable, expected string) { Expect(RenderMarkdown(text, gitHub)).To(Equal(expected)) },
		Entry("muted text", Text{Content: "note", Style: "text-muted"}, "note"),
		Entry("slate", Text{Content: "note", Style: "text-slate-600"}, "note"),
		Entry("unsafe characters keep their emphasis", Text{Content: "75%", Style: "font-bold text-red-600"}, "**75%**"),
		Entry("long text, which math cannot wrap", red(strings.Repeat("word ", 9)), strings.Repeat("word ", 9)),
		Entry("text touching the next word", Text{}.Add(red("slow")).Append("er"), "slower"),
		Entry("text touching the previous word", Text{}.Append("un").Add(red("slow")), "unslow"),
		Entry("two coloured parts that touch", Text{}.Add(red("a")).Add(red("b")), "ab"),
		Entry("nested text that touches", Text{}.Append("un").Add(Text{}.Add(red("slow")).Append(" x")), "unslow x"),
		Entry("a link label", Link{Href: "https://example.test", Content: red("slow")}, "[slow](https://example.test)"),
	)
})
