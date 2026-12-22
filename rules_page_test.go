package main

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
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

// A sentence, and the words of the program's own errors, which are none.
var (
	aSentence = regexp.MustCompile(`^[A-Z][^.]*[a-z][^.]*\b.*\.$`)
	ourErrors = regexp.MustCompile(`(?i)add filter rule|too short \(|unknown (?:rule )?(?:type|kind)|invalid (?:ip|cidr)|parse|: (?:address|value|invalid|"|not )|must have|:.*:.*: `)
)

// sayWhatIsWrong fails unless the reason a rule was refused is a sentence for a
// person, on the field it is about (T11's U14 and U4).
func sayWhatIsWrong(t *testing.T, a answer, value string) {
	t.Helper()
	wrong := 0
	for _, el := range a.elements {
		if !el.has("aria-invalid") {
			continue
		}
		wrong++
		if el.attr("name") != "value" || el.attr("aria-invalid") != "true" || !el.has("autofocus") {
			t.Errorf("GRD-AC24 %q: the field %q is marked as wrong, with the focus on it: %v; want the rule's, with the focus", value, el.attr("name"), el.has("autofocus"))
		}
		id := el.attr("aria-describedby")
		if reason, found := block(a, "the reason", regexp.MustCompile(`<\w+[^>]*\bid="`+regexp.QuoteMeta(id)+`"`)); !found || id == "" {
			t.Errorf("GRD-R12 %q: the field is not tied to the reason: aria-describedby=%q", value, id)
		} else {
			aReason(t, value, reason.words)
		}
	}
	if wrong != 1 {
		t.Errorf("GRD-AC24 %q: %d fields are marked as wrong, want the one it was typed in", value, wrong)
	}
}

func aReason(t *testing.T, value, says string) {
	t.Helper()
	said := says
	if typed := strings.Join(strings.Fields(value), " "); typed != "" {
		said = strings.ReplaceAll(says, typed, "it")
	}
	if !aSentence.MatchString(said) || ourErrors.MatchString(said) || len(strings.Fields(said)) < 4 {
		t.Errorf("GRD-AC24 %q is refused with %q, want a whole sentence that names what is wrong", value, says)
	}
}

func TestAWrongRuleIsNotSavedAndSaysWhy(t *testing.T) { // GRD-AC24, spam.rules.3, 4
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for _, tt := range []struct{ kind, ruleType, value, note string }{
		{"block", "cidr", "45.155.204.0/99", ""}, {"block", "cidr", "45.155.204.0", ""}, {"block", "ip", "45.155.204", ""},
		{"block", "keyword", "a", ""}, {"block", "email", "bot@localhost", ""}, {"block", "email", "a\u00a0b@example.com", ""}, {"allow", "email", "a\u2003b@example.com", "a customer"},
		{"block", "email", "a\x7fb@example.com", ""}, {"block", "ip", "2001:db8::/32", ""}, {"block", "email", "not an address", ""}, {"block", "domain", "no dot", ""}, {"allow", "email", `<img src=x onerror=alert(2)>`, "a customer"},
	} {
		a := must(t, v.post("/admin/rules", url.Values{"kind": {tt.kind}, "type": {tt.ruleType}, "value": {tt.value}, "note": {tt.note}}), 200)
		if !strings.Contains(a.body, "notice-error") && !strings.Contains(a.body, "field-error") || strings.Count(a.words, strings.Join(strings.Fields(tt.value), " ")) == 0 {
			t.Errorf("GRD-AC24 %+v: it does not say what is wrong with it: %.300q", tt, mainOf(a).words)
		}
		sayWhatIsWrong(t, a, tt.value)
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
				if f := fieldsOf(a, el.form); f.Get("kind") == tt.kind && (tt.kind == "allow" || (f.Get("type") == "keyword") == (tt.ruleType == "keyword")) {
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

// A rule that is refused where a message is read says it as a notice there.
func TestARuleRefusedInTheQuarantineSaysWhyInASentence(t *testing.T) { // GRD-AC24, GRD-R20, T11's U14
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	held(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada", "email": "ada@example.com"})
	v := admin(t, r)
	for _, tt := range [][3]string{
		{"block", "email", "not an address"}, {"allow", "email", "a\u00a0b@example.com"}, {"block", "ip", "45.155.204"}, {"block", "cidr", "45.155.204.0/99"},
		{"block", "keyword", "a"}, {"block", "planet", "ada"}, {"block", "email", "   "}, {"other", "email", "ada@example.com"},
	} {
		a := must(t, said(t, v, v.post("/admin/rules", url.Values{"kind": {tt[0]}, "type": {tt[1]}, "value": {tt[2]}, "held": {"a"}})), 200)
		if sender(heldPanel(t, a)) != "Ada" || !strings.Contains(a.body, "notice-error") {
			t.Errorf("GRD-R20 %q: the message is not open after it, or there is no notice", tt)
		}
		aReason(t, tt[2], notices(a))
		if got := rulesOf(t, s); len(got) > 0 {
			t.Errorf("GRD-AC24 %q: the rules are %q, want none", tt, got)
		}
	}
}
