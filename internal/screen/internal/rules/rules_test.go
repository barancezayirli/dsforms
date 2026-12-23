package rules

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/screen/internal/addr"
	"time"
)

func TestValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		kind     string
		value    string
		want     string
		wantErr  bool
		errMatch string
	}{
		// email
		{name: "email is lowercased", kind: TypeEmail, value: "Spammer@Example.COM", want: "spammer@example.com"},
		{name: "email with display name is reduced to the address", kind: TypeEmail, value: "Bot <bot@example.com>", want: "bot@example.com"},
		{name: "email without @ is rejected", kind: TypeEmail, value: "notanemail", wantErr: true},
		{name: "empty email is rejected", kind: TypeEmail, value: "  ", wantErr: true},

		// domain
		{name: "domain is lowercased", kind: TypeDomain, value: "Example.RU", want: "example.ru"},
		{name: "domain strips a leading @", kind: TypeDomain, value: "@example.ru", want: "example.ru"},
		{name: "domain strips a leading dot", kind: TypeDomain, value: ".example.ru", want: "example.ru"},
		{name: "subdomain is fine", kind: TypeDomain, value: "mail.example.co.uk", want: "mail.example.co.uk"},
		{name: "domain without a dot is rejected", kind: TypeDomain, value: "localhost", wantErr: true},
		{name: "domain with a scheme is rejected", kind: TypeDomain, value: "http://example.ru", wantErr: true},
		{name: "domain with a space is rejected", kind: TypeDomain, value: "exa mple.ru", wantErr: true},

		// ip
		{name: "ipv4", kind: TypeIP, value: "45.155.204.7", want: "45.155.204.7"},
		{name: "ipv6 is normalised", kind: TypeIP, value: "2001:0DB8::0001", want: "2001:db8::1"},
		{name: "not an ip", kind: TypeIP, value: "45.155.204", wantErr: true},
		{name: "cidr in the ip field is rejected", kind: TypeIP, value: "45.155.204.0/24", wantErr: true},

		// cidr
		{name: "cidr is normalised to its network address", kind: TypeCIDR, value: "45.155.204.7/24", want: "45.155.204.0/24"},
		{name: "ipv6 cidr", kind: TypeCIDR, value: "2001:db8::/32", want: "2001:db8::/32"},
		{name: "bare ip in the cidr field is rejected", kind: TypeCIDR, value: "45.155.204.7", wantErr: true},

		// keyword
		{name: "keyword is lowercased and trimmed", kind: TypeKeyword, value: "  Crypto Pump  ", want: "crypto pump"},
		{name: "empty keyword is rejected", kind: TypeKeyword, value: "   ", wantErr: true},
		{name: "one-character keyword is rejected", kind: TypeKeyword, value: "a", wantErr: true},

		{name: "unknown type", kind: "nonsense", value: "x", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Validate(tt.kind, tt.value)
			if tt.wantErr {
				if err == nil {
					t.Errorf("Validate(%q, %q) = %q, want an error", tt.kind, tt.value, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate(%q, %q) unexpected error: %v", tt.kind, tt.value, err)
			}
			if got != tt.want {
				t.Errorf("Validate(%q, %q) = %q, want %q", tt.kind, tt.value, got, tt.want)
			}
		})
	}
}

