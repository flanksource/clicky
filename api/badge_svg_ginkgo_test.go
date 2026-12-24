package api

import (
	"encoding/xml"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type svgBadge struct {
	Width int    `xml:"width,attr"`
	Title string `xml:"title"`
	Rects []struct {
		X     int    `xml:"x,attr"`
		Width int    `xml:"width,attr"`
		Fill  string `xml:"fill,attr"`
	} `xml:"rect"`
	Texts []struct {
		Fill  string `xml:"fill,attr"`
		Value string `xml:",chardata"`
	} `xml:"text"`
}

func parseBadge(badge LabelBadge) svgBadge {
	GinkgoHelper()
	var parsed svgBadge
	decoder := xml.NewDecoder(strings.NewReader(badge.SVG()))
	decoder.Strict = true
	Expect(decoder.Decode(&parsed)).To(Succeed())
	return parsed
}

var _ = Describe("SVG badges", func() {
	DescribeTable("draws a status in its tone's colour beside its label",
		func(tone Tone, fill string) {
			badge := parseBadge(Status{Label: "42 passed", Tone: tone}.LabelBadge("tests"))
			Expect(badge.Title).To(Equal("tests: 42 passed"))
			Expect(badge.Rects).To(HaveLen(2))
			Expect([]string{badge.Rects[0].Fill, badge.Rects[1].Fill}).To(Equal([]string{badgeLabelColor, fill}))
			Expect([]string{badge.Texts[0].Value, badge.Texts[1].Value}).To(Equal([]string{"tests", "42 passed"}))
		},
		Entry("success", ToneSuccess, "#15803d"),
		Entry("danger", ToneDanger, "#b91c1c"),
		Entry("warning", ToneWarning, "#a16207"),
		Entry("info", ToneInfo, "#1d4ed8"),
		Entry("neutral", ToneNeutral, "#475569"),
		Entry("unset", Tone(""), "#475569"),
	)

	It("lays its parts side by side over the whole width", func() {
		badge := parseBadge(LabelBadge{Label: "lint", Value: "clean"})
		Expect(badge.Rects[1].X).To(Equal(badge.Rects[0].Width))
		Expect(badge.Width).To(Equal(badge.Rects[0].Width + badge.Rects[1].Width))
	})

	It("grows with its text, by the width of each character", func() {
		width := func(value string) int { return parseBadge(LabelBadge{Label: "tests", Value: value}).Width }
		Expect(width("2 failed, 40 passed")).To(BeNumerically(">", width("40 passed")))
		Expect(width("mmmm")).To(BeNumerically(">", width("iiii")))
		Expect(width("日本")).To(BeNumerically(">", width("ab")))
		Expect(width("éà")).To(BeNumerically("<", width("日本")))
		Expect(width("····")).To(BeNumerically("<", width("aaaa")))
	})

	It("escapes markup and drops characters XML cannot hold", func() {
		badge := parseBadge(LabelBadge{Label: `<a href="x">`, Value: "a & b\x00\n </text>"})
		Expect([]string{badge.Texts[0].Value, badge.Texts[1].Value}).To(Equal([]string{`<a href="x">`, "a & b </text>"}))
	})

	It("draws a value alone as one part, and nothing for an empty badge", func() {
		Expect(parseBadge(LabelBadge{Value: "prod"}).Rects).To(HaveLen(1))
		Expect(LabelBadge{}.SVG()).To(BeEmpty())
	})

	It("uses dark text on a light background and loads nothing external", func() {
		Expect(parseBadge(LabelBadge{Value: "prod", Color: "bg-gray-100"}).Texts[0].Fill).To(Equal("#333333"))
		Expect(parseBadge(LabelBadge{Value: "down", Color: "bg-red-600"}).Texts[0].Fill).To(Equal("#ffffff"))
		Expect(strings.ReplaceAll(LabelBadge{Label: "a", Value: "b"}.SVG(), "http://www.w3.org/2000/svg", "")).NotTo(ContainSubstring("http"))
	})
})
