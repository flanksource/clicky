package api

import (
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var (
	gitHub      = MarkdownOptions{Platform: MarkdownPlatformGitHub}
	azureDevOps = MarkdownOptions{Platform: MarkdownPlatformAzureDevOps}
	slack       = MarkdownOptions{Dialect: DialectSlack}
)

type htmlOnly struct{ markup string }

func (h htmlOnly) String() string   { return "" }
func (h htmlOnly) ANSI() string     { return "" }
func (h htmlOnly) HTML() string     { return h.markup }
func (h htmlOnly) Markdown() string { return "" }

var _ = Describe("Status", func() {
	verified := Status{Label: "Verified", Tone: ToneSuccess}

	It("keeps its symbol where GitHub drops the colour", func() {
		Expect(RenderMarkdown(verified, gitHub)).To(Equal("**✓ Verified**"))
		Expect(RenderMarkdown(verified, azureDevOps)).To(SatisfyAll(ContainSubstring("background-color:"), ContainSubstring("✓ Verified")))
		Expect(RenderMarkdown(verified, slack)).To(Equal("✓ Verified"))
		Expect(verified.String()).To(Equal("✓ Verified"))
		Expect(verified.HTML()).To(SatisfyAll(ContainSubstring("badge"), ContainSubstring("✓ Verified")))
		Expect(verified.ANSI()).To(SatisfyAll(ContainSubstring("\x1b["), ContainSubstring("✓ Verified")))
	})

	It("renders nothing without a label", func() {
		for _, empty := range []Textable{Status{Tone: ToneDanger}, ChangeStatus("")} {
			Expect([]string{empty.String(), empty.ANSI(), empty.HTML(), empty.Markdown(), RenderMarkdown(empty, gitHub)}).To(HaveEach(BeEmpty()))
		}
	})

	It("rejects tones and change statuses it does not know", func() {
		Expect(func() { _ = Status{Label: "x", Tone: "purple"}.String() }).To(PanicWith(ContainSubstring(`unknown tone "purple"`)))
		Expect(func() { _ = ChangeStatus("modified").String() }).To(PanicWith(ContainSubstring(`unknown change status "modified"`)))
	})
})

var _ = Describe("StatusBar", func() {
	tests := StatusBar{Segments: []StatusSegment{{"passed", 24, ToneSuccess}, {"skipped", 0, ToneNeutral}, {"failed", 6, ToneDanger}}}

	It("draws a stacked colour bar on GitHub and a text bar elsewhere", func() {
		Expect(RenderMarkdown(tests, gitHub)).To(Equal(`$\color{#15803d}\rule{64pt}{8pt}\color{#b91c1c}\rule{16pt}{8pt}$ 24 passed · 6 failed`))
		Expect(tests.String()).To(Equal("████████▒▒ 24 passed · 6 failed"))
		Expect(RenderMarkdown(tests, azureDevOps)).To(SatisfyAll(ContainSubstring("████████</span>"), ContainSubstring("24 passed · 6 failed"), Not(ContainSubstring(`\rule`))))
		Expect(RenderMarkdown(tests, MarkdownOptions{Platform: MarkdownPlatformGitHub, NoColor: true})).To(Equal(tests.String()))
	})

	It("draws plain text inside a link, where LaTeX does not render", func() {
			linked := Link{Href: "https://example.test/tests", Content: Text{}.Add(tests)}
			Expect(RenderMarkdown(linked, gitHub)).To(SatisfyAll(
				HavePrefix("[████████"), ContainSubstring("24 passed · 6 failed"), HaveSuffix("](https://example.test/tests)"), Not(ContainSubstring("$")),
			))
		})

		DescribeTable("shares the cells so every segment stays visible",
		func(expected []int, counts ...int) {
			segments := make([]StatusSegment, len(counts))
			for i, count := range counts {
				segments[i].Count = count
			}
			Expect(statusBarWidths(segments, 10)).To(Equal(expected))
		},
		Entry("one segment fills the bar", []int{10}, 3),
		Entry("a tiny share keeps one cell", []int{9, 1}, 999, 1),
		Entry("rounding down is absorbed", []int{4, 3, 3}, 1, 1, 1),
		Entry("rounding up is absorbed", []int{8, 1, 1}, 1000, 1, 1),
		Entry("more segments than cells keep one each", []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1),
	)

	It("renders nothing without counts and rejects negative ones", func() {
		Expect(RenderMarkdown(StatusBar{Segments: []StatusSegment{{Label: "passed"}}}, gitHub)).To(BeEmpty())
		Expect(func() { _ = StatusBar{Segments: []StatusSegment{{Label: "x", Count: -1}}}.String() }).To(Panic())
	})
})

var _ = Describe("Change primitives", func() {
	It("counts files and lines, leaving out zeros", func() {
		Expect(DiffStat{Files: 3, Added: 12, Removed: 3, Modified: 4}.String()).To(Equal("3 files +12 −3 ~4"))
		Expect(DiffStat{Files: 1, Removed: 2}.String()).To(Equal("1 file −2"))
		Expect(RenderMarkdown(DiffStat{Added: 12, Modified: 4}, gitHub)).To(Equal(`$\color{#15803d}{\textsf{+12}}$ $\color{#a16207}{\textsf{∼4}}$`))
		Expect(DiffStat{}.HTML()).To(BeEmpty())
	})

	fields := FieldDiff{Rows: []FieldChange{
		{Label: "DueDay", Before: Text{Content: "1"}, After: Text{Content: "15"}},
		{Label: "Mode", After: Text{Content: "a|b"}, Note: "new"},
	}}

	It("renders changed values as a table", func() {
		Expect(RenderMarkdown(fields, gitHub)).To(Equal(strings.Join([]string{
			"| Value | Before | After |",
			"| --- | --- | --- |",
			"| DueDay | 1 | 15 |",
			`| Mode | — | a\|b (new) |`,
		}, "\n")))
		for _, output := range []string{fields.String(), fields.ANSI(), fields.HTML()} {
			Expect(output).To(SatisfyAll(ContainSubstring("DueDay"), ContainSubstring("15"), ContainSubstring("—")))
		}
	})

	It("renders changed values inline", func() {
		inline := fields
		inline.Inline = true
		Expect(RenderMarkdown(inline, gitHub)).To(Equal("- **DueDay** ~~1~~ → 15\n- **Mode** — → a|b (new)"))
		Expect(inline.String()).To(Equal("DueDay 1 → 15\nMode — → a|b (new)"))
	})

	It("keeps a value that only renders in the target format", func() {
			icon := htmlOnly{markup: `<i class="icon"></i>`}
			diff := FieldDiff{Rows: []FieldChange{{Label: "Status", After: icon}}}
			Expect(diff.HTML()).To(ContainSubstring(`<i class="icon"></i>`))
			Expect(diff.HTML()).To(ContainSubstring(`<td class="border border-gray-300 px-3 py-2"><i class="icon"></i></td>`))
			Expect(diff.String()).To(ContainSubstring("—"))
		})

		commit := CommitRef{
		SHA: "a1b2c3d4e5f6", URL: "https://example.test/c/a1b2c3d4e5f6", Subject: "Move due day", Author: "Alex",
		Date: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC), PullRequest: 12, PullRequestURL: "https://example.test/pull/12",
	}

	It("cites a commit in full and by its short SHA", func() {
		Expect(RenderMarkdown(commit, gitHub)).To(Equal("[a1b2c3d](https://example.test/c/a1b2c3d4e5f6) Move due day ([\\#12](https://example.test/pull/12)) · Alex · 2026-12-16"))
		Expect(commit.PrettyShort().Markdown()).To(Equal("[a1b2c3d](https://example.test/c/a1b2c3d4e5f6)"))
		Expect(CommitRef{SHA: "abc"}.String()).To(Equal("abc"))
	})

	const lines = `$\color{#15803d}{\textsf{+12}}$ $\color{#b91c1c}{\textsf{−3}}$`
	entry := ChangeEntry{
		Name: "AnnualFee", Title: Text{Content: "Annual fee follows the billing date"}, Status: ChangeAdded, Lines: DiffStat{Added: 12, Removed: 3},
		Description: Text{Content: "The fee is charged on the first bill."},
		Fields:      FieldDiff{Rows: []FieldChange{{Label: "DueDay", Before: Text{Content: "1"}, After: Text{Content: "15"}}}},
		Affects:     []Textable{InlineCode("Standard"), InlineCode("Premium")},
		Commits:     []CommitRef{commit},
	}

	It("renders a full change as Markdown blocks", func() {
		Expect(RenderMarkdown(entry, gitHub)).To(Equal(strings.Join([]string{
			"### `AnnualFee` Annual fee follows the billing date · **\\+ Added** · " + lines,
			"The fee is charged on the first bill.",
			"| Value | Before | After |\n| --- | --- | --- |\n| DueDay | 1 | 15 |",
			"Affects `Standard`, `Premium` · Commits [a1b2c3d](https://example.test/c/a1b2c3d4e5f6)",
		}, "\n\n")))
		Expect(entry.HTML()).To(SatisfyAll(ContainSubstring("<h3>"), ContainSubstring("<code>AnnualFee</code>"), ContainSubstring("<table")))
		Expect(entry.String()).To(HavePrefix("AnnualFee Annual fee follows the billing date · + Added · +12 −3\nThe fee"))
	})

	It("keeps a brief change to one line", func() {
		brief := entry
		brief.Brief, brief.URL = true, "https://example.test/fee"
		Expect(RenderMarkdown(brief, gitHub)).To(Equal("[`AnnualFee`](https://example.test/fee) Annual fee follows the billing date · **\\+ Added** · " + lines + " — The fee is charged on the first bill."))
	})

	It("leaves out the parts a change does not have", func() {
		Expect(RenderMarkdown(ChangeEntry{Title: Text{Content: "Cleanup"}, Level: 4}, gitHub)).To(Equal("#### Cleanup"))
	})
})

