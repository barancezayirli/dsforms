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
// one with it, alone and in brackets.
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
		for _, around := range [][2]string{{"", ""}, {" ", " "}, {"<", ">"}, {"Ops, too <", ">"}} {
			_, without, refused := sender.ReadAddress(around[0] + typed + around[1])
			text := around[0] + typed + "." + around[1]
			if _, got, err := sender.ReadAddress(text); got != without || (err == nil) != (refused == nil) {
				t.Errorf("F4-1 %q is read as %q (%v), want %q (%v)", text, got, err, without, refused)
			}
		}
		if _, ok := sender.Bare(want); ok && sender.ReadsAsItself(want+".") {
			t.Errorf("F4-1 %q is said to be read as itself, and the email goes to %q", want+".", want)
		}
	})
}

// F4-2: quotes around a setting go only when they are one pair around the whole of
// it. Two texts in quotes, one at each end, keep theirs.
func TestOnlyOnePairAroundTheWholeSettingGoes(t *testing.T) {
	t.Parallel()
	same := func(typed, want string) {
		t.Helper()
		if got := sender.Setting(typed); got != want {
			t.Errorf("F4-2 the setting %q is read as %q, want %q", typed, got, want)
		}
	}
	const address = "<a@b.example>"
	for _, q := range []string{`"`, `'`} {
		for _, first := range []string{"A", "A, B", "Yılmaz & Söhne", ""} {
			for _, between := range []string{" " + address + " ", " a@b.example ", ", ", " and ", " " + address + ", " + q + "C" + q + " <c@b.example> "} {
				two := q + first + q + between + q + "B" + q
				same(two, two)
				same(" "+two+"\n", two)
			}
			if first != "" {
				same(q+first+q, first)
				same(" "+q+first+" "+address+q+"\n", first+" "+address)
			}
		}
		same(q, q)
		same(q+q, "")
		same(q+"A"+q+" "+address, q+"A"+q+" "+address)
		same("A "+q+"B"+q, "A "+q+"B"+q)
	}
	// One pair around two texts in quotes of the other kind.
	for outer, inner := range map[string]string{`"`: `'`, `'`: `"`} {
		two := inner + "A" + inner + " " + address + " " + inner + "B" + inner
		same(outer+two+outer, two)
	}
	same(`"A \"x\"" `+address+` "B"`, `"A \"x\"" `+address+` "B"`)
}