func rule(kind, typ, value string) Rule {
	return Rule{ID: kind + ":" + typ + ":" + value, Kind: kind, Type: typ, Value: value, CreatedAt: time.Now()}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		rules   []Rule
		data    map[string]string
		ip      string
		wantID  string
		wantHit bool
	}{
		{
			name:    "no rules, no match",
			data:    map[string]string{"email": "a@example.com"},
			ip:      "1.2.3.4",
			wantHit: false,
		},
		{
			name:    "email matches case-insensitively",
			rules:   []Rule{rule(KindBlock, TypeEmail, "bot@example.com")},
			data:    map[string]string{"email": "BOT@Example.com"},
			wantID:  "block:email:bot@example.com",
			wantHit: true,
		},
		{
			name:    "email rule does not match a different address",
			rules:   []Rule{rule(KindBlock, TypeEmail, "bot@example.com")},
			data:    map[string]string{"email": "real@example.com"},
			wantHit: false,
		},
		{
			name:    "domain matches the address suffix",
			rules:   []Rule{rule(KindBlock, TypeDomain, "example.ru")},
			data:    map[string]string{"email": "someone@example.ru"},
			wantID:  "block:domain:example.ru",
			wantHit: true,
		},
		{
			name:    "domain matches a subdomain",
			rules:   []Rule{rule(KindBlock, TypeDomain, "example.ru")},
			data:    map[string]string{"email": "someone@mail.example.ru"},
			wantID:  "block:domain:example.ru",
			wantHit: true,
		},
		{
			// The suffix check must be anchored on a dot, or "example.ru"
			// would block "notexample.ru" — a different organisation.
			name:    "domain does not match a lookalike suffix",
			rules:   []Rule{rule(KindBlock, TypeDomain, "example.ru")},
			data:    map[string]string{"email": "someone@notexample.ru"},
			wantHit: false,
		},
		{
			name:    "ip matches exactly",
			rules:   []Rule{rule(KindBlock, TypeIP, "45.155.204.7")},
			data:    map[string]string{},
			ip:      "45.155.204.7",
			wantID:  "block:ip:45.155.204.7",
			wantHit: true,
		},
		{
			name:    "cidr contains the ip",
			rules:   []Rule{rule(KindBlock, TypeCIDR, "45.155.204.0/24")},
			data:    map[string]string{},
			ip:      "45.155.204.99",
			wantID:  "block:cidr:45.155.204.0/24",
			wantHit: true,
		},
		{
			name:    "cidr does not contain an outside ip",
			rules:   []Rule{rule(KindBlock, TypeCIDR, "45.155.204.0/24")},
			data:    map[string]string{},
			ip:      "45.155.205.1",
			wantHit: false,
		},
		{
			// Keyword rules feed the scorer at the usual weight instead of
			// short-circuiting, so Match must ignore them entirely.
			name:    "keyword rules never match here",
			rules:   []Rule{rule(KindBlock, TypeKeyword, "casino")},
			data:    map[string]string{"message": "best casino ever"},
			wantHit: false,
		},
		{
			name: "any email-shaped field is considered, not just \"email\"",
			rules: []Rule{
				rule(KindBlock, TypeDomain, "example.ru"),
			},
			data:    map[string]string{"contact_address": "someone@example.ru"},
			wantID:  "block:domain:example.ru",
			wantHit: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := Match(tt.rules, tt.data, tt.ip)
			if ok != tt.wantHit {
				t.Fatalf("Match() hit = %v, want %v (got rule %+v)", ok, tt.wantHit, got)
			}
			if ok && got.ID != tt.wantID {
				t.Errorf("Match() matched %q, want %q", got.ID, tt.wantID)
			}
		})
	}
}

// TestMatchPrefersAllow is the precedence rule the whole feature rests on: an
// operator who allowlists an address after a false positive must not have it
// held again by a broader block rule they forgot about.
func TestMatchPrefersAllow(t *testing.T) {
	t.Parallel()
	rules := []Rule{
		rule(KindBlock, TypeDomain, "example.ru"),
		rule(KindAllow, TypeEmail, "real@example.ru"),
	}
	got, ok := Match(rules, map[string]string{"email": "real@example.ru"}, "")
	if !ok {
		t.Fatal("expected a match")
	}
	if got.Kind != KindAllow {
		t.Errorf("matched a %s rule (%s), want the allow rule to win", got.Kind, got.ID)
	}

	// And a non-allowlisted address on the same domain is still blocked.
	got, ok = Match(rules, map[string]string{"email": "bot@example.ru"}, "")
	if !ok || got.Kind != KindBlock {
		t.Errorf("bot@example.ru should still be blocked, got ok=%v rule=%+v", ok, got)
	}
}

func TestKeywords(t *testing.T) {
	t.Parallel()
	rules := []Rule{
		rule(KindBlock, TypeKeyword, "crypto pump"),
		rule(KindBlock, TypeEmail, "bot@example.com"),
		rule(KindAllow, TypeKeyword, "ignored"),
	}
	got := Keywords(rules)
	if len(got) != 1 || got[0] != "crypto pump" {
		t.Errorf("Keywords() = %v, want just the blocking keyword", got)
	}
}

