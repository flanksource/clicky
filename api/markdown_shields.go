package api

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/flanksource/clicky/api/icons"
	"github.com/flanksource/clicky/internal/markdownutil"
)

// externalImages reports that icons may be images from api.iconify.design.
func (o MarkdownOptions) externalImages() bool {
	return o.Shields && o.Dialect == DialectGFM && !o.NoColor && o.supports("images")
}

// shieldBadges reports that badges may be images from img.shields.io. A
// platform that styles badges itself does not need them.
func (o MarkdownOptions) shieldBadges() bool {
	return o.externalImages() && !o.supports("badgeStyle")
}

// Icon sizes in pixels. A badge's text is small, and a larger icon stands out
// above its background.
const (
	iconSize      = 16
	badgeIconSize = 12
)

// iconMarkdown is an icon as an image of size pixels, with its Unicode form as
// the alt text; "" when value is not an icon that has an image.
func iconMarkdown(value Textable, size int, options MarkdownOptions) string {
	var icon icons.Icon
	switch v := value.(type) {
	case icons.Icon:
		icon = v
	case *icons.Icon:
		if v == nil {
			return ""
		}
		icon = *v
	}
	source := icon.ImageURL()
	if source == "" {
		return ""
	}
	if options.Platform == MarkdownPlatformAzureDevOps {
		// The image size syntax Microsoft documents.
		return fmt.Sprintf("![%s](%s =%dx%d)", markdownutil.Text(icon.Unicode), markdownutil.Destination(source), size, size)
	}
	return fmt.Sprintf(`<img src="%s" alt="%s" width="%d" height="%d">`, htmlEscapeString(source), htmlEscapeString(icon.Unicode), size, size)
}

// shieldMarkdown is a badge as a shields.io image: one part, or a label and
// value. badgeColor picks its colour from classes.
func shieldMarkdown(classes string, parts ...string) string {
	segments := make([]string, 0, len(parts)+1)
	for _, part := range parts {
		// Shields separates parts with "-" and reads "_" as a space.
		part = strings.NewReplacer("-", "--", "_", "__").Replace(strings.Join(strings.Fields(part), " "))
		segments = append(segments, strings.ReplaceAll(url.PathEscape(part), "+", "%2B"))
	}
	source := "https://img.shields.io/badge/" + strings.Join(append(segments, badgeColor(classes)[1:]), "-") + ".svg?style=flat-square"
	alt := markdownutil.Text(strings.Join(strings.Fields(strings.Join(parts, ": ")), " "))
	return "![" + alt + "](" + markdownutil.Destination(source) + ")"
}

// alertIcons are the icon and colour of each alert tone, matching GitHub's own
// alerts, for platforms that have none.
var alertIcons = map[string]icons.Icon{
	"note":      {Unicode: "ℹ", Iconify: "lucide:info", Style: "text-blue-700"},
	"tip":       {Unicode: "✓", Iconify: "lucide:lightbulb", Style: "text-green-700"},
	"important": {Unicode: "!", Iconify: "lucide:message-square-warning", Style: "text-purple-700"},
	"warning":   {Unicode: "⚠", Iconify: "lucide:triangle-alert", Style: "text-yellow-700"},
	"caution":   {Unicode: "✗", Iconify: "lucide:octagon-alert", Style: "text-red-700"},
}

// alertLabel is the first line of a callout on a platform without alerts, in the
// tone's colour where the platform keeps it, and with its icon when images are on.
func (o MarkdownOptions) alertLabel(tone, label string) string {
	icon, text := alertIcons[tone], Text{Content: label, Style: "font-bold"}
	if o.Platform != "" && o.cssColors() {
		text.Style += " " + icon.Style
	}
	rendered := RenderMarkdown(text, o)
	if o.externalImages() {
		return iconMarkdown(icon, iconSize, o) + " " + rendered
	}
	return rendered
}
