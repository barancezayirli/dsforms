package store

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/screen"
)

func TestAddAndListFilterRules(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "Example.RU", "seen in logs"); err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}
	if _, err := s.AddFilterRule(screen.KindAllow, screen.TypeEmail, "Real@Example.RU", "restored"); err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}

	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("got %d rules, want 2", len(rules))
	}

	byValue := map[string]screen.Rule{}
	for _, r := range rules {
		byValue[r.Value] = r
	}
	// Values must come back normalised, not as typed.
	if _, ok := byValue["example.ru"]; !ok {
		t.Errorf("domain was not normalised on the way in: %v", byValue)
	}
	if got, ok := byValue["real@example.ru"]; !ok {
		t.Errorf("email was not normalised on the way in: %v", byValue)
	} else if got.Note != "restored" {
		t.Errorf("Note = %q, want %q", got.Note, "restored")
	}
}

// The unique constraint is on the normalised value, so two spellings of the
// same rule must collide rather than both being stored.
func TestAddFilterRuleRejectsDuplicates(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "example.ru", ""); err != nil {
		t.Fatalf("first add: %v", err)
	}
	_, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "EXAMPLE.RU", "")
	if err == nil {
		t.Fatal("adding the same rule in different case should fail, got nil")
	}

	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 1 {
		t.Errorf("got %d rules after a duplicate add, want 1", len(rules))
	}
}

// The same value may legitimately exist as both a block and an allow of
// different types; only (kind, type, value) together must be unique.
func TestAddFilterRuleAllowsSameValueDifferentKind(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeIP, "45.155.204.7", ""); err != nil {
		t.Fatalf("block add: %v", err)
	}
	if _, err := s.AddFilterRule(screen.KindAllow, screen.TypeIP, "45.155.204.7", ""); err != nil {
		t.Errorf("allow add with the same value should be permitted: %v", err)
	}
}

func TestAddFilterRuleValidates(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeIP, "not-an-ip", ""); err == nil {
		t.Error("an invalid IP should be rejected before it reaches the database")
	}
	if _, err := s.AddFilterRule("sideways", screen.TypeIP, "1.2.3.4", ""); err == nil {
		t.Error("an unknown kind should be rejected")
	}
	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 0 {
		t.Errorf("invalid rules were persisted: %v", rules)
	}
}

func TestDeleteFilterRule(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	r, err := s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "crypto pump", "")
	if err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}
	removed, err := s.DeleteFilterRule(r.ID)
	if err != nil {
		t.Fatalf("DeleteFilterRule: %v", err)
	}
	if !removed {
		t.Error("DeleteFilterRule reported no row removed for a rule that existed")
	}
	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 0 {
		t.Errorf("rule survived deletion: %v", rules)
	}
}

// TestARuleCountsEachMessageOnceWhenManyArriveAtOnce: the count tells which rules do
// work and which can go. Messages come through two programs that have the file open, half
// of them held and half accepted. Each is counted on the rule that decided it, and on no
// other. That the two agree when a write fails is asked in rush_test.go.
func TestARuleCountsEachMessageOnceWhenManyArriveAtOnce(t *testing.T) { // T15-AC2, F3
	t.Parallel()
	path := filepath.Join(t.TempDir(), "forms.db")
	one, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	seedForm(t, one, "f1")
	ids := map[string]string{}
	for value, kind := range map[string]string{"held.example": screen.KindBlock, "accepted.example": screen.KindAllow, "unused.example": screen.KindBlock} {
		rule, err := one.AddFilterRule(kind, screen.TypeDomain, value, "")
		if err != nil {
			t.Fatal(err)
		}
		ids[value] = rule.ID
	}

	const each = 6 // of either kind, through either program
	start := make(chan struct{})
	var ended sync.WaitGroup
	for program, s := range map[string]*Store{"one": one, "other": other} {
		for i := range each {
			held := heldFixture(fmt.Sprint(program, "-held-", i), "f1", 9, time.Now())
			held.RuleID = ids["held.example"]
			accepted := Submission{ID: fmt.Sprint(program, "-accepted-", i), FormID: "f1", RawData: "{}", RuleID: ids["accepted.example"]}
			ended.Go(func() {
				<-start
				if _, err := s.TakeHeldSubmission(held, 9, 5, nil, NoLimit()); err != nil {
					t.Error(err)
				}
			})
			ended.Go(func() {
				<-start
				if _, err := s.TakeSubmission(accepted, NoLimit()); err != nil {
					t.Error(err)
				}
			})
		}
	}
	close(start)
	ended.Wait()

	rules, err := one.ListFilterRules()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, rule := range rules {
		got[rule.Value] = rule.Hits
	}
	if want := map[string]int{"held.example": 12, "accepted.example": 12, "unused.example": 0}; !maps.Equal(got, want) {
		t.Errorf("the rules counted %v, want %v", got, want)
	}
}