// TestMatchAllowRulesOnlyConsiderTheSenderField is the regression test for a
// full spam bypass. Match scans every submitted field for an email-shaped
// value, and the submit handler accepts arbitrary field names — so appending a
// junk field holding an allowlisted address made Match return an allow rule,
// skipping the block list and all content scoring.
//
// The allowlisted address is typically the operator's own or a known customer's,
// so it is guessable rather than secret.
//
// The asymmetry is deliberate: scanning every field is right for a *block* rule
// (a spammer will not helpfully put their address in a field called "email"),
// and catastrophic for an *allow* rule (any mention becomes a skeleton key).
func TestMatchAllowRulesOnlyConsiderTheSenderField(t *testing.T) {
	t.Parallel()

	allow := []Rule{rule(KindAllow, TypeEmail, "vip@customer.com")}
	allowDomain := []Rule{rule(KindAllow, TypeDomain, "customer.com")}

	tests := []struct {
		name    string
		rules   []Rule
		data    map[string]string
		wantHit bool
	}{
		{
			name:    "allow matches the canonical sender field",
			rules:   allow,
			data:    map[string]string{"email": "vip@customer.com", "message": "hello"},
			wantHit: true,
		},
		{
			name:    "allow matches the sender field whatever its case",
			rules:   allow,
			data:    map[string]string{"Email": "VIP@Customer.com"},
			wantHit: true,
		},
		{
			name:  "an allowlisted address in an unrelated field does NOT match",
			rules: allow,
			data: map[string]string{
				"email":   "mallory@spam.example",
				"message": "[url=http://x]casino[/url]",
				"zz":      "vip@customer.com",
			},
			wantHit: false,
		},
		{
			name:    "the same trick with a domain rule does not work either",
			rules:   allowDomain,
			data:    map[string]string{"email": "mallory@spam.example", "note": "vip@customer.com"},
			wantHit: false,
		},
		{
			name:    "an allowlisted address in the message body alone does not match",
			rules:   allow,
			data:    map[string]string{"message": "please cc vip@customer.com"},
			wantHit: false,
		},

		// HTTP field names are case-sensitive, so "email" and "Email" are two
		// distinct fields that a single submission can carry at once. Matching
		// every field whose name case-insensitively equals "email" therefore left
		// the bypass open: the first fix narrowed the skeleton key from any field
		// name to a case variant, which is one keystroke, not a closed hole.
		//
		// Ambiguity is the resolution. Two fields both claiming to be the sender
		// means the sender is unknown, and a permissive rule must never fire on a
		// guess.
		{
			name:  "a second email-cased field does NOT unlock the allow rule",
			rules: allow,
			data: map[string]string{
				"email": "mallory@spam.example",
				"Email": "vip@customer.com",
			},
			wantHit: false,
		},
		{
			name:  "nor does an upper-cased one",
			rules: allow,
			data: map[string]string{
				"email": "mallory@spam.example",
				"EMAIL": "vip@customer.com",
			},
			wantHit: false,
		},
		{
			name:  "nor a mixed-cased one",
			rules: allow,
			data: map[string]string{
				"email": "mallory@spam.example",
				"eMaIl": "vip@customer.com",
			},
			wantHit: false,
		},
		{
			name:  "nor two variants with no exact-case sender at all",
			rules: allow,
			data: map[string]string{
				"Email": "mallory@spam.example",
				"EMAIL": "vip@customer.com",
			},
			wantHit: false,
		},
		{
			name:  "the same trick with a domain rule does not work either",
			rules: allowDomain,
			data: map[string]string{
				"email": "mallory@spam.example",
				"Email": "vip@customer.com",
			},
			wantHit: false,
		},
		{
			name:  "an ambiguous sender does not suppress a block rule",
			rules: []Rule{rule(KindBlock, TypeEmail, "mallory@spam.example")},
			data: map[string]string{
				"email": "mallory@spam.example",
				"Email": "vip@customer.com",
			},
			wantHit: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := Match(tt.rules, tt.data, "")
			if ok != tt.wantHit {
				t.Errorf("Match() hit = %v, want %v (matched %+v)", ok, tt.wantHit, got)
			}
		})
	}
}

