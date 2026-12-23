package screen

import (
	"net"
	"net/mail"
	"strings"
	"testing"
)

// TestCheckRulesFindsRulesThatCanNeverFire is the regression test for a rule
// that fails open in silence.
//
// A block rule is stored normalised, and matching compares against that stored
// form. So a rule stored under an older normalisation can be permanently
// unmatchable: "bot@localhost" was accepted by the pre-seal validator, which did
// not require a dot after the @, and today's Canonical does — meaning matching
// can never produce that value. The rule sits on the rules screen looking active
// while protecting nothing, and nothing tells the operator.
//
// That is the same shape as the three bypasses: a wrong answer that looks like a
// right one. The difference is that this one can be detected exactly, by asking
// whether the stored value still round-trips through the validator.
func TestCheckRulesFindsRulesThatCanNeverFire(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		rule    Rule
		wantBad bool
		reason  string
	}{
		{"a normal email rule", Rule{ID: "1", Kind: KindBlock, Type: TypeEmail, Value: "bot@example.com"}, false, ""},
		{"a normal domain rule", Rule{ID: "2", Kind: KindBlock, Type: TypeDomain, Value: "example.com"}, false, ""},
		{"a normal cidr rule", Rule{ID: "3", Kind: KindBlock, Type: TypeCIDR, Value: "203.0.113.0/24"}, false, ""},
		{"a keyword rule", Rule{ID: "4", Kind: KindBlock, Type: TypeKeyword, Value: "casino"}, false, ""},

		// Stored by an older binary under a normalisation this one cannot produce.
		{"legacy: no dot in the domain", Rule{ID: "5", Kind: KindBlock, Type: TypeEmail, Value: "bot@localhost"}, true,
			"the old validator allowed it; Canonical requires a dot"},
		{"legacy: not normalised at all", Rule{ID: "6", Kind: KindBlock, Type: TypeEmail, Value: "Bot <bot@example.com>"}, true,
			"stored in display-name form, which matching reduces away"},
		{"legacy: uppercase never folded", Rule{ID: "7", Kind: KindBlock, Type: TypeDomain, Value: "Example.COM"}, true,
			"matching lowercases, so this can never be produced"},

		// Corrupt beyond normalisation.
		// Individually valid fields, inert in combination: Match skips keyword
		// rules and Keywords() takes only block-kind ones, so this scores
		// nothing while being displayed among the working keywords.
		{"an allow keyword", Rule{ID: "11", Kind: KindAllow, Type: TypeKeyword, Value: "casino"}, true,
			"an allow-kind keyword is consulted by neither the matcher nor the scorer"},

		{"unknown kind", Rule{ID: "8", Kind: "BLOCK", Type: TypeEmail, Value: "bot@example.com"}, true,
			"Match iterates only allow and block, so this is skipped entirely"},
		{"unknown type", Rule{ID: "9", Kind: KindBlock, Type: "nonsense", Value: "x"}, true, "no matcher for this type"},
		{"empty value", Rule{ID: "10", Kind: KindBlock, Type: TypeEmail, Value: ""}, true, "matches nothing"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			problems := CheckRules([]Rule{tt.rule})
			if tt.wantBad && len(problems) == 0 {
				t.Errorf("CheckRules found no problem with %+v — %s", tt.rule, tt.reason)
			}
			if !tt.wantBad && len(problems) != 0 {
				t.Errorf("CheckRules flagged a healthy rule: %v", problems)
			}
			if tt.wantBad && len(problems) == 1 && problems[0].RuleID != tt.rule.ID {
				t.Errorf("problem names rule %q, want %q", problems[0].RuleID, tt.rule.ID)
			}
		})
	}
}

