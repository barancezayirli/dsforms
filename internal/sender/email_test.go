package sender

import (
	"errors"
	"strings"
	"testing"
)

// What is kept of a typed address, and which spellings are one mailbox. The forms and accounts
// that ask this are in notify_address_test.go of the root package.

// TestWhatIsKeptOfATypedAddress: the address alone, or nothing. An install's own mail server may
// know more kinds than anybody signs up with.
func TestWhatIsKeptOfATypedAddress(t *testing.T) { // PAY-AC39, ORG-AC36, GRD-AC26
	t.Parallel()
	const none = ""
	long := strings.Repeat("a", 64)
	for typed, want := range map[string][2]string{ // on the service, and on an install
		"ada@x.example":             {"ada@x.example", "ada@x.example"},
		" \tada@x.example \u00a0":   {"ada@x.example", "ada@x.example"},
		"Ada+News@X.Example":        {"Ada+News@x.example", "Ada+News@x.example"}, // whose capitals only that server knows
		"Ada <a@x.example>":         {"a@x.example", "a@x.example"},
		`"Ada, of X" <a@x.example>`: {"a@x.example", "a@x.example"},
		"ada@x.example.":            {"ada@x.example", "ada@x.example"},
		"иван@ПОЧТА.example":        {"иван@почта.example", "иван@почта.example"},
		"o'neil@sub.shop.example":   {"o'neil@sub.shop.example", "o'neil@sub.shop.example"},
		long + "@x.example":         {long + "@x.example", long + "@x.example"},

		"root@LocalHost":                  {none, "root@localhost"},
		`"john doe"@x.example`:            {none, `"john doe"@x.example`},
		"ada@[192.0.2.1]":                 {none, "ada@[192.0.2.1]"},
		`"a@b"@x.example`:                 {none, `"a@b"@x.example`},
		`Ops <"a b"@mail>`:                {none, `"a b"@mail`},
		long + "a@x.example":              {},
		"":                                {},
		" ":                               {},
		"ada":                             {},
		"@x.example":                      {},
		"ada@":                            {},
		"ada@.example":                    {},
		"ada@x..example":                  {},
		"a@x.example,b@x.example":         {},
		"a@x.example; b@x.example":        {},
		"<a@x.example>, <b@x.example>":    {},
		"a@x.example\r\nBcc: b@x.example": {},
		"a\u200bda@x.example":             {}, // a sign that nobody sees
		"ada\u202e@x.example":             {}, // one that turns what follows
		"ada@x exam.ple":                  {},
		"ada@b@x.example":                 {},
		"a@" + strings.Repeat("x.", 126) + "example": {}, // more than a mail server takes
	} {
		for i, where := range []string{"on the service", "on an install"} {
			got, err := OneAddress(typed, i == 1)
			if got != want[i] || (want[i] == none) != errors.Is(err, ErrNotEmail) || want[i] != none && err != nil {
				t.Errorf("PAY-AC39 %s %.80q is kept as %q, %v; want %q", where, typed, got, err, want[i])
			}
			if err != nil {
				continue
			}
			if again, err := OneAddress(got, i == 1); again != got || err != nil {
				t.Errorf("PAY-AC39 %s what is kept, %q, is read again as %q, %v", where, got, again, err)
			}
		}
	}
}

// TestOneMailboxHasOneSpelling: of the domain every letter is small, before it only A to Z. Another
// mailbox never gets the same, or somebody would say yes for it.
func TestOneMailboxHasOneSpelling(t *testing.T) { // PAY-AC39, ORG-R20
	t.Parallel()
	for typed, want := range map[string]string{
		"MIA@Box.Example":        "mia@box.example",
		"Иван@ПОЧТА.рф":          "Иван@почта.рф",      // before the "@" the server alone knows
		"\u212aim@x.example":     "\u212aim@x.example", // the sign for Kelvin is no k there
		"kim@boo\u212as.example": "kim@books.example",  // and is one in a domain
		"ada@\u0130.example":     "ada@\u0130.example", // whose small form is two signs
		`"A@B"@X.example`:        `"a@b"@x.example`,
		"NOBODY":                 "nobody",
		"":                       "",
	} {
		if got := Folded(typed); got != want {
			t.Errorf("ORG-R20 %q is %q, want %q", typed, got, want)
		}
	}
	for _, two := range [][2]string{{"kim@x.example", "\u212aim@x.example"}, {"i@x.example", "\u0130@x.example"}, {"иван@x.example", "Иван@x.example"}} {
		if Folded(two[0]) == Folded(two[1]) {
			t.Errorf("ORG-R20 %q and %q are taken for one mailbox", two[0], two[1])
		}
	}
}
