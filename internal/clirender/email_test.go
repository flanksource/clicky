package clirender

import (
	"bytes"
	"strings"

	"github.com/flanksource/clicky/formatters"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("email output", func() {
	render := func(input, format string) (string, error) {
		var output bytes.Buffer
		err := RenderInput(nil, format, Options{
			Stdin: strings.NewReader(input), Stdout: &output,
			Format: formatters.FormatOptions{Format: "email"},
		})
		return output.String(), err
	}

	It("wraps text in a complete email document", func() {
		body, err := render("Review requested", "text")
		Expect(err).NotTo(HaveOccurred())
		Expect(body).To(And(ContainSubstring("Review requested"), ContainSubstring("</html>")))
		Expect(resolveInputOutputPath("out/*", "input.yaml", "email")).To(Equal("out/input.html"))
	})

	It("renders structured YAML with escaped content, initials and branded actions", func() {
		body, err := render(`kind: EmailNotification
title: Review requested
brand:
  name: Review
  color: "#125abc"
card:
  title:
    label: Change 123
  badge: Pending
comment:
  author: Éva de León
  parts:
    - text: "<script>unsafe</script>"
action:
  label: Open change
  url: https://example.org/123`, "yaml")
		Expect(err).NotTo(HaveOccurred())
		Expect(body).To(And(ContainSubstring(">ÉL<"), ContainSubstring("&lt;script&gt;"),
			ContainSubstring("background:#125abc"), ContainSubstring(">Pending<"),
			ContainSubstring(`href="https://example.org/123"`), ContainSubstring("</html>")))
		Expect(body).NotTo(ContainSubstring("<script"))
	})

	DescribeTable("rejects invalid notification data", func(field string) {
		_, err := render(`{"kind":"EmailNotification","title":"Review",`+field+`}`, "json")
		Expect(err).To(HaveOccurred())
	},
		Entry("unsafe action", `"action":{"label":"Go","url":"javascript:alert(1)"}`),
		Entry("CSS injection", `"brand":{"color":"red;background:url(x)"}`),
		Entry("unknown field", `"titel":"Review"`),
	)
})
