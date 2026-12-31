package letter

import (
	_ "embed"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

//go:embed letter.html
var layout string

var page = template.Must(template.New("letter").Parse(layout))

// piece is a part of the body: text, or an address of the owner's that can be
// clicked.
type piece struct {
	Text string
	Link bool
}

// Render writes both versions of an email.
func Render(l Letter) (text, html string, err error) {
	l = tidy(l).marked()
	var b strings.Builder
	if err := page.Execute(&b, struct {
		Letter
		Pieces []piece
		Parts  []part
		Last   *Link
		Named  string
	}{l, pieces(l.Body), l.parts(), l.last(), madeWith}); err != nil {
		return "", "", fmt.Errorf("render the email: %w", err)
	}
	return plain(l), b.String(), nil
}

// tidy is the letter with every line end written as "\n" and nothing that is not
// UTF-8. The slices and links are copies.
func tidy(l Letter) Letter {
	s := func(v string) string {
		return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.ToValidUTF8(v, "\uFFFD"))
	}
	for _, v := range []*string{&l.Brand, &l.By, &l.Title, &l.Intro, &l.MoreFacts, &l.MoreBody, &l.MoreItems, &l.After, &l.Long, &l.Foot, &l.Organization, &l.Postal} {
		*v = s(*v)
	}
	l.Organization = sender.OneLine(l.Organization, sender.Breaks)
	l.Facts = append([]Fact(nil), l.Facts...)
	for i, f := range l.Facts {
		l.Facts[i] = Fact{Name: s(f.Name), Value: s(f.Value)}
	}
	l.Items = append([]Item(nil), l.Items...)
	for i, it := range l.Items {
		l.Items[i] = Item{Title: s(it.Title), Note: s(it.Note), Value: s(it.Value)}
	}
	l.Body = append([]Span(nil), l.Body...)
	for i, span := range l.Body {
		l.Body[i].Text = s(span.Text)
	}
	for _, link := range []**Link{&l.Button, &l.FootLink} {
		if *link != nil {
			*link = &Link{Text: s((*link).Text), URL: (*link).URL}
		}
	}
	return l
}

// plain is the letter as text: the same words in the same order, a blank line
// between its parts.
func plain(l Letter) string {
	var parts []string
	add := func(lines ...string) {
		var kept []string
		for _, line := range lines {
			if line != "" {
				kept = append(kept, line)
			}
		}
		if len(kept) > 0 {
			parts = append(parts, strings.Join(kept, "\n"))
		}
	}
	add(l.Brand)
	heading := strings.TrimSpace(l.By + " " + l.Title)
	if l.By != "" {
		heading = Line(strings.TrimSpace(Apart(l.By) + " " + l.Title))
	}
	add(heading)
	add(l.Intro)
	var facts []string
	for _, f := range l.Facts {
		if f.Name == "" {
			facts = append(facts, f.Value)
		} else {
			facts = append(facts, labelled(f.Name, f.Value))
		}
	}
	add(facts...)
	add(l.MoreFacts)
	var body strings.Builder
	for _, span := range l.Body {
		body.WriteString(span.Text)
	}
	add(body.String())
	add(l.MoreBody)
	for _, it := range l.Items {
		add(it.Title, it.Note, it.Value)
	}
	add(l.MoreItems)
	if l.Button != nil {
		add(l.Button.Text + ": " + l.Button.URL)
	}
	add(l.After)
	add(strings.TrimSpace(l.Long))
	foot := []string{l.Foot}
	if l.FootLink != nil {
		foot = append(foot, l.FootLink.Text+": "+l.FootLink.URL)
	}
	// The address line by line, so that an empty one makes no part of its own.
	foot = append(append(foot, l.Organization), strings.Split(l.Postal, "\n")...)
	if last := l.last(); last != nil {
		foot = append(foot, last.Text+": "+last.URL)
	}
	add(foot...)
	if l.MadeWith {
		add(madeWith)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

// part is one paragraph of the long text as it is drawn: a heading, a list or running text.
type part struct {
	Heading bool
	Words   []piece
	Items   [][]piece
}

// parts are the paragraphs of the long text. Where an address stands in one of our own, it can be clicked.
func (l Letter) parts() []part {
	if strings.TrimSpace(l.Long) == "" {
		return nil
	}
	linked := func(s string) []piece { return pieces([]Span{{Text: s, Own: l.LongOwn}}) }
	var all []part
	for i, words := range strings.Split(strings.TrimSpace(l.Long), "\n\n") {
		p := part{Heading: slices.Contains(l.LongHeadings, i)}
		if list, is := strings.CutPrefix(words, "- "); is && !p.Heading {
			for _, item := range strings.Split(list, "\n- ") {
				p.Items = append(p.Items, linked(item))
			}
		} else {
			p.Words = linked(words)
		}
		all = append(all, p)
	}
	return all
}

// blank stands for what was filled in, while the owner's text is searched for
// addresses. It is no space, so an address with a blank in it stays one word.
const blank = '\x00'

// pieces cuts the body at the addresses the owner wrote. A word with a blank in
// it is not the owner's alone, so nothing in it is a link.
func pieces(body []Span) []piece {
	var seen []rune // the body, with one blank for all that was filled in
	var filled []string
	for _, span := range body {
		if !span.Own {
			seen, filled = append(seen, blank), append(filled, span.Text)
			continue
		}
		seen = append(seen, []rune(strings.ReplaceAll(span.Text, string(blank), "\uFFFD"))...)
	}
	var out []piece
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, piece{Text: text.String()})
			text.Reset()
		}
	}
	next := 0
	write := func(r []rune) {
		for _, c := range r {
			if c != blank {
				text.WriteRune(c)
				continue
			}
			text.WriteString(filled[next])
			next++
		}
	}
	for at := 0; at < len(seen); {
		end := at
		for end < len(seen) && !unicode.IsSpace(seen[end]) {
			end++
		}
		word := seen[at:end]
		from, to := address(word)
		if to > from {
			write(word[:from])
			flush()
			out = append(out, piece{Text: string(word[from:to]), Link: true})
			write(word[to:])
		} else {
			write(word)
		}
		for at = end; at < len(seen) && unicode.IsSpace(seen[at]); at++ {
			text.WriteRune(seen[at])
		}
	}
	flush()
	return out
}

// address is where in a word a web address begins and ends; from equals to when
// there is none. Punctuation after it is not part of it, nor is a bracket that
// was not opened inside it.
func address(word []rune) (from, to int) {
	s := string(word)
	if strings.ContainsRune(s, blank) {
		return 0, 0
	}
	start, scheme := -1, ""
	for _, begins := range []string{"https://", "http://"} {
		if i := strings.Index(strings.ToLower(s), begins); i >= 0 && (start < 0 || i < start) {
			start, scheme = i, begins
		}
	}
	// ToLower can change how long a text is, so the place is checked.
	if start < 0 || start+len(scheme) > len(s) || !strings.EqualFold(s[start:start+len(scheme)], scheme) {
		return 0, 0
	}
	link := s[start:]
	if i := strings.IndexAny(link, `<>"`); i >= 0 {
		link = link[:i]
	}
	for len(link) > len(scheme) {
		last := link[len(link)-1]
		unopened := last == ')' && strings.Count(link, "(") < strings.Count(link, ")") ||
			last == ']' && strings.Count(link, "[") < strings.Count(link, "]")
		if !unopened && !strings.ContainsRune(".,;:!?'", rune(last)) {
			break
		}
		link = link[:len(link)-1]
	}
	if len(link) <= len(scheme) {
		return 0, 0
	}
	from = len([]rune(s[:start]))
	return from, from + len([]rune(link))
}
