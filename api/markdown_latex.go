package api

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flanksource/clicky/api/tailwind"
)

// maxLatexRunes bounds coloured math text, which a page cannot wrap.
const maxLatexRunes = 40

// cssColors reports that the target keeps inline CSS colours.
func (o MarkdownOptions) cssColors() bool {
	return o.Dialect == DialectGFM && !o.NoColor && (o.Platform == "" || o.supports("textColor"))
}

// latexColors reports that coloured text has to be math: the platform drops CSS
// colours but renders LaTeX text in colour.
func (o MarkdownOptions) latexColors() bool {
	return o.Dialect == DialectGFM && !o.NoColor && !o.plainText && !o.cssColors() && o.supports("mathColor")
}

// latexMarkdown is content as inline math in style's colour, or "" when it
// should stay ordinary Markdown. Greys stay ordinary: they only mute text, and
// near-black or near-white would vanish in one of the page's themes.
func latexMarkdown(content string, style TailwindStyle) string {
	text := strings.TrimSpace(content)
	if isNeutralColor(style.Foreground) || utf8.RuneCountInString(text) > maxLatexRunes {
		return ""
	}
	latex, ok := tailwind.Style{
		Foreground: style.Foreground, Background: style.Background,
		Bold: style.Bold, Italic: style.Italic, Underline: style.Underline, Strikethrough: style.Strikethrough,
	}.Latex(text)
	if !ok {
		return ""
	}
	start := strings.Index(content, text)
	return content[:start] + "$" + latex + "$" + content[start+len(text):]
}

// isNeutralColor reports a missing colour or one with too little saturation to
// read as a hue, such as every Tailwind gray and slate.
func isNeutralColor(hex string) bool {
	value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil || len(hex) != 7 {
		return true
	}
	red, green, blue := int(value>>16), int(value>>8&0xff), int(value&0xff)
	return max(red, green, blue)-min(red, green, blue) < 48
}

// joinLatexSafe renders parts side by side. Inline math only renders when its
// `$` stand clear of the text around them, so a part that would touch its
// neighbour falls back to uncoloured text.
func joinLatexSafe(parts []func(MarkdownOptions) string, options MarkdownOptions) string {
	rendered := make([]string, len(parts))
	for i, part := range parts {
		rendered[i] = part(options)
	}
	plain := options
	plain.plainText = true
	fallback := make([]bool, len(parts))
	for changed := true; changed; {
		changed = false
		previous := -1
		for i := range parts {
			if rendered[i] == "" {
				continue
			}
			if previous >= 0 && latexTouches(rendered[previous], rendered[i]) {
				for _, side := range []int{previous, i} {
					if !fallback[side] {
						fallback[side], changed = true, true
						rendered[side] = parts[side](plain)
					}
				}
			}
			previous = i
		}
	}
	return strings.Join(rendered, "")
}

func latexTouches(left, right string) bool {
	last, _ := utf8.DecodeLastRuneInString(left)
	first, _ := utf8.DecodeRuneInString(right)
	if strings.HasSuffix(left, "}$") && !unicode.IsSpace(first) && !strings.ContainsRune(".,:;!?)", first) {
		return true
	}
	return strings.HasPrefix(right, `$\`) && !unicode.IsSpace(last) && last != '('
}
