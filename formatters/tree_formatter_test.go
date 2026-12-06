package formatters

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/flanksource/clicky/api"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/term"
)

var _ = Describe("TreeFormatter label width", func() {
	longLabel := "expected status Active but got Pending " + strings.Repeat("x", 160) + " END"
	format := func() string {
		root := &api.SimpleTreeNode{
			Label:    "suite",
			Children: []api.TreeNode{&api.SimpleTreeNode{Label: longLabel}},
		}
		return NewTreeFormatter(api.DefaultTheme(), true, nil).FormatTreeFromRoot(root)
	}

	BeforeEach(func() {
		GinkgoT().Setenv("COLUMNS", "")
		api.InvalidateTerminalSize()
		DeferCleanup(api.InvalidateTerminalSize)
	})

	It("keeps a long label whole when stderr is not a terminal", func() {
		Expect(term.IsTerminal(int(os.Stderr.Fd()))).To(BeFalse(), "spec requires stderr redirected away from a terminal")
		Expect(format()).To(ContainSubstring(longLabel))
	})

	It("truncates a long label to a pinned terminal width", func() {
		api.SetTerminalWidth(40)
		out := format()
		Expect(out).NotTo(ContainSubstring(" END"))
		Expect(out).To(ContainSubstring("…"))
	})
})

// blankGutterLine matches a rendered tree line carrying only tree-connector
// glyphs (│ ├ ╰ └ ─) and whitespace — a line where the node label contributed
// no visible content. lipgloss right-pads lines, so trailing space is ignored.
var blankGutterLine = regexp.MustCompile(`^[\s│├╰└─]*$`)

// TestFormatTreeDropsBlankGutterLines renders a tree whose first (non-last)
// child carries a multi-line label with leading, trailing, and internal blank
// lines plus trailing whitespace. A non-last child uses the "│" continuation
// gutter, so any surviving blank physical line shows up as a "│"-only line.
// Policy: every blank line in a node label is dropped, so the rendered tree has
// no blank gutter lines at all; content lines stay in order.
func TestFormatTreeDropsBlankGutterLines(t *testing.T) {
	child := &api.SimpleTreeNode{
		Label: "\nroot  \n\n\nchild line\n  \n\ntail  \n",
	}
	sibling := &api.SimpleTreeNode{Label: "sibling"}
	parent := &api.SimpleTreeNode{
		Label:    "parent",
		Children: []api.TreeNode{child, sibling},
	}

	f := NewTreeFormatter(api.DefaultTheme(), true, nil)
	out := f.FormatTreeFromRoot(parent)
	lines := strings.Split(out, "\n")

	for i, line := range lines {
		if blankGutterLine.MatchString(line) {
			t.Errorf("blank gutter line at index %d (should be dropped):\n%s", i, out)
		}
	}

	// The first child's label must sit on the branch line — leading blank gone.
	if rootLine := lines[1]; !strings.Contains(rootLine, "root") {
		t.Errorf("expected first child line to carry 'root', got %q in:\n%s", rootLine, out)
	}

	for _, want := range []string{"parent", "root", "child line", "tail", "sibling"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}

	rootIdx := strings.Index(out, "root")
	childIdx := strings.Index(out, "child line")
	tailIdx := strings.Index(out, "tail")
	if !(rootIdx < childIdx && childIdx < tailIdx) {
		t.Errorf("content lines out of order: root=%d child=%d tail=%d in:\n%s", rootIdx, childIdx, tailIdx, out)
	}
}
