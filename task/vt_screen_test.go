package task

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// vtScreen is a terminal emulator that remembers what was on screen after every
// Write. A terminal may repaint between any two write(2) calls, so those
// snapshots are the states a user can actually see. A synchronized update
// (DEC mode 2026) is one state, however many writes it takes.
type vtScreen struct {
	width, height int
	cells         [][]string
	row, col      int
	scrollback    []string
	frames        [][]string
	synchronized  bool
	// unsynchronized emulates a terminal without mode 2026 that repaints after
	// every control sequence, the worst a slow or chunked reader can do.
	unsynchronized bool
	parser         *ansi.Parser
}

func newVTScreen(width, height int) *vtScreen {
	s := &vtScreen{width: width, height: height, parser: ansi.NewParser()}
	for range height {
		s.cells = append(s.cells, s.blankRow())
	}
	return s
}

func (s *vtScreen) blankRow() []string {
	return slices.Repeat([]string{" "}, s.width)
}

func (s *vtScreen) Write(p []byte) (int, error) {
	var state byte
	var captured bool
	for rest := p; len(rest) > 0; {
		captured = false
		seq, width, n, next := ansi.DecodeSequence(rest, state, s.parser)
		rest, state = rest[n:], next
		if width > 0 {
			s.put(string(seq), width)
		} else {
			s.control(string(seq))
			captured = s.unsynchronized || string(seq) == ansi.ResetModeSynchronizedOutput
			if captured {
				s.frames = append(s.frames, s.lines())
			}
		}
	}
	if !s.synchronized && !captured {
		s.frames = append(s.frames, s.lines())
	}
	return len(p), nil
}

func (s *vtScreen) put(grapheme string, width int) {
	if s.col+width > s.width {
		s.col = 0
		s.lineFeed()
	}
	s.cells[s.row][s.col] = grapheme
	for i := 1; i < width; i++ {
		s.cells[s.row][s.col+i] = ""
	}
	s.col += width
}

func (s *vtScreen) lineFeed() {
	if s.row < s.height-1 {
		s.row++
		return
	}
	s.scrollback = append(s.scrollback, rowText(s.cells[0]))
	s.cells = append(s.cells[1:], s.blankRow())
}

// control applies the sequences the renderer emits. Anything else panics: an
// ignored sequence would make every assertion about the screen meaningless.
func (s *vtScreen) control(seq string) {
	switch seq {
	case "\n":
		s.col = 0 // the tty line discipline maps NL to CR NL
		s.lineFeed()
		return
	case "\r":
		s.col = 0
		return
	case "\t":
		s.col = min(s.col+8-s.col%8, s.width-1)
		return
	case ansi.SetModeSynchronizedOutput:
		s.synchronized = true
		return
	case ansi.ResetModeSynchronizedOutput:
		s.synchronized = false
		return
	}
	param, _ := s.parser.Param(0, 1)
	switch ansi.Cmd(s.parser.Command()).Final() {
	case 'A':
		s.row = max(0, s.row-param)
	case 'H':
		row, _ := s.parser.Param(0, 1)
		col, _ := s.parser.Param(1, 1)
		s.row, s.col = min(max(row, 1), s.height)-1, min(max(col, 1), s.width)-1
	case 'K':
		mode, _ := s.parser.Param(0, 0)
		// After a full row the cursor still sits on the last cell.
		from, to := min(s.col, s.width-1), s.width
		switch mode {
		case 1:
			from, to = 0, min(s.col+1, s.width)
		case 2:
			from = 0
		}
		for i := from; i < to; i++ {
			s.cells[s.row][i] = " "
		}
	case 'J':
		if mode, _ := s.parser.Param(0, 0); mode != 0 {
			panic(fmt.Sprintf("vtScreen: unsupported erase mode %d in %q", mode, seq))
		}
		for i := min(s.col, s.width-1); i < s.width; i++ {
			s.cells[s.row][i] = " "
		}
		for i := s.row + 1; i < s.height; i++ {
			s.cells[i] = s.blankRow()
		}
	case 'm':
	default:
		panic(fmt.Sprintf("vtScreen: unsupported sequence %q", seq))
	}
}

func rowText(cells []string) string {
	return strings.TrimRight(strings.Join(cells, ""), " ")
}

func (s *vtScreen) lines() []string {
	lines := make([]string, s.height)
	for i, cells := range s.cells {
		lines[i] = rowText(cells)
	}
	return lines
}

// history is everything the user can scroll back to, ending with the screen.
func (s *vtScreen) history() string {
	return strings.Join(append(slices.Clone(s.scrollback), s.lines()...), "\n")
}

var _ = Describe("vtScreen", func() {
	It("records each synchronized update in a single write exactly once", func() {
		s := newVTScreen(4, 1)
		fmt.Fprint(s, ansi.SetModeSynchronizedOutput, "a", ansi.ResetModeSynchronizedOutput,
			ansi.SetModeSynchronizedOutput, "\rb", ansi.ResetModeSynchronizedOutput)
		Expect(s.frames).To(Equal([][]string{{"a"}, {"b"}}))
	})

	It("wraps, scrolls, moves and erases like a terminal", func() {
		s := newVTScreen(4, 3)
		fmt.Fprint(s, "abcdef\n界界x")
		Expect(s.lines()).To(Equal([]string{"ef", "界界", "x"}))
		Expect(s.scrollback).To(Equal([]string{"abcd"}))
		fmt.Fprint(s, "\x1b[1A\x1b[2K\rhi", ansi.CursorHomePosition, "\x1b[31mZ\x1b[0m")
		Expect(s.lines()).To(Equal([]string{"Zf", "hi", "x"}))
		fmt.Fprint(s, "\x1b[J")
		Expect(s.lines()).To(Equal([]string{"Z", "", ""}))
		fmt.Fprint(s, "\rfull\x1b[K")
		Expect(s.lines()).To(Equal([]string{"ful", "", ""}))
	})

	It("records one visible state per write, or per synchronized update", func() {
		s := newVTScreen(4, 1)
		fmt.Fprint(s, "a")
		fmt.Fprint(s, ansi.SetModeSynchronizedOutput)
		fmt.Fprint(s, "\x1b[2K\r")
		fmt.Fprint(s, "b", ansi.ResetModeSynchronizedOutput)
		Expect(s.frames).To(Equal([][]string{{"a"}, {"b"}}))
	})
})
