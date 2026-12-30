// Package fields is what a form accepts: any field, or only those that its owner chose, each of
// a kind and some of them required. It is pure: it reads no request and no database.
package fields

import (
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// Kind is what a chosen field holds.
type Kind string

// The kinds there are, as they are stored.
const (
	Text   Kind = "text" // one line
	Email  Kind = "email"
	Number Kind = "number"
	Long   Kind = "long" // text of any length and lines
)

// Kinds are all of them.
var Kinds = []Kind{Text, Email, Number, Long}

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

// Posted is what a visitor sent: every value under each name, and those names whose first filled
// value stands for a file, each with the names of its files.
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
	// ofNoKind is for a field of a kind that there is none of, which takes nothing.
	ofNoKind Why = "This can't be taken."
)

// Judge gives what is kept of a message, by the owner's names, or every reason to refuse it, in
// the owner's order.
func (r Rules) Judge(posted Posted) (kept map[string]string, wrong []Problem) {
	kept = map[string]string{}
	if r.Any {
		for name, values := range posted.Values {
			switch {
			case len(values) == 0:
			case (Field{Name: name}).holdsAddress():
				kept[name] = First(values)
			default:
				kept[name] = Joined(values)
			}
		}
		return kept, nil
	}
	sent := spellings(posted.Values)
	for _, f := range r.List {
		names, ok := f.spelled(sent)
		if !ok {
			wrong = append(wrong, Problem{f.Name, SentTwice})
			continue
		}
		var values []string
		file := false
		for _, name := range names {
			values = append(values, posted.Values[name]...)
			_, is := posted.Files[name]
			file = file || is
		}
		if value, why := f.keeps(values, file); why != "" {
			wrong = append(wrong, Problem{f.Name, why})
		} else if len(names) > 0 {
			kept[f.Name] = value
		}
	}
	if len(wrong) > 0 {
		return nil, wrong
	}
	return kept, nil
}

// Files is those of what Judge keeps whose value stands for a file, each with the file's name,
// by the names that Judge gives. A chosen field that holds an address keeps no file, and one that
// came in several spellings is a file only where each is: what is typed in one has to be read.
func (r Rules) Files(posted Posted) map[string]string {
	if r.Any {
		return posted.Files
	}
	sent, out := spellings(posted.Values), map[string]string{}
	for _, f := range r.List {
		names, _ := f.spelled(sent)
		var files []string
		for _, name := range names {
			if file, is := posted.Files[name]; is {
				files = append(files, file)
			}
		}
		if len(files) > 0 && len(files) == len(names) && !f.holdsAddress() {
			out[f.Name] = Joined(files)
		}
	}
	return out
}

// folded is a name without the blanks around it and without a difference between capitals.
func folded(name string) string { return strings.ToLower(sender.TrimBlank(name)) }

// spellings are the names that were sent, by what each is folded to.
func spellings(values url.Values) map[string][]string {
	out := map[string][]string{}
	for name, v := range values {
		if len(v) > 0 {
			out[folded(name)] = append(out[folded(name)], name)
		}
	}
	return out
}

// spelled are the names of sent that are this field, in one order whatever theirs is. ok is false
// where there are several and one would have to be picked. A field that refuses nothing keeps what
// each has: a message with both was taken before the field was chosen.
func (f Field) spelled(sent map[string][]string) (names []string, ok bool) {
	names = sent[folded(f.Name)]
	if len(names) > 1 && !f.RefusesNothing() {
		return nil, false
	}
	slices.Sort(names)
	return names, true
}

// lineBreaks are what ends a line.
const lineBreaks = "\n\r\v\f\u0085\u2028\u2029"

var aNumber = regexp.MustCompile(`^[+-]?[0-9]+([.,][0-9]+)?$`)

// judge is why a value can't stand in a field, or "". file says that it stands for a file.
func judge(f Field, value string, file bool) Why {
	if sender.Blank(value) {
		if f.Required {
			return Missing
		}
		return ""
	}
	// A field named "email" is who wrote, whatever its kind.
	if f.holdsAddress() {
		if file || !isAddress(value) {
			return NotEmail
		}
	}
	switch f.Kind {
	case Email, Long:
		return ""
	case Number:
		if file || !aNumber.MatchString(sender.TrimBlank(value)) {
			return NotNumber
		}
		return ""
	case Text:
		if strings.ContainsAny(sender.TrimBlank(value), lineBreaks) {
			return NotOneLine
		}
		return ""
	default:
		return ofNoKind
	}
}

// isAddress says that a value is one address: to who sends to it, and to the check of every
// message, which takes what an email program reads.
func isAddress(value string) bool {
	_, _, readErr := sender.ReadAddress(value)
	_, parseErr := mail.ParseAddress(value)
	return readErr == nil && parseErr == nil
}

// Label is a field's name as a person reads it: with a capital letter, and blanks for underscores.
func Label(name string) string {
	read := sender.TrimBlank(strings.ReplaceAll(name, "_", " "))
	if read == "" {
		return name
	}
	first, size := utf8.DecodeRuneInString(read)
	return string(unicode.ToUpper(first)) + read[size:]
}
