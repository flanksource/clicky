package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/flanksource/clicky/internal/markdownutil"
)

// InlineCode is an identifier set as code within a line.
type InlineCode string

func (c InlineCode) String() string { return string(c) }
func (c InlineCode) ANSI() string   { return Text{Content: string(c), Style: "font-mono"}.ANSI() }
func (c InlineCode) HTML() string {
	if c == "" {
		return ""
	}
	return "<code>" + htmlEscapeString(string(c)) + "</code>"
}
func (c InlineCode) Markdown() string {
	if c == "" {
		return ""
	}
	return markdownutil.CodeSpan(string(c))
}

// ChangeStatus is what happened to an entity between two versions.
type ChangeStatus string

const (
	ChangeAdded   ChangeStatus = "added"
	ChangeChanged ChangeStatus = "changed"
	ChangeRemoved ChangeStatus = "removed"
)

// Status is the badge the change renders as.
func (c ChangeStatus) Status() Status {
	switch c {
	case "":
		return Status{}
	case ChangeAdded:
		return Status{Label: "Added", Tone: ToneSuccess, Symbol: "+", Icon: "lucide:circle-plus"}
	case ChangeChanged:
		return Status{Label: "Changed", Tone: ToneWarning, Symbol: "~", Icon: "lucide:circle-dot"}
	case ChangeRemoved:
		return Status{Label: "Removed", Tone: ToneDanger, Symbol: "−", Icon: "lucide:circle-minus"}
	}
	panic(fmt.Sprintf("unknown change status %q (want added, changed or removed)", string(c)))
}

func (c ChangeStatus) String() string   { return c.Status().String() }
func (c ChangeStatus) ANSI() string     { return c.Status().ANSI() }
func (c ChangeStatus) HTML() string     { return c.Status().HTML() }
func (c ChangeStatus) Markdown() string { return c.Status().Markdown() }
func (c ChangeStatus) MarkdownWithOptions(options MarkdownOptions) string {
	return c.Status().MarkdownWithOptions(options)
}

// DiffStat counts changed files and lines: "3 files +12 −3 ~4". Zero counts
// are left out.
type DiffStat struct {
	Files    int `json:"files,omitempty"`
	Added    int `json:"added,omitempty"`
	Removed  int `json:"removed,omitempty"`
	Modified int `json:"modified,omitempty"`
}

func (d DiffStat) text() Text {
	var parts []Textable
	if d.Files == 1 {
		parts = append(parts, Text{Content: "1 file"})
	} else if d.Files > 1 {
		parts = append(parts, Text{Content: fmt.Sprintf("%d files", d.Files)})
	}
	for _, line := range []struct {
		count       int
		sign, style string
	}{
		{d.Added, "+", "text-green-700"},
		{d.Removed, "−", "text-red-700"},
		{d.Modified, "~", "text-yellow-700"},
	} {
		if line.count > 0 {
			parts = append(parts, Text{Content: fmt.Sprintf("%s%d", line.sign, line.count), Style: line.style})
		}
	}
	return joinText(parts, " ")
}

func (d DiffStat) String() string   { return d.text().String() }
func (d DiffStat) ANSI() string     { return d.text().ANSI() }
func (d DiffStat) HTML() string     { return d.text().HTML() }
func (d DiffStat) Markdown() string { return d.text().Markdown() }
func (d DiffStat) MarkdownWithOptions(options MarkdownOptions) string {
	return RenderMarkdown(d.text(), options)
}

// FieldChange is one named value before and after a change. A nil Before or
// After means the value did not exist on that side.
type FieldChange struct {
	Label  string   `json:"label"`
	Before Textable `json:"before,omitempty"`
	After  Textable `json:"after,omitempty"`
	Note   string   `json:"note,omitempty"`
}

// FieldDiff lists changed values, as a before/after table or, when Inline, one
// "label old → new" line each. Use Diff for changes to a body of text.
type FieldDiff struct {
	Rows   []FieldChange `json:"rows"`
	Inline bool          `json:"inline,omitempty"`
}

var fieldDiffHeaders = []string{"Value", "Before", "After"}

func valueOrDash(value Textable, render func(Textable) string) Textable {
	if value == nil || render(value) == "" {
		return Text{Content: "—", Style: "text-muted"}
	}
	return value
}

// cells are the row's label, before and after, in fieldDiffHeaders order.
func (f FieldChange) cells(render func(Textable) string) []Textable {
	after := Text{}.Add(valueOrDash(f.After, render))
	if f.Note != "" {
		after = after.Append(" ("+f.Note+")", "text-muted")
	}
	return []Textable{Text{Content: f.Label}, valueOrDash(f.Before, render), after}
}

