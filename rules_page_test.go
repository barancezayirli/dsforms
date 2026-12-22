package main

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The filter rules (T11).

func TestTheFilterRulesShowWhatIsSet(t *testing.T) { // GRD-AC24, spam.rules.1, 5, 6, 7
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for _, rule := range [][4]string{
		{"block", "domain", "cheap.example", ""}, {"block", "ip", "203.0.113.9", ""}, {"allow", "email", "ada@example.com", `Long-time <b>customer</b>, was held in May`},
		{"block", "keyword", "guest post", ""}, {"block", "keyword", "<script>alert(1)</script>", ""},
	} {
		if _, err := s.AddFilterRule(rule[0], rule[1], rule[2], rule[3]); err != nil {
			t.Fatal(err)
		}
	}
	// One that no message can match any more, as an old version left it.
	if _, err := s.DB().Exec(`INSERT INTO filter_rules (id, kind, type, value) VALUES ('old', 'block', 'email', 'bot@localhost');
		UPDATE filter_rules SET hits = 1204 WHERE value = 'cheap.example'`); err != nil {
		t.Fatal(err)
	}
	a := must(t, v.get("/admin/rules"), 200)
	onlyWords(t, "GRD-AC24 the rules", a)
	for _, want := range []string{
		"3 rules", "cheap.example domain 1204", "203.0.113.9 ip 0", "ada@example.com Long-time <b>customer</b>, was held in May", "guest post", "<script>alert(1)</script>",
		"1 rule can never match", "Lenient · 9", "Balanced · 6", "Strict · 4", "Allow always beats block.",
	} {
		if !strings.Contains(a.words, want) {
			t.Errorf("GRD-AC24 the rules do not say %q: %q", want, mainOf(a).words)
		}
	}
	if says := notices(a); !strings.Contains(says, "bot@localhost") {
		t.Errorf("GRD-AC24 the rule that can never match is not named: %q", says)
	}
	buttons := buttonsOf(mainOf(a))
	for _, value := range []string{"cheap.example", "203.0.113.9", "bot@localhost", "ada@example.com", "guest post", "<script>alert(1)</script>"} {
		if !slices.ContainsFunc(buttons, func(name string) bool { return strings.HasPrefix(name, "Remove") && strings.HasSuffix(name, value) }) {
			t.Errorf("GRD-AC24 no button removes %q: %q", value, buttons)
		}
	}
}

func TestAWrongRuleIsNotSavedAndSaysWhy(t *testing.T) { // GRD-AC24, spam.rules.3, 4
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for _, tt := range []struct{ kind, ruleType, value, note string }{
		{"block", "cidr", "45.155.204.0/99", ""}, {"block", "cidr", "45.155.204.0", ""}, {"block", "ip", "45.155.204", ""},
		{"block", "email", "not an address", ""}, {"block", "domain", "no dot", ""}, {"allow", "email", `<img src=x onerror=alert(2)>`, "a customer"},
	} {
		a := must(t, v.post("/admin/rules", url.Values{"kind": {tt.kind}, "type": {tt.ruleType}, "value": {tt.value}, "note": {tt.note}}), 200)
		if !strings.Contains(a.body, "notice-error") && !strings.Contains(a.body, "field-error") || strings.Count(a.words, tt.value) == 0 {
			t.Errorf("GRD-AC24 %+v: it does not say what is wrong with it: %.300q", tt, mainOf(a).words)
		}
		if strings.Contains(a.words, "Rule added") || strings.Contains(a.words, "add filter rule") {
			t.Errorf("GRD-AC24 %+v: it says %.300q", tt, mainOf(a).words)
		}
		onlyWords(t, a.path, a)
		if got := rulesOf(t, s); len(got) != 0 {
			t.Errorf("GRD-AC24 %+v: the rules are %q, want none", tt, got)
		}
		// What was typed is still there to be corrected, as in a form's settings (T7).
		var sent url.Values
		for _, el := range a.elements {
			if el.name == "form" && el.attr("action") == "/admin/rules" {
				if f := fieldsOf(a, el.form); f.Get("kind") == tt.kind && (tt.kind == "allow" || f.Get("type") != "keyword") {
					sent = f
				}
			}
		}
		if sent.Get("value") != tt.value || sent.Get("type") != tt.ruleType || sent.Get("note") != tt.note {
			t.Errorf("GRD-AC24 %+v: the form has %v, and not what was typed", tt, sent)
		}
	}
	a := said(t, v, v.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"cidr"}, "value": {"45.155.204.0/24"}}))
	if got := rulesOf(t, s); !slices.Equal(got, []string{"block cidr 45.155.204.0/24"}) || !regexp.MustCompile(`(?i)rule added`).MatchString(notices(a)) {
		t.Errorf("GRD-AC24 a right one: the rules are %q, and it says %q", got, notices(a))
	}
}
