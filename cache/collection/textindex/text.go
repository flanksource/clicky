package textindex

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// MinRunes is the fewest characters, wildcards and spaces aside, a text needs
// to search: a shorter one parses to the zero Text, which matches nothing.
const MinRunes = 2

// Wildcard stands for any run of characters, as in SQL LIKE.
const Wildcard = '%'

// Text is a parsed search text; matching ignores case.
//
// Without a Wildcard, names are split into words at spaces, punctuation,
// digits and capitals, and every word of the text must begin at some word of
// the record: "billing", "scheme bill" and "schemebill" all find
// "ManageSchemeBilling". A number also finds itself padded with zeros.
//
// With a Wildcard the whole text is a single pattern found anywhere in one
// field, each Wildcard being a gap: "eme%ill" finds it too. No other character
// is special.
type Text struct {
	input       string
	words       []word
	joined      string
	segments    []string
	approximate bool
}

// word is one whitespace-separated word of a text: whole, for a Whole field,
// and split as a name is.
type word struct {
	whole string
	parts []string
}

// Parse reads input; see Text and MinRunes.
func Parse(input string) Text {
	runes := 0
	for _, r := range input {
		if r != Wildcard && !unicode.IsSpace(r) {
			runes++
		}
	}
	if runes < MinRunes {
		return Text{}
	}
	if strings.ContainsRune(input, Wildcard) {
		input = strings.TrimSpace(input)
		segments := strings.Split(strings.ToLower(input), string(Wildcard))
		return Text{input: input, segments: slices.DeleteFunc(segments, func(s string) bool { return s == "" })}
	}
	fields := strings.Fields(input)
	text := Text{input: strings.Join(fields, " ")}
	for _, field := range fields {
		parts := SplitName(field)
		text.words = append(text.words, word{whole: strings.ToLower(field), parts: parts})
		text.joined += strings.Join(parts, "")
	}
	if text.joined != "" {
		text.words = slices.DeleteFunc(text.words, func(w word) bool { return len(w.parts) == 0 })
	}
	return text
}

// String is the text as typed, its outer and, but for a pattern, repeated
// spaces removed.
func (t Text) String() string { return t.input }

// IsZero reports a text too short to search.
func (t Text) IsZero() bool { return t.input == "" }

// IsPattern reports a text written with a Wildcard.
func (t Text) IsPattern() bool { return len(t.segments) != 0 }

// Segments are the lowercased literals between a pattern's wildcards, in the
// order one field must hold them.
func (t Text) Segments() []string { return slices.Clone(t.segments) }

// Approximate is t also matching misspelled words: one letter added, missing,
// wrong or swapped with the next in a word of four letters or more, two in one
// of eight or more. A pattern is unchanged.
func (t Text) Approximate() Text {
	t.approximate = !t.IsPattern()
	return t
}

// IsApproximate reports a text that also matches misspelled words.
func (t Text) IsApproximate() bool { return t.approximate }

// Match reports whether doc matches.
func (t Text) Match(doc Doc) bool { return newMatcher(t).tier(prepare(doc)) != tierNone }

// Compare orders two matching docs as every Searcher does: the ones whose
// title is the text first, then those whose title begins with it, those whose
// title fields match alone, and the rest; each by title, then by id.
func (t Text) Compare(a, b Doc) int {
	m, first, second := newMatcher(t), prepare(a), prepare(b)
	return cmp.Or(cmp.Compare(m.tier(first), m.tier(second)), cmp.Compare(first.title, second.title), cmp.Compare(first.id, second.id))
}

const (
	tierExact = iota
	tierBegins
	tierTitle
	tierField
	tierNone
)

// matcher is a Text over many docs. Names repeat their words, so it keeps how
// near each was to a misspelled one. It is used by one goroutine.
type matcher struct {
	Text
	near map[[2]string]bool
}

func newMatcher(t Text) matcher {
	m := matcher{Text: t}
	if t.approximate {
		m.near = map[[2]string]bool{}
	}
	return m
}

func (m matcher) tier(doc prepared) int {
	switch {
	case m.joined != "" && doc.joined == m.joined:
		return tierExact
	case m.joined != "" && strings.HasPrefix(doc.joined, m.joined):
		return tierBegins
	case m.matches(doc.titles):
		return tierTitle
	case m.matches(doc.fields):
		return tierField
	}
	return tierNone
}

func (m matcher) matches(fields []preparedField) bool {
	if m.IsPattern() {
		return slices.ContainsFunc(fields, m.matchesPattern)
	}
	for _, w := range m.words {
		if !slices.ContainsFunc(fields, func(field preparedField) bool { return m.matchesWord(field, w) }) {
			return false
		}
	}
	return len(m.words) != 0
}