// line is the inline form. strike crosses out the replaced value, which then
// keeps only its text.
func (f FieldChange) line(strike bool, render func(Textable) string) Text {
	cells := f.cells(render)
	before := cells[1]
	if strike && f.Before != nil && f.Before.String() != "" {
		before = Text{Content: f.Before.String(), Style: "line-through text-muted"}
	}
	return Text{Content: f.Label, Style: "font-bold"}.Append(" ").Add(before).Append(" → ", "text-muted").Add(cells[2])
}

func (d FieldDiff) table(render func(Textable) string) TextTable {
	table := TextTable{}
	for _, header := range fieldDiffHeaders {
		table.Headers = append(table.Headers, Text{Content: header, Style: "font-bold"})
		table.FieldNames = append(table.FieldNames, header)
	}
	for _, row := range d.Rows {
		cells := TableRow{}
		for i, cell := range row.cells(render) {
			cells[fieldDiffHeaders[i]] = NewTypedValue(cell)
		}
		table.Rows = append(table.Rows, cells)
	}
	return table
}

func (d FieldDiff) lines(strike bool, render func(Textable) string) []string {
	lines := make([]string, len(d.Rows))
	for i, row := range d.Rows {
		lines[i] = render(row.line(strike, render))
	}
	return lines
}

func (d FieldDiff) String() string {
	switch {
	case len(d.Rows) == 0:
		return ""
	case d.Inline:
		return strings.Join(d.lines(false, Textable.String), "\n")
	}
	return d.table(Textable.String).String()
}

func (d FieldDiff) ANSI() string {
	switch {
	case len(d.Rows) == 0:
		return ""
	case d.Inline:
		return strings.Join(d.lines(true, Textable.ANSI), "\n")
	}
	return d.table(Textable.ANSI).ANSI()
}

func (d FieldDiff) HTML() string {
	switch {
	case len(d.Rows) == 0:
		return ""
	case d.Inline:
		return "<div>" + strings.Join(d.lines(true, Textable.HTML), "</div><div>") + "</div>"
	}
	return d.table(Textable.HTML).HTML()
}

func (d FieldDiff) Markdown() string { return d.MarkdownWithOptions(MarkdownOptions{}) }

// MarkdownWithOptions renders inline rows as list items so they stay on
// separate lines. Slack has no tables, so it always gets the inline rows.
func (d FieldDiff) MarkdownWithOptions(options MarkdownOptions) string {
	if len(d.Rows) == 0 {
		return ""
	}
	render := func(value Textable) string { return RenderMarkdown(value, options) }
	if options.Dialect == DialectSlack {
		return "• " + strings.Join(d.lines(false, render), "\n• ")
	}
	if d.Inline {
		return "- " + strings.Join(d.lines(true, render), "\n- ")
	}
	rows := make([][]string, len(d.Rows))
	for i, row := range d.Rows {
		for _, cell := range row.cells(render) {
			rows[i] = append(rows[i], render(cell))
		}
	}
	return strings.TrimRight(plainMarkdownTable(fieldDiffHeaders, rows), "\n")
}

// CommitRef is a commit as a document cites it. The caller supplies the links,
// so it works with any git host.
type CommitRef struct {
	SHA            string    `json:"sha"`
	URL            string    `json:"url,omitempty"`
	Subject        string    `json:"subject,omitempty"`
	Author         string    `json:"author,omitempty"`
	Date           time.Time `json:"date,omitzero"`
	PullRequest    int       `json:"pullRequest,omitempty"`
	PullRequestURL string    `json:"pullRequestUrl,omitempty"`
}

const shortSHALength = 7

// PrettyShort is the abbreviated SHA, linked when the commit has a URL.
func (c CommitRef) PrettyShort() Textable {
	return Link{Href: c.URL, Content: Text{Content: c.SHA[:min(len(c.SHA), shortSHALength)], Style: "font-mono"}}
}

// text is the full line: SHA, subject, pull request, author and date, each
// left out when not known.
func (c CommitRef) text() Text {
	var parts []Textable
	for _, part := range []Textable{c.PrettyShort(), Text{Content: c.Subject}} {
		if part.String() != "" {
			parts = append(parts, part)
		}
	}
	if c.PullRequest > 0 {
		number := Link{Href: c.PullRequestURL, Content: Text{Content: fmt.Sprintf("#%d", c.PullRequest)}}
		parts = append(parts, Text{}.Append("(").Add(number).Append(")"))
	}
	lines := []Textable{joinText(parts, " ")}
	if c.Author != "" {
		lines = append(lines, Text{Content: c.Author, Style: "text-muted"})
	}
	if !c.Date.IsZero() {
		lines = append(lines, Text{Content: c.Date.Format(time.DateOnly), Style: "text-muted"})
	}
	return joinText(lines, " · ")
}

