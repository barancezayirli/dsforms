package fields

import (
	"maps"
	"slices"

	"github.com/barancezayirli/formward/internal/sender"
)

// Address is the field of a message that holds the address of whoever wrote it, by the name that
// it has in the message. ok is false where nobody gave one.
//
// It is the field "email". Where neither the message nor the form has one, and the form accepts
// only the chosen fields, it is the first of the kind Email in the list, as the list is now. A
// field that has its place and was left empty is nobody, and so are two spellings of one name.
func (r Rules) Address(data map[string]string) (field string, ok bool) {
	if field, ok = sender.EmailField(data); ok || r.Any {
		return field, ok
	}
	if slices.ContainsFunc(slices.Collect(maps.Keys(data)), sender.NamedAddress) ||
		slices.ContainsFunc(r.List, func(f Field) bool { return sender.NamedAddress(f.Name) }) {
		return "", false
	}
	first := slices.IndexFunc(r.List, func(f Field) bool { return f.Kind == Email })
	if first < 0 {
		return "", false
	}
	found := 0
	for name := range data {
		if folded(name) == folded(r.List[first].Name) {
			field = name
			found++
		}
	}
	if found != 1 || sender.Blank(data[field]) {
		return "", false
	}
	return field, true
}

// Writer is a message of this form beside where its address is.
func (r Rules) Writer(data map[string]string) sender.Writer {
	field, _ := r.Address(data)
	return sender.Writer{Data: data, At: field}
}

// Theirs says that a field of this name is where the address of whoever wrote belongs.
func (r Rules) Theirs(name string) bool {
	_, ok := r.Address(map[string]string{name: "x"})
	return ok
}
