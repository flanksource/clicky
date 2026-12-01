package schemaform

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// longSelect is one required select of count services, each label padded to
// labelWidth characters.
func longSelect(count, labelWidth int) string {
	values := make([]string, count)
	labels := make([]string, count)
	for i := range count {
		values[i] = fmt.Sprintf("%q", fmt.Sprintf("svc-%02d", i))
		label := fmt.Sprintf("service %02d ", i)
		labels[i] = fmt.Sprintf("%q: %q", fmt.Sprintf("svc-%02d", i), label+strings.Repeat("x", max(0, labelWidth-len(label))))
	}
	return `{"type": "object", "required": ["service"], "properties": {"service": {"type": "string", "title": "Service", "enum": [` +
		strings.Join(values, ",") + `], "x-enum-labels": {` + strings.Join(labels, ",") + `}}}}`
}

// listed counts the view's lines that show an option.
func listed(view string) int {
	return strings.Count(view, "service ")
}

var _ = Describe("an open long select", func() {
	It("lists as many options as the terminal leaves room for", func() {
		const height = 40
		h := newHarness(longSelect(60, 0), height)
		Expect(h.focused()).To(Equal("service"))
		h.keys(tea.KeyEnter)
		view := h.m.View()
		Expect(listed(view)).To(BeNumerically(">", maxVisibleOptions))
		Expect(strings.Count(view, "\n") + 1).To(BeNumerically("<=", height))
	})

	It("keeps a short terminal's list to the minimum", func() {
		h := newHarness(longSelect(60, 0), 12)
		h.keys(tea.KeyEnter)
		Expect(listed(h.m.View())).To(BeNumerically(">=", maxVisibleOptions-1))
	})

	It("filters its options as the user types and chooses the first that matches", func() {
		h := newHarness(longSelect(60, 0), 40)
		h.keys(tea.KeyEnter)
		h.typed("service 4")
		view := h.m.View()
		Expect(view).To(And(ContainSubstring("service 41"), ContainSubstring("service 47")))
		Expect(view).NotTo(ContainSubstring("service 05"))
		h.keys(tea.KeyEnter)
		Expect(h.st.Values()).To(HaveKeyWithValue("service", "svc-40"))
	})

	It("cuts each option to the editor's width, so none wraps", func() {
		h := newHarness(longSelect(30, 300), 40)
		h.keys(tea.KeyEnter)
		for _, line := range strings.Split(h.m.View(), "\n") {
			Expect(lipgloss.Width(line)).To(BeNumerically("<=", 100), line)
		}
		Expect(listed(h.m.View())).To(BeNumerically(">", maxVisibleOptions))
	})
})

var _ = Describe("an option wider than its list", func() {
	It("cuts its label and keeps its badges", func() {
		option := Option{Label: "orders-api " + strings.Repeat("--flag ", 40), Badges: []Badge{{Label: "agent"}, {Label: "512 MiB"}}}
		shown := option.displayWithin(60)
		Expect(lipgloss.Width(shown)).To(BeNumerically("<=", 60))
		Expect(shown).To(And(HavePrefix("orders-api --flag"), ContainSubstring("…"), ContainSubstring("[agent]"), ContainSubstring("[512 MiB]")))
	})

	It("shows a label that fits whole", func() {
		option := Option{Label: "orders-api", Badges: []Badge{{Label: "agent"}}}
		Expect(option.displayWithin(60)).To(Equal(option.display()))
	})
})

var _ = Describe("a short select", func() {
	It("opens without a filter, taking keys as moves", func() {
		h := newHarness(longSelect(3, 0), 40)
		h.keys(tea.KeyEnter, tea.KeyDown, tea.KeyEnter)
		Expect(h.st.Values()).To(HaveKeyWithValue("service", "svc-01"))
	})
})
