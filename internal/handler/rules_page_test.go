package handler

import (
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/screen"
)

// A rule that is not saved comes back in the fields it was typed in, with the
// reason at that list alone, and nothing is stored.
func TestARuleThatIsNotSavedComesBackAsItWasTyped(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	in.fill() // blocks example.ru and the word casino, allows ada@example.com
	rules := func() int {
		list, err := in.s.ListFilterRules()
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	had := rules()
	for _, tt := range []struct {
		name, kind, sort, value, note string
		list                          string // where the reason stands
		reason                        string // "" is any
	}{
		{"an address that is none", "block", "email", "no address", "", "Blocklist", ""},
		{"a domain that is none", "block", "domain", "a b", "", "Blocklist", ""},
		{"an IP that is none", "block", "ip", "300.1.1.1", "", "Blocklist", ""},
		{"a sender blocked before", "block", "domain", "example.ru", "", "Blocklist", "That rule already exists."},
		{"a word of nothing", "block", "keyword", "  ", "", "Custom keywords", ""},
		{"a word that is there", "block", "keyword", "casino", "", "Custom keywords", "That rule already exists."},
		{"an allowed address that is none", "allow", "email", "ada at example", "a customer", "Allowlist", ""},
		{"an address allowed before", "allow", "email", "ada@example.com", "again", "Allowlist", "That rule already exists."},
	} {
		a := in.post("/admin/rules", url.Values{"kind": {tt.kind}, "type": {tt.sort}, "value": {tt.value}, "note": {tt.note}})
		if a.code != 200 || rules() != had {
			t.Errorf("T15-AC2 %s: %d to %q, %d rules more", tt.name, a.code, a.to, rules()-had)
			continue
		}
		if n := strings.Count(a.body, `id="rule-error"`); n != 1 {
			t.Errorf("T15-AC2 %s: %d reasons, want one", tt.name, n)
		}
		// The reason stands in the card of its own list.
		before, after, _ := strings.Cut(a.body, `id="rule-error"`)
		at := strings.LastIndex(before, `<span class="card-title">`)
		title, _, _ := strings.Cut(before[at+len(`<span class="card-title">`):], "<")
		if title != tt.list {
			t.Errorf("T15-AC2 %s: the reason stands at %q, want %q", tt.name, title, tt.list)
		}
		if tt.reason != "" && !strings.Contains(a.words, tt.reason) {
			t.Errorf("T15-AC2 %s: the page does not say %q", tt.name, tt.reason)
		}
		form, _, _ := strings.Cut(after, "</form>")
		if !strings.Contains(form, `value="`+tt.value+`"`) || tt.note != "" && !strings.Contains(form, tt.note) {
			t.Errorf("T15-AC2 %s: what was typed is gone from the fields:\n%s", tt.name, form)
		}
		if tt.list == "Blocklist" && !strings.Contains(form, `value="`+tt.sort+`" checked`) {
			t.Errorf("T15-AC2 %s: the sort of rule is no longer picked", tt.name)
		}
	}
	// A right one is saved, and the fields are free again.
	a := in.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"spam@example.org"}})
	if a.to != "/admin/rules" || a.kind != "success" || rules() != had+1 {
		t.Errorf("T15-AC2 a right rule: to %q with %q, %d more", a.to, a.told, rules()-had)
	}
}

// From a held message a rule leads back to that message, however it went.
func TestARuleFromAHeldMessageLeadsBackToIt(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	in.fill()
	for _, tt := range []struct{ value, kind, told string }{
		{"new@example.org", "success", "Rule added."},
		{"new@example.org", "success", "That rule already exists."},
		{"no address", "error", ""},
	} {
		a := in.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {tt.value}, "held": {"h2"}, "from": {"3"}})
		if a.code != 303 || !strings.Contains(a.to, "sel=h2") || !strings.Contains(a.to, "from=3") {
			t.Errorf("T15-AC2 %q: %d to %q, want the message on its page", tt.value, a.code, a.to)
		}
		if a.kind != tt.kind || a.told == "" || !strings.Contains(a.told, tt.told) {
			t.Errorf("T15-AC2 %q: told %q %q, want a %s: %q", tt.value, a.kind, a.told, tt.kind, tt.told)
		}
	}
	exec(t, in.s, "CREATE TRIGGER full BEFORE INSERT ON filter_rules BEGIN SELECT RAISE(ABORT, 'zz-full'); END")
	a := in.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"other@example.org"}, "held": {"h2"}})
	if a.kind != "error" || a.told != "That rule could not be saved." || !strings.Contains(a.to, "sel=h2") {
		t.Errorf("T15-AC2 a rule that can't be saved: to %q, told %q %q", a.to, a.kind, a.told)
	}
}

// Rules that can't work are counted, and "filters nothing" is only said when it is
// true of all of them.
func TestThePageSaysHowManyRulesDoNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	dead, half := screen.RuleProblem{}, screen.RuleProblem{MatchesText: true}
	for _, tt := range []struct {
		problems []screen.RuleProblem
		want     string
	}{
		{nil, ""},
		{[]screen.RuleProblem{dead}, "1 rule can never match, so it filters nothing."},
		{[]screen.RuleProblem{dead, dead}, "2 rules can never match, so they filter nothing."},
		{[]screen.RuleProblem{half}, "1 rule doesn't work as meant."},
		{[]screen.RuleProblem{dead, half}, "2 rules don't work as meant."},
	} {
		if got := (filterRulesData{Problems: tt.problems}).Dead(); got != tt.want {
			t.Errorf("T15-AC2 %d rules: %q, want %q", len(tt.problems), got, tt.want)
		}
	}
}
