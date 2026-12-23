package webhook

import (
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// A chat notice. A chat refuses the whole message for one part that is too long
// or empty, and reads some signs as its own, so what a visitor typed, and a
// form's name, is cut to fit, written to show as typed, and measured as sent.
// Lengths are in units of UTF-16: neither service says how it counts an emoji,
// and this is the larger number. slack.go and discord.go have what each takes.

const (
	heading  = "New Submission: "
	noName   = "Field with no name"
	cutName  = "…"
	cutValue = "… (goes on)"
)

// size is how long a text is for either service.
func size(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// fit is typed as write makes it, in at most most units. Of one that does not
// fit only the start is read: it is cut between letters, and ends in end. How
// long a sign is when written can depend on what is around it, so each length
// is measured on the text as it would be sent.
func fit(typed string, most int, write func(string) string, end string) string {
	// Writing makes no text shorter, so more than most letters never fit.
	start, letters := typed, 0
	for at := range typed {
		if letters == most {
			_, wide := utf8.DecodeRuneInString(typed[at:])
			start = typed[:at+wide]
			break
		}
		letters++
	}
	if len(start) == len(typed) {
		if whole := write(typed); size(whole) <= most {
			return whole
		}
	}
	cut := func(letters int) string {
		kept, _ := sender.Excerpt(start, letters)
		return write(kept)
	}
	tooMany := sort.Search(most+1, func(n int) bool { return size(cut(n)) > most-size(end) })
	return cut(max(tooMany-1, 0)) + end
}

// filled are the fields that a notice shows, in the order of their names. One
// without a value is not shown, and either service refuses it.
func filled(data map[string]string) []sender.Field {
	var fields []sender.Field
	for _, name := range slices.Sorted(maps.Keys(data)) {
		value := data[name]
		if strings.TrimSpace(value) == "" {
			continue
		}
		if strings.TrimSpace(name) == "" {
			name = noName
		}
		fields = append(fields, sender.Field{Key: name, Value: value})
	}
	return fields
}
