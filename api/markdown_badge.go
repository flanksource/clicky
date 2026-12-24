package api

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/flanksource/clicky/api/icons"
	"github.com/flanksource/clicky/api/tailwind"
	"github.com/flanksource/clicky/internal/markdownutil"
)

// badgeLabelColor is shields.io's background for the label half of a badge.
const badgeLabelColor = "#555555"

// styledBadges reports that the platform keeps the CSS styledBadge needs.
func (o MarkdownOptions) styledBadges() bool {
	return o.Platform != "" && o.cssColors() && o.supports("badgeStyle")
}

// styledBadge is a badge in CSS that looks like shields.io's flat-square style,
// without sending its text anywhere: one part, or a label and value. Azure
// DevOps drops border-radius, so clicky-ui's rounded badge cannot be drawn there.
// icon goes before the first part when images are on.
func styledBadge(classes string, icon icons.Icon, options MarkdownOptions, parts ...string) string {
	var badge strings.Builder
	for i, part := range parts {
		background := badgeColor(classes)
		if i < len(parts)-1 {
			background = badgeLabelColor
		}
		color := badgeTextColor(background)
		content := markdownutil.Text(strings.Join(strings.Fields(part), " "))
		if i == 0 && options.externalImages() {
			icon.Style = color
			if image := iconMarkdown(icon, badgeIconSize, options); image != "" {
				content = image + " " + content
			}
		}
		fmt.Fprintf(&badge, `<span style="background-color: %s; color: %s; padding-top: 3px; padding-bottom: 3px; padding-left: 6px; padding-right: 6px; font-family: Verdana, sans-serif; font-size: 11px; white-space: nowrap">%s</span>`,
			background, color, content)
	}
	return badge.String()
}

// badgeColor is the one solid colour for a badge styled with classes: the
// darker of its text and background, so "bg-green-100 text-green-700" and
// "bg-green-700 text-white" are both green-700.
func badgeColor(classes string) string {
	style, color := tailwind.ParseStyle(classes), ""
	for _, candidate := range []string{style.Foreground, style.Background} {
		if len(candidate) == 7 && candidate[0] == '#' && (color == "" || colorBrightness(candidate) < colorBrightness(color)) {
			color = candidate
		}
	}
	if color == "" {
		return "#6b7280"
	}
	return color
}

// badgeTextColor is the text colour that reads on background, switching to
// dark text where shields.io does.
func badgeTextColor(background string) string {
	if colorBrightness(background) > 0.69 {
		return "#333333"
	}
	return "#ffffff"
}

// colorBrightness is how bright a #rrggbb colour looks, from 0 to 1.
func colorBrightness(hex string) float64 {
	value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		panic(fmt.Sprintf("invalid colour %q (want #rrggbb)", hex))
	}
	return float64((value>>16)*299+(value>>8&0xff)*587+(value&0xff)*114) / 255000
}