// A flagged rule must genuinely be unmatchable — otherwise the warning is noise,
// and an operator who deletes a working rule because of it is worse off.
func TestCheckRulesOnlyFlagsRulesThatReallyCannotMatch(t *testing.T) {
	t.Parallel()

	// The value this rule was meant to block, submitted exactly.
	dead := Rule{ID: "d", Kind: KindBlock, Type: TypeEmail, Value: "bot@localhost"}
	if len(CheckRules([]Rule{dead})) == 0 {
		t.Fatal("expected the legacy rule to be flagged")
	}
	sc := New(8)
	v := sc.Decide(Input{FormID: "f", Fields: map[string]string{"email": "bot@localhost"},
		IP: "1.2.3.4", Rules: []Rule{dead}, Threshold: DefaultThreshold})
	if v.Matched {
		t.Error("the rule flagged as dead actually matched; the warning would be wrong")
	}

	live := Rule{ID: "l", Kind: KindBlock, Type: TypeEmail, Value: "bot@example.com"}
	if p := CheckRules([]Rule{live}); len(p) != 0 {
		t.Fatalf("healthy rule flagged: %v", p)
	}
	v = sc.Decide(Input{FormID: "f2", Fields: map[string]string{"email": "bot@example.com"},
		IP: "1.2.3.4", Rules: []Rule{live}, Threshold: DefaultThreshold})
	if !v.Matched {
		t.Error("the rule passed as healthy did not match")
	}
}

// realAddress says whether a text is an address that a person can have: one that a
// mail program reads as it stands, without quotes, a name or a blank.
func realAddress(text string) bool {
	a, err := mail.ParseAddress(text)
	return err == nil && a.Address == text && !strings.ContainsFunc(text, blankOrControl)
}

// everMatches says whether the screener matches some message with a rule: one with a
// real address, a real IP address, or a text. It asks the screener, with messages
// that are made of the value in every way it could stand in one.
func everMatches(r Rule) bool {
	r.ID = "R1"
	plain := strings.TrimSpace(r.Value)
	matches := func(in Input) bool { // a keyword is no match but adds to the score
		in.Threshold = MaxThreshold
		without := decide(in, false)
		in.Rules = []Rule{r}
		with := decide(in, false)
		return with.Matched && with.MatchedRuleID == r.ID || !with.Matched && with.Score > without.Score
	}
	if matches(Input{Fields: map[string]string{"message": "Look at " + plain + " now"}}) {
		return true
	}
	ips := []string{plain}
	if ip, _, err := net.ParseCIDR(plain); err == nil {
		ips = append(ips, ip.String())
	}
	for _, text := range ips {
		if ip := net.ParseIP(text); ip != nil && matches(Input{IP: ip.String()}) {
			return true
		}
	}
	as := []string{plain, strings.TrimSuffix(plain, ".")}
	if a, err := mail.ParseAddress(plain); err == nil {
		as = append(as, a.Address)
	}
	for _, v := range as {
		for _, text := range []string{v, "ada@" + v, "ada@mail." + v} {
			if realAddress(text) && matches(Input{Fields: map[string]string{"email": text}}) {
				return true
			}
		}
	}
	return false
}

