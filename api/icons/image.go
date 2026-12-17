package icons

import (
	"net/url"
	"strings"

	"github.com/flanksource/clicky/api/tailwind"
)

// imageColor colours an icon whose style names no colour. An SVG image cannot
// inherit the page's text colour and would be black, unreadable on a dark page;
// this grey shows on both themes.
const imageColor = "#6b7280"

// ImageURL is the icon as an SVG on Iconify's public API, in the colour of its
// style, for pages that render images but not web components. It is "" without a
// "set:name" Iconify name. Multi-colour sets keep their own colours.
func (i Icon) ImageURL() string {
	set, name, ok := strings.Cut(i.Iconify, ":")
	if !ok || set == "" || name == "" {
		return ""
	}
	color := imageColor
	for _, class := range strings.Fields(i.Style) {
		if strings.HasPrefix(class, "bg-") {
			continue
		}
		if hex := tailwind.Color(class); len(hex) == 7 && hex[0] == '#' {
			color = hex
		}
	}
	return "https://api.iconify.design/" + url.PathEscape(set) + "/" + url.PathEscape(name) + ".svg?color=" + url.QueryEscape(color)
}
