package handler

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/screen"
)

// The filter rules screen.

func TestRulesPageAddAndValidate(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)

	form := url.Values{"kind": {"block"}, "type": {"domain"}, "value": {"Spam.Example"}}
	if w := doAdminRequest(t, s, r, "POST", "/admin/rules", form.Encode()); w.Code != http.StatusSeeOther {
		t.Fatalf("add status = %d, want 303", w.Code)
	}

	body := doAdminRequest(t, s, r, "GET", "/admin/rules", "").Body.String()
	if !strings.Contains(body, "spam.example") {
		t.Errorf("rule not listed normalised: %q", body)
	}

	// A bad value is the operator mistyping: it re-renders with an inline error
	// rather than 500ing or silently succeeding.
	bad := url.Values{"kind": {"block"}, "type": {"ip"}, "value": {"not-an-ip"}}
	w := doAdminRequest(t, s, r, "POST", "/admin/rules", bad.Encode())
	if w.Code != http.StatusOK {
		t.Fatalf("invalid rule status = %d, want 200 (re-render)", w.Code)
	}
	if !strings.Contains(w.Body.String(), `class="err"`) {
		t.Error("no inline error shown for an invalid rule")
	}
	rules, _ := s.ListFilterRules()
	if len(rules) != 1 {
		t.Errorf("invalid rule was persisted: %v", rules)
	}
}

func TestRulesSplitByKind(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", ""); err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}
	if _, err := s.AddFilterRule(screen.KindAllow, screen.TypeEmail, "vip@example.com", ""); err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}

	body := doAdminRequest(t, s, r, "GET", "/admin/rules", "").Body.String()
	if !strings.Contains(body, `<span class="block">spam.example</span>`) {
		t.Error("block rule not in the blocklist")
	}
	if !strings.Contains(body, `<span class="allow">vip@example.com</span>`) {
		t.Error("allow rule not in the allowlist")
	}
}

// DeleteRule is a security-relevant mutation — it removes a block rule — and had
// no test, while its inverse AddRule was well covered. A rule that silently
// fails to delete, or deletes the wrong one, changes what gets through the
// filter.
func TestDeleteRuleRemovesOnlyTheNamedRule(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)

	keep, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", "")
	if err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}
	drop, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "bot@spam.example", "")
	if err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}

	w := doAdminRequest(t, s, r, "POST", "/admin/rules/"+drop.ID+"/delete", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}
	if typ, msg := flashFrom(t, w); typ != "success" {
		t.Errorf("flash = (%q, %q), want a success", typ, msg)
	}

	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("rules remaining = %d, want 1", len(rules))
	}
	if rules[0].ID != keep.ID {
		t.Errorf("the wrong rule was deleted: %q remains, expected %q", rules[0].ID, keep.ID)
	}
}

// An unknown id must not report success. Deleting a rule the operator believes
// is gone, when it is not, is the direction that lets spam through.
func TestDeleteRuleUnknownIDDoesNotClaimSuccess(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", ""); err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}

	w := doAdminRequest(t, s, r, "POST", "/admin/rules/no-such-rule/delete", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}

	// The point of the test, and what it did not previously check: the flash.
	// It passed against a handler that said "Rule removed." for a no-op, which
	// is the whole failure it is named for.
	typ, msg := flashFrom(t, w)
	if typ == "success" {
		t.Errorf("flashed success (%q) for a rule that does not exist", msg)
	}

	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 1 {
		t.Errorf("rules remaining = %d, want the real rule untouched", len(rules))
	}
}

