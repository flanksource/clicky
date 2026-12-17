package formatters

import (
	"fmt"
	"strings"

	"github.com/flanksource/clicky/api"
)

// markdownPlatforms are the formats that are Markdown written for one host.
// The names match facet's render formats.
var markdownPlatforms = map[string]api.MarkdownPlatform{
	"gfm":              api.MarkdownPlatformGitHub,
	"gfm-azure-devops": api.MarkdownPlatformAzureDevOps,
}

// MarkdownShieldsHelp describes --markdown-shields, including what it sends out.
const MarkdownShieldsHelp = "With gfm, draw badges and icons as images from img.shields.io and api.iconify.design. Badge text is sent to shields.io"

// MarkdownFormatPlatform is the platform a format name such as "gfm" renders
// Markdown for; false for every other format, plain "markdown" included.
func MarkdownFormatPlatform(format string) (api.MarkdownPlatform, bool) {
	platform, ok := markdownPlatforms[strings.ToLower(strings.TrimSpace(format))]
	return platform, ok
}

// markdownPlatformFor is the platform to render format with. It fails when
// format names one platform and --markdown-platform selected another.
func markdownPlatformFor(format string, selected api.MarkdownPlatform) (api.MarkdownPlatform, error) {
	platform, ok := MarkdownFormatPlatform(format)
	if !ok {
		return selected, nil
	}
	if selected != "" && selected != platform {
		return "", fmt.Errorf("--format %s renders for %s and cannot be combined with --markdown-platform %s", format, platform, selected)
	}
	return platform, nil
}

// resolveMarkdownFormat replaces a platform format with "markdown" plus its
// platform, so everything after it handles one Markdown format. A formatter
// registered under the same name keeps it. Markdown for a platform keeps its
// colours when only a redirected stdout turned them off.
func (o *FormatOptions) resolveMarkdownFormat() error {
	if _, ok := MarkdownFormatPlatform(o.Format); ok {
		if _, registered := GetCustomFormatter(o.Format); registered {
			return nil
		}
		platform, err := markdownPlatformFor(o.Format, o.MarkdownPlatform)
		if err != nil {
			return err
		}
		o.Format, o.MarkdownPlatform = "markdown", platform
	}
	markdown := canonicalFormat(strings.ToLower(o.Format)) == "markdown" || (o.Format == "" && o.Markdown)
	if markdown && o.MarkdownShields && o.MarkdownPlatform == "" {
		return fmt.Errorf("--markdown-shields needs a platform: use --format gfm or gfm-azure-devops")
	}
	if markdown && o.MarkdownPlatform != "" && o.noColorFromStdout {
		o.NoColor, o.noColorFromStdout = false, false
	}
	return nil
}

func (o FormatOptions) markdownOptions(noColor bool) api.MarkdownOptions {
	return api.MarkdownOptions{Platform: o.MarkdownPlatform, NoColor: noColor || o.NoColor, Shields: o.MarkdownShields}
}
