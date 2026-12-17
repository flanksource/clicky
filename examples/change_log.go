//go:build ignore

// A change log written for pull request comments. Try:
//
//	go run change_log.go
//	go run change_log.go --format gfm
//	mkdir -p .tmp
//	go run change_log.go --format gfm=.tmp/pr.md,gfm-azure-devops=.tmp/ado.md
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/pflag"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/formatters"
)

type release struct {
	Changes    []api.ChangeEntry
	Supporting []api.ChangeEntry
	Tests      api.StatusBar
}

func (r release) Pretty() api.Text {
	text := clicky.Text("").Add(clicky.Heading(2, clicky.Text("Release 1.4"))).NewLine().NewLine().
		Append("Tests ").Add(r.Tests).NewLine().NewLine()
	for _, change := range r.Changes {
		text = text.Add(change).NewLine().NewLine()
	}
	text = text.Add(clicky.Heading(3, clicky.Text("Supporting changes"))).NewLine().NewLine()
	supporting := api.List{}
	for _, change := range r.Supporting {
		supporting.Items = append(supporting.Items, change)
	}
	return text.Add(supporting).NewLine().NewLine().
		Add(clicky.Admonition(api.SeverityWarning, clicky.Text("Before merging"), clicky.Text("Run the billing cycle on staging first.")))
}

func main() {
	var opts formatters.FormatOptions
	formatters.BindPFlags(pflag.CommandLine, &opts)
	pflag.Parse()
	if err := opts.ParseFormatSpec(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	commit := api.CommitRef{SHA: "a1b2c3d4e5f60718", URL: "https://example.com/commit/a1b2c3d4e5f60718", Subject: "Move the due day", Author: "Alex", Date: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	err := clicky.PrintAndWriteSinks(release{
		Tests: api.StatusBar{Segments: []api.StatusSegment{{Label: "passed", Count: 24, Tone: api.ToneSuccess}, {Label: "failed", Count: 2, Tone: api.ToneDanger}}},
		Changes: []api.ChangeEntry{{
			Name: "AnnualFee", URL: "https://example.com/AnnualFee.xml", Title: clicky.Text("Annual fee follows the billing date"),
			Status: api.ChangeChanged, Lines: api.DiffStat{Added: 12, Removed: 3},
			Description: clicky.Text("The fee is charged on the first bill after the anniversary."),
			Fields:      api.FieldDiff{Rows: []api.FieldChange{{Label: "DueDay", Before: clicky.Text("1"), After: clicky.Text("15")}}},
			Affects:     []api.Textable{api.InlineCode("Standard"), api.InlineCode("Premium")},
			Commits:     []api.CommitRef{commit},
		}},
		Supporting: []api.ChangeEntry{{
			Name: "BillingCalendar", Title: clicky.Text("New calendar table"), Status: api.ChangeAdded,
			Description: clicky.Text("Holds the billing dates the fee reads."), Brief: true,
		}},
	}, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
