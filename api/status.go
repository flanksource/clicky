package api

import (
	"fmt"
	"math"
	"strings"

	"github.com/flanksource/clicky/api/icons"
	"github.com/flanksource/clicky/api/tailwind"
)

// Tone is how a status reads at a glance, independent of its label.
type Tone string

const (
	// ToneNeutral is a status that carries no judgement. The empty Tone means the same.
	ToneNeutral Tone = "neutral"
	ToneSuccess Tone = "success"
	ToneWarning Tone = "warning"
	ToneDanger  Tone = "danger"
	ToneInfo    Tone = "info"
)

// toneStyle is how a tone looks. The symbol and the bar glyph keep the meaning
// where colour is dropped: GitHub Markdown, NO_COLOR and plain text.
type toneStyle struct {
	symbol, text, background, bar, icon string
}

var toneStyles = map[Tone]toneStyle{
	ToneNeutral: {"○", "text-slate-600", "bg-slate-100", "░", "lucide:circle"},
	ToneSuccess: {"✓", "text-green-700", "bg-green-100", "█", "lucide:circle-check"},
	ToneWarning: {"⚠", "text-yellow-700", "bg-yellow-100", "▓", "lucide:triangle-alert"},
	ToneDanger:  {"✗", "text-red-700", "bg-red-100", "▒", "lucide:circle-x"},
	ToneInfo:    {"ℹ", "text-blue-700", "bg-blue-100", "■", "lucide:info"},
}

func (t Tone) style() toneStyle {
	if t == "" {
		t = ToneNeutral
	}
	style, ok := toneStyles[t]
	if !ok {
		panic(fmt.Sprintf("unknown tone %q (want success, warning, danger, info or neutral)", string(t)))
	}
	return style
}

// Status is a labelled state. It renders as a coloured badge where colour
// works and as symbol plus label everywhere else, so "✓ Verified" never loses
// its meaning. An empty Label renders nothing.
type Status struct {
	Label string `json:"label"`
	Tone  Tone   `json:"tone,omitempty"`
	// Symbol replaces the tone's own symbol.
	Symbol string `json:"symbol,omitempty"`
	// Icon is an Iconify name such as "lucide:rocket", drawn in place of the
	// symbol where Markdown icons are images. A custom Symbol has none by default.
	Icon string `json:"icon,omitempty"`
}

func (s Status) String() string {
	if s.Label == "" {
		return ""
	}
	symbol := s.Symbol
	if symbol == "" {
		symbol = s.Tone.style().symbol
	}
	return symbol + " " + s.Label
}

func (s Status) iconify() icons.Icon {
	style := s.Tone.style()
	icon := icons.Icon{Unicode: s.Symbol, Iconify: s.Icon, Style: style.text}
	if s.Symbol == "" {
		icon.Unicode = style.symbol
		if s.Icon == "" {
			icon.Iconify = style.icon
		}
	}
	return icon
}

func (s Status) badge() Textable {
	label := s.String()
	if label == "" {
		return Text{}
	}
	style := s.Tone.style()
	return Badge(label, style.background, style.text)
}

// LabelBadge is the status as the value of a two-part badge headed label, in
// its tone's colours. The label says what the status is of, so no symbol is drawn.
func (s Status) LabelBadge(label string) LabelBadge {
	style := s.Tone.style()
	return LabelBadge{Label: label, Value: s.Label, Color: style.background, TextColor: style.text}
}

func (s Status) ANSI() string {
	label := s.String()
	if label == "" {
		return ""
	}
	return Text{Content: label, Style: s.Tone.style().text + " font-semibold"}.ANSI()
}

func (s Status) HTML() string     { return s.badge().HTML() }
func (s Status) Markdown() string { return s.MarkdownWithOptions(MarkdownOptions{}) }
func (s Status) MarkdownWithOptions(options MarkdownOptions) string {
	if icon := s.iconify(); icon.Iconify != "" && s.Label != "" && options.externalImages() && options.styledBadges() {
		style := s.Tone.style()
		return styledBadge(style.background+" "+style.text, icon, options, s.Label)
	}
	return RenderMarkdown(s.badge(), options)
}

