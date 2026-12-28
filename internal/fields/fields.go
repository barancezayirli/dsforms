// Package fields is what a form accepts: any field, or only those that its owner chose, each of
// a kind and some of them required. It is pure: it reads no request and no database.
package fields

import "net/url"

// Kind is what a chosen field holds.
type Kind string

// The kinds there are, as they are stored.
const (
	Text   Kind = "text" // one line
	Email  Kind = "email"
	Number Kind = "number"
	Long   Kind = "long" // text of any length and lines
)

// Most is how many fields can be chosen for a form.
const Most = 50

// Field is a chosen one. Its name is as the owner spells it.
type Field struct {
	Name     string
	Kind     Kind
	Required bool
}

// Rules are what a form accepts. The zero value accepts nothing, so that rules that could not be
// read let nothing in.
type Rules struct {
	Any  bool    // every field is kept, and List is what was chosen before
	List []Field // in the owner's order
}

// Posted is what a visitor sent: every value under each name, and those names whose value stands
// for a file, each with the file's name alone.
type Posted struct {
	Values url.Values
	Files  map[string]string
}

// Why is why a field is refused, as the visitor reads it. It never says what they sent.
type Why string

// Problem is a chosen field that a message is refused for.
type Problem struct {
	Name string // as the owner spells it
	Why  Why
}

// What can be wrong with a field.
const (
	Missing    Why = "This is needed."
	NotEmail   Why = "This is not an email address."
	NotNumber  Why = "This is not a number."
	NotOneLine Why = "This has to be one line."
	SentTwice  Why = "This was sent twice, under two spellings."
)

// Judge gives what is kept of a message, by the owner's names, or every reason to refuse it, in
// the owner's order.
func (r Rules) Judge(posted Posted) (kept map[string]string, wrong []Problem) { panic("todo") }

// Label is a field's name as a person reads it: with a capital letter, and blanks for underscores.
func Label(name string) string { panic("todo") }
