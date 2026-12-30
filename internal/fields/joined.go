package fields

import (
	"net/url"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
)

// Joined is what is kept of a field that was sent with these values, in the order they came:
// all of them, joined by sender.Between, each that is empty left out and each that is the same kept once.
// One value alone stays as it was sent.
func Joined(values []string) string {
	if len(values) == 1 {
		return values[0]
	}
	kept, seen := []string{}, map[string]bool{}
	for _, v := range values {
		if filled(v) && !seen[v] {
			kept, seen[v] = append(kept, v), true
		}
	}
	return strings.Join(kept, sender.Between)
}

// First is what is kept of a field that holds an address: the first of these values that is filled
// in, as it was sent. The later ones do nothing. One value alone stays as it was sent.
func First(values []string) string {
	for _, v := range values {
		if filled(v) {
			return v
		}
	}
	return Joined(values) // none is filled in
}

func filled(value string) bool { return !sender.Blank(value) }

// holdsAddress says that a field is where an address is typed, which is no row of boxes: a field
// of the kind Email, and one named as the sender's address, whatever its kind.
func (f Field) holdsAddress() bool { return f.Kind == Email || sender.NamedAddress(f.Name) }

// RefusesNothing says that no message is refused for what it has, or lacks, under this field's
// name: it is text of any length that need not be there, and no address is asked of it.
func (f Field) RefusesNothing() bool { return !f.Required && f.Kind == Long && !f.holdsAddress() }

// keeps is what a chosen field keeps of the values that were sent under its name, or why one of
// them can't stand in it. file says that one of them stands for a file, which only an address
// asks: the value of a file is no number, by what stands behind its name.
func (f Field) keeps(sent []string, file bool) (value string, why Why) {
	if f.holdsAddress() {
		value = First(sent)
		why = judge(f, value, file)
		// An empty one that came first was taken for a field that may be left empty, and still is.
		if why != "" && !f.Required && slices.IndexFunc(sent, filled) > 0 {
			return "", ""
		}
		return value, why
	}
	value = Joined(sent)
	if !filled(value) {
		return value, judge(f, value, false)
	}
	for _, one := range sent {
		if filled(one) {
			if why = judge(f, one, false); why != "" {
				return "", why
			}
		}
	}
	return value, ""
}

// Every is what is kept where every field is taken, which refuses none: by the names that
// were sent.
func Every(sent url.Values) map[string]string {
	kept, _ := Rules{Any: true}.Judge(Posted{Values: sent})
	return kept
}

// Apart are the values with an "@" of the fields that are kept joined from several, each once,
// for who looks for an address in each.
func (r Rules) Apart(posted Posted) (out []string) {
	seen := map[string]bool{}
	add := func(f Field, values []string) {
		if len(values) < 2 || f.holdsAddress() {
			return
		}
		for _, v := range values {
			if strings.Contains(v, "@") && !seen[v] {
				out, seen[v] = append(out, v), true
			}
		}
	}
	if r.Any {
		for name := range posted.Values {
			add(Field{Name: name}, posted.Values[name])
		}
		return out
	}
	sent := spellings(posted.Values)
	for _, f := range r.List {
		names, _ := f.spelled(sent)
		var values []string
		for _, name := range names {
			values = append(values, posted.Values[name]...)
		}
		add(f, values)
	}
	return out
}
