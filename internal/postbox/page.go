package postbox

import (
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// Page is the styled version of an email, as a tree.
type Page struct {
	Name  string // "" for a piece of text
	Attrs map[string]string
	Kids  []*Page
	Data  string // the text of a piece of text, a <style> or a <title>
}

// Parse reads HTML into its elements.
func Parse(source string) (*Page, error) {
	source = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !strings.ContainsRune("\t\r\n", r) {
			return unicode.ReplacementChar
		}
		return r
	}, source)
	in := xml.NewDecoder(strings.NewReader(source))
	in.Strict, in.AutoClose, in.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	top := &Page{Name: "#page"}
	open := []*Page{top}
	for {
		token, err := in.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the styled version is not HTML: %w", err)
		}
		at := open[len(open)-1]
		switch token := token.(type) {
		case xml.StartElement:
			el := &Page{Name: strings.ToLower(token.Name.Local), Attrs: map[string]string{}}
			for _, a := range token.Attr {
				el.Attrs[strings.ToLower(a.Name.Local)] = a.Value
			}
			at.Kids, open = append(at.Kids, el), append(open, el)
		case xml.EndElement:
			if len(open) > 1 {
				open = open[:len(open)-1]
			}
		case xml.CharData:
			at.Kids = append(at.Kids, &Page{Data: string(token)})
		}
	}
	if len(top.All("body")) != 1 {
		return nil, fmt.Errorf("the styled version has %d bodies", len(top.All("body")))
	}
	return top, nil
}

// All is every element with one of these names, in reading order; with no name,
// every element.
func (p *Page) All(names ...string) (out []*Page) {
	if p.Name != "" && p.Name[0] != '#' && (len(names) == 0 || slices.Contains(names, p.Name)) {
		out = append(out, p)
	}
	for _, kid := range p.Kids {
		out = append(out, kid.All(names...)...)
	}
	return out
}

var blocks = []string{"p", "div", "h1", "h2", "h3", "h4", "table", "tr", "ul", "ol", "li", "br", "hr", "blockquote", "section", "main", "header", "footer", "pre"}

// Text is what a person reads, a line for each block. The cells of a row stand
// beside each other. Line breaks in the source count only where the element
// itself, in its own style, says that they are kept.
func (p *Page) Text() string {
	var b strings.Builder
	p.read(&b, false)
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (p *Page) read(b *strings.Builder, kept bool) {
	switch {
	case p.Name == "" && kept:
		b.WriteString(Newlines(p.Data))
		return
	case p.Name == "":
		if text := words(p.Data); text != "" {
			b.WriteString(ends(p.Data, true) + text + ends(p.Data, false))
		} else if p.Data != "" {
			b.WriteByte(' ')
		}
		return
	case p.Name == "head" || p.Name == "style" || p.Name == "script":
		return
	}
	style := strings.ReplaceAll(strings.ToLower(p.Attrs["style"]), " ", "")
	kept = kept || p.Name == "pre" || strings.Contains(style, "white-space:pre")
	block := slices.Contains(blocks, p.Name)
	if said := b.String(); block && said != "" && (p.Name == "br" || !strings.HasSuffix(said, "\n")) {
		b.WriteByte('\n')
	}
	for _, kid := range p.Kids {
		kid.read(b, kept)
	}
	if block && p.Name != "br" && !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	if p.Name == "td" || p.Name == "th" {
		b.WriteByte(' ')
	}
}

// ends is the space a text begins or ends with, as one space.
func ends(s string, first bool) string {
	trimmed := strings.TrimRight(s, " \t\r\n")
	if first {
		trimmed = strings.TrimLeft(s, " \t\r\n")
	}
	if trimmed != s {
		return " "
	}
	return ""
}

// Links is where every link leads, in reading order.
func (p *Page) Links() []string {
	out := []string{}
	for _, a := range p.All("a", "area") {
		if to, found := a.Attrs["href"]; found {
			out = append(out, to)
		}
	}
	return out
}

// Shape is the page without its words: every element with its attributes. Two
// emails of one shape differ in their words alone. Where a link leads is not
// part of it, nor is a line break.
func (p *Page) Shape() string {
	var out []string
	for _, el := range p.All() {
		if el.Name == "br" {
			continue
		}
		line := el.Name
		for _, name := range slices.Sorted(maps.Keys(el.Attrs)) {
			value := el.Attrs[name]
			if name == "href" {
				value = "…"
			}
			line += fmt.Sprintf(" %s=%q", name, value)
		}
		if el.Name == "style" {
			line += " " + el.inside()
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func (p *Page) inside() string {
	var b strings.Builder
	for _, kid := range p.Kids {
		b.WriteString(kid.Data)
	}
	return b.String()
}

// passive are the elements that load nothing and do nothing.
var passive = []string{
	"html", "head", "meta", "title", "style", "body", "div", "span", "p", "br", "hr", "a", "strong", "b", "em", "small",
	"h1", "h2", "h3", "h4", "table", "thead", "tbody", "tr", "td", "th", "center", "pre", "ul", "ol", "li", "main", "header", "footer", "section",
}

// LoadsNothing fails on an element that can load or do something, on an address
// anywhere but in a link, and on a link that leads anywhere but to these.
func (e Email) LoadsNothing(t testing.TB, links ...string) {
	t.Helper()
	for _, fault := range e.Page.faults(links) {
		t.Errorf("%s:\n%.3000s", fault, e.HTML)
	}
}

func (p *Page) faults(links []string) (out []string) {
	for _, to := range p.Links() {
		if !slices.Contains(links, to) {
			out = append(out, fmt.Sprintf("a link leads to %q, want only %q", to, links))
		}
	}
	for _, el := range p.All() {
		if !slices.Contains(passive, el.Name) {
			out = append(out, fmt.Sprintf("the email has a <%s>", el.Name))
		}
		styles := el.Attrs["style"]
		if el.Name == "style" {
			styles = el.inside()
		}
		for _, loads := range []string{"url(", "@import", "@font-face", "//", "expression(", `\`} {
			if strings.Contains(strings.ToLower(styles), loads) {
				out = append(out, fmt.Sprintf("the style of a <%s> has %q", el.Name, loads))
			}
		}
		for name, value := range el.Attrs {
			switch {
			case name == "href" && el.Name == "a", name == "style", name == "xmlns":
			case slices.Contains([]string{"src", "srcset", "background", "poster", "data", "action", "href", "http-equiv", "ping"}, name),
				strings.HasPrefix(name, "on"), strings.Contains(value, "//"):
				out = append(out, fmt.Sprintf("a <%s> has %s=%q", el.Name, name, value))
			}
		}
	}
	return out
}
