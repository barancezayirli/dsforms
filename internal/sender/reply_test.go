package sender_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/sender"
)

// The link that answers a message is made of what a stranger typed. It opens an
// email to that one person, and nothing they typed becomes a second recipient, a
// subject or a text.
func TestAReplyGoesToTheOneWhoWroteAndNobodyElse(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, tt := range []struct {
		name string
		data map[string]string
		link string
	}{
		{"an address", map[string]string{"email": "ada@example.com"}, "mailto:ada@example.com"},
		{"in any capitals", map[string]string{"EMail": "ada@example.com"}, "mailto:ada@example.com"},
		{"with a name", map[string]string{"email": "Ada Byron <ada@example.com>"}, "mailto:ada@example.com"},
		{"a plus sign is not a blank", map[string]string{"email": "ada+news@example.com"}, "mailto:ada%2Bnews@example.com"},
		{"a subject and a copy", map[string]string{"email": "ada?subject=Hi&cc=eve@example.com"}, "mailto:ada%3Fsubject%3DHi%26cc%3Deve@example.com"},
		{"a second person in quotes", map[string]string{"email": `"eve,ada"@example.com`}, "mailto:%22eve%2Cada%22@example.com"},
		{"a blank in quotes", map[string]string{"email": `"ada b"@example.com`}, "mailto:%22ada%20b%22@example.com"},
		{"no address", map[string]string{"email": "call me"}, ""},
		{"two addresses", map[string]string{"email": "ada@example.com, eve@example.com"}, ""},
		{"nothing typed", map[string]string{"email": ""}, ""},
		{"an address in another field", map[string]string{"message": "ada@example.com"}, ""},
		{"no field", nil, ""},
	} {
		link := fields.Rules{Any: true}.Writer(tt.data).ReplyTo()
		if link != tt.link {
			t.Errorf("T15-AC2 %s: the reply is %q, want %q", tt.name, link, tt.link)
		}
		if link == "" {
			continue
		}
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "mailto" || u.RawQuery != "" || strings.Contains(u.Opaque, ",") {
			t.Errorf("T15-AC2 %s: a browser reads %q as more than one address (%+v, %v)", tt.name, link, u, err)
		}
	}
}

// Who wrote is named once: the address stands under the name, and is left out where
// it is the name.
func TestTheAddressStandsUnderTheNameUnlessItIsTheName(t *testing.T) { // T15-AC2
	t.Parallel()
	long := strings.Repeat("a", 120) + "@example.com"
	for _, tt := range []struct {
		name                 string
		data                 map[string]string
		email, beside, under string
		nameField, mailField string
	}{
		{"a name and an address", map[string]string{"Name": "Ada", "email": "ada@example.com", "message": "hi"},
			"ada@example.com", "ada@example.com", "ada@example.com", "Name", "email"},
		{"an address alone", map[string]string{"EMAIL": "ada@example.com", "message": "hi"}, "ada@example.com", "", "", "", "EMAIL"},
		{"a name alone", map[string]string{"name": "Ada"}, "", "", "", "name", ""},
		{"blank ones", map[string]string{"name": " ", "email": " ", "city": "London"}, "", "", "", "", ""},
		{"a byte order mark in each, which is nothing to read (S3)", map[string]string{"name": "\uFEFF", "email": " \uFEFF", "city": "London"}, "", "", "", "", ""},
		{"a long address, cut in a list alone", map[string]string{"name": "Ada", "email": long}, long, long, long[:100] + "…", "name", "email"},
		{"none", map[string]string{"city": "London"}, "", "", "", "", ""},
	} {
		who := fields.Rules{Any: true}.Writer(tt.data)
		if got := who.Email(); got != tt.email {
			t.Errorf("T15-AC2 %s: the address is %q, want %q", tt.name, got, tt.email)
		}
		if got := who.EmailBeside(); got != tt.beside {
			t.Errorf("T15-AC2 %s: under the name of the open message stands %q, want %q", tt.name, got, tt.beside)
		}
		if got := who.EmailUnder(); got != tt.under {
			t.Errorf("T15-AC2 %s: under the name in a list stands %q, want %q", tt.name, got, tt.under)
		}
		if got, ok := sender.NameField(tt.data); got != tt.nameField || ok != (tt.nameField != "") {
			t.Errorf("T15-AC2 %s: the name is in the field %q (%v), want %q", tt.name, got, ok, tt.nameField)
		}
		if got, ok := sender.EmailField(tt.data); got != tt.mailField || ok != (tt.mailField != "") {
			t.Errorf("T15-AC2 %s: the address is in the field %q (%v), want %q", tt.name, got, ok, tt.mailField)
		}
	}
}

// What can't be one address is refused, with a reason, and is never sent to the
// part of it that can.
func TestATextThatIsNotOneAddressIsRefused(t *testing.T) { // T15-AC2
	t.Parallel()
	for typed, reason := range map[string]string{
		"":                                 "there is none",
		"  ":                               "there is none",
		"ada@b.example\r\nBcc: eve@c.test": "it has a line break or a control character in it",
		"ada@b.example\u2028eve@c.test":    "it has a line break or a control character in it",
		"ada@b.example eve@c.test":         "it is more than one address",
		"ada l":                            "it is not an address",
	} {
		_, address, err := sender.ReadAddress(typed)
		if err == nil || address != "" || !strings.Contains(err.Error(), reason) {
			t.Errorf("T15-AC2 %q is read as %q (%v), want it refused: %s", typed, address, err, reason)
		}
	}
	// A name in quotes loses them, and what was escaped inside them, also where an
	// email program can't read the whole.
	name, address, err := sender.ReadAddress(`"Ada \"the\" L" <ada..l@b.example>`)
	if name != `Ada "the" L` || address != "ada..l@b.example" || err != nil {
		t.Errorf("T15-AC2 the name is read as %q and the address as %q (%v)", name, address, err)
	}
}
