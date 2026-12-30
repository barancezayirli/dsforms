package screen

import (
	"maps"
	"net/mail"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode"
)

// The rule about the sender of a message (T11, A3): it is for the address that
// was read from the message, it matches that message, and no other address.

// oddSenders are what a field "email" can hold beside a plain address.
var oddSenders = []string{
	"ada@example.com", " Ada@EXAMPLE.com\t", "Ada Lind <ada@example.com>", `"Lind, Ada" <ada@example.com>`, `"ada"@example.com`, "(a note)ada@example.com",
	"ada@example.com.", "Ada Lind <Ada@example.com.>", "ada@example.com..", "ada@example.com,", ".(@0.0.",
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
	var out []string
	for _, v := range []string{strings.TrimSpace(v), withoutDot(v)} {
		out = append(out, small(v))
		if a, err := mail.ParseAddress(v); err == nil {
			out = append(out, small(a.Address), small(strings.Trim((&mail.Address{Address: a.Address}).String(), "<>")))
		}
	}
	return out
}

// dotAtTheEnd is the dot of a whole domain name, and blanks beside it, where an
// address ends: at the end of a text, before a last ">", or before a last comment.
var dotAtTheEnd = regexp.MustCompile(`[\s\v\pZ\x{85}]*\.[\s\v\pZ\x{85}]*(>?[\s\v\pZ\x{85}]*(?:\([^()]*\))?)$`)

// withoutDot is a value without that dot (F4-3).
func withoutDot(v string) string {
	return dotAtTheEnd.ReplaceAllString(strings.TrimSpace(v), "$1")
}

