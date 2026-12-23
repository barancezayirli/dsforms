package rules

import (
	"strings"
	"testing"
)

// A rule is called dead only when no message can match it: an owner who removes a
// rule that worked loses its protection, and one who keeps a dead one has none.
func TestARuleIsDeadOnlyWhenNoMessageCanMatchIt(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, tt := range []struct {
		kind, value string
		can, text   bool // some message; a field with exactly this text
	}{
		{TypeEmail, "ada@example.com", true, true},
		{TypeEmail, "Ada@example.com", false, false},
		{TypeEmail, "bot@localhost", false, false},
		{TypeEmail, "ada b@example.com", false, false},
		{TypeEmail, "@example.com", false, true},
		{TypeEmail, "ada@exa,mple.com", false, true},
		{TypeEmail, "", false, false},

		{TypeDomain, "example.ru", true, false},
		{TypeDomain, "localhost", true, false}, // one below it: ada@mail.localhost
		{TypeDomain, "Example.ru", false, false},
		{TypeDomain, "@example.ru", false, false},
		{TypeDomain, "exa mple.ru", false, false},
		{TypeDomain, "exa,mple.ru", false, false},

		{TypeIP, "203.0.113.7", true, false},
		{TypeIP, "2001:db8::1", true, false},
		{TypeIP, "2001:0db8::1", false, false},
		{TypeIP, "203.0.113", false, false},

		{TypeCIDR, "192.0.2.0/24", true, false},
		{TypeCIDR, "192.0.2.7/24", true, false}, // read as the range it is in
		{TypeCIDR, "192.0.2.0", false, false},

		{TypeKeyword, "casino", true, false},
		{TypeKeyword, "C", true, false},
		{TypeKeyword, " \t", false, false},

		{"colour", "blue", false, false},
	} {
		r := Rule{ID: "r1", Kind: KindBlock, Type: tt.kind, Value: tt.value}
		if got := CanMatch(r); got != tt.can {
			t.Errorf("T15-AC2 the %s rule %q can match a message: %v, want %v", tt.kind, tt.value, got, tt.can)
		}
		if got := MatchesText(r); got != tt.text {
			t.Errorf("T15-AC2 the %s rule %q matches its own text: %v, want %v", tt.kind, tt.value, got, tt.text)
		}
	}
}

// What a name on the internet may look like, at each end of its limits.
func TestADomainRuleIsMadeOfAHostName(t *testing.T) { // T15-AC2
	t.Parallel()
	label := strings.Repeat("a", 63)
	most := strings.Repeat(label+".", 3) // 192 characters
	for _, tt := range []struct {
		name, value string
		ok          bool
	}{
		{"a hyphen inside", "my-shop.example", true},
		{"a hyphen first", "-shop.example", false},
		{"a hyphen last", "shop-.example", false},
		{"a part of 63", label + ".example", true},
		{"a part of 64", label + "a.example", false},
		{"253 characters", most + strings.Repeat("b", 58) + ".ru", true},
		{"254 characters", most + strings.Repeat("b", 59) + ".ru", false},
		{"an underscore", "my_shop.example", false},
		{"two dots", "shop..example", false},
		{"a page", "https://shop.example/", false},
	} {
		got, err := Validate(TypeDomain, tt.value)
		if (err == nil) != tt.ok || tt.ok && got != tt.value {
			t.Errorf("T15-AC2 %s: %q is saved as %q (%v), want it saved: %v", tt.name, tt.value, got, err, tt.ok)
		}
	}
}
