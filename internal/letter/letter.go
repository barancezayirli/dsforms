// Package letter makes the one layout every email has, as a styled version and
// as plain text with the same words. It sends nothing and imports nothing from
// internal/.
package letter

// Letter is what an email says, from top to bottom.
type Letter struct {
	Brand    string // whose email it is, at the top
	Title    string
	Intro    string
	Facts    []Fact
	Body     []Span
	Items    []Item
	Button   *Link
	After    string // the quiet line under the button
	Foot     string // below the card
	FootLink *Link  // after the foot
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

// Render writes both versions of an email.
func Render(l Letter) (text, html string, err error) { panic("todo") }

// Fill puts a person's name, email and position where an owner's text has
// "{{name}}", "{{email}}" and "{{position}}". What was filled in is not the
// owner's own.
func Fill(text string, p Person) []Span { panic("todo") }
