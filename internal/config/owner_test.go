package config

import (
	"strings"
	"testing"
)

// SERVICE_OWNER names the account whose agent may run the hosted service (LCH-R9). Whether there is such an
// account is asked when somebody comes: hosted_owner_access_test.go in the root.

// TestTheOwnerIsOneAddressOrNobody. Like the others here it isn't parallel: it sets the environment.
func TestTheOwnerIsOneAddressOrNobody(t *testing.T) { // LCH-R9, LCH-AC9
	for typed, want := range map[string]string{
		"": "", "  ": "",
		"ada@people.example":        "ada@people.example",
		" ada@people.example \t":    "ada@people.example",
		"Ada <ada@people.example>":  "ada@people.example",
		"ada+agent@people.example":  "ada+agent@people.example",
		"o'hara.ada@people.example": "o'hara.ada@people.example",
	} {
		cfg, _, refused := hostedWith(t, map[string]string{"SERVICE_OWNER": typed})
		if refused != "" || cfg.Hosted.Owner != want {
			t.Errorf("LCH-R9 with SERVICE_OWNER=%q the owner is %q, want %q; it says %q", typed, cfg.Hosted.Owner, want, refused)
		}
	}
}

// TestAnOwnerThatIsNoAddressIsRefusedByName: a slip would leave the service without its owner, and nobody would know
// why. The refusal doesn't repeat what was typed, as it goes to the log.
func TestAnOwnerThatIsNoAddressIsRefusedByName(t *testing.T) { // LCH-R9, LCH-AC9
	for _, typed := range []string{
		"zz-ada", "zz-ada@", "@zz-people.example", "zz-ada@people.example, zz-ben@people.example", "zz-ada@people.example zz-ben@people.example",
		"zz-ada@people.example;zz-ben@people.example", "zz-ada@people.example\nzz-ben@people.example", "zz-a\u202eda@people.example", "zz-ada@people.example\u200b",
	} {
		_, _, refused := hostedWith(t, map[string]string{"SERVICE_OWNER": typed})
		if !strings.Contains(refused, "SERVICE_OWNER") {
			t.Errorf("LCH-R9 SERVICE_OWNER=%q is not refused by name: %q", typed, refused)
		}
		if strings.Contains(refused, "zz-") {
			t.Errorf("LCH-R9 the refusal of SERVICE_OWNER=%q repeats what was typed: %q", typed, refused)
		}
	}
}
