// Package sender has the rules for a submission's fields, whose names a stranger
// chose: which one says who wrote, which one is the text, and how a list cuts
// them short. And for how an email address is read. The pages, the daily list and the emails all ask here. It imports
// nothing from internal/.
package sender

import (
	"maps"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// Field is a field of a submission, as it was filled in.
type Field struct{ Key, Value string }

// A stranger chooses the field names, so each rule reads the fields in sorted
// order: two that fit must not take turns.

// senderKinds are the fields that name a sender, the best first. The first
// nameKinds of them hold a person's name.
var senderKinds = []string{"name", "fullname", "email", "from", "subject"}

const nameKinds = 2

// messageKinds are the fields that hold the text of a message, the best first.
var messageKinds = []string{"message", "body", "content"}

var fieldSpacing = strings.NewReplacer(" ", "", "_", "", "-", "")

// isKind says whether a field is of a kind, in any capitals. "Full Name",
// "full_name" and "fullName" are one; "company name" and "username" are none.
func isKind(key, kind string) bool {
	if kind == "fullname" {
		key = fieldSpacing.Replace(key)
	}
	return strings.EqualFold(key, kind)
}

// Nearness says how near a field's name is to those that forms usually have, which name who
// wrote or hold the text of the message: 0 is such a name as it is listed here, in small
// letters, 1 another spelling of one, and 2 any other name.
func Nearness(key string) int {
	listed := func(kinds []string) bool { return slices.Contains(kinds, key) }
	spelled := func(kind string) bool { return isKind(key, kind) }
	switch {
	case listed(senderKinds), listed(messageKinds):
		return 0
	case slices.ContainsFunc(senderKinds, spelled), slices.ContainsFunc(messageKinds, spelled):
		return 1
	}
	return 2
}

// IsBlank is what counts as nothing where something is needed: space, and the
// byte order mark, which nobody can see. static/question.js has the same list.
func IsBlank(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' }

// TrimBlank is s without what counts as nothing at its ends.
func TrimBlank(s string) string { return strings.TrimFunc(s, IsBlank) }

// Blank says whether nothing was filled in.
func Blank(s string) bool { return TrimBlank(s) == "" }

// filledIn is the field of the best of these kinds that was filled in. ok says
// whether there is one: a field can have no name, so "" is no answer to that.
func filledIn(data map[string]string, kinds ...string) (key string, ok bool) {
	keys := slices.Sorted(maps.Keys(data))
	for _, kind := range kinds {
		for _, k := range keys {
			if isKind(k, kind) && !Blank(data[k]) {
				return k, true
			}
		}
	}
	return "", false
}

// How often what failed is tried. Every place reads it here.
const (
	// SendTries is after how many failed attempts an email that is no step of a message is
	// given up: a confirmation, one to a waitlist, one of the service itself.
	SendTries = 3
	// RunTries is how often a step of a message is tried by itself.
	RunTries = 5
)

// What a list shows of a stranger's text, in characters.
const nameShown, previewShown = 100, 200

// Cut is the start of a text, for a list: a longer one ends in "…". Blanks at
// the ends are dropped, and those between count as one. It never splits what a
// reader sees as one character.
func Cut(s string, limit int) string {
	var r []rune
	apart := false
	for _, c := range s {
		if unicode.IsSpace(c) {
			apart = len(r) > 0
			continue
		}
		if apart {
			r = append(r, ' ')
			apart = false
		}
		if r = append(r, c); len(r) > limit {
			return strings.TrimRight(string(r[:wholeSigns(r, limit)]), " ") + "…"
		}
	}
	return string(r)
}

// steppedBack is how far a cut goes back for a sign made of several characters.
// One with more parts is cut where the limit is.
const steppedBack = 32

// addsOn are characters that change the one before them, beside marks: the
// later parts of a Korean letter, skin tones, and what Unicode lists as such.
var addsOn = []*unicode.RangeTable{unicode.M, unicode.Other_Grapheme_Extend, unicode.Join_Control, {
	R16: []unicode.Range16{{Lo: 0x1160, Hi: 0x11FF, Stride: 1}, {Lo: 0xD7B0, Hi: 0xD7FB, Stride: 1}},
	R32: []unicode.Range32{{Lo: 0x1F3FB, Hi: 0x1F3FF, Stride: 1}},
}}

// takesNext are characters that join the next one to those before: the joiner
// of emoji, and the signs that join two letters in the scripts of India.
const takesNext = "\u200d\u094d\u09cd\u0acd\u0b4d\u0c4d\u0d4d"

// wholeSigns is where to cut r, at limit or a little before it, so that what a
// reader sees as one character is not split.
func wholeSigns(r []rune, limit int) int {
	for at := limit; at > 0 && at >= limit-steppedBack; at-- {
		if beginsSign(r, at) {
			return at
		}
	}
	return limit
}

// beginsSign says whether what a reader sees as one character begins at r[at].
func beginsSign(r []rune, at int) bool {
	return at == 0 || !unicode.In(r[at], addsOn...) && !strings.ContainsRune(takesNext, r[at-1]) && !splitsFlag(r, at)
}

// Letters is how many characters a reader sees in s: a letter with its marks is
// one, and so is a picture of several parts.
func Letters(s string) (n int) {
	r := []rune(s)
	for at := range r {
		if beginsSign(r, at) {
			n++
		}
	}
	return n
}

// splitsFlag says whether at is between the two halves of a flag, which are
// counted from the first half in the row.
func splitsFlag(r []rune, at int) bool {
	halves := 0
	for halves < at && unicode.Is(unicode.Regional_Indicator, r[at-1-halves]) {
		halves++
	}
	return unicode.Is(unicode.Regional_Indicator, r[at]) && halves%2 == 1 && halves <= steppedBack
}

// Name is who wrote, whole, for the open message: their name, then their
// address, and when there is neither, whatever they filled in.
func Name(data map[string]string) string {
	if k, ok := filledIn(data, senderKinds...); ok {
		return data[k]
	}
	for _, k := range slices.Sorted(maps.Keys(data)) {
		if !Blank(data[k]) {
			return data[k]
		}
	}
	return "Submission"
}

// Label is the sender's name in a list.
func Label(data map[string]string) string {
	return Cut(Name(data), nameShown)
}

// AddressName is what a field is called, in any capitals, that holds the sender's address.
const AddressName = "email"

// Email is what was filled in as AddressName, or "".
func Email(data map[string]string) string {
	if k, ok := filledIn(data, AddressName); ok {
		return data[k]
	}
	return ""
}

// EmailBeside is the address shown under the sender's name: none when the
// address is what names them.
func EmailBeside(data map[string]string) string {
	if email := Email(data); email != Name(data) {
		return email
	}
	return ""
}

// EmailUnder is EmailBeside in a list.
func EmailUnder(data map[string]string) string {
	return Cut(EmailBeside(data), nameShown)
}

// ReplyTo is the link that writes to the sender, or "" when the field "email"
// holds no address. The public form accepts what mail.ParseAddress reads, so
// the address is taken out the same way, and written back with the quotes it
// needs. All but the "@" before the domain is escaped, so that nothing in it is
// read as a second recipient, a subject or a body.
func ReplyTo(data map[string]string) string {
	for _, k := range slices.Sorted(maps.Keys(data)) {
		if !isKind(k, AddressName) {
			continue
		}
		if a, err := mail.ParseAddress(data[k]); err == nil {
			address := strings.Trim((&mail.Address{Address: a.Address}).String(), "<>")
			at := strings.LastIndex(address, "@")
			return "mailto:" + inLink(address[:at]) + "@" + inLink(address[at+1:])
		}
	}
	return ""
}

func inLink(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// Split separates the text of a message from the other fields,
// which are returned in a stable order. Every page that shows either asks here.
func Split(data map[string]string) (fields []Field, text string) {
	textKey, ok := filledIn(data, messageKinds...)
	for _, k := range slices.Sorted(maps.Keys(data)) {
		if ok && k == textKey {
			text = data[k]
		} else {
			fields = append(fields, Field{Key: k, Value: data[k]})
		}
	}
	return fields, text
}

// Preview is the start of what someone wrote: their message, or, without one,
// the other fields they filled in, beside what names them above it. A field
// without a name is shown as its value alone.
func Preview(data map[string]string) string {
	fields, text := Split(data)
	if text != "" {
		return Cut(text, previewShown)
	}
	name, named := filledIn(data, senderKinds...)
	email, mailed := filledIn(data, AddressName)
	var parts []string
	for _, f := range fields {
		if named && f.Key == name || mailed && f.Key == email || Blank(f.Value) {
			continue
		}
		parts = append(parts, f.Key+" "+f.Value)
	}
	return Cut(strings.Join(parts, " · "), previewShown)
}

// NameField is the field that holds the sender's name, when one was filled in.
func NameField(data map[string]string) (key string, ok bool) {
	return filledIn(data, senderKinds[:nameKinds]...)
}

// NameTyped is the name that was filled in, or "" when none was. A list and an
// email name a person by it.
func NameTyped(data map[string]string) string {
	if key, ok := NameField(data); ok {
		return data[key]
	}
	return ""
}

// EmailField is the field that holds the sender's address, when one was filled
// in.
func EmailField(data map[string]string) (key string, ok bool) {
	return filledIn(data, AddressName)
}

// NamedAddress says whether a field of this name would be taken for the sender's address.
func NamedAddress(name string) bool { return isKind(TrimBlank(name), AddressName) }

// Excerpt is the start of a text as it was written, line breaks and all, and
// whether something was left off. It ends at a whole word; a word longer than a
// hundred characters is cut instead, at a whole character.
func Excerpt(text string, limit int) (start string, cut bool) {
	const longestWord = 100
	text = strings.TrimRightFunc(text, unicode.IsSpace) // nothing to read
	r := []rune(text)
	if len(r) <= limit {
		return text, false
	}
	at := limit
	for at > 0 && at > limit-longestWord && !unicode.IsSpace(r[at]) {
		at--
	}
	if !unicode.IsSpace(r[at]) {
		at = wholeSigns(r, limit)
	}
	return strings.TrimRightFunc(string(r[:at]), unicode.IsSpace), true
}
