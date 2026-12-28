package logline

import (
	"strings"
	"testing"
)

func TestIDGivesBackOnlyAnIDOfOurForm(t *testing.T) { // ORG-AC34
	t.Parallel()
	const ours, none = "0a0a0a0a-0a0a-4a0a-8a0a-000000000001", "(no id of ours)"
	for id, want := range map[string]string{
		ours: ours, "": none, "zz@asked.example": none, "0a0a0a0a0a0a4a0a8a0a000000000001": none,
		"urn:uuid:" + ours: none, "{" + ours + "}": none, ours + "\n": none, "zz@asked.example.zz@asked.examples": none,
	} {
		if got := ID(id); got != want {
			t.Errorf("ID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestAddressGivesBackOnlyAnAddress(t *testing.T) { // ORG-AC34
	t.Parallel()
	const none = "(no address)"
	for from, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "203.0.113.9:4711": "203.0.113.9:4711", "[2001:db8::a]:4711": "[2001:db8::a]:4711",
		"fe80::9%eth0": "fe80::9%eth0", "fe80::9%zz said": none, "[fe80::9%zz said]:4711": none, "fe80::9%" + strings.Repeat("z", 16): none,
		"": none, "zz@people.example": none, "203.0.113.9:zz": none, "203.0.113.9 (honeypot)": none,
	} {
		if got := Address(from); got != want {
			t.Errorf("Address(%q) = %q, want %q", from, got, want)
		}
	}
}

func TestNameIsQuotedWhereItCouldPassForSomethingElse(t *testing.T) { // ORG-AC34
	t.Parallel()
	for name, want := range map[string]string{
		"jonas": "jonas", "Zoë Müller": "Zoë Müller", `a" b`: `"a\" b"`, "a\nb": `"a\nb"`, "a\x1b": `"a\x1b"`, "a\u2028": `"a\u2028"`, "a\xff": `"a\xff"`,
	} {
		if got := Name(name); got != want {
			t.Errorf("Name(%q) = %s, want %s", name, got, want)
		}
	}
}