func (m matcher) matchesPattern(field preparedField) bool {
	rest := field.lower
	for _, segment := range m.segments {
		_, after, found := strings.Cut(rest, segment)
		if !found {
			return false
		}
		rest = after
	}
	return true
}

func (m matcher) matchesWord(field preparedField, w word) bool {
	if field.whole {
		return strings.HasPrefix(field.lower, w.whole)
	}
	for _, part := range w.parts {
		if !m.beginsAt(field, part) {
			return false
		}
	}
	return len(w.parts) != 0
}

// beginsAt reports whether some word of field, with the ones after it run
// together, begins with part, or one word is part padded or misspelled.
func (m matcher) beginsAt(field preparedField, part string) bool {
	unpadded := strings.TrimLeft(part, "0")
	for i, start := range field.starts {
		if strings.HasPrefix(field.joined[start:], part) {
			return true
		}
		end := len(field.joined)
		if i+1 < len(field.starts) {
			end = field.starts[i+1]
		}
		held := field.joined[start:end]
		if unpadded != "" && held[0] == '0' && strings.TrimLeft(held, "0") == unpadded {
			return true
		}
		if m.approximate && m.isNear(part, held) {
			return true
		}
	}
	return false
}

func (m matcher) isNear(part, held string) bool {
	key := [2]string{part, held}
	near, known := m.near[key]
	if !known {
		near = Misspelled(part, held)
		m.near[key] = near
	}
	return near
}

// Misspelled reports whether typed is held but for the mistakes Approximate
// allows; both are lowercase words.
func Misspelled(typed, held string) bool {
	if typed == "" || held == "" {
		return false
	}
	a, b := []rune(typed), []rune(held)
	edits := 0
	switch {
	case unicode.IsDigit(a[0]) || unicode.IsDigit(b[0]):
	case len(a) >= 8:
		edits = 2
	case len(a) >= 4:
		edits = 1
	}
	return edits != 0 && max(len(a)-len(b), len(b)-len(a)) <= edits && distance(a, b) <= edits
}

// distance is how many letters added, removed, replaced or swapped with the
// next turn a into b.
func distance(a, b []rune) int {
	before, previous, current := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := range a {
		current[0] = i + 1
		for j := range b {
			replaced := previous[j]
			if a[i] != b[j] {
				replaced++
			}
			current[j+1] = min(previous[j+1]+1, current[j]+1, replaced)
			if i > 0 && j > 0 && a[i] == b[j-1] && a[i-1] == b[j] {
				current[j+1] = min(current[j+1], before[j-1]+1)
			}
		}
		before, previous, current = previous, current, before
	}
	return previous[len(b)]
}

// SplitName is a name's words, lowercased: runs of letters or of digits, a
// run of letters breaking where a capital starts a word.
func SplitName(name string) []string {
	var words []string
	runes := []rune(name)
	start := 0
	flush := func(end int) {
		if end > start {
			words = append(words, strings.ToLower(string(runes[start:end])))
		}
	}
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush(i)
			start = i + 1
		case i > start && breaksBefore(runes, i):
			flush(i)
			start = i
		}
	}
	flush(len(runes))
	return words
}

// breaksBefore reports whether a word starts at i, in a run of letters and
// digits: "Rate|50", "scheme|Billing" and "XML|Rule".
func breaksBefore(runes []rune, i int) bool {
	previous, r := runes[i-1], runes[i]
	if unicode.IsDigit(previous) != unicode.IsDigit(r) {
		return true
	}
	return unicode.IsUpper(r) && (!unicode.IsUpper(previous) || i+1 < len(runes) && unicode.IsLower(runes[i+1]))
}

// prepared is a doc made ready for matching; fields includes the titles.
type prepared struct {
	id     string
	title  string
	joined string
	titles []preparedField
	fields []preparedField
}

// preparedField is a field lowercased and, unless whole, its words run
// together with where each starts.
type preparedField struct {
	lower  string
	whole  bool
	joined string
	starts []int
}

func prepare(doc Doc) prepared {
	out := prepared{id: doc.ID, fields: make([]preparedField, 0, len(doc.Fields))}
	var titles []string
	for _, field := range doc.Fields {
		ready := preparedField{lower: strings.ToLower(field.Text), whole: field.Whole}
		if !field.Whole {
			for _, name := range SplitName(field.Text) {
				ready.starts = append(ready.starts, len(ready.joined))
				ready.joined += name
			}
		}
		out.fields = append(out.fields, ready)
		if field.Title {
			out.titles = append(out.titles, ready)
			titles = append(titles, ready.lower)
			out.joined += ready.joined
		}
	}
	out.title = strings.Join(titles, " ")
	return out
}
