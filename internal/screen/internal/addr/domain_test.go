package addr

import (
	"slices"
	"testing"
)

// A rule for a domain takes the addresses of it and of those below it, however
// they are written, and no text that only has the domain in it.
func TestAnAddressIsInItsDomainAndInNoOther(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, tt := range []struct {
		value, domain string
		in            bool
	}{
		{"ada@example.ru", "example.ru", true},
		{"ADA@Example.RU", "example.ru", true},
		{"  ada@example.ru  ", "example.ru", true},
		{"ada@mail.example.ru", "example.ru", true},
		{"ada@a.b.example.ru", "example.ru", true},
		{"ada@example.ru.", "example.ru", true},
		{"Ada Byron <ada@example.ru>", "example.ru", true},
		{`"ada b"@example.ru`, "example.ru", true},
		{`"ada@home.example"@example.ru`, "example.ru", true},
		{`Ada <"ada b"@mail.EXAMPLE.ru>`, "example.ru", true},

		{"ada@notexample.ru", "example.ru", false},
		{"ada@example.ru.evil.example", "example.ru", false},
		{"ada@example.ru", "mail.example.ru", false},
		{`"ada@example.ru"@home.example`, "example.ru", false},
		{"ada@ru", "ru", false},
		{"example.ru", "example.ru", false},
		{"write to ada@example.ru please", "example.ru", false},
		{"write to ada@example.ru", "example.ru", false},
		{"ada@example.ru, eve@example.ru", "example.ru", false},
		{"ada@example.ru\neve", "example.ru", false},
		{"", "example.ru", false},
		// The Kelvin sign is no "k", whatever a computer makes of it in small letters.
		{"ada@wor\u212as.example", "works.example", false},
	} {
		if got := InDomain(tt.value, tt.domain); got != tt.in {
			t.Errorf("T15-AC2 %q is in %s: %v, want %v", tt.value, tt.domain, got, tt.in)
		}
	}
}

// TestADomainIsReadWithoutTheDotAtItsEnd: it is read once. No rule has such a dot, so the domain
// with it would be compared with every rule and match none.
func TestADomainIsReadWithoutTheDotAtItsEnd(t *testing.T) { // T58
	t.Parallel()
	for value, want := range map[string][]string{
		"ada@example.ru":            {"example.ru"},
		"ada@example.ru.":           {"example.ru"},
		"Ada <ada@example.ru.>":     {"example.ru"},
		`"ada b"@example.ru.`:       {"example.ru"},
		"ada@example.ru. (at work)": {"example.ru"},
		"ada@ru.":                   {"ru."}, // 1.3.0 took it for an address
		"example.ru.":               nil,
	} {
		if got := Hosts(value); !slices.Equal(got, want) {
			t.Errorf("T58 the domains of %q are %q, want %q", value, got, want)
		}
	}
}

// A form needs no field for an address. One that has it takes one address, and two
// fields that both claim to be it are refused, as in every version so far.
func TestAMessageHasOneSenderOrNone(t *testing.T) { // T15-AC2, GRD-D27
	t.Parallel()
	for _, tt := range []struct {
		name   string
		fields map[string]string
		valid  bool
	}{
		{"no such field", map[string]string{"message": "hello"}, true},
		{"no field at all", nil, true},
		{"an address", map[string]string{"email": "ada@example.com", "message": "hello"}, true},
		{"an address with a name", map[string]string{"Email": "Ada <ada@example.com>"}, true},
		{"an address inside a company", map[string]string{"email": "ada@localhost"}, true},
		{"a field left empty", map[string]string{"email": "", "message": "hello"}, true},
		{"blanks alone", map[string]string{"Email": " \t\r\n\u00a0"}, true},
		{"two fields, one of them empty", map[string]string{"email": "", "Email": "ada@example.com"}, false},
		{"two fields, the other with blanks", map[string]string{"email": "ada@example.com", "EMAIL": "  "}, false},
		{"a text that is none", map[string]string{"email": "call me"}, false},
		{"two addresses in one field", map[string]string{"email": "ada@example.com, eve@example.com"}, false},
		{"two fields", map[string]string{"email": "ada@example.com", "Email": "eve@example.com"}, false},
		{"two fields that say the same", map[string]string{"email": "ada@example.com", "EMAIL": "ada@example.com"}, false},
		{"a text in a field of another name", map[string]string{"contact": "call me"}, true},
	} {
		if got := SenderValid(tt.fields); got != tt.valid {
			t.Errorf("T15-AC2 %s: accepted %v, want %v", tt.name, got, tt.valid)
		}
	}
}
