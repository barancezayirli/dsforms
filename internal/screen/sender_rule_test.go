package screen

import (
	"net/mail"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// The rule about the sender of a message (T11, A3): it is for the address that
// was read from the message, it matches that message, and no other address.

// oddSenders are what a field "email" can hold beside a plain address.
var oddSenders = []string{
	"ada@example.com", " Ada@EXAMPLE.com\t", "Ada Lind <ada@example.com>", `"Lind, Ada" <ada@example.com>`, `"ada"@example.com`, "(a note)ada@example.com",
	`"\"ada\""@example.com`, `"(a note)ada"@example.com`, `"a\\b"@example.com`, `"a,b"@example.com`, `"a b"@example.com`, `"<ada"@example.com`,
	"a\u00a0b@example.com", "a\u2003b@example.com", "a\u3000b@example.com", "a\u0085b@example.com", "a\x00b@example.com", "a\x7fb@example.com", "ada@exam\u00a0ple.com",
	"call me", "\xdc@.", "ada@localhost", "a@b@example.com", "",
}

func blankOrControl(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// asTheyWroteIt are the ways to read one address in a value, with nothing of this
// program in it: as a mail program does, and as it stands. A to Z become small.
func asTheyWroteIt(v string) []string {
	small := func(s string) string { // byte by byte: a sender can hold what is no letter at all
		out := []byte(s)
		for i, c := range out {
			if c >= 'A' && c <= 'Z' {
				out[i] = c + 'a' - 'A'
			}
		}
		return string(out)
	}
	out := []string{small(strings.TrimSpace(v))}
	if a, err := mail.ParseAddress(strings.TrimSpace(v)); err == nil {
		out = append(out, small(a.Address), small(strings.Trim((&mail.Address{Address: a.Address}).String(), "<>")))
	}
	return out
}

func FuzzARuleAboutTheSenderIsForThatSenderAlone(f *testing.F) { // GRD-D8, T11's A3
	for i, one := range oddSenders {
		f.Add(one, oddSenders[(i+1)%len(oddSenders)])
		f.Add(one, "ada@example.com")
	}
	f.Fuzz(func(t *testing.T, sender, other string) {
		address, ok := SenderAddress(map[string]string{"email": sender})
		if !ok {
			return // no button
		}
		if strings.ContainsFunc(address, blankOrControl) {
			t.Fatalf("the sender %q is read as %q, with a blank or a control character in it; want none", sender, address)
		}
		stored, err := ValidateRule(TypeEmail, address)
		if err != nil || stored != address {
			t.Fatalf("the sender %q is read as %q, and the rule made of it is for %q (%v)", sender, address, stored, err)
		}
		if !slices.Contains(asTheyWroteIt(sender), address) {
			t.Fatalf("the sender %q is read as %q, which is not what they wrote", sender, address)
		}
		for _, kind := range []string{KindBlock, KindAllow} {
			matches := func(email string) bool {
				return decide(Input{Fields: map[string]string{"email": email}, Rules: []Rule{{ID: "R1", Kind: kind, Type: TypeEmail, Value: stored}}}, false).Matched
			}
			if !matches(sender) {
				t.Errorf("the %s rule for %q does not match the message it was made from, by %q", kind, stored, sender)
			}
			if matches(other) && !slices.Contains(asTheyWroteIt(other), address) {
				t.Errorf("the %s rule for %q, made from %q, matches a message by %q", kind, stored, sender, other)
			}
		}
	})
}

func TestARuleForAnAddressWithABlankOrAControlCharacterIsRefused(t *testing.T) { // GRD-AC24, T11's A3
	t.Parallel()
	var blanks []rune
	for r := rune(1); r <= unicode.MaxRune; r++ {
		if blankOrControl(r) {
			blanks = append(blanks, r)
		}
	}
	if len(blanks) < 60 {
		t.Fatalf("only %d blanks and control characters", len(blanks))
	}
	var made, read []string
	for _, r := range append(blanks, 0) {
		for _, address := range []string{"a" + string(r) + "b@example.com", "ab@exam" + string(r) + "ple.com", `"a` + string(r) + `b"@example.com`, "Ada <a" + string(r) + "b@example.com>"} {
			if got, err := ValidateRule(TypeEmail, address); err == nil {
				made = append(made, address+" as "+got)
			}
			if got, ok := SenderAddress(map[string]string{"email": address}); ok {
				read = append(read, address+" as "+got)
			}
		}
	}
	if len(made) > 0 {
		t.Errorf("a rule is made for %d of these addresses, such as %q; want each refused", len(made), made[0])
	}
	if len(read) > 0 {
		t.Errorf("%d of these are read as a sender, such as %q; want none", len(read), read[0])
	}
	// Around it they are taken off, as when an address is pasted.
	if got, err := ValidateRule(TypeEmail, "\t ada@example.com\u00a0\n"); err != nil || got != "ada@example.com" {
		t.Errorf("with blanks around it the rule is for %q (%v), want ada@example.com", got, err)
	}
}

// domainMatches says whether a rule for example.com matches a message with these fields, and does what its kind says.
func domainMatches(t *testing.T, kind string, fields map[string]string) bool {
	t.Helper()
	got := decide(Input{Fields: fields, Rules: []Rule{{ID: "R1", Kind: kind, Type: TypeDomain, Value: "example.com"}}}, false)
	if got.Matched && got.Hold != (kind == KindBlock) {
		t.Errorf("the %s rule for example.com matches %q, and held is %v", kind, fields, got.Hold)
	}
	return got.Matched
}

// What is no sender for a button is still a message from a domain: whatever
// stands before the "@", quoted or not, the rule for the domain matches it.
func TestADomainRuleMatchesEveryAddressOfTheDomain(t *testing.T) { // spam.rules.1, T11's A3 and E5
	t.Parallel()
	addresses := []string{
		"ada@example.com", " Ada@EXAMPLE.com\t", "Ada <ada@mail.example.com>", `"Lind, Ada" <ada@example.com>`, "mailto:ada@example.com",
		"a\u00a0b@example.com", "a\u2003b@example.com", "a\u0085b@example.com", "a\x00b@example.com", "a\x7fb@example.com",
		`"\"ada\""@example.com`, `"(a note)ada"@example.com`, `"a b"@mail.example.com`, `Ada <"a b"@example.com>`, `" "@example.com`,
	}
	quoted := []rune{'\t', '\u00e9'}
	for r := ' '; r <= '~'; r++ {
		quoted = append(quoted, r)
	}
	for _, r := range quoted {
		escaped := string(r)
		if r == '"' || r == '\\' {
			escaped = `\` + escaped
		}
		addresses = append(addresses, `"a`+escaped+`b"@example.com`)
	}
	for _, address := range addresses {
		for _, one := range []struct{ kind, field string }{{KindBlock, "email"}, {KindBlock, "website"}, {KindAllow, "email"}, {KindAllow, "Email"}} {
			if !domainMatches(t, one.kind, map[string]string{one.field: address}) {
				t.Errorf("the %s rule for example.com does not match a message with %q in %q", one.kind, address, one.field)
			}
		}
	}
}

func TestADomainRuleMatchesNothingElse(t *testing.T) { // spam.rules.1, T11's E5
	t.Parallel()
	for _, other := range []string{
		"ada@notexample.com", "ada@example.com.example.org", `"ada@example.com"@example.org`, `"a b@example.com"@example.org`, `"ada@example.com" <ada@example.org>`, `"@example.com" <"a b"@example.org>`,
		"write to ada@example.com", "ada@example.com is where I am", "ada@example.org, kenji@example.com", "ada@example.org,kenji@example.com", "ada@example.org kenji@example.com",
		"example.com", "https://example.com/a", "",
	} {
		for _, kind := range []string{KindBlock, KindAllow} {
			if domainMatches(t, kind, map[string]string{"email": other}) {
				t.Errorf("the %s rule for example.com matches a message with the email %q", kind, other)
			}
		}
	}
	// An allow rule is about who sent it: the one field "email", and no other.
	for _, address := range []string{"ada@example.com", `"a b"@example.com`, "a\u00a0b@example.com"} {
		for _, fields := range []map[string]string{
			{"website": address}, {"email": "ada@example.org", "website": address}, {"email": "ada@example.org", "Email": address}, {"email": address, "EMAIL": address},
		} {
			if domainMatches(t, KindAllow, fields) {
				t.Errorf("the allow rule for example.com matches a message with the fields %q", fields)
			}
		}
	}
}
