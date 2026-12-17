package api

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Markdown platforms", func() {
	It("omits empty badges without producing a thematic break", func() {
		opts := MarkdownOptions{Platform: MarkdownPlatformGitHub}
		Expect(RenderMarkdown(LabelBadge{}, opts)).To(BeEmpty())
		Expect(RenderMarkdown(Badge(""), opts)).To(BeEmpty())
	})
	It("keeps alerts and progress readable across platforms", func() {
		o := MarkdownOptions{Platform: MarkdownPlatformGitHub}
		Expect(o.Progress(75)).To(ContainSubstring(`\rule{60pt}{8pt}`))
		Expect(o.Alert("tip", Text{Content: "Check logs"})).To(Equal("> [!TIP]\n> Check logs"))
		o.Platform = MarkdownPlatformAzureDevOps
		Expect(o.Progress(75)).To(Equal("████████░░ 75%"))
		Expect(o.Alert("tip", Text{Content: "Check logs"})).To(Equal("> <span style=\"color: #15803d\">**Tip**</span>\n> Check logs"))
	})
	It("renders styled children without GitHub CSS", func() {
		label := Badge("Verified", "bg-green-100 text-green-700")
		opts := MarkdownOptions{Platform: MarkdownPlatformGitHub}
		Expect(RenderMarkdown(label, opts)).To(Equal("**Verified**"))
		Expect(RenderMarkdown(Text{Content: "ok", Style: "text-red-500"}, opts)).NotTo(ContainSubstring("style="))
		opts.Platform = MarkdownPlatformAzureDevOps
		Expect(RenderMarkdown(label, opts)).To(ContainSubstring("background-color:"))
		opts.NoColor = true
		Expect(RenderMarkdown(label, opts)).NotTo(ContainSubstring("color:"))
	})
})