// StatusSegment is one status in a StatusBar and how many items are in it.
type StatusSegment struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Tone  Tone   `json:"tone,omitempty"`
}

// StatusBar is a count mix drawn as one proportional bar followed by the
// counts: "████████▒▒ 24 passed · 2 failed". Segments with a zero count are
// left out, and a bar with no counts renders nothing.
type StatusBar struct {
	Segments []StatusSegment `json:"segments"`
}

const statusBarCells = 10

func (b StatusBar) visible() []StatusSegment {
	visible := make([]StatusSegment, 0, len(b.Segments))
	for _, segment := range b.Segments {
		if segment.Count < 0 {
			panic(fmt.Sprintf("status bar segment %q has a negative count: %d", segment.Label, segment.Count))
		}
		if segment.Count > 0 {
			visible = append(visible, segment)
		}
	}
	return visible
}

// statusBarWidths shares cells between segments in proportion to their counts.
// Every segment keeps at least one cell; the widest absorbs the rounding.
func statusBarWidths(segments []StatusSegment, cells int) []int {
	total := 0
	for _, segment := range segments {
		total += segment.Count
	}
	widths := make([]int, len(segments))
	used := 0
	for i, segment := range segments {
		widths[i] = max(1, int(math.Round(float64(segment.Count*cells)/float64(total))))
		used += widths[i]
	}
	for used != cells {
		widest := 0
		for i, width := range widths {
			if width > widths[widest] {
				widest = i
			}
		}
		if used > cells {
			if widths[widest] == 1 {
				break
			}
			widths[widest]--
			used--
		} else {
			widths[widest]++
			used++
		}
	}
	return widths
}

// text draws the bar with a glyph per tone, or solid where colour is certain to
// tell the segments apart.
func (b StatusBar) text(solid bool) Text {
	segments := b.visible()
	if len(segments) == 0 {
		return Text{}
	}
	text := Text{}
	for i, width := range statusBarWidths(segments, statusBarCells) {
		style := segments[i].Tone.style()
		if solid {
			style.bar = "█"
		}
		text = text.Append(strings.Repeat(style.bar, width), style.text)
	}
	return text.Append(" " + statusBarCounts(segments))
}

func statusBarCounts(segments []StatusSegment) string {
	counts := make([]string, len(segments))
	for i, segment := range segments {
		counts[i] = strings.TrimSpace(fmt.Sprintf("%d %s", segment.Count, segment.Label))
	}
	return strings.Join(counts, " · ")
}

func (b StatusBar) String() string   { return b.text(false).String() }
func (b StatusBar) ANSI() string     { return b.text(false).ANSI() }
func (b StatusBar) HTML() string     { return b.text(false).HTML() }
func (b StatusBar) Markdown() string { return b.MarkdownWithOptions(MarkdownOptions{}) }

func (b StatusBar) MarkdownWithOptions(options MarkdownOptions) string {
	segments := b.visible()
	if len(segments) == 0 || options.Dialect != DialectGFM || options.NoColor || options.plainText {
		return RenderMarkdown(b.text(false), options)
	}
	if !options.supports("stackedRules") {
		return RenderMarkdown(b.text(options.cssColors()), options)
	}
	rules := make([]ruleSegment, len(segments))
	for i, segment := range segments {
		rules[i] = ruleSegment{size: segment.Count, color: tailwind.Color(segment.Tone.style().text)}
	}
	return mathRules(rules) + " " + RenderMarkdown(Text{Content: statusBarCounts(segments)}, options)
}

type ruleSegment struct {
	size  int
	color string
}

// mathRules draws segments as one 80pt bar of coloured LaTeX rules, the only
// coloured bar GitHub Markdown renders.
func mathRules(segments []ruleSegment) string {
	total := 0
	for _, segment := range segments {
		total += segment.size
	}
	var rules strings.Builder
	for _, segment := range segments {
		if segment.size > 0 {
			points := math.Round(8000*float64(segment.size)/float64(total)) / 100
			fmt.Fprintf(&rules, `\color{%s}\rule{%gpt}{8pt}`, segment.color, points)
		}
	}
	return "$" + rules.String() + "$"
}