// Filter rules must store timestamps in the same layout as every other write.
// A raw time.Time binds as "2026-09-09 20:51:12 +0000 UTC", which date()
// cannot parse and which sorts wrongly against rows written by the column's own
// datetime('now') default — this table has one, so the two formats would end up
// side by side.
func TestAddFilterRuleStoresQueryableTimestamps(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", ""); err != nil {
		t.Fatalf("AddFilterRule: %v", err)
	}

	var day *string
	var raw string
	err := s.db.QueryRow("SELECT date(created_at), created_at FROM filter_rules").Scan(&day, &raw)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if day == nil {
		t.Fatalf("SQLite cannot parse created_at %q — date() returned NULL", raw)
	}
	if want := time.Now().UTC().Format("2006-01-02"); *day != want {
		t.Errorf("date(created_at) = %q, want %q", *day, want)
	}
}

// An id that does not exist must report that nothing went, so the handler can
// avoid confirming a removal that did not happen.
func TestDeleteFilterRuleUnknownID(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	removed, err := s.DeleteFilterRule("no-such-rule")
	if err != nil {
		t.Fatalf("DeleteFilterRule: %v", err)
	}
	if removed {
		t.Error("DeleteFilterRule reported a removal for an id that does not exist")
	}
}

// F4-3: whatever is typed, no rule is saved that the rules page then calls useless.
// It is refused as a wrong value is, and nothing is stored.
func TestNoRuleIsSavedThatCanNeverMatch(t *testing.T) {
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	s := mustNew(t)
	kinds := []string{screen.KindBlock, screen.KindAllow}
	types := []string{screen.TypeEmail, screen.TypeDomain, screen.TypeIP, screen.TypeCIDR, screen.TypeKeyword}

	values := []string{"", " ", "@", ".", "@example.com", "@.example.com", ".example.com", "example.com.", "localhost", "bot@localhost", "casino", "q", "0.0.0.0/0", "::/0", "::ffff:203.0.113.7", "::ffff:203.0.113.0/120", "::ffff:0:0/95", "2001:DB8::1", "2001:db8::7/32", `"ada"@example.com`, `"a b"@example.com`, "Ada <ada@example.com.>"}
	for _, start := range []string{"ada@example.com", "Ada <ada@example.com>", "example.com", "203.0.113.7", "203.0.113.7/24", "2001:db8::1", "2001:db8::/32", "guest post"} {
		values = append(values, start)
		for i := range len(start) + 1 {
			for _, piece := range []string{" ", "\t", "\x00", "\u00a0", "\u2003", "\x7f", `"`, `\`, "@", "<", ">", "(", ")", "[", "]", ",", ";", ":", ".", "/", "%", "-", "K", "\u212a", "\u0130", "\u00e9", "\xff"} {
				values = append(values, start[:i]+piece+start[i:])
			}
		}
	}

	var saved []screen.Rule
	refused := 0
	for _, kind := range kinds {
		for _, ruleType := range types {
			for _, value := range values {
				rule, err := s.AddFilterRule(kind, ruleType, value, "")
				var invalid InvalidRuleError
				switch {
				case err == nil:
					saved = append(saved, rule)
				case errors.As(err, &invalid):
					refused++
					// An address that a message can come from as it stands is no wrong one.
					if ruleType == screen.TypeEmail && len(screen.CheckRules([]screen.Rule{{ID: "r", Kind: kind, Type: ruleType, Value: value}})) == 0 {
						t.Errorf("F4-3 the %s rule for the address %q is refused, and it can match: %v", kind, value, err)
					}
				case !errors.Is(err, ErrRuleExists):
					t.Fatalf("F4-3 the %s rule of the type %s for %q: %v", kind, ruleType, value, err)
				}
			}
		}
	}
	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != len(saved) {
		t.Errorf("F4-3 %d rules were saved, and %d are there", len(saved), len(rules))
	}
	byID, said := map[string]screen.Rule{}, map[string]int{}
	for _, rule := range rules {
		byID[rule.ID] = rule
	}
	for _, problem := range screen.CheckRules(rules) {
		rule := byID[problem.RuleID]
		if said[rule.Kind+rule.Type]++; said[rule.Kind+rule.Type] <= 5 { // enough is said
			t.Errorf("F4-3 the %s rule of the type %s for %q was saved, and is then called useless: %s", rule.Kind, rule.Type, rule.Value, problem.Reason)
		}
	}
	if len(said) > 0 {
		t.Errorf("F4-3 of %d saved rules these are called useless, by kind and type: %v", len(rules), said)
	}
	if len(saved) < 500 || refused < 500 {
		t.Errorf("F4-3 only %d rules were saved and %d refused", len(saved), refused)
	}
}

// F4-3: what can match is still saved, in the form that the page shows.
func TestARuleThatCanMatchIsSavedInItsPlainForm(t *testing.T) {
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	for _, tt := range []struct{ ruleType, typed, saved string }{
		{screen.TypeDomain, "@example.com", "example.com"}, {screen.TypeDomain, " @Example.COM ", "example.com"}, {screen.TypeDomain, ".example.com", "example.com"},
		{screen.TypeDomain, "mail.example.com", "mail.example.com"}, {screen.TypeDomain, "example.com.", "example.com"}, {screen.TypeDomain, "@Example.com.", "example.com"},
		{screen.TypeEmail, "ada@example.com.", "ada@example.com"}, {screen.TypeEmail, "Ada <Ada@Example.com.>", "ada@example.com"},
		{screen.TypeEmail, "Ada <Ada@Example.com>", "ada@example.com"}, {screen.TypeEmail, "ada@ex_ample.com", "ada@ex_ample.com"}, {screen.TypeEmail, "\u00e9@example.com", "\u00e9@example.com"}, {screen.TypeEmail, "ada@[203.0.113.7]", "ada@[203.0.113.7]"},
		{screen.TypeIP, "2001:0DB8::0001", "2001:db8::1"}, {screen.TypeIP, "::ffff:203.0.113.7", "203.0.113.7"},
		{screen.TypeCIDR, "45.155.204.7/24", "45.155.204.0/24"}, {screen.TypeCIDR, "0.0.0.0/0", "0.0.0.0/0"},
		{screen.TypeKeyword, " Guest Post ", "guest post"}, {screen.TypeKeyword, "\u4e2d", "\u4e2d"}, {screen.TypeKeyword, "@example.com", "@example.com"},
	} {
		for _, kind := range []string{screen.KindBlock, screen.KindAllow} {
			if kind == screen.KindAllow && tt.ruleType == screen.TypeKeyword {
				continue // it lets nothing through
			}
			s := mustNew(t)
			if _, err := s.AddFilterRule(kind, tt.ruleType, tt.typed, ""); err != nil {
				t.Errorf("F4-3 the %s rule of the type %s for %q is refused: %v", kind, tt.ruleType, tt.typed, err)
				continue
			}
			if rules, err := s.ListFilterRules(); err != nil || len(rules) != 1 || rules[0].Value != tt.saved || rules[0].Kind != kind {
				t.Errorf("F4-3 the %s rule of the type %s for %q is saved as %+v (%v), want %q", kind, tt.ruleType, tt.typed, rules, err, tt.saved)
			}
			if _, err := s.AddFilterRule(kind, tt.ruleType, tt.saved, ""); !errors.Is(err, ErrRuleExists) {
				t.Errorf("F4-3 the %s rule of the type %s for %q is there as %q, and adding that gives %v", kind, tt.ruleType, tt.typed, tt.saved, err)
			}
		}
	}
}
