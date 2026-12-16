package api

import (
	"fmt"
	"strings"
)

func (p MarkdownPlatform) String() string { return string(p) }
func (p MarkdownPlatform) Type() string   { return "platform" }
func (p *MarkdownPlatform) Set(value string) error {
	if _, ok := markdownCapabilities[MarkdownPlatform(value)]; !ok {
		return fmt.Errorf("unknown Markdown platform %q", value)
	}
	*p = MarkdownPlatform(value)
	return nil
}

// Progress renders an integer percentage with a visible numeric label.
func (o MarkdownOptions) Progress(percent int) string {
	if percent < 0 || percent > 100 {
		panic(fmt.Sprintf("progress outside 0..100: %d", percent))
	}
	count := (percent + 5) / 10
	bar := strings.Repeat("█", count) + strings.Repeat("░", 10-count)
	if o.Dialect == DialectGFM && !o.NoColor && o.supports("rule") {
		var rules strings.Builder
		for _, seg := range []struct {
			size  int
			color string
		}{{percent, "#2563eb"}, {100 - percent, "#cbd5e1"}} {
			if seg.size > 0 {
				fmt.Fprintf(&rules, `\color{%s}\rule{%gpt}{8pt}`, seg.color, float64(seg.size*8)/10)
			}
		}
		bar = "$" + rules.String() + "$"
	}
	return fmt.Sprintf("%s %d%%", bar, percent)
}

func (o MarkdownOptions) Alert(tone string, body Textable) string {
	switch tone {
	case "note", "tip", "important", "warning", "caution":
	default:
		panic("invalid alert tone: " + tone)
	}
	label := strings.ToUpper(tone[:1]) + tone[1:]
	prefix := "**" + label + "**"
	if o.Dialect == DialectSlack {
		prefix = "*" + label + "*"
	} else if o.Dialect == DialectGFM && o.supports("alerts") {
		prefix = "[!" + strings.ToUpper(tone) + "]"
	}
	return quoteLines(prefix + "\n" + RenderMarkdown(body, o))
}
