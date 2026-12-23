package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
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
		"3 rules", "cheap.example domain 1,204", "203.0.113.9 ip 0", "ada@example.com Long-time <b>customer</b>, was held in May", "guest post", "<script>alert(1)</script>",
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
		// F4-3: what the page would then call useless.
		{"block", "email", "@example.com", ""}, {"allow", "email", "@example.com", "a customer"}, {"block", "email", "ada@example.com..", ""}, {"allow", "email", "ada@example.com..", "a customer"},
		{"block", "email", "ada@.example.com", ""}, {"allow", "email", "ada@example..com", "a customer"}, {"block", "email", "ada@example.com>", ""}, {"block", "email", "ada@example.com,", ""}, {"allow", "email", "ada\xff@example.com", "a customer"},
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

// F4-3: what stops a rule from being saved is said in the page's own sentences, and a
// domain may be typed with the "@" before it.
func TestARuleThatCouldNeverMatchIsRefusedInThePagesSentence(t *testing.T) { // GRD-AC24
	t.Parallel()
	const useless = "A keyword can only hold a message, never let one through"
	for _, tt := range []struct{ kind, ruleType, value, says string }{
		{"block", "email", "@example.com", "A rule can't be made of @example.com, because it is not an email address."},
		{"allow", "email", "ada@example.com,", "A rule can't be made of ada@example.com,, because it is not an email address."},
		{"allow", "keyword", "casino", useless}, {"allow", "keyword", "a customer", useless},
	} {
		for _, from := range []string{"", "a"} { // the page of the rules, and a held message
			r, s := testRouter(t)
			aForm(t, s, "f1", "Contact")
			held(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada", "email": "ada@example.com"})
			v := admin(t, r)
			a := v.post("/admin/rules", url.Values{"kind": {tt.kind}, "type": {tt.ruleType}, "value": {tt.value}, "held": {from}})
			if from != "" {
				a = said(t, v, a)
			}
			must(t, a, 200)
			says := notices(a)
			if !strings.Contains(says, tt.says) || strings.Contains(says, "two characters") || strings.Contains(says, "Rule added") {
				t.Errorf("F4-3 the %s rule of the type %s for %q, from %q: it says %q, want %q", tt.kind, tt.ruleType, tt.value, from, says, tt.says)
			}
			if got := rulesOf(t, s); len(got) != 0 {
				t.Errorf("F4-3 the %s rule of the type %s for %q, from %q: the rules are %q, want none", tt.kind, tt.ruleType, tt.value, from, got)
			}
			if from == "" && !slices.ContainsFunc(a.elements, func(el element) bool {
				return el.name == "input" && el.attr("name") == "value" && el.attr("value") == tt.value && el.attr("aria-invalid") == "true"
			}) {
				t.Errorf("F4-3 the %s rule of the type %s: %q is not in the field that is marked as wrong", tt.kind, tt.ruleType, tt.value)
			}
		}
	}
	r, s := testRouter(t)
	v := admin(t, r)
	for _, kind := range []string{"block", "allow"} {
		if a := said(t, v, v.post("/admin/rules", url.Values{"kind": {kind}, "type": {"domain"}, "value": {"@example.com"}})); strings.Contains(a.words, "can never match") {
			t.Errorf("F4-3 the %s rule for the domain @example.com is called useless: %q", kind, notices(a))
		}
	}
	said(t, v, v.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"ada@example.com."}}))
	if got := rulesOf(t, s); !slices.Equal(got, []string{"allow domain example.com", "block domain example.com", "block email ada@example.com"}) {
		t.Errorf("F4-3 the domain @example.com and the address ada@example.com. make the rules %q", got)
	}
}