// Block rules keep scanning every field — that is the half of the asymmetry
// that must not regress while fixing the other half.
func TestMatchBlockRulesStillScanEveryField(t *testing.T) {
	t.Parallel()

	rules := []Rule{rule(KindBlock, TypeDomain, "spam.example")}
	data := map[string]string{"contact_address": "bot@spam.example", "message": "hi"}

	got, ok := Match(rules, data, "")
	if !ok || got.Kind != KindBlock {
		t.Errorf("a block rule must match an address in any field; got ok=%v rule=%+v", ok, got)
	}
}

// TestCanonicalAddressAcceptsEveryFormValidateAccepts pins the other half of the
// same root cause: the package had three definitions of "an address".
//
// Validate stored a rule using mail.ParseAddress, which accepts RFC 5322
// display-name form. Matching used emailShaped, which rejected any value
// containing a space. So "Bot <bot@example.com>" validated, stored, and rendered
// to the operator as the sender while being invisible to every block rule — one
// token the spammer fully controls, defeating both email and domain rules
// permanently.
//
// The property: anything Validate accepts as a rule must also be recognisable in
// a submission, and both must reduce to the same string.
func TestCanonicalAddressAcceptsEveryFormValidateAccepts(t *testing.T) {
	t.Parallel()

	forms := []string{
		"bot@example.com",
		"Bot <bot@example.com>",
		"<bot@example.com>",
		"BOT@EXAMPLE.COM",
		"\"Bot Sender\" <bot@example.com>",
	}
	for _, v := range forms {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			stored, err := Validate(TypeEmail, v)
			if err != nil {
				t.Fatalf("Validate(%q) = %v; a form the parser accepts must be storable", v, err)
			}
			matched, ok := addr.Canonical(v)
			if !ok {
				t.Fatalf("Canonical(%q) did not recognise a form Validate stored", v)
			}
			if matched != stored {
				t.Errorf("Validate stored %q but matching reduces to %q — the two disagree "+
					"about what this address is, which is a rule that never fires", stored, matched)
			}
		})
	}
}

// TestMatchesFailsClosedOnDegenerateInput pins the boundaries a mutation sweep
// found unguarded.
//
// Each of these was a surviving mutant: flipping the return kept the whole suite
// green. They are the returns that decide what happens when input is not what
// the matcher expects, and for an *allow* rule "match" is the dangerous
// direction — an allow rule matching skips the block list and all scoring.
func TestMatchesFailsClosedOnDegenerateInput(t *testing.T) {
	t.Parallel()

	t.Run("an unrecognised rule type matches nothing", func(t *testing.T) {
		t.Parallel()
		// The severe case is an allow rule: if an unknown type matched, every
		// submission would be allowlisted and the filter would be off entirely.
		allow := []Rule{{ID: "A", Kind: KindAllow, Type: "nonsense", Value: "whatever"}}
		if r, ok := Match(allow, map[string]string{"email": "spammer@bad.example"}, "203.0.113.5"); ok {
			t.Errorf("an unknown-type allow rule matched (%+v) — that allowlists everything", r)
		}
		block := []Rule{{ID: "B", Kind: KindBlock, Type: "nonsense", Value: "whatever"}}
		if _, ok := Match(block, map[string]string{"email": "a@b.com"}, "203.0.113.5"); ok {
			t.Error("an unknown-type block rule matched")
		}
	})

	t.Run("an unparseable client IP matches no ip or cidr rule", func(t *testing.T) {
		t.Parallel()
		// ExtractIP takes the first X-Forwarded-For entry, which is submitter
		// input, so a value net.ParseIP rejects is reachable.
		rs := []Rule{
			{ID: "A", Kind: KindAllow, Type: TypeCIDR, Value: "203.0.113.0/24"},
			{ID: "B", Kind: KindAllow, Type: TypeIP, Value: "203.0.113.5"},
		}
		for _, ip := range []string{"", "not-an-ip", "999.999.999.999", "203.0.113.5, 10.0.0.1"} {
			if r, ok := Match(rs, map[string]string{"email": "a@b.com"}, ip); ok {
				t.Errorf("ip %q matched rule %s — a malformed address must not allowlist", ip, r.ID)
			}
		}
		// and a well-formed one still matches, or the guard is just breaking the feature
		if _, ok := Match(rs, map[string]string{"email": "a@b.com"}, "203.0.113.5"); !ok {
			t.Error("a valid in-range IP no longer matches")
		}
	})

	t.Run("a keyword rule never matches here", func(t *testing.T) {
		t.Parallel()
		// Keyword rules feed the scorer at the usual weight. If they matched
		// here they would hold outright, which is the behaviour the weighting
		// deliberately avoids.
		rs := []Rule{{ID: "K", Kind: KindBlock, Type: TypeKeyword, Value: "casino"}}
		if _, ok := Match(rs, map[string]string{"message": "best casino ever"}, "203.0.113.5"); ok {
			t.Error("a keyword rule matched in Match; it should reach the scorer instead")
		}
	})
}

