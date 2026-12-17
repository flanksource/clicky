package main

import (
	"time"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/api/icons"
)

// MarkdownOptions for the markdown kitchen sink.
type MarkdownOptions struct{}

// showMarkdown puts every render primitive in one document, so a change to a
// Markdown renderer can be checked in one paste: --format markdown, gfm or
// gfm-azure-devops.
func showMarkdown(_ MarkdownOptions) (any, error) {
	document := markdownBlocks(clicky.Heading(1, clicky.Text("Markdown kitchen sink")),
		clicky.Text("Every Clicky render primitive in one document."))
	for _, section := range []struct {
		title  string
		blocks []api.Textable
	}{
		{"Text", markdownText()},
		{"Lists", markdownLists()},
		{"Badges and status", markdownStatus()},
		{"Icons and badges in a table", markdownIconTable()},
		{"Callouts", markdownCallouts()},
		{"Code", markdownCode()},
		{"Tables", markdownTables()},
		{"Trees and collapsed sections", markdownNested()},
		{"Change log", markdownChangeLog()},
		{"Quotes and footnotes", markdownNotes()},
	} {
		document = document.NewLine().NewLine().
			Add(markdownBlocks(append([]api.Textable{clicky.Heading(2, clicky.Text(section.title))}, section.blocks...)...))
	}
	return document, nil
}

// markdownBlocks separates blocks with a blank line, which Markdown needs
// between a heading, paragraph, table or list.
func markdownBlocks(blocks ...api.Textable) api.Text {
	text := api.Text{}
	for i, block := range blocks {
		if i > 0 {
			text = text.NewLine().NewLine()
		}
		text = text.Add(block)
	}
	return text
}

func markdownText() []api.Textable {
	return []api.Textable{
		clicky.Text("").Append("Bold", "font-bold").Append(", ").Append("italic", "italic").Append(", ").
			Append("struck out", "line-through").Append(", ").Append("uppercase", "uppercase").Append(", ").
			Append("red", "text-red-600").Append(" and ").Append("bold blue", "font-bold text-blue-600").Append("."),
		clicky.Text("").Append("Inline code ").Add(api.InlineCode("a|b `c`")).Append(" and escaped characters: *not bold* <b>not HTML</b> #1 [not a link]"),
		clicky.Text("").Append("Icons ").Add(icons.Success).Append(" ").Add(icons.Warning).Append(" ").Add(icons.Error).
			Append(", an avatar ").Add(clicky.Avatar("Alex", "https://avatars.githubusercontent.com/u/9919")).Append(" and a date ").Add(api.HumanDate(markdownDate, time.DateOnly)),
		createDocLinks(),
		clicky.ButtonGroup(clicky.Button("View docs", "https://docs.flanksource.com"), clicky.Button("Report issue", "https://github.com/flanksource/clicky/issues")),
		clicky.Comment("a comment, hidden when the Markdown is rendered"),
		api.ANSIText{Content: "\x1b[32mcaptured terminal text\x1b[0m"},
		clicky.HTMLElement("kbd", "Ctrl+C"),
	}
}

func markdownLists() []api.Textable {
	items := []api.Textable{clicky.Text("First"), clicky.Text("Second", "font-bold"), clicky.Text("Third")}
	return []api.Textable{
		clicky.List(items...),
		api.List{Items: items, Ordered: true},
		api.List{Items: items, MaxInline: 3},
		clicky.KeyValue("Region", "us-east-1"),
		clicky.Map(map[string]string{"host": "db.example.com", "port": "5432"}),
		clicky.Map(map[string]string{"host": "db.example.com", "port": "5432", "database": "production", "ssl": "required"}),
	}
}

