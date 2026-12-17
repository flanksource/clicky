package formatters

import (
	"bytes"
	"context"

	"github.com/flanksource/clicky/api"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

type reviewRow struct {
	Name  string         `json:"name"`
	State api.LabelBadge `json:"state"`
}

var _ = Describe("gfm formats", func() {
	document := api.Text{}.
		Add(api.Badge("Verified", "bg-green-100 text-green-700")).NewLine().
		Append("slow", "text-red-600").NewLine().
		Add(api.Admonition{Severity: api.SeverityTip, Body: api.Text{Content: "Read the log"}}).NewLine().
		Add(api.Collapsed{Label: "Checks", Content: api.Text{}.Append("ok", "text-green-600")})

	It("renders each platform through --format alone", func() {
		manager := NewFormatManager()
		gitHub, err := manager.FormatWithOptions(FormatOptions{Format: "gfm"}, document)
		Expect(err).NotTo(HaveOccurred())
		Expect(gitHub).To(Equal("**Verified**\n$\\color{#dc2626}{\\textsf{slow}}$\n> [!TIP]\n> Read the log\n<details>\n<summary>Checks</summary>\n\n$\\color{#16a34a}{\\textsf{ok}}$\n</details>"))

		azure, err := manager.FormatWithOptions(FormatOptions{Format: "GFM-Azure-DevOps"}, document)
		Expect(err).NotTo(HaveOccurred())
		Expect(azure).To(SatisfyAll(ContainSubstring("background-color:"), ContainSubstring(`<span style="color:`), ContainSubstring("> <span style=\"color: #15803d\">**Tip**</span>\n> Read the log")))
	})

	It("matches the equivalent platform flag for tables and structs", func() {
		manager := NewFormatManager()
		rows := []reviewRow{{"unit", api.LabelBadge{Label: "result", Value: "passed"}}}
		for format, platform := range markdownPlatforms {
			expected, err := manager.FormatWithOptions(FormatOptions{Format: "markdown", MarkdownPlatform: platform}, rows)
			Expect(err).NotTo(HaveOccurred())
			Expect(expected).To(ContainSubstring("| unit |"))
			Expect(manager.FormatWithOptions(FormatOptions{Format: format}, rows)).To(Equal(expected))
			Expect(manager.Format(format, rows)).To(Equal(expected))
		}
	})

	It("leaves plain markdown as it was", func() {
		Expect(NewFormatManager().FormatWithOptions(FormatOptions{Format: "markdown"}, document)).To(SatisfyAll(
			ContainSubstring("!!! tip"), ContainSubstring(`class="badge`)))
	})

	It("accepts both platforms as sinks of one spec", func() {
		opts := FormatOptions{Format: "gfm=pr.md,gfm-azure-devops=ado.md"}
		Expect(opts.ParseFormatSpec()).To(Succeed())
		Expect(opts.Sinks).To(Equal([]FormatSink{{Format: "gfm", File: "pr.md"}, {Format: "gfm-azure-devops", File: "ado.md"}}))
	})

	It("rejects a format and platform that disagree", func() {
		opts := FormatOptions{Format: "gfm", MarkdownPlatform: api.MarkdownPlatformAzureDevOps}
		_, err := NewFormatManager().FormatWithOptions(opts, document)
		Expect(err).To(MatchError(ContainSubstring("--format gfm renders for github and cannot be combined with --markdown-platform azure-devops")))
		Expect(opts.ParseFormatSpec()).To(MatchError(ContainSubstring("cannot be combined")))
		opts.MarkdownPlatform = api.MarkdownPlatformGitHub
		Expect(opts.ParseFormatSpec()).To(Succeed())
	})

	It("lists field changes inline in Slack, which has no tables", func() {
		diff := api.FieldDiff{Rows: []api.FieldChange{
			{Label: "DueDay", Before: api.Text{Content: "1"}, After: api.Text{Content: "15"}},
			{Label: "Mode", After: api.Text{Content: "on"}, Note: "new"},
		}}
		Expect(NewSlackFormatter().Format(diff, FormatOptions{})).To(MatchJSON(
			`{"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"• *DueDay* 1 → 15\n• *Mode* — → on (new)"}}]}`))
	})

	It("keeps platform colours through a redirect but not through --no-color", func() {
		restore := stdoutIsTerminal
		stdoutIsTerminal = func() bool { return false }
		DeferCleanup(func() { stdoutIsTerminal = restore })
		for _, name := range []string{"NO_COLOR", "COLOR", "CLICKY_FORCE_INTERACTIVE"} {
			GinkgoT().Setenv(name, "")
		}
		GinkgoT().Setenv("TERM", "xterm-256color")
		red := api.Text{Content: "slow", Style: "text-red-600"}
		render := func(opts FormatOptions) string {
			opts.ResolveNoColor()
			output, err := NewFormatManager().FormatWithOptions(MergeOptions(FormatOptions{}, opts), red)
			Expect(err).NotTo(HaveOccurred())
			return output
		}
		Expect(render(FormatOptions{Format: "gfm-azure-devops"})).To(ContainSubstring("color:"))
		Expect(render(FormatOptions{Markdown: true, MarkdownPlatform: api.MarkdownPlatformAzureDevOps})).To(ContainSubstring("color:"))
		Expect(render(FormatOptions{Format: "gfm-azure-devops", NoColor: true})).To(Equal("slow"))
		Expect(render(FormatOptions{Format: "markdown"})).To(Equal("slow"))
		Expect(render(FormatOptions{Format: "pretty"})).To(Equal("slow"))
		GinkgoT().Setenv("NO_COLOR", "1")
		Expect(render(FormatOptions{Format: "gfm-azure-devops"})).To(Equal("slow"))
	})

	It("hands a registered gfm formatter its value unwrapped", func() {
			var received any
			RegisterFormatter("gfm", func(data any, _ FormatOptions) (string, error) {
				received = data
				return "custom", nil
			})
			DeferCleanup(UnregisterFormatter, "gfm")

			output, err := NewFormatManager().Format("gfm", document)
			Expect(err).NotTo(HaveOccurred())
			Expect(output).To(Equal("custom"))
			Expect(received).To(Equal(document))
		})

		It("accepts a registered gfm formatter with the Azure DevOps platform", func() {
			RegisterFormatter("gfm", func(any, FormatOptions) (string, error) { return "custom", nil })
			DeferCleanup(UnregisterFormatter, "gfm")

			opts := FormatOptions{Format: "gfm=pr.md", MarkdownPlatform: api.MarkdownPlatformAzureDevOps}
			Expect(opts.ParseFormatSpec()).To(Succeed())
		})

		It("drops platform colours when --no-color is passed on a redirected stdout", func() {
			restore := stdoutIsTerminal
			stdoutIsTerminal = func() bool { return false }
			DeferCleanup(func() { stdoutIsTerminal = restore })
			for _, name := range []string{"NO_COLOR", "COLOR", "CLICKY_FORCE_INTERACTIVE"} {
				GinkgoT().Setenv(name, "")
			}
			GinkgoT().Setenv("TERM", "xterm-256color")

			var opts FormatOptions
			flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
			BindPFlags(flags, &opts)
			Expect(flags.Parse([]string{"--no-color"})).To(Succeed())
			opts.Format = "gfm-azure-devops"
			opts.ResolveNoColor()

			output, err := NewFormatManager().FormatWithOptions(MergeOptions(FormatOptions{}, opts), api.Text{Content: "slow", Style: "text-red-600"})
			Expect(err).NotTo(HaveOccurred())
			Expect(output).To(Equal("slow"))
		})

		It("streams table rows for the platform", func() {
		columns := []api.ColumnDef{{Name: "state", Label: "State"}}
		for format, cell := range map[string]string{"markdown": "**result**: passed", "gfm": "**result: passed**", "gfm-azure-devops": "**result: passed**"} {
			var output bytes.Buffer
			rows := &sliceRowIterator{columns: columns, rows: []map[string]any{{"state": api.LabelBadge{Label: "result", Value: "passed"}}}}
			_, err := WriteTableStream(context.Background(), &output, rows, StreamOptions{Format: format})
			Expect(err).NotTo(HaveOccurred())
			Expect(output.String()).To(Equal("| State |\n| --- |\n| "+cell+" |\n"), format)
		}
	})
})
