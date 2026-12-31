// Package letter makes the one layout every email has, as a styled version and
// as plain text with the same words. It sends nothing, and of internal/ it asks
// only sender, to cut a name.
package letter

import (
	"fmt"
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
	// Long is a long text to read, after all else in the card: paragraphs parted by an empty
	// line, a list as lines that begin with "- ". LongHeadings are the numbers of the paragraphs
	// that are headings, the first being 0. LongOwn says that the words are our own or an
	// owner's, so that an address in them can be clicked.
	Long         string
	LongHeadings []int
	LongOwn      bool
	Foot         string // below the card
	FootLink     *Link  // after the foot
	// Organization and Postal say who writes to a waitlist and where people can write to them, between
	// the foot and the link to leave; "" is neither. A line of Postal ends with "\n".
	Organization string
	Postal       string
	Leave        string // the whole address at which its reader leaves a waitlist, or ends these emails, after all else; "" in any other email

	// MadeWith has our name stand at the very end, in an email to a visitor who may see it.
	MadeWith bool
	// Sender is the name that the sender has in place of the configured one, "" for that one.
	Sender string

	Mark   bool // the Brand is the product's own name, and has its mark beside it
	Quoted bool // the body is what somebody else wrote, and is set apart in a box
	Theirs bool // the title, the subject and the body are what somebody else wrote
	Ends   bool // Leave is where an address outside ends the emails about messages, which are no list
}

// Foot gives the foot of an email to a waitlist, whichever kind it is: who writes, as name says
// (nil on an install, which has no name), and the postal address that postal gives, "" for none.
// Both are read as each is now. An email whose foot can't be read is not to be sent without it.
func Foot(name, postal func() (string, error)) func(*Letter) error {
	return func(l *Letter) (err error) {
		if name != nil {
			if l.Organization, err = name(); err != nil {
				return fmt.Errorf("the name of the organization: %w", err)
			}
		}
		if l.Postal, err = postal(); err != nil {
			return err
		}
		return nil
	}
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

// madeWith is what names us.
const madeWith = "Made with Formward"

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

// GiftAt is the whole address at which the key of an email opens what a form gives, on the site
// at site.
func GiftAt(site, formID, key string) string {
	return strings.TrimRight(site, "/") + "/f/" + formID + giftPath + key
}

// giftPath is what stands before the key in an address of GiftAt.
const giftPath = "/thanks/"

// Gift is the key in the button of an email of a freebie, "" in any other email. No log may tell it.
func (l Letter) Gift() string {
	if l.Button == nil {
		return ""
	}
	_, key, _ := strings.Cut(l.Button.URL, giftPath)
	return key
}

// Person is who a waitlist email goes to.
type Person struct {
	Name     string
	Email    string
	Position int

	noList bool // of an email that is of no waitlist, where "{{position}}" is a word as any other
}

// fill puts a person's name, email and position where an owner's text has
// "{{name}}", "{{email}}" and "{{position}}", the address without what stands
// behind a "+" (sender.Untagged). What was filled in is not the owner's own. A blank that stays empty still has a span, so that Render knows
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
	blanks := []struct{ mark, value string }{{"{{name}}", p.Name}, {"{{email}}", sender.Untagged(p.Email)}, {"{{position}}", position}}
	if p.noList {
		blanks = blanks[:2]
	}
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

// ForFreebie is the email that gives what a form gives: brand at the top, the owner's subject and
// text with the person filled in, one button, and why it came. The button's address is one of
// GiftAt. It returns the subject too, which is the form's name when nothing is left of it.
func ForFreebie(brand, form, subject, body string, button Link, p Person) (string, Letter) {
	p.Name, p.noList = Name(p.Name), true
	said := filled(subject, form, p)
	return said, Letter{
		Theirs: true,
		Brand:  brand,
		Title:  said,
		Body:   fill(body, p),
		Button: &button,
		Foot:   "You get this because you filled in " + Apart(form),
	}
}

// filled is an owner's subject with the person filled in, or else when nothing is left of it.
func filled(subject, or string, p Person) string {
	var title strings.Builder
	for _, s := range fill(subject, p) {
		title.WriteString(s.Text)
	}
	if said := title.String(); !sender.Blank(said) {
		return said
	}
	return or
}

// ForWaitlist is the email a waitlist sends to one person, the confirmation and
// an email to everyone alike: the waitlist's name at the top, and the owner's
// subject and text with the person filled in. It returns the subject too, which
// is the waitlist's name when nothing is left of it.
func ForWaitlist(waitlist, subject, body string, p Person) (string, Letter) {
	p.Name = Name(p.Name)
	said := filled(subject, waitlist, p)
	return said, Letter{
		Theirs: true,
		Brand:  waitlist,
		Title:  said,
		Body:   fill(body, p),
		Foot:   "You get this because you joined " + Apart(waitlist),
	}
}