func markdownStatus() []api.Textable {
	tones := api.Text{}
	for _, status := range []api.Status{
		{Label: "Verified", Tone: api.ToneSuccess}, {Label: "Slow", Tone: api.ToneWarning}, {Label: "Failed", Tone: api.ToneDanger},
		{Label: "Queued", Tone: api.ToneInfo}, {Label: "Skipped"}, {Label: "Deploying", Tone: api.ToneInfo, Symbol: "🚀"},
	} {
		tones = tones.Add(status).Append(" ")
	}
	return []api.Textable{
		tones,
		clicky.Text("").Add(clicky.Badge("stable", "bg-green-100 text-green-800")).Append(" ").Add(clicky.Badge("amd64", "bg-purple-100 text-purple-800")),
		createLabelBadges(),
		api.StatusBar{Segments: []api.StatusSegment{
			{Label: "passed", Count: 24, Tone: api.ToneSuccess}, {Label: "warned", Count: 3, Tone: api.ToneWarning},
			{Label: "failed", Count: 2, Tone: api.ToneDanger}, {Label: "skipped", Count: 5}, {Label: "error", Tone: api.ToneDanger},
		}},
	}
}

// markdownIconTable is the case for --markdown-shields: icons and badges as images
// where GitHub shows no CSS.
func markdownIconTable() []api.Textable {
	table := clicky.Table("Status", "Requirement", "Coverage", "Result")
	table.FieldNames = []string{"status", "requirement", "coverage", "result"}
	for _, row := range []struct {
		icon                  icons.Icon
		requirement, coverage string
		result                api.Status
	}{
		{icons.Icon{Unicode: "✓", Iconify: "lucide:circle-check", Style: "text-green-600"}, "Authentication", "100%", api.Status{Label: "Passed", Tone: api.ToneSuccess}},
		{icons.Icon{Unicode: "✗", Iconify: "lucide:circle-x", Style: "text-red-600"}, "Authorization", "42%", api.Status{Label: "Failed", Tone: api.ToneDanger}},
		{icons.Icon{Unicode: "⚠", Iconify: "lucide:triangle-alert", Style: "text-amber-500"}, "Session", "75%", api.Status{Label: "Partial", Tone: api.ToneWarning}},
		{icons.Loading, "Audit", "—", api.Status{Label: "Running", Tone: api.ToneInfo}},
	} {
		table.Rows = append(table.Rows, api.TableRow{
			"status": api.NewTypedValue(row.icon), "requirement": api.NewTypedValue(row.requirement),
			"coverage": api.NewTypedValue(row.coverage), "result": api.NewTypedValue(row.result),
		})
	}
	return []api.Textable{table, clicky.Text("").Add(icons.Processing).Append(" Deploying to staging")}
}

func markdownCallouts() []api.Textable {
	body := clicky.Text("").Append("Run the ").Append("billing cycle", "font-bold").Append(" on staging first.")
	blocks := []api.Textable{}
	for _, severity := range []api.Severity{api.SeverityNote, api.SeverityInfo, api.SeverityTip, api.SeverityWarning, api.SeverityDanger} {
		blocks = append(blocks, clicky.Admonition(severity, clicky.Text("Before merging"), body))
	}
	return append(blocks, clicky.Admonition(api.SeverityTip, nil, clicky.Text("A callout without a title.")))
}

func markdownCode() []api.Textable {
	return []api.Textable{
		clicky.CodeBlock("sql", "SELECT name, COUNT(*)\nFROM users\nGROUP BY name;"),
		clicky.CodeBlock("markdown", "A fence inside a fence:\n```go\nfmt.Println()\n```"),
		clicky.Diff("replicas: 1\nimage: app:v1\n", "replicas: 3\nimage: app:v1\n", "a/deploy.yaml", "b/deploy.yaml"),
		createSampleStackTrace(),
	}
}

func markdownTables() []api.Textable {
	return []api.Textable{
		api.NewTableFrom([]markdownCheck{
			{"unit", api.Status{Label: "Passed", Tone: api.ToneSuccess}, "covers a|b", nil},
			{"lint", api.Status{Label: "Failed", Tone: api.ToneDanger}, "first line\nsecond line", clicky.CodeBlock("text", "api/change.go:12: unused variable")},
		}),
		api.NewEmptyTable(markdownCheck{}.Columns()),
	}
}

