package sender

import (
	"maps"
	"net/mail"
	"net/url"
	"slices"
	"strings"
)

// Writer is a message beside the field that has the address of whoever wrote it, which
// fields.Rules.Address finds. Who wrote, and what a list shows of them, is asked of it.
type Writer struct {
	Data map[string]string
	At   string // the field with the address, "" for nobody
}

// byName is the message with the address of a form of which nothing is known: in the field
// AddressName.
func byName(data map[string]string) Writer {
	key, _ := filledIn(data, AddressName)
	return Writer{data, key}
}

// Email is the address, or "".
func (w Writer) Email() string {
	if w.At == "" {
		return ""
	}
	return w.Data[w.At]
}

// naming is the field that names whoever wrote: their name, then their address, then the
// other fields of senderKinds.
func (w Writer) naming() (key string, ok bool) {
	if key, ok = filledIn(w.Data, senderKinds[:nameKinds]...); ok {
		return key, true
	}
	if !Blank(w.Email()) {
		return w.At, true
	}
	return filledIn(w.Data, senderKinds[nameKinds:]...)
}

// Name is who wrote, whole, for the open message: what naming gives, and when there is
// nothing of that, whatever they filled in.
func (w Writer) Name() string {
	if k, ok := w.naming(); ok {
		return w.Data[k]
	}
	for _, k := range slices.Sorted(maps.Keys(w.Data)) {
		if !Blank(w.Data[k]) {
			return w.Data[k]
		}
	}
	return "Submission"
}

// Label is the sender's name in a list.
func (w Writer) Label() string { return Cut(w.Name(), nameShown) }

// EmailBeside is the address shown under the sender's name: none when the
// address is what names them.
func (w Writer) EmailBeside() string {
	if email := w.Email(); email != w.Name() {
		return email
	}
	return ""
}

// EmailUnder is EmailBeside in a list.
func (w Writer) EmailUnder() string { return Cut(w.EmailBeside(), nameShown) }

// ReplyTo is the link that writes to the sender, or "" when there is no address. The public
// form accepts what mail.ParseAddress reads, so the address is taken out the same way, and
// written back with the quotes it needs. All but the "@" before the domain is escaped, so
// that nothing in it is read as a second recipient, a subject or a body.
func (w Writer) ReplyTo() string {
	a, err := mail.ParseAddress(w.Email())
	if err != nil {
		return ""
	}
	address := strings.Trim((&mail.Address{Address: a.Address}).String(), "<>")
	at := strings.LastIndex(address, "@")
	return "mailto:" + inLink(address[:at]) + "@" + inLink(address[at+1:])
}

func inLink(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// Preview is the start of what someone wrote: their message, or, without one,
// the other fields they filled in, beside what names them above it. A field
// without a name is shown as its value alone.
func (w Writer) Preview() string {
	all, text := Split(w.Data)
	if text != "" {
		return Cut(text, previewShown)
	}
	name, named := w.naming()
	var parts []string
	for _, f := range all {
		if named && f.Key == name || w.At != "" && f.Key == w.At || Blank(f.Value) {
			continue
		}
		parts = append(parts, f.Key+" "+f.Value)
	}
	return Cut(strings.Join(parts, " · "), previewShown)
}