// F4-3: a rule for an address that nobody can write from still matches a field with
// exactly that text, as in 1.3.0. The page names it, and does not say that it matches
// nothing.
func TestARuleThatCatchesNoSenderIsNotSaidToMatchNothing(t *testing.T) { // GRD-AC24, spam.rules.5
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for i, value := range []string{"ada@example.com,", "@example.com"} {
		if _, err := s.DB().Exec("INSERT INTO filter_rules (id, kind, type, value) VALUES (?, 'block', 'email', ?)", string(rune('a'+i)), value); err != nil {
			t.Fatal(err)
		}
		a := must(t, v.get("/admin/rules"), 200)
		says := notices(a)
		if !strings.Contains(says, value) || !strings.Contains(says, "catches no sender") {
			t.Errorf("F4-3 with %q the page says %q, want the rule and that it catches no sender", value, says)
		}
		for _, wrong := range []string{"can never match", "matches nothing", "filters nothing", "filter nothing"} {
			if strings.Contains(says, wrong) {
				t.Errorf("F4-3 with %q the page says that a rule %s, and it matches that text: %q", value, wrong, says)
			}
		}
		if !slices.ContainsFunc(buttonsOf(mainOf(a)), func(name string) bool { return strings.HasSuffix(name, value) }) {
			t.Errorf("F4-3 %q is not in the list with a button that removes it", value)
		}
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
		{"block", "email", "@example.com"}, {"allow", "email", "ada@example.com,"}, {"block", "email", "ada@example..com"}, {"allow", "keyword", "casino"}, // F4-3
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

// What the program says to itself about a rule that can never match.
var ourReasons = regexp.MustCompile(`(?i)matching produces|no longer a valid|unrecognised|consulted|stored as|this version|normal(?:ised|ized) form|: it\b|[‘’"“]{2}`)

func TestARuleThatCanNeverMatchSaysWhatIsWrongAndWhatToDo(t *testing.T) { // GRD-AC24, spam.rules.5, T11's L1
	t.Parallel()
	type dead struct{ kind, ruleType, value, about string }
	all := []dead{
		{"block", "email", "bot@localhost", "address"}, {"block", "email", "Bot <bot@example.com>", "address"}, {"allow", "email", "ADA@example.com", "address"}, {"block", "email", "a\u00a0b@example.com", "address"},
		{"block", "domain", "Example.COM", "domain"}, {"block", "domain", "no dot", "domain"}, {"block", "domain", "https://example.com/", "domain"},
		{"block", "ip", "45.155.204", "IP address"}, {"block", "ip", "2001:DB8::1", "IP address"}, {"block", "cidr", "45.155.204.0/99", "range"},
		{"allow", "keyword", "invoice", "keyword"}, {"block", "email", `<img src=x onerror=alert(2)>`, "address"}, {"block", "email", "ada@example.com,", "address"},
	}
	whole := regexp.MustCompile(`^[A-Z][^.]*[a-z].*\.$`)
	toDo := regexp.MustCompile(`(?i)\b(?:remove|delete)\b.*`)
	look := func(t *testing.T, rules []dead) {
		r, s := testRouter(t)
		for i, one := range rules { // as an old version left it: this one saves none of these
			if _, err := s.DB().Exec("INSERT INTO filter_rules (id, kind, type, value, created_at) VALUES (?, ?, ?, ?, datetime('now', ?))", string(rune('a'+i)), one.kind, one.ruleType, one.value, fmt.Sprintf("-%d minutes", i)); err != nil {
				t.Fatal(err)
			}
		}
		a := must(t, admin(t, r).get("/admin/rules"), 200)
		onlyWords(t, "GRD-AC24 the rules", a)
		says := strings.Split(notices(a), " | ")
		for _, one := range rules {
			value := strings.Join(strings.Fields(one.value), " ")
			// Not the notice of 45.155.204.0/99 for 45.155.204: which stands first is up to when they were made.
			i := slices.IndexFunc(says, regexp.MustCompile(`(?:^|\W)`+regexp.QuoteMeta(value)+`(?:[^\w.]|\.\W|\.?$)`).MatchString)
			if i < 0 {
				t.Errorf("GRD-AC24 no notice names %q: %q", value, says)
				continue
			}
			text := says[i]
			// The value may stand before the sentence, as in "bot@localhost: This is ...".
			if rest := strings.TrimLeft(strings.TrimPrefix(text, value), " :—–"); rest != "" && rest != text && unicode.IsUpper([]rune(rest)[0]) {
				text = rest
			}
			text = regexp.MustCompile(`(^|\W)`+regexp.QuoteMeta(value)+`(\W|$)`).ReplaceAllString(text, "${1}it${2}")
			text = regexp.MustCompile(`^it\b`).ReplaceAllString(text, "It")
			if !whole.MatchString(text) || ourErrors.MatchString(text) || ourReasons.MatchString(text) || len(strings.Fields(text)) < 6 {
				t.Errorf("GRD-AC24 the %s rule of the type %s: it says %q, want whole sentences for a person", one.kind, one.ruleType, says[i])
			}
			if !strings.Contains(text, one.about) {
				t.Errorf("GRD-AC24 the %s rule of the type %s: it says %q, and not that something is wrong with the %s", one.kind, one.ruleType, says[i], one.about)
			}
			if !toDo.MatchString(text) {
				t.Errorf("GRD-AC24 the %s rule of the type %s: it says %q, and not what to do", one.kind, one.ruleType, says[i])
			}
		}
	}
	for _, one := range all {
		t.Run(one.kind+" "+one.ruleType+" "+one.value, func(t *testing.T) {
			t.Parallel()
			look(t, []dead{one})
		})
	}
	// The page has the newest first, so each of them stands before each other one once.
	t.Run("all of them at once", func(t *testing.T) {
		t.Parallel()
		look(t, all)
	})
	t.Run("all of them at once, made the other way round", func(t *testing.T) {
		t.Parallel()
		turned := slices.Clone(all)
		slices.Reverse(turned)
		look(t, turned)
	})
}

func TestTheExamplesOfTheRulesFitWhatIsAsked(t *testing.T) { // U9
	t.Parallel()
	r, _ := testRouter(t)
	picked, example, reason := "", "", ""
	for _, el := range must(t, admin(t, r).get("/admin/rules"), 200).elements {
		switch label := el.attr("aria-label"); {
		case el.attr("name") == "type" && el.has("checked"):
			picked = el.attr("value")
		case label == "Rule to block":
			example = el.attr("placeholder")
		case el.attr("name") == "note":
			reason = label + ": " + el.attr("placeholder")
		}
	}
	if picked != "email" || !regexp.MustCompile(`^[\w.]+@[\w.]+\.\w+$`).MatchString(example) {
		t.Errorf("U9 the kind %q is picked, and the example is %q, want an address", picked, example)
	}
	if !regexp.MustCompile(`(?i)if any|optional|leave (?:it )?(?:out|empty)`).MatchString(reason) {
		t.Errorf("U9 the reason to allow says %q, and not that it may be left out", reason)
	}
}