func (c CommitRef) String() string   { return c.text().String() }
func (c CommitRef) ANSI() string     { return c.text().ANSI() }
func (c CommitRef) HTML() string     { return c.text().HTML() }
func (c CommitRef) Markdown() string { return c.text().Markdown() }
func (c CommitRef) MarkdownWithOptions(options MarkdownOptions) string {
	return RenderMarkdown(c.text(), options)
}

// ChangeEntry is one change in a change log. In full it is a heading followed
// by what changed, its effects, the changed values and what it reaches. Brief
// keeps it to one line of identity and description, for supporting changes.
type ChangeEntry struct {
	// Name is the changed entity, linked to URL when set.
	Name  string   `json:"name,omitempty"`
	URL   string   `json:"url,omitempty"`
	Title Textable `json:"title,omitempty"`

	Status ChangeStatus `json:"status,omitempty"`
	Lines  DiffStat     `json:"lines,omitzero"`

	Description Textable    `json:"description,omitempty"`
	Effects     Textable    `json:"effects,omitempty"`
	Fields      FieldDiff   `json:"fields,omitzero"`
	Affects     []Textable  `json:"affects,omitempty"`
	Commits     []CommitRef `json:"commits,omitempty"`

	Brief bool `json:"brief,omitempty"`
	// Level is the heading level of a full entry; zero means 3.
	Level int `json:"-"`
}

func (c ChangeEntry) identity(render func(Textable) string) Text {
	var name []Textable
	if c.Name != "" {
		name = append(name, Link{Href: c.URL, Content: Text{}.Add(InlineCode(c.Name))})
	}
	if c.Title != nil {
		name = append(name, c.Title)
	}
	parts := []Textable{}
	for _, part := range []Textable{joinText(name, " "), c.Status, c.Lines} {
		if render(part) != "" {
			parts = append(parts, part)
		}
	}
	return joinText(parts, " · ")
}

func (c ChangeEntry) references() Text {
	var parts []Textable
	if len(c.Affects) > 0 {
		parts = append(parts, Text{Content: "Affects ", Style: "text-muted"}.Add(joinText(c.Affects, ", ")))
	}
	if len(c.Commits) > 0 {
		commits := make([]Textable, len(c.Commits))
		for i, commit := range c.Commits {
			commits[i] = commit.PrettyShort()
		}
		parts = append(parts, Text{Content: "Commits ", Style: "text-muted"}.Add(joinText(commits, ", ")))
	}
	return joinText(parts, " · ")
}

// blocks are the rendered parts of the entry, without the empty ones.
func (c ChangeEntry) blocks(render func(Textable) string) []string {
	level := c.Level
	if level == 0 {
		level = 3
	}
	parts := []Textable{Heading{Level: level, Content: c.identity(render)}, c.Description, c.Effects, c.Fields, c.references()}
	if c.Brief {
		line := []Textable{c.identity(render)}
		if c.Description != nil {
			line = append(line, c.Description)
		}
		parts = []Textable{joinText(line, " — ")}
	}
	var blocks []string
	for _, part := range parts {
		if part == nil {
			continue
		}
		block := strings.Trim(render(part), "\n")
		if block == "" {
			continue
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func (c ChangeEntry) String() string { return strings.Join(c.blocks(Textable.String), "\n") }
func (c ChangeEntry) ANSI() string   { return strings.Join(c.blocks(Textable.ANSI), "\n") }
func (c ChangeEntry) HTML() string {
	return `<div class="change-entry"><div>` + strings.Join(c.blocks(Textable.HTML), "</div><div>") + "</div></div>"
}
func (c ChangeEntry) Markdown() string { return c.MarkdownWithOptions(MarkdownOptions{}) }
func (c ChangeEntry) MarkdownWithOptions(options MarkdownOptions) string {
	return strings.Join(c.blocks(func(part Textable) string { return RenderMarkdown(part, options) }), "\n\n")
}

func joinText(parts []Textable, separator string) Text {
	text := Text{}
	for i, part := range parts {
		if i > 0 {
			text = text.Append(separator)
		}
		text = text.Add(part)
	}
	return text
}
