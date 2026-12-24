package api

import (
	"fmt"
	"html"
	"math"
	"strings"
	"unicode"
)

const (
	svgBadgeHeight  = 20
	svgBadgePadding = 6
)

// verdana11 is the width in pixels of each printable ASCII character, from the
// space on, in 11px Verdana, the font of shields.io's badges.
var verdana11 = [...]float64{
	3.9, 4.3, 5.1, 9.0, 7.0, 11.8, 8.0, 3.0, 5.0, 5.0, 7.0, 9.0, 4.0, 5.0, 4.0, 5.0, // space to /
	7.0, 7.0, 7.0, 7.0, 7.0, 7.0, 7.0, 7.0, 7.0, 7.0, 5.0, 5.0, 9.0, 9.0, 9.0, 6.0, // 0 to ?
	11.0, 7.5, 7.5, 7.7, 8.5, 7.0, 6.3, 8.5, 8.3, 4.6, 5.0, 7.6, 6.1, 9.3, 8.2, 8.7, // @ to O
	6.6, 8.7, 7.6, 7.5, 6.8, 8.1, 7.5, 10.9, 7.5, 6.8, 7.5, 5.0, 5.0, 5.0, 9.0, 7.0, // P to _
	7.0, 6.6, 6.9, 5.7, 6.9, 6.6, 3.9, 6.9, 7.0, 3.0, 3.8, 6.5, 3.0, 10.7, 7.0, 6.7, // ` to o
	6.9, 6.9, 4.7, 5.7, 4.3, 7.0, 6.5, 9.0, 6.5, 6.5, 5.8, 7.0, 5.0, 7.0, 9.0, // p to ~
}

func svgTextWidth(text string) int {
	width := 0.0
	for _, r := range text {
		switch index := int(r) - ' '; {
		case index >= 0 && index < len(verdana11):
			width += verdana11[index]
		case r == '·':
			width += 4
		case r < 0x1100: // the alphabets before the wide scripts
			width += 7
		default:
			width += 11 // the em, which wide scripts fill
		}
	}
	return int(math.Ceil(width))
}

// SVG draws the badge as a standalone image in shields.io's flat-square style,
// for a server to answer where only an image can show live state. It loads
// nothing external and leaves out Icon. An empty badge draws nothing.
func (b LabelBadge) SVG() string {
	var parts []string
	for _, part := range []string{b.Label, b.Value} {
		if part = svgText(part); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	var body strings.Builder
	x := 0
	for i, part := range parts {
		background := badgeColor(b.Color + " " + b.TextColor)
		if i < len(parts)-1 {
			background = badgeLabelColor
		}
		textWidth := svgTextWidth(part)
		width := textWidth + 2*svgBadgePadding
		fmt.Fprintf(&body, `<rect x="%d" width="%d" height="%d" fill="%s"/>`, x, width, svgBadgeHeight, background)
		fmt.Fprintf(&body, `<text x="%d" y="14" textLength="%d" fill="%s">%s</text>`, x+svgBadgePadding, textWidth, badgeTextColor(background), html.EscapeString(part))
		x += width
	}
	title := html.EscapeString(strings.Join(parts, ": "))
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" role="img" aria-label="%s" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11"><title>%s</title>%s</svg>`,
		x, svgBadgeHeight, title, title, body.String())
}

// svgText is text on one line without the characters XML cannot hold.
func svgText(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || (unicode.IsControl(r) && !unicode.IsSpace(r)) || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, text)), " ")
}