var _ = Describe("Existing primitives on a Markdown platform", func() {
	It("renders a tree as a nested list", func() {
		tree := TextTree{Node: Text{Content: "services"}, Children: []TextTree{
			{Node: Text{Content: "api"}, Children: []TextTree{{Node: Text{Content: "routes"}}}},
			{Node: Text{Content: "worker"}},
		}}
		Expect(RenderMarkdown(tree, gitHub)).To(Equal("- services\n  - api\n    - routes\n  - worker"))
		Expect(RenderMarkdown(TextTree{Children: tree.Children}, gitHub)).To(HavePrefix("- api\n  - routes\n- worker"))
		Expect(RenderMarkdown(tree, MarkdownOptions{})).To(Equal(tree.Markdown()))
	})

	It("renders a command link without CSS on GitHub", func() {
		Expect(RenderMarkdown(NewLinkCommand("demo").AddText("Run", "text-purple-600"), gitHub)).To(Equal(`$\color{#9333ea}{\textsf{Run}}$`))
	})

	It("keeps the detail heading of a multi-line cell on one line", func() {
		table := TextTable{
			Headers: TextList{Text{Content: "Note"}}, FieldNames: []string{"note"},
			Rows:      []TableRow{{"note": NewTypedValue(Text{Content: "first\nsecond"})}},
			RowDetail: []Textable{Text{Content: "detail"}},
		}
		Expect(RenderMarkdown(table, gitHub)).To(ContainSubstring("#### ¹ first second <a id="))
	})
})

var _ = Describe("Admonition on a Markdown platform", func() {
	warning := Admonition{Severity: SeverityWarning, Title: Text{Content: "Check the date"}, Body: Text{Content: "It moved."}}

	It("renders a native callout", func() {
		Expect(RenderMarkdown(warning, gitHub)).To(Equal("> [!WARNING]\n> **Check the date**\n>\n> It moved."))
		Expect(RenderMarkdown(warning, azureDevOps)).To(Equal("> <span style=\"color: #a16207\">**Warning**</span>\n> **Check the date**\n>\n> It moved."))
		Expect(warning.Markdown()).To(HavePrefix("!!! warning Check the date"))
	})

	DescribeTable("maps each severity to a GitHub alert",
		func(severity Severity, alert string) {
			Expect(RenderMarkdown(Admonition{Severity: severity, Body: Text{Content: "x"}}, gitHub)).To(Equal("> [!" + alert + "]\n> x"))
		},
		Entry("note", SeverityNote, "NOTE"),
		Entry("info", SeverityInfo, "NOTE"),
		Entry("tip", SeverityTip, "TIP"),
		Entry("warning", SeverityWarning, "WARNING"),
		Entry("danger", SeverityDanger, "CAUTION"),
	)
})
