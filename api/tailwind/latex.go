package tailwind

import (
	"regexp"
	"strings"
	"unicode"
)

var latexHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Latex converts text in this style to a LaTeX math expression, without its
// `$` delimiters: ParseStyle("font-bold text-red-600").Latex("Failed") is
// `\color{#dc2626}{\textbf{Failed}}`. It is for pages that render math but drop
// CSS, such as GitHub Markdown.
//
// It covers text colour, bold, italic, underline and text transforms. Math text
// takes one font, so bold wins over italic. ok is false when the result would
// not be what the style asks for: no visible text, a background or
// strikethrough, a colour that is not a six-digit hex, or a character that
// LaTeX or Markdown reads as syntax.
func (s Style) Latex(text string) (latex string, ok bool) {
	text = TransformText(text, s.TextTransform)
	// `~` is a space in LaTeX; the operator looks the same.
	text = strings.ReplaceAll(text, "~", "∼")
	if strings.TrimSpace(text) == "" || s.Background != "" || s.Strikethrough || strings.ContainsFunc(text, latexSyntax) {
		return "", false
	}
	font := `\textsf`
	if s.Bold {
		font = `\textbf`
	} else if s.Italic {
		font = `\textit`
	}
	latex = font + "{" + text + "}"
	if s.Underline {
		latex = `\underline{` + latex + "}"
	}
	if s.Foreground != "" {
		if !latexHexColor.MatchString(s.Foreground) {
			return "", false
		}
		latex = `\color{` + s.Foreground + "}{" + latex + "}"
	}
	return latex, true
}

// latexSyntax reports a character that cannot appear as itself in math text
// inside Markdown. Escaping is no way out: Markdown consumes the backslash.
func latexSyntax(r rune) bool {
	if r > unicode.MaxASCII {
		return !unicode.IsPrint(r)
	}
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" .,:;+-=/()!?'", r)
}
