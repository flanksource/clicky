package api

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Azure DevOps keeps inline CSS and prints LaTeX text macros as source, so
// every colour there is CSS.
var _ = Describe("Markdown for Azure DevOps", func() {
	shields := MarkdownOptions{Platform: MarkdownPlatformAzureDevOps, Shields: true}
	segment := func(background, color, content string) string {
		return `<span style="background-color: ` + background + `; color: ` + color + `; padding-top: 3px; padding-bottom: 3px; padding-left: 6px; padding-right: 6px; font-family: Verdana, sans-serif; font-size: 11px; white-space: nowrap">` + content + `</span>`
	}

	DescribeTable("draws badges like shields.io's flat-square style",
		func(badge Textable, expected string) {
			Expect(RenderMarkdown(badge, azureDevOps)).To(Equal(expected))
		},
		Entry("status", Status{Label: "Passed", Tone: ToneSuccess}, segment("#15803d", "#ffffff", "✓ Passed")),
		Entry("soft colours", Badge("stable", "bg-green-100 text-green-800"), segment("#166534", "#ffffff", "stable")),
		Entry("solid colours", Badge("down", "bg-red-600 text-white"), segment("#dc2626", "#ffffff", "down")),
		Entry("light colours", Badge("plain"), segment("#e5e7eb", "#333333", "plain")),
		Entry("label and value", LabelBadge{Label: "env", Value: "prod", Color: "bg-blue-100", TextColor: "text-blue-800"},
			segment("#555555", "#ffffff", "env")+segment("#1e40af", "#ffffff", "prod")),
		Entry("value alone", LabelBadge{Value: "prod", TextColor: "text-blue-800"}, segment("#1e40af", "#ffffff", "prod")),
		Entry("Markdown and HTML in the label", Badge("a_b *c* <i>", "text-blue-800"), segment("#1e40af", "#ffffff", `a\_b \*c\* \<i\>`)),
		Entry("empty badge", Badge(""), ""),
		Entry("empty label badge", LabelBadge{}, ""),
	)

	It("puts an icon in the badge's text colour inside it when images are on", func() {
		Expect(RenderMarkdown(Status{Label: "Passed", Tone: ToneSuccess}, shields)).To(Equal(
			segment("#15803d", "#ffffff", "![✓](https://api.iconify.design/lucide/circle-check.svg?color=%23ffffff =12x12) Passed")))
		Expect(RenderMarkdown(LabelBadge{Label: "status", Value: "ok", Color: "bg-green-100", TextColor: "text-green-700", Icon: "mdi:check-circle"}, shields)).To(Equal(
			segment("#555555", "#ffffff", "![](https://api.iconify.design/mdi/check-circle.svg?color=%23ffffff =12x12) status") + segment("#15803d", "#ffffff", "ok")))
		Expect(RenderMarkdown(LabelBadge{Value: "ok", Color: "bg-green-100", Icon: "mdi:check"}, shields)).To(ContainSubstring("check.svg?color=%23333333 "))
		Expect(RenderMarkdown(ChangeAdded, shields)).To(ContainSubstring("lucide/circle-plus.svg"))
	})

	It("draws a status's own icon, and keeps a custom symbol that has none", func() {
		Expect(RenderMarkdown(Status{Label: "Live", Icon: "lucide:rocket"}, shields)).To(ContainSubstring("lucide/rocket.svg"))
		Expect(RenderMarkdown(Status{Label: "Live", Symbol: "🚀"}, shields)).To(SatisfyAll(ContainSubstring("🚀 Live"), Not(ContainSubstring("iconify"))))
	})

	It("draws a solid status bar, since colour tells its parts apart", func() {
		bar := StatusBar{Segments: []StatusSegment{{"passed", 4, ToneSuccess}, {"failed", 1, ToneDanger}}}
		Expect(RenderMarkdown(bar, azureDevOps)).To(Equal(`<span style="color: #15803d">████████</span><span style="color: #b91c1c">██</span> 4 passed · 1 failed`))
		Expect(RenderMarkdown(bar, MarkdownOptions{Platform: MarkdownPlatformAzureDevOps, NoColor: true})).To(Equal("████████▒▒ 4 passed · 1 failed"))
	})

	DescribeTable("colours callout labels, with an icon when images are on",
		func(severity Severity, icon, hex, label string) {
			callout := Admonition{Severity: severity, Body: Text{Content: "x"}}
			colored := `<span style="color: #` + hex + `">**` + label + "**</span>\n> x"
			Expect(RenderMarkdown(callout, azureDevOps)).To(Equal("> " + colored))
			Expect(RenderMarkdown(callout, shields)).To(SatisfyAll(HavePrefix("> !["),
				HaveSuffix("](https://api.iconify.design/lucide/"+icon+".svg?color=%23"+hex+" =16x16) "+colored)))
			Expect(RenderMarkdown(callout, MarkdownOptions{Platform: MarkdownPlatformAzureDevOps, NoColor: true})).To(Equal("> **" + label + "**\n> x"))
		},
		Entry("note", SeverityNote, "info", "1d4ed8", "Note"),
		Entry("tip", SeverityTip, "lightbulb", "15803d", "Tip"),
		Entry("warning", SeverityWarning, "triangle-alert", "a16207", "Warning"),
		Entry("danger", SeverityDanger, "octagon-alert", "b91c1c", "Caution"),
	)

	It("leaves GitHub's native alerts and Slack alone", func() {
		tip := Admonition{Severity: SeverityTip, Body: Text{Content: "x"}}
		Expect(RenderMarkdown(tip, MarkdownOptions{Platform: MarkdownPlatformGitHub, Shields: true})).To(Equal("> [!TIP]\n> x"))
		Expect(MarkdownOptions{Dialect: DialectSlack, Shields: true}.Alert("tip", Text{Content: "x"})).To(Equal("> *Tip*\n> x"))
	})
})
