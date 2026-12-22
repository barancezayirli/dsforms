package handler

import (
	"net/mail"
	"net/url"
	"sort"
	"strings"
)

// Who sent a message and what they wrote first, for every page that lists or
// shows one. A stranger chooses the field names, so each rule reads the fields
// in sorted order: two that fit must not take turns.

// senderKinds are the fields that name a sender, the best first.
var senderKinds = []string{"name", "fullname", "email", "from", "subject"}

var fieldSpacing = strings.NewReplacer(" ", "", "_", "", "-", "")

// kindOf says which of senderKinds a field is, or "". "Full Name", "full_name"
// and "fullName" are one; "company name" and "username" are none.
func kindOf(key string) string {
	plain := strings.ToLower(key)
	if fieldSpacing.Replace(plain) == "fullname" {
		return "fullname"
	}
	for _, kind := range senderKinds {
		if plain == kind {
			return kind
		}
	}
	return ""
}

func sortedKeys(data map[string]string) []string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// What a list shows of a stranger's text, in characters.
const nameShown, previewShown = 100, 200

// cut is the start of a text, for a list: a longer one ends in "…".
func cut(s string, limit int) string {
	n := 0
	for i := range s {
		if n == limit {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

// namedBy says who wrote, by their name, then their address, and when there is
// neither, by whatever they filled in. field is where the name stands, when
// that is a field that names a sender, and "" otherwise.
func namedBy(data map[string]string) (name, field string) {
	keys := sortedKeys(data)
	for _, kind := range senderKinds {
		for _, k := range keys {
			if kindOf(k) == kind && strings.TrimSpace(data[k]) != "" {
				return data[k], k
			}
		}
	}
	for _, k := range keys {
		if strings.TrimSpace(data[k]) != "" {
			return data[k], ""
		}
	}
	return "Submission", ""
}

// senderName is the sender's name whole, for the open message.
func senderName(data map[string]string) string {
	name, _ := namedBy(data)
	return name
}

// senderLabel is the sender's name in a list.
func senderLabel(data map[string]string) string {
	return cut(senderName(data), nameShown)
}

// emailField is the field "email", in any capitals, that was filled in.
func emailField(data map[string]string) string {
	for _, k := range sortedKeys(data) {
		if kindOf(k) == "email" && strings.TrimSpace(data[k]) != "" {
			return k
		}
	}
	return ""
}

// emailOf is what was filled in there.
func emailOf(data map[string]string) string {
	return data[emailField(data)]
}

// emailBeside is the address shown under the sender's name: none when the
// address is what names them.
func emailBeside(data map[string]string) string {
	if email := emailOf(data); email != senderName(data) {
		return email
	}
	return ""
}

// emailUnder is emailBeside in a list.
func emailUnder(data map[string]string) string {
	return cut(emailBeside(data), nameShown)
}

// replyTo is the link that writes to the sender, or "" when the field "email"
// holds no address. The public form accepts what mail.ParseAddress reads, so
// the address is taken out the same way, and written back with the quotes it
// needs. All but "@" is escaped, so that nothing in it is read as a second
// recipient, a subject or a body.
func replyTo(data map[string]string) string {
	for _, k := range sortedKeys(data) {
		if !strings.EqualFold(k, "email") {
			continue
		}
		if a, err := mail.ParseAddress(data[k]); err == nil {
			address := strings.Trim((&mail.Address{Address: a.Address}).String(), "<>")
			escaped := strings.NewReplacer("+", "%20", "%40", "@").Replace(url.QueryEscape(address))
			return "mailto:" + escaped
		}
	}
	return ""
}

// The fields that hold the text of a message, the best first.
var messageKeys = []string{"message", "body", "content"}

// splitSubmissionFields separates the text of a message from the other fields,
// which are returned in a stable order. Every page that shows either asks here.
func splitSubmissionFields(data map[string]string) ([]Field, string) {
	keys := sortedKeys(data)
	text := ""
	for _, want := range messageKeys {
		for _, k := range keys {
			if text == "" && strings.EqualFold(k, want) && strings.TrimSpace(data[k]) != "" {
				text = k
			}
		}
	}
	var fields []Field
	for _, k := range keys {
		if k != text || text == "" {
			fields = append(fields, Field{Key: k, Value: data[k]})
		}
	}
	if text == "" {
		return fields, ""
	}
	return fields, data[text]
}

// previewOf is the start of what someone wrote: their message, or, without one,
// the other fields they filled in, beside what names them above it.
func previewOf(data map[string]string) string {
	fields, message := splitSubmissionFields(data)
	if message != "" {
		return cut(message, previewShown)
	}
	_, named := namedBy(data)
	email := emailField(data)
	var parts []string
	for _, f := range fields {
		if f.Key == named || f.Key == email || strings.TrimSpace(f.Value) == "" {
			continue
		}
		parts = append(parts, f.Key+" "+f.Value)
	}
	return cut(strings.Join(parts, " · "), previewShown)
}