func TestARuleIsNamedAsDeadExactlyWhenItMatchesNoMessage(t *testing.T) { // GRD-AC24, spam.rules.5, T11's M1
	t.Parallel()
	works := map[string][]string{
		TypeEmail: {"ada@example.com", "ada+news@example.com", "ada@xn--exmple-cua.com", "ada@ex_ample.com", "\u00e9@example.com", "ada@203.0.113.7", "ada@example.com."},
		TypeDomain: {"example.com", "a_b.example.com", "-a.example.com", "xn--exmple-cua.com", "ex\u00e4mple.com", "localhost", "com", "203.0.113.7",
			strings.Repeat("a", 70) + ".example.com"},
		TypeIP:      {"203.0.113.7", "2001:db8::1", "::1", "0.0.0.0"},
		TypeCIDR:    {"203.0.113.0/24", "203.0.113.7/24", "203.0.113.7/32", "0.0.0.0/0", "2001:db8::/32", "2001:DB8::1/32", "2001:0db8:0::/32", "::ffff:203.0.113.0/120"},
		TypeKeyword: {"guest post", "Guest Post", "q", "Q", " our prices ", "\u4e2d", "\u00c9T\u00c9", "?", "two  blanks", "ada@example.com", "203.0.113.7/24", "<b>"},
	}
	dead := map[string][]string{
		TypeEmail:   {"", " ", "bot@localhost", "Bot <bot@example.com>", "ADA@example.com", " ada@example.com", "a\u00a0b@example.com", "a\x00b@example.com", `"a b"@example.com`, `"ada"@example.com`, "ada", "example.com", "a@b@example.com"},
		TypeDomain:  {"", "https://example.com/", "exam ple.com", "exam\u00a0ple.com", "Example.COM", " example.com", "example.com ", "no dot", "@example.com", "ada@example.com"},
		TypeIP:      {"", "45.155.204", "2001:DB8::1", "2001:0db8::1", "::ffff:203.0.113.7", "203.0.113.007", " 203.0.113.7", "203.0.113.0/24", "example.com"},
		TypeCIDR:    {"", "45.155.204.0/99", "203.0.113.7", " 203.0.113.0/24", "203.0.113.0/-1", "example.com"},
		TypeKeyword: {"", " ", "\t\n", "\u00a0"},
	}
	look := func(r Rule, matches bool) {
		t.Helper()
		problems := CheckRules([]Rule{r})
		switch named := len(problems) > 0; {
		case named && matches:
			t.Errorf("the %s rule of the type %s for %q works, and is named as one that can never match: %q", r.Kind, r.Type, r.Value, problems[0].Reason)
		case !named && !matches:
			t.Errorf("the %s rule of the type %s for %q can never match, and is not named", r.Kind, r.Type, r.Value)
		case named && (len(problems) != 1 || problems[0].RuleID != r.ID):
			t.Errorf("the %s rule of the type %s for %q is named as %+v", r.Kind, r.Type, r.Value, problems)
		}
	}
	var all []string
	known := map[Rule]bool{}
	for matches, values := range map[bool]map[string][]string{true: works, false: dead} {
		for ruleType, some := range values {
			for _, value := range some {
				all = append(all, value)
				for _, kind := range []string{KindBlock, KindAllow} {
					r := Rule{ID: "r1", Kind: kind, Type: ruleType, Value: value}
					want := matches && (kind == KindBlock || ruleType != TypeKeyword) // a keyword can only hold
					known[r] = true
					if got := everMatches(r); got != want {
						t.Errorf("the %s rule of the type %s for %q matches a message: %v, want %v", kind, ruleType, value, got, want)
					}
					look(r, want)
				}
			}
		}
	}
	// And each of these values in a rule of every other kind, as the screener has it.
	for _, value := range all {
		for _, kind := range []string{KindBlock, KindAllow, "BLOCK", ""} {
			for _, ruleType := range []string{TypeEmail, TypeDomain, TypeIP, TypeCIDR, TypeKeyword, "planet"} {
				if r := (Rule{ID: "r1", Kind: kind, Type: ruleType, Value: value}); !known[r] {
					known[r] = true
					look(r, everMatches(r))
				}
			}
		}
	}
}

// F4-3: a rule for an address that nobody can write from, which an older version
// saved, does what it did: it matches a field with exactly that text. So it is not
// said to match nothing, but to catch no sender.
func TestARuleOfAnOlderVersionGoesOnMatchingItsText(t *testing.T) {
	t.Parallel()
	values := []string{"@example.com", "ada@example.com,", "ada@example..com", "ada@.example.com", "ada@example.com>", "ada@example.com..", "ada@example.com."}
	for i := range len("ada@example.com") + 1 {
		for _, piece := range []string{".", ",", ";", ">", "<", "[", "]", "\\", "/", ":", "?", "\u00e9", "\xff"} {
			values = append(values, "ada@example.com"[:i]+piece+"ada@example.com"[i:])
		}
	}
	named := 0
	for _, value := range values {
		if was, ok := canonical130(value); !ok || was != value {
			continue // 1.3.0 did not save it so
		}
		for _, kind := range []string{KindBlock, KindAllow} {
			r := Rule{ID: "R1", Kind: kind, Type: TypeEmail, Value: value}
			if !decide(Input{Fields: map[string]string{"email": value}, Rules: []Rule{r}}, false).Matched {
				t.Errorf("F4-3 the %s rule for %q does not match a message with that text, and it did in 1.3.0", kind, value)
			}
			for _, problem := range CheckRules([]Rule{r}) {
				named++
				if !strings.Contains(problem.Reason, "catches no sender") || strings.Contains(problem.Reason, "nothing") || strings.Contains(problem.Reason, "never") {
					t.Errorf("F4-3 the %s rule for %q matches that text, and it says %q; want that it catches no sender", kind, value, problem.Reason)
				}
			}
		}
	}
	if named < 20 {
		t.Errorf("F4-3 only %d rules were named", named)
	}
}
