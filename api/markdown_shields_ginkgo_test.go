package api

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/api/icons"
)

var _ = Describe("Markdown shields", func() {
	shields := MarkdownOptions{Platform: MarkdownPlatformGitHub, Shields: true}
	azureShields := MarkdownOptions{Platform: MarkdownPlatformAzureDevOps, Shields: true}

	DescribeTable("renders badges as shields.io images",
		func(badge Textable, expected string) { Expect(RenderMarkdown(badge, shields)).To(Equal(expected)) },
		Entry("status", Status{Label: "Passed", Tone: ToneSuccess}, "![✓ Passed](https://img.shields.io/badge/%E2%9C%93%20Passed-15803d.svg?style=flat-square)"),
		Entry("plus sign", ChangeAdded, `![\+ Added](https://img.shields.io/badge/%2B%20Added-15803d.svg?style=flat-square)`),
		Entry("change status", ChangeRemoved, "![− Removed](https://img.shields.io/badge/%E2%88%92%20Removed-b91c1c.svg?style=flat-square)"),
		Entry("badge with only a background", Badge("stable", "bg-green-500"), "![stable](https://img.shields.io/badge/stable-22c55e.svg?style=flat-square)"),
		Entry("solid badge with white text", Badge("down", "bg-red-600 text-white"), "![down](https://img.shields.io/badge/down-dc2626.svg?style=flat-square)"),
		Entry("label and value", LabelBadge{Label: "env", Value: "prod", Color: "bg-blue-100", TextColor: "text-blue-800"}, "![env: prod](https://img.shields.io/badge/env-prod-1e40af.svg?style=flat-square)"),
		Entry("value alone", LabelBadge{Value: "prod"}, "![prod](https://img.shields.io/badge/prod-e5e7eb.svg?style=flat-square)"),
		Entry("reserved characters", Badge("a-b_c / (x) 100% [y]", "text-blue-700"), `![a-b\_c / (x) 100% \[y\]](https://img.shields.io/badge/a--b__c%20%2F%20%28x%29%20100%25%20%5By%5D-1d4ed8.svg?style=flat-square)`),
		Entry("empty badge", Badge(""), ""),
	)

	DescribeTable("renders icons as Iconify images",
		func(icon icons.Icon, expected string) {
			Expect(RenderMarkdown(icon, shields)).To(Equal(expected))
			Expect(RenderMarkdown(&icon, shields)).To(Equal(expected))
		},
		Entry("coloured", icons.Success, `<img src="https://api.iconify.design/ion/checkmark.svg?color=%2322c55e" alt="✓" width="16" height="16">`),
		Entry("named colour", icons.Warning, `<img src="https://api.iconify.design/ion/warning.svg?color=%23f59e0b" alt="⚠️" width="16" height="16">`),
		Entry("without a colour", icons.Icon{Unicode: "x", Iconify: "lucide:circle-x"}, `<img src="https://api.iconify.design/lucide/circle-x.svg?color=%236b7280" alt="x" width="16" height="16">`),
		Entry("animated", icons.Loading, `<img src="https://api.iconify.design/svg-spinners/180-ring.svg?color=%233b82f6" alt="⟳" width="16" height="16">`),
		Entry("without an Iconify name", icons.Icon{Unicode: "x"}, "x"),
	)

	It("works inside links, tables and text", func() {
		Expect(RenderMarkdown(Link{Href: "https://example.test/run", Content: Text{}.Add(Status{Label: "Failed", Tone: ToneDanger})}, shields)).To(Equal(
			"[![✗ Failed](https://img.shields.io/badge/%E2%9C%97%20Failed-b91c1c.svg?style=flat-square)](https://example.test/run)"))
		table := TextTable{Headers: TextList{Text{Content: "Status"}}, FieldNames: []string{"status"}, Rows: []TableRow{{"status": NewTypedValue(icons.Error)}}}
		Expect(RenderMarkdown(table, shields)).To(ContainSubstring(`| <img src="https://api.iconify.design/ion/close.svg?color=%23ef4444" alt="✗" width="16" height="16"> |`))
	})

	It("loads nothing external unless asked, and never without colour", func() {
		value := Text{}.Add(icons.Success).Append(" ").Add(Status{Label: "Passed", Tone: ToneSuccess}).Append(" ").Add(LabelBadge{Label: "env", Value: "prod"})
		plain := shields
		plain.NoColor = true
		for _, options := range []MarkdownOptions{{}, gitHub, azureDevOps, plain, {Shields: true}, {Shields: true, Dialect: DialectSlack}, {Shields: true, Dialect: DialectMDX}} {
			Expect(RenderMarkdown(value, options)).NotTo(ContainSubstring("https://"))
		}
	})

	It("uses the Azure DevOps image size syntax for icons", func() {
		Expect(RenderMarkdown(icons.Success, azureShields)).To(Equal("![✓](https://api.iconify.design/ion/checkmark.svg?color=%2322c55e =16x16)"))
	})
})
