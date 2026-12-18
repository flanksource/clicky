// Package email describes branded notification content for Clicky's email formatter.
package email

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strings"
)

type Notification struct {
	Kind       string   `json:"kind,omitempty"`
	Brand      Brand    `json:"brand"`
	Title      string   `json:"title"`
	Context    Link     `json:"context"`
	Topic      string   `json:"topic,omitempty"`
	Card       *Card    `json:"card,omitempty"`
	Comment    *Comment `json:"comment,omitempty"`
	Action     *Link    `json:"action,omitempty"`
	Footer     string   `json:"footer,omitempty"`
	FooterLink Link     `json:"footerLink"`
}

type Brand struct {
	Name  string `json:"name"`
	Logo  string `json:"logo,omitempty"`
	Color string `json:"color,omitempty"`
}

type Link struct {
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
}

type Card struct {
	Title    Link    `json:"title"`
	Badge    string  `json:"badge,omitempty"`
	Lead     string  `json:"lead,omitempty"`
	Text     string  `json:"text,omitempty"`
	Details  []Field `json:"details,omitempty"`
	Metadata []Field `json:"metadata,omitempty"`
}

type Field struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Comment struct {
	Author string `json:"author"`
	Parts  []Part `json:"parts"`
}

type Part struct {
	Text    string `json:"text"`
	Mention bool   `json:"mention,omitempty"`
}

func (c Comment) Initials() string {
	names := strings.Fields(c.Author)
	if len(names) == 0 {
		return ""
	}
	initials := string([]rune(names[0])[0])
	if len(names) > 1 {
		initials += string([]rune(names[len(names)-1])[0])
	}
	return strings.ToUpper(initials)
}

// Decode recognizes typed notifications and explicitly tagged JSON or YAML objects.
func Decode(input any) (*Notification, error) {
	switch v := input.(type) {
	case Notification:
		return &v, nil
	case *Notification:
		if v == nil {
			return nil, errors.New("nil email notification")
		}
		return v, nil
	case map[string]any:
		if v["kind"] != "EmailNotification" {
			return nil, nil
		}
		data, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		var n Notification
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&n); err != nil {
			return nil, fmt.Errorf("decode email notification: %w", err)
		}
		return &n, nil
	}
	return nil, nil
}

//go:embed notification.gohtml
var layout string

var notification = template.Must(template.New("notification").Parse(layout))
var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (n Notification) validate() error {
	if strings.TrimSpace(n.Title) == "" {
		return errors.New("email notification requires a title")
	}
	if n.Brand.Color != "" && !hexColor.MatchString(n.Brand.Color) {
		return errors.New("email brand color must be #RRGGBB")
	}
	if n.Brand.Logo != "" && strings.TrimSpace(n.Brand.Name) == "" {
		return errors.New("email logo requires a brand name")
	}
	if n.Comment != nil && strings.TrimSpace(n.Comment.Author) == "" {
		return errors.New("email comment requires an author")
	}
	links := []Link{n.Context, n.FooterLink, {Label: n.Brand.Name, URL: n.Brand.Logo}}
	if n.Card != nil {
		if strings.TrimSpace(n.Card.Title.Label) == "" {
			return errors.New("email card requires a title")
		}
		links = append(links, n.Card.Title)
	}
	if n.Action != nil {
		if n.Action.URL == "" {
			return errors.New("email action requires a URL")
		}
		links = append(links, *n.Action)
	}
	for _, link := range links {
		if link.URL == "" {
			continue
		}
		u, err := url.Parse(link.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return fmt.Errorf("invalid email URL for %q", link.Label)
		}
		if strings.TrimSpace(link.Label) == "" {
			return errors.New("email link requires a label")
		}
	}
	return nil
}

func (n Notification) Render() (string, error) {
	if err := n.validate(); err != nil {
		return "", err
	}
	if n.Brand.Color == "" {
		n.Brand.Color = "#2652d9"
	}
	var body strings.Builder
	if err := notification.Execute(&body, n); err != nil {
		return "", fmt.Errorf("render email notification: %w", err)
	}
	return body.String(), nil
}