func FuzzARuleAboutTheSenderIsForThatSenderAlone(f *testing.F) { // GRD-D8, T11's A3
	for i, one := range oddSenders {
		f.Add(one, oddSenders[(i+1)%len(oddSenders)])
		f.Add(one, "ada@example.com")
	}
	f.Fuzz(func(t *testing.T, sender, other string) {
		address, ok := SenderAddressAt(map[string]string{"email": sender}, "email")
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
			if got, ok := SenderAddressAt(map[string]string{"email": address}, "email"); ok {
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

// domainMatches says whether a rule for a domain matches a message with these fields, and does what its kind says.
func domainMatches(t *testing.T, kind, domain string, fields map[string]string) bool {
	t.Helper()
	got := decide(Input{Fields: fields, Rules: []Rule{{ID: "R1", Kind: kind, Type: TypeDomain, Value: domain}}}, false)
	if got.Matched && got.Hold != (kind == KindBlock) {
		t.Errorf("the %s rule for %s matches %q, and held is %v", kind, domain, fields, got.Hold)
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
			if !domainMatches(t, one.kind, "example.com", map[string]string{one.field: address}) {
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
			if domainMatches(t, kind, "example.com", map[string]string{"email": other}) {
				t.Errorf("the %s rule for example.com matches a message with the email %q", kind, other)
			}
		}
	}
	// An allow rule is about who sent it: the one field "email", and no other.
	for _, address := range []string{"ada@example.com", `"a b"@example.com`, "a\u00a0b@example.com"} {
		for _, fields := range []map[string]string{
			{"website": address}, {"email": "ada@example.org", "website": address}, {"email": "ada@example.org", "Email": address}, {"email": address, "EMAIL": address},
		} {
			if domainMatches(t, KindAllow, "example.com", fields) {
				t.Errorf("the allow rule for example.com matches a message with the fields %q", fields)
			}
		}
	}
}

// addedByF4 says whether a value is one that a rule for a domain matches since F4,
// when the dot at the end of a whole domain name went. It must match one with the dot
// right behind the address, or before the ">", and may match one with a blank or a
// comment beside the dot.
func addedByF4(v, domain string) (must, may bool) {
	bare := withoutDot(v)
	may = bare != strings.TrimSpace(v) && (addedByE5(bare, domain) || domainMatchedIn130(KindBlock, domain, map[string]string{"email": bare}))
	v = strings.TrimSpace(v)
	return may && (v == bare+"." && !strings.HasSuffix(bare, ">") && !strings.HasSuffix(bare, ")") || strings.HasSuffix(bare, ">") && v == strings.TrimSuffix(bare, ">")+".>"), may
}

// addedByE5 says whether a value is one of those a rule for a domain matches since
// E5, and 1.3.0 did not: an address of it with a blank or an "@" in quotes before
// the "@". It is read as a mail program does.
func addedByE5(v, domain string) bool {
	a, err := mail.ParseAddress(strings.TrimSpace(v))
	if err != nil {
		return false
	}
	at := strings.LastIndex(a.Address, "@")
	host := asciiLower130(a.Address[at+1:])
	return strings.ContainsAny(a.Address[:at], " \t@") && (host == domain || strings.HasSuffix(host, "."+domain))
}

// asIn130 fails unless a rule for a domain, of either kind, matches a message with
// this value where 1.3.0's did, and beside those only what E5 and F4 add.
func asIn130(t *testing.T, domain, v string) (added bool) {
	t.Helper()
	const other = "ada@example.org"
	added = addedByE5(v, domain)
	dotted, maybe := addedByF4(v, domain)
	for _, one := range []struct {
		kind   string
		fields map[string]string
		reads  bool // the rule looks at this value
	}{
		{KindBlock, map[string]string{"email": v}, true},
		{KindBlock, map[string]string{"email": other, "website": v}, true},
		{KindAllow, map[string]string{"email": v}, true},
		{KindAllow, map[string]string{"email": other, "website": v}, false},
		{KindAllow, map[string]string{"email": other, "Email": v}, false},
	} {
		was := domainMatchedIn130(one.kind, domain, one.fields)
		if got, want := domainMatches(t, one.kind, domain, one.fields), was || one.reads && (added || dotted); got != want && !(got && one.reads && maybe) {
			t.Errorf("the %s rule for %s with the fields %q: matches is %v, want %v; in 1.3.0 it was %v", one.kind, domain, one.fields, got, want, was)
		}
	}
	return added
}

func TestADomainRuleMatchesWhatItDidIn130(t *testing.T) { // spam.rules.1, T11's B2
	t.Parallel()
	short := []string{"a@example.com", `"a"@example.com`, `A <"a"@example.com>`}
	starts := append([]string{
		"Ada <ada@mail.example.com>", `"Ada Lind" <"a"@example.com>`, "ada@example.com (a note)", "ada@a.example.com", "ada@localhost", "ada@notexample.com", "example.com",
	}, short...)
	most := []string{ // two of them at once, in a short one
		" ", "\t", "\x00", "\u00a0", `"`, `\`, "@", "<", ">", "(", ",",
	}
	pieces := append([]string{
		"\n", "\r", "\v", "\f", "\x1f", "\x7f", "\u0085", "\u2003", "\u2028", "\u3000", "\u200b", "\ufeff", ")", "[", "]", ".", ":", ";", "=", "K", "\u212a", "\u0130", "\u00e9", "\x80", "\xff",
	}, most...)
	tried := map[string]bool{}
	try := func(v string) { tried[v] = true }
	for _, start := range append(starts, oddSenders...) {
		try(start)
		for i := range len(start) + 1 {
			for _, piece := range pieces {
				try(start[:i] + piece + start[i:])
			}
		}
	}
	for _, start := range short {
		for i := range len(start) + 1 {
			for j := i; j <= len(start); j++ {
				for _, one := range most {
					for _, two := range most {
						try(start[:i] + one + start[i:j] + two + start[j:])
					}
				}
			}
		}
	}
	// Shared out among the processors: for one alone it is long.
	var added atomic.Int64
	var all sync.WaitGroup
	values, parts := slices.Collect(maps.Keys(tried)), runtime.GOMAXPROCS(0)
	for part := range parts {
		all.Go(func() {
			for n := part; n < len(values); n += parts {
				if t.Failed() && n > 5000 { // enough is said
					return
				}
				if asIn130(t, "example.com", values[n]) {
					added.Add(1)
				}
			}
		})
	}
	all.Wait()
	// Letters that become an A to Z when they are made small are not that letter.
	for _, v := range []string{"ada@mike.example", "ada@MIKE.example", "ada@mi\u212ae.example", "ada@M\u0130KE.example", `"a b"@mi\u212ae.example`, `"a b"@a.MIKE.example`} {
		asIn130(t, "mike.example", v)
	}
	if !t.Failed() && (len(tried) < 20_000 || added.Load() < 100) {
		t.Errorf("only %d values were tried, %d of them E5's", len(tried), added.Load())
	}
}

func FuzzADomainRuleMatchesWhatItDidIn130(f *testing.F) { // spam.rules.1, T11's B2
	for _, v := range append(oddSenders, "ada@a\u00a0b.example.com", `"a b"@mail.example.com`, `Ada <"a@b"@example.com>`) {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) { asIn130(t, "example.com", v) })
}

// F4-3: the dot at the end of a whole domain name makes no difference, in a rule or in
// a message.
func TestADotAtTheEndMakesNoDifferenceToARule(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		ruleType, saved string
		typed           []string
		catches, not    []string
	}{
		{TypeEmail, "ada@example.com", []string{"ada@example.com", "ada@example.com.", " Ada@Example.com. ", "Ada <ada@example.com.>"},
			[]string{"ada@example.com", "ada@example.com.", " ADA@example.com. ", "Ada <ada@example.com>", "Ada <ada@example.com.>"},
			[]string{"ada@example.org.", "eve@example.com.", "ada@mail.example.com.", "ada@example.com..", "write to ada@example.com."}},
		{TypeDomain, "example.com", []string{"example.com", "example.com.", "@example.com.", " Example.COM. "},
			[]string{"ada@example.com", "ada@example.com.", "ada@mail.example.com.", "Ada <ada@example.com.>", `"a b"@example.com.`},
			[]string{"ada@example.org.", "ada@notexample.com.", "ada@example.com..", "ada@example.com.example.org.", "write to ada@example.com."}},
	} {
		for _, typed := range tt.typed {
			value, err := ValidateRule(tt.ruleType, typed)
			if err != nil || value != tt.saved {
				t.Errorf("F4-3 the %s rule for %q is saved for %q (%v), want %q", tt.ruleType, typed, value, err, tt.saved)
			}
		}
		stored := []string{tt.saved}
		if tt.ruleType == TypeEmail {
			stored = append(stored, tt.saved+".") // as an older version saved it
		}
		for _, value := range stored {
			for _, kind := range []string{KindBlock, KindAllow} {
				r := Rule{ID: "R1", Kind: kind, Type: tt.ruleType, Value: value}
				if problems := CheckRules([]Rule{r}); len(problems) > 0 {
					t.Errorf("F4-3 the %s rule for %q works, and is named: %s", kind, value, problems[0].Reason)
				}
				for want, some := range map[bool][]string{true: tt.catches, false: tt.not} {
					for _, email := range some {
						if got := decide(Input{Fields: map[string]string{"email": email}, Rules: []Rule{r}}, false).Matched; got != want {
							t.Errorf("F4-3 the %s rule for %q matches a message by %q: %v, want %v", kind, value, email, got, want)
						}
					}
				}
			}
		}
	}
	for _, email := range []string{"ada@example.com.", "Ada <Ada@example.com.>"} {
		if got, ok := SenderAddressAt(map[string]string{"email": email}, "email"); !ok || got != "ada@example.com" {
			t.Errorf("F4-3 the sender %q is read as %q (%v), want ada@example.com", email, got, ok)
		}
	}
	for _, wrong := range []string{"ada@example.com..", "ada@example.com,", "ada@example..com", "@example.com", "@example.com.", "ada@.", "ada@example"} {
		if got, err := ValidateRule(TypeEmail, wrong); err == nil {
			t.Errorf("F4-3 a rule is made for the address %q, as %q; want it refused", wrong, got)
		}
	}
	if got, err := ValidateRule(TypeKeyword, "example.com."); err != nil || got != "example.com." {
		t.Errorf("F4-3 the keyword example.com. is saved as %q (%v), want it as it was typed", got, err)
	}
}
