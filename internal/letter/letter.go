// Package letter makes the one layout every email has, as a styled version and
// as plain text with the same words. It sends nothing and imports nothing from
// internal/.
package letter

import (
	"strconv"
	"strings"
)

// Letter is what an email says, from top to bottom.
type Letter struct {
	Brand    string // whose email it is, at the top
	Title    string
	Intro    string
	Facts    []Fact
	Body     []Span
	Items    []Item
	Button   *Link
	After    string // the quiet lines under the button
	Foot     string // below the card
	FootLink *Link  // after the foot

	Mark   bool // the Brand is the product's own name, and has its mark beside it
	Quoted bool // the body is what somebody else wrote, and is set apart in a box
}

// Fact is one field and what was filled in.
type Fact struct{ Name, Value string }

// Item is one row of a list.
type Item struct{ Title, Note, Value string }

// Link is a button, or the link in the foot.
type Link struct{ Text, URL string }

// Span is a piece of the body. Only in an owner's own text do web addresses
// become links.
type Span struct {
	Text string
	Own  bool
}

// Person is who a waitlist email goes to.
type Person struct {
	Name     string
	Email    string
	Position int
}

// Fill puts a person's name, email and position where an owner's text has
// "{{name}}", "{{email}}" and "{{position}}". What was filled in is not the
// owner's own. A blank that stays empty still has a span, so that Render knows
// that one was there. A position of 0 is someone who is no longer on the list.
func Fill(text string, p Person) []Span {
	position := ""
	if p.Position > 0 {
		position = strconv.Itoa(p.Position)
	}
	blanks := []struct{ mark, value string }{{"{{name}}", p.Name}, {"{{email}}", p.Email}, {"{{position}}", position}}
	var out []Span
	own := func(s string) {
		if s != "" {
			out = append(out, Span{Text: s, Own: true})
		}
	}
	for {
		first, at := -1, len(text)
		for i, b := range blanks {
			if n := strings.Index(text, b.mark); n >= 0 && n < at {
				first, at = i, n
			}
		}
		if first < 0 {
			own(text)
			return out
		}
		own(text[:at])
		out = append(out, Span{Text: blanks[first].value})
		text = text[at+len(blanks[first].mark):]
	}
}

// ForWaitlist is the email a waitlist sends to one person, the confirmation and
// an email to everyone alike: the waitlist's name at the top, and the owner's
// subject and text with the person filled in. It returns the subject too.
func ForWaitlist(waitlist, subject, body string, p Person) (string, Letter) {
	var title strings.Builder
	for _, s := range Fill(subject, p) {
		title.WriteString(s.Text)
	}
	return title.String(), Letter{
		Brand: waitlist,
		Title: title.String(),
		Body:  Fill(body, p),
		Foot:  "You get this because you joined " + waitlist,
	}
}
