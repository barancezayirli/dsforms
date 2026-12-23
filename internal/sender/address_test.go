package sender_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// T10-F3: "<...>" at the end holds the address, and a text that ends with a ">" and
// has not one address there is refused with a reason.
func TestReadAddressWithABracketAtTheEnd(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]string{
		`Ops, too <ops@b.example>`:       "ops@b.example",
		`Ops, too <"a>b"@b.example>`:     "a>b@b.example",
		`ada@b.example, <ops@b.example>`: "ops@b.example",
		`ops@b.example>`:                 "",
		`>`:                              "",
		`Ops, too <ops>`:                 "",
		`Ops <too> <ops@b.example>`:      "",
		`<a@b.example>, <ops@b.example>`: "",
	} {
		_, address, err := sender.ReadAddress(typed)
		if address != want || (err == nil) != (want != "") {
			t.Errorf("T10-F3 %q is read as %q (%v), want %q", typed, address, err, want)
		}
	}
}

// T10-1: an address that is taken as it stands is one that an email program can read
// once it is quoted. The dot at the end of a whole domain name is no part of it.
func TestABareAddressCanBeRead(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]string{
		"ada@b.example":       "ada@b.example",
		`"ada l"@b.example`:   "ada l@b.example",
		"ada l@b.example":     "ada l@b.example",
		"ada..l@b.example":    "ada..l@b.example",
		"jürgen@müller.exam":  "jürgen@müller.exam",
		"ada@b.example.":      "ada@b.example",
		"ada@b.example..":     "",
		"ada@b..example":      "",
		"ada@.example":        "",
		"ada@b.example, eve@": "",
		"ada@eve@b.example":   "",
		`"ada@b.example`:      "",
		"@b.example":          "",
		"ada":                 "",
	} {
		address, ok := sender.Bare(typed)
		if ok != (want != "") || ok && address != want {
			t.Errorf("T10-1 %q is read as %q (%v), want %q", typed, address, ok, want)
		}
	}
}

// F4-1: the dot at the end of a whole domain name is no part of an address, for who
// gets an email as for who sends it. Whatever is an address without it is the same
// one with it, alone, in brackets, with a blank beside the dot, and with a comment
// behind it, which is no part of an address either.
func FuzzADotAtTheEndOfAnAddressChangesNothing(f *testing.F) {
	for _, typed := range []string{"ada@b.example", `"ada l"@b.example`, "ada l@b.example", "ada..l@b.example", `"ada."@b.example`, `"a@d.a"@b.example`, "jürgen@müller.example", "ada@localhost", "o'brien+news/x=1@b.example", "ada.@b.example"} {
		f.Add(typed)
	}
	f.Fuzz(func(t *testing.T, typed string) {
		_, want, err := sender.ReadAddress(typed)
		bare, ok := sender.Bare(typed)
		last, _ := utf8.DecodeLastRuneInString(typed)
		if err != nil || !ok || bare != want || strings.TrimSpace(typed) != typed || strings.ContainsAny(typed, "<>") || !unicode.IsLetter(last) && !unicode.IsDigit(last) {
			return // not one address that ends with its domain, or a bracket in it is read as one around it
		}
		for _, around := range [][2]string{{"", ""}, {" ", " "}, {"<", ">"}, {"< ", " >"}, {"Ops, too <", ">"}, {"", " (Ada)"}, {"", "(Ada, Boxworks)"}, {"", " (ada@c.example)"}} {
			for _, dot := range []string{"", ".", " ."} {
				text := around[0] + typed + dot + around[1]
				if _, got, err := sender.ReadAddress(text); got != want || err != nil {
					t.Errorf("F4-1 %q is read as %q (%v), want %q", text, got, err, want)
				}
			}
		}
		if _, ok := sender.Bare(want); ok && sender.ReadsAsItself(want+".") {
			t.Errorf("F4-1 %q is said to be read as itself, and the email goes to %q", want+".", want)
		}
	})
}

// F4-2: quotes at both ends of a setting go, whatever stands between them, and so
// the address in it is the one it always was.
func FuzzTheQuotesAtTheEndsOfASettingChangeNoAddress(f *testing.F) {
	for _, q := range []string{`"`, `'`} {
		for _, typed := range []string{
			"The Owners" + q + " Club <me@x.example>", "Rock " + q + "n" + q + " Roll <me@x.example>", "Acme " + q + "Inc" + q + " <me@x.example>", q + "Acme" + q + " <me@x.example>",
			"me@x.example", "Acme <me@x.example>", q + q + "A" + q + " B" + q + " <me@x.example>", "Acme" + q + "s <me@x.example>", "", q,
		} {
			f.Add(q + typed + q)
			f.Add(" " + q + typed + q + "\n")
			f.Add(`'"` + typed + `"'`)
			f.Add(typed)
		}
		f.Add(q + "A" + q + " <me@x.example> " + q + "B" + q)
	}
	f.Fuzz(func(t *testing.T, typed string) {
		inside := strings.TrimSpace(typed)
		for len(inside) > 1 && strings.ContainsAny(inside[:1], `"'`) && inside[len(inside)-1] == inside[0] {
			inside = strings.TrimSpace(inside[1 : len(inside)-1])
		}
		_, want, refused := sender.ReadAddress(inside)
		if _, got, err := sender.ReadAddress(sender.Setting(typed)); got != want || (err == nil) != (refused == nil) {
			t.Errorf("F4-2 the address in %q is %q (%v), want %q (%v), as in %q", typed, got, err, want, refused, inside)
		}
	})
}
