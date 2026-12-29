// Package letter makes the one layout every email has, as a styled version and
// as plain text with the same words. It sends nothing, and of internal/ it asks
// only sender, to cut a name.
package letter

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// Letter is what an email says, from top to bottom.
type Letter struct {
	Brand     string // whose email it is, at the top
	By        string // the typed name the title begins with, in its own direction
	Title     string
	Intro     string
	Facts     []Fact
	MoreFacts string // what is left out of the fields, right after them
	Body      []Span
	MoreBody  string // what is left out of the body, right after it
	Items     []Item
	MoreItems string // what is left out of the list, right after it
	Button    *Link
	After     string // the quiet lines under the button
	Foot      string // below the card
	FootLink  *Link  // after the foot
	Leave     string // the whole address at which its reader leaves a waitlist, or ends these emails, after all else; "" in any other email

	Mark   bool // the Brand is the product's own name, and has its mark beside it
	Quoted bool // the body is what somebody else wrote, and is set apart in a box
	Ends   bool // Leave is where an address outside ends the emails about messages, which are no list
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

// LeaveAt is the whole address at which the person with this key leaves a waitlist, on the
// site at site.
func LeaveAt(site, waitlistID, key string) string {
	return strings.TrimRight(site, "/") + "/w/" + waitlistID + "/leave/" + key
}

// What the link after all else is called: of a waitlist email, and of one about a message to an
// address outside.
const (
	leaveIt = "Leave the list"
	endThem = "End these emails"
)

// last is the link after all else, or nil.
func (l Letter) last() *Link {
	switch {
	case l.Leave == "":
		return nil
	case l.Ends:
		return &Link{Text: endThem, URL: l.Leave}
	}
	return &Link{Text: leaveIt, URL: l.Leave}
}

// Person is who a waitlist email goes to.
type Person struct {
	Name     string
	Email    string
	Position int
}

// fill puts a person's name, email and position where an owner's text has
// "{{name}}", "{{email}}" and "{{position}}". What was filled in is not the
// owner's own. A blank that stays empty still has a span, so that Render knows
// that one was there. A position of 0 is someone who is no longer on the list.
//
// A position inside a web address is left as the address takes it, with no
// comma.
//
// An empty name takes the blank before it along: "Hi {{name}}," gives "Hi,". A
// line break stays.
func fill(text string, p Person) []Span {
	position, bare := "", ""
	if p.Position > 0 {
		position, bare = sender.Count(p.Position), strconv.Itoa(p.Position)
	}
	blanks := []struct{ mark, value string }{{"{{name}}", p.Name}, {"{{email}}", p.Email}, {"{{position}}", position}}
	whole := text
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
		before, after := text[:at], text[at+len(blanks[first].mark):]
		value := blanks[first].value
		if blanks[first].mark == "{{position}}" && inAddress(whole[:len(whole)-len(text)+at]) {
			value = bare
		}
		if blanks[first].mark == "{{name}}" && p.Name == "" {
			trimmed := strings.TrimRightFunc(before, blankInLine)
			// A blank that was the space before it, with blanks of earlier names.
			taken := trimmed != before
			if trimmed == "" {
				for len(out) > 0 && out[len(out)-1].Own {
					last := &out[len(out)-1]
					kept := strings.TrimRightFunc(last.Text, blankInLine)
					taken = taken || kept != last.Text
					if last.Text = kept; kept != "" {
						break
					}
					out = out[:len(out)-1]
				}
			}
			before = trimmed
			own(before)
			// Where the name stood apart from what follows, nothing marks its
			// place: an address before it is the owner's alone, and stays one.
			if !taken || !endsAWord(after) {
				out = append(out, Span{})
			}
		} else {
			own(before)
			out = append(out, Span{Text: value})
		}
		text = after
	}
}

// inAddress says that what follows before, with no blank in between, is part of
// a web address.
func inAddress(before string) bool {
	word := strings.ToLower(before[strings.LastIndexFunc(before, unicode.IsSpace)+1:])
	return strings.Contains(word, "http://") || strings.Contains(word, "https://")
}

// blankInLine is a blank that is not a line break.
func blankInLine(r rune) bool { return unicode.IsSpace(r) && r != '\n' && r != '\r' }

// endsAWord says that text begins with a blank or a sign that ends a word.
func endsAWord(text string) bool {
	r, _ := utf8.DecodeRuneInString(text)
	return text == "" || unicode.IsSpace(r) || strings.ContainsRune(".,;:!?)]", r)
}

// longestName is the most characters a waitlist email has of a person's name.
const longestName = 100

// emailName is a person's name as a waitlist email has it. A signup needs no
// proof that the address is one's own, so what a stranger typed as a name is one
// line of what can be seen, cut short, and left out when it holds an address.
// What is judged is what is sent. The blanks behind dots don't count to the cut.
func emailName(name string) string {
	name = sender.Cut(visible(name), longestName)
	if holdsAddress(name) {
		return ""
	}
	return apartAtDots(name)
}

// ForWaitlist is the email a waitlist sends to one person, the confirmation and
// an email to everyone alike: the waitlist's name at the top, and the owner's
// subject and text with the person filled in. It returns the subject too, which
// is the waitlist's name when nothing is left of it.
func ForWaitlist(waitlist, subject, body string, p Person) (string, Letter) {
	p.Name = emailName(p.Name)
	var title strings.Builder
	for _, s := range fill(subject, p) {
		title.WriteString(s.Text)
	}
	said := title.String()
	if sender.Blank(said) {
		said = waitlist
	}
	return said, Letter{
		Brand: waitlist,
		Title: said,
		Body:  fill(body, p),
		Foot:  "You get this because you joined " + waitlist,
	}
}