// TestUnvalidatedValuesNeverOverMatch pins the property that makes the Rule
// invariant safe to leave unenforced at the point of use.
//
// Rule.Value is documented as normalised by Validate before storage, and Decide
// passes rules straight to Match without re-checking. That was sound while the
// only producer was the store, which validates every write — but the handler's
// consumer interfaces made the producer pluggable, so the type now permits a
// rule whose value never round-tripped through Validate.
//
// The reason that is not a hole is this: every matcher compares against a
// canonicalised address, so a malformed value matches *nothing* rather than
// something extra. It fails closed. For a block rule that means spam gets
// through — no worse than the rule not existing, and screen.CheckRules already
// reports such rules to the operator as inert. For an allow rule it means no
// bypass, which is the direction that matters.
//
// Re-validating inside Decide would cost a validation per rule per submission on
// the public submit path and change no outcome. Asserting the property is the
// cheaper half of that trade — and unlike a comment, it fails if someone later
// makes a matcher looser.
func TestUnvalidatedValuesNeverOverMatch(t *testing.T) {
	t.Parallel()

	// Values Validate would reject or rewrite: empty, unnormalised case,
	// whitespace, a bare dot, a lone suffix.
	bad := []string{"", " ", ".", "@", "MIKE@Works.com", "  spam@x.com  ", "*", "%"}

	data := map[string]string{
		"email":   "someone@example.com",
		"message": "an ordinary message",
	}
	const ip = "203.0.113.5"

	for _, typ := range []string{TypeEmail, TypeDomain, TypeIP, TypeCIDR, TypeKeyword} {
		for _, kind := range []string{KindAllow, KindBlock} {
			for _, v := range bad {
				r := Rule{ID: "R1", Kind: kind, Type: typ, Value: v}
				if _, hit := Match([]Rule{r}, data, ip); hit {
					t.Errorf("a %s/%s rule with the unvalidated value %q matched an "+
						"ordinary submission.\nAn unvalidated rule must be inert: matching "+
						"*more* is how an allow rule becomes a bypass and a block rule "+
						"starts holding legitimate mail.", kind, typ, v)
				}
			}
		}
	}
}

// TestEmptyKeywordIsNotASubstringOfEverything covers the one path where a bad
// value could plausibly match everything rather than nothing.
//
// Keyword rules do not go through Match; Keywords() hands them to the scorer,
// which does a substring test — and every string contains "". The scorer drops
// blank keywords before that, so this asserts the drop rather than trusting it.
func TestEmptyKeywordIsNotASubstringOfEverything(t *testing.T) {
	t.Parallel()

	got := Keywords([]Rule{
		{ID: "K1", Kind: KindBlock, Type: TypeKeyword, Value: ""},
		{ID: "K2", Kind: KindBlock, Type: TypeKeyword, Value: "   "},
		{ID: "K3", Kind: KindBlock, Type: TypeKeyword, Value: "casino"},
	})

	// Keywords passes values through; the scorer is what filters blanks. Both
	// halves are checked, here and in score's own tests, because a blank reaching
	// strings.Contains would score every submission on every field.
	for _, kw := range got {
		if strings.TrimSpace(kw) == "" {
			t.Errorf("Keywords returned a blank keyword %q — if the scorer ever stops "+
				"filtering these, every submission matches it on every field", kw)
		}
	}
}
