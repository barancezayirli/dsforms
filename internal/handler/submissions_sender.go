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

// senderLabel names who wrote: by their name, then their address, and when
// there is neither, by whatever they filled in.
func senderLabel(data map[string]string) string {
	keys := sortedKeys(data)
	for _, kind := range senderKinds {
		for _, k := range keys {
			if kindOf(k) == kind && strings.TrimSpace(data[k]) != "" {
				return data[k]
			}
		}
	}
	for _, k := range keys {
		if strings.TrimSpace(data[k]) != "" {
			return data[k]
		}
	}
	return "Submission"
}

// emailOf is what was filled in as the field "email", in any capitals.
func emailOf(data map[string]string) string {
	for _, k := range sortedKeys(data) {
		if kindOf(k) == "email" && strings.TrimSpace(data[k]) != "" {
			return data[k]
		}
	}
	return ""
}

// emailUnder is the address shown under the sender's name: none when the
// address is what names them.
func emailUnder(data map[string]string) string {
	if email := emailOf(data); email != senderLabel(data) {
		return email
	}
	return ""
}

// replyTo is the link that writes to the sender, or "" when the field "email"
// holds no address. The address is escaped, so that nothing in it is read as a
// second recipient, a subject or a body.
func replyTo(data map[string]string) string {
	for _, k := range sortedKeys(data) {
		if !strings.EqualFold(k, "email") {
			continue
		}
		v := strings.TrimSpace(data[k])
		if a, err := mail.ParseAddress(v); err == nil && a.Address == v {
			return "mailto:" + url.PathEscape(v)
		}
	}
	return ""
}

// previewOf is the start of what someone wrote: their message, or, without one,
// the other fields they filled in, beside those that already name them.
func previewOf(data map[string]string) string {
	fields, message := splitSubmissionFields(data)
	if strings.TrimSpace(message) != "" {
		return message
	}
	var parts []string
	for _, f := range fields {
		if kindOf(f.Key) != "" || strings.TrimSpace(f.Value) == "" {
			continue
		}
		parts = append(parts, f.Key+" "+f.Value)
	}
	return strings.Join(parts, " · ")
}