// TestRulesPageSurfacesDeadRules covers the wiring, not the rendering.
//
// The template test asserts rules.html renders a Problems block when given one.
// Nothing asserted that RulesPage actually calls CheckRules and passes the
// result — so replacing that call with an empty slice silently removed the whole
// user-facing point of the feature, with every test still green.
func TestRulesPageSurfacesDeadRules(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)

	// A rule the current matcher can never produce. Written straight to the
	// table, because AddFilterRule would reject it — which is the situation: it
	// was stored by a binary whose validator accepted it.
	if _, err := s.DB().Exec(
		`INSERT INTO filter_rules (id, kind, type, value, note, hits, created_at)
		 VALUES ('legacy1','block','email','bot@localhost','',0,datetime('now'))`); err != nil {
		t.Fatalf("seeding the legacy rule: %v", err)
	}

	body := doAdminRequest(t, s, r, "GET", "/admin/rules", "").Body.String()

	// Assert on the warning, not on the rule value: the value also appears in
	// the block-list table below, so checking for it passes whether or not
	// CheckRules ran at all. The first version of this test did exactly that,
	// and a mutant removing the CheckRules call survived it.
	if !strings.Contains(body, "can never match") {
		t.Errorf("the rules page rendered no warning for a rule that cannot fire; "+
			"an operator would see it listed as active and believe they were "+
			"protected.\nbody = %q", body)
	}
	if !strings.Contains(body, "bot@localhost") {
		t.Error("the warning did not name which rule is dead")
	}
}

// A store failure must not read as a clean bill of health. "No problems found"
// and "I could not look" are different statements, and only one of them is true
// when the query failed.
func TestRulesPageDoesNotClaimHealthWhenItCannotLook(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	cookie := loginCookie(t, s)

	if _, err := s.DB().Exec("DROP TABLE filter_rules"); err != nil {
		t.Fatalf("DROP TABLE: %v", err)
	}

	w := doAdminRequestAs(t, cookie, r, "GET", "/admin/rules", "")
	if w.Code == http.StatusOK {
		t.Errorf("status = 200 with an unreadable rules table; the page would render " +
			"an empty, problem-free rule list that the operator has no reason to doubt")
	}
}

// TestAddRuleKeepsTheNote covers a field that existed end to end except for the
// one place it had to start: the input.
//
// AddRule reads r.PostFormValue("note"), the store persists it, and rules.html
// renders it under each allow entry — but none of the three forms on that page
// posted a note, so it was always empty and the render was dead markup. A column,
// a parameter and a template branch, none of them reachable.
func TestAddRuleKeepsTheNote(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)

	form := url.Values{
		"kind":  {"allow"},
		"type":  {"email"},
		"value": {"vip@customer.com"},
		"note":  {"renewal contact, do not filter"},
	}
	if w := doAdminRequest(t, s, r, "POST", "/admin/rules", form.Encode()); w.Code != http.StatusSeeOther {
		t.Fatalf("add status = %d, want 303", w.Code)
	}

	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	var found bool
	for _, rule := range rules {
		if rule.Value == "vip@customer.com" {
			found = true
			if rule.Note != "renewal contact, do not filter" {
				t.Errorf("stored note = %q, want the submitted one.\nAn allow rule "+
					"skips every check; six months on, the note is the only record of "+
					"why it exists.", rule.Note)
			}
		}
	}
	if !found {
		t.Fatal("the allow rule was not stored at all")
	}
}

// TestRulesPageOffersANoteWhereItRendersOne is the other half: the real template
// must both collect the note and show it. Asserted against templates/rules.html
// rather than the stub, because the stub is what made this invisible — it
// renders neither, so every existing test passed with the input missing.
func TestRulesPageOffersANoteWhereItRendersOne(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile(filepath.Join(templateDir, "rules.html"))
	if err != nil {
		t.Fatalf("read rules.html: %v", err)
	}
	src := string(body)

	if !strings.Contains(src, "{{.Note}}") {
		t.Fatal("rules.html renders no note anywhere; if the field is dead, remove " +
			"the column and the handler's read of it rather than leaving three " +
			"pieces of a feature lying around")
	}
	if !strings.Contains(src, `name="note"`) {
		t.Error("rules.html renders {{.Note}} but no form on the page posts a note, " +
			"so it is always empty and the render is dead markup")
	}
}