type markdownCheck struct {
	Name   string
	Status api.Status
	Notes  string
	Detail api.Textable
}

func (markdownCheck) Columns() []api.ColumnDef {
	return []api.ColumnDef{
		api.Column("name").Label("Check").Style("font-semibold").Build(),
		api.Column("status").Label("Status").Build(),
		api.Column("notes").Label("Notes").Build(),
	}
}

func (c markdownCheck) Row() map[string]any {
	return map[string]any{"name": c.Name, "status": c.Status, "notes": c.Notes}
}

func (c markdownCheck) RowDetail() api.Textable { return c.Detail }

func markdownNested() []api.Textable {
	return []api.Textable{
		clicky.Tree(clicky.Text("services"),
			clicky.Tree(clicky.Text("api"), clicky.Tree(clicky.Text("handlers")), clicky.Tree(clicky.Text("routes"))),
			clicky.Tree(clicky.Text("worker"))),
		clicky.Collapsed("Passed checks (1)", api.NewTableFrom([]markdownCheck{{"types", api.Status{Label: "Passed", Tone: api.ToneSuccess}, "", nil}})),
		clicky.Collapsed("Log", clicky.CodeBlock("text", "connection refused\nretrying")),
	}
}

var markdownDate = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

func markdownChangeLog() []api.Textable {
	commits := []api.CommitRef{
		{SHA: "a1b2c3d4e5f60718", URL: "https://example.com/commit/a1b2c3d4e5f60718", Subject: "Move the due day", Author: "Alex", Date: markdownDate, PullRequest: 12, PullRequestURL: "https://example.com/pull/12"},
		{SHA: "b2c3d4e5f6071829", Subject: "Add the calendar table"},
	}
	fields := api.FieldDiff{Rows: []api.FieldChange{
		{Label: "DueDay", Before: clicky.Text("1"), After: clicky.Text("15")},
		{Label: "Calendar", After: api.InlineCode("BillingCalendar"), Note: "new"},
		{Label: "LegacyMode", Before: clicky.Text("on")},
	}}
	inline := fields
	inline.Inline = true
	statuses := api.Text{}
	for _, status := range []api.ChangeStatus{api.ChangeAdded, api.ChangeChanged, api.ChangeRemoved} {
		statuses = statuses.Add(status).Append(" ")
	}
	return []api.Textable{
		statuses.Add(api.DiffStat{Files: 3, Added: 12, Removed: 3, Modified: 4}),
		api.ChangeEntry{
			Name: "AnnualFee", URL: "https://example.com/AnnualFee.xml", Title: clicky.Text("Annual fee follows the billing date"),
			Status: api.ChangeChanged, Lines: api.DiffStat{Added: 12, Removed: 3},
			Description: clicky.Text("The fee is charged on the first bill after the anniversary."),
			Effects:     clicky.Text("Existing policies move on their next anniversary."),
			Fields:      fields,
			Affects:     []api.Textable{api.InlineCode("Standard"), api.InlineCode("Premium")},
			Commits:     commits,
		},
		clicky.List(
			api.ChangeEntry{Name: "BillingCalendar", Title: clicky.Text("New calendar table"), Status: api.ChangeAdded, Description: clicky.Text("Holds the billing dates."), Brief: true},
			api.ChangeEntry{Name: "LegacyFee", Status: api.ChangeRemoved, Lines: api.DiffStat{Removed: 40}, Brief: true},
		),
		inline,
		clicky.List(commits[0], commits[1]),
	}
}

func markdownNotes() []api.Textable {
	return []api.Textable{
		clicky.Blockquote(clicky.Text("").Append("Quoted text").NewLine().Append("across two lines", "italic")),
		clicky.Text("").Append("Rates include VAT").Add(clicky.FootnoteRef("vat")).Append("."),
		clicky.Footnotes(clicky.Footnote("vat", clicky.Text("Value-added tax."))),
	}
}
