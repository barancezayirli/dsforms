package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// What is done with held messages (T11). Every button is pressed as it stands on
// the page, so that no test knows which address it sends to.

// press presses the button with a name in one part of a page, as a browser
// without the script does: it sends the form that the button belongs to, with
// the button's own value and the tick boxes of these messages.
func press(t *testing.T, v *visitor, a answer, part *regexp.Regexp, name string, ticked ...string) answer {
	t.Helper()
	within, ok := block(a, "that part", part)
	if !ok {
		t.Fatalf("%s has no part %v", a.path, part)
	}
	names := buttonsOf(within)
	at := slices.Index(names, name)
	if at < 0 || slices.Index(names[at+1:], name) >= 0 {
		t.Fatalf("%s: want one button %q, of %q", a.path, name, names)
	}
	button := buttonsAt(within)[at]
	els, _ := readHTML(within.body[button[0]:button[1]])

	form, which := piece(a, "the form", ""), 0
	id := els[0].attr("form")
	if id != "" {
		form = a
		for _, el := range a.elements {
			if el.name == "form" && el.attr("id") == id {
				which = el.form
			}
		}
	} else if begin := strings.LastIndex(within.body[:button[0]], "<form"); begin >= 0 && !strings.Contains(within.body[begin:button[0]], "</form>") {
		text, _, _ := strings.Cut(within.body[begin:], "</form>")
		form, which = piece(a, "the form", text+"</form>"), 1
	}
	if which == 0 {
		t.Fatalf("%s: the button %q stands in no form", a.path, name)
	}
	sent := fieldsOf(form, which)
	if els[0].attr("name") != "" {
		sent.Set(els[0].attr("name"), els[0].attr("value"))
	}
	for _, one := range ticked {
		i := slices.IndexFunc(a.elements, func(el element) bool {
			return el.name == "input" && el.attr("type") == "checkbox" && el.attr("value") == one && id != "" && el.attr("form") == id
		})
		if i < 0 {
			t.Fatalf("%s: no tick box for %s that goes with %q", a.path, one, name)
		}
		sent.Add(a.elements[i].attr("name"), one)
	}
	for _, el := range form.elements {
		if el.name == "form" && el.form == which {
			if !strings.EqualFold(el.attr("method"), "post") {
				t.Fatalf("%s: the button %q does not post", a.path, name)
			}
			return v.post(el.attr("action"), sent)
		}
	}
	t.Fatalf("%s: the form of %q is not there", a.path, name)
	return answer{}
}

// whereIs says what became of a message.
func whereIs(t *testing.T, s *store.Store, id string) string {
	t.Helper()
	var isHeld, read bool
	switch err := s.DB().QueryRow("SELECT is_held, read FROM submissions WHERE id = ?", id).Scan(&isHeld, &read); {
	case errors.Is(err, sql.ErrNoRows):
		return "gone"
	case err != nil:
		t.Fatal(err)
	case isHeld:
		return "held"
	case read:
		return "inbox, read"
	}
	return "inbox, unread"
}

// countDeleted is how a page says that messages were deleted.
var countDeleted = regexp.MustCompile(`(?i)\d+ submissions? (?:was |were )?deleted`)

// heldActions are the buttons of an open held message, with what each makes of
// it, and whether it stays open.
var heldActions = []struct {
	button, becomes string
	rule            string
}{
	{"Not spam", "inbox, unread", ""},
	{"Delete", "gone", ""},
	{"Block this IP address", "held", "block ip 203.0.113.5"},
	{"Block this sender", "held", "block email %s@example.com"},
	{"Always allow this sender", "held", "allow email %s@example.com"},
	{"Report a mistake", "held", ""},
}

// rulesOf are the filter rules, each as "kind type value".
func rulesOf(t *testing.T, s *store.Store) []string {
	t.Helper()
	rules, err := s.ListFilterRules()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, rule := range rules {
		out = append(out, rule.Kind+" "+rule.Type+" "+rule.Value)
	}
	slices.Sort(out)
	return out
}

func TestAnActionHitsTheOpenMessageAndTheListStaysOnItsPage(t *testing.T) { // GRD-R20, GRD-AC46, GRD-D8
	t.Parallel()
	span := func(from, to, without int) (out []string) {
		for i := from; i <= to; i++ {
			if i != without {
				out = append(out, fmt.Sprintf("f1-%d", i))
			}
		}
		return out
	}
	for _, action := range heldActions {
		t.Run(action.button, func(t *testing.T) {
			t.Parallel()
			for _, tt := range []struct {
				name, path  string
				open        int
				meanwhile   string   // what another person did since the page was made
				stays, left []string // the page after it, when the message is still held, and when it is not
				next        string   // the message that is open when this one is not held any more
			}{
				{"on the second page", "/admin/quarantine?sel=f1-40&from=2", 40, "", span(26, 50, 0), span(26, 51, 40), "f1-41"},
				{"on the second page of 50", "/admin/quarantine?sel=f1-55&from=2&size=50", 55, "", span(51, 60, 0), span(51, 60, 55), "f1-56"},
				{"on the first of the page", "/admin/quarantine?sel=f1-26&from=2", 26, "", span(26, 50, 0), span(27, 51, 0), "f1-27"},
				{"with none chosen", "/admin/quarantine", 1, "", span(1, 25, 0), span(2, 26, 0), "f1-2"},
				{"on the last one of all", "/admin/quarantine?sel=f1-60&from=3", 60, "", span(51, 60, 0), span(51, 59, 0), "f1-59"},
				{"when the next one is gone too", "/admin/quarantine?sel=f1-40&from=2", 40, "DELETE FROM submissions WHERE id = 'f1-41'", append(span(26, 40, 0), span(42, 51, 0)...), append(span(26, 39, 0), span(42, 52, 0)...), ""},
				{"on a page that is gone since", "/admin/quarantine?sel=f1-55&from=3", 55, "DELETE FROM submissions WHERE id IN ('f1-1','f1-2','f1-3','f1-4','f1-5','f1-6','f1-7','f1-8','f1-9','f1-10','f1-11')", span(37, 60, 0), span(37, 60, 55), "f1-56"},
				{"on a page that moved since", "/admin/quarantine?sel=f1-26&from=2", 26, "UPDATE submissions SET created_at = datetime('now') WHERE id IN ('f1-59', 'f1-60')", span(24, 48, 0), append(span(24, 25, 0), span(27, 49, 0)...), "f1-27"},
			} {
				r, s := testRouter(t)
				aForm(t, s, "f1", "Contact")
				manyHeld(t, s, "f1", 60)
				v := admin(t, r)
				page := must(t, v.get(tt.path), 200)
				if tt.meanwhile != "" {
					if _, err := s.DB().Exec(tt.meanwhile); err != nil {
						t.Fatal(err)
					}
				}
				id, name := fmt.Sprintf("f1-%d", tt.open), fmt.Sprintf("Person %05d", tt.open)
				after := must(t, said(t, v, press(t, v, page, openedAt, action.button)), 200)
				where := fmt.Sprintf("GRD-R20 %q %s", action.button, tt.name)
				if got := whereIs(t, s, id); got != action.becomes {
					t.Errorf("%s: the open message is %s, want %s", where, got, action.becomes)
				}
				if got := whereIs(t, s, "f1-12"); got != "held" {
					t.Errorf("%s: another message is %s, want it held", where, got)
				}
				if u, err := url.Parse(after.path); err != nil || u.Path != "/admin/quarantine" {
					t.Errorf("%s leads to %s, want the quarantine", where, after.path)
					continue
				}
				want := tt.stays
				if action.becomes != "held" {
					want = tt.left
				}
				order, rows := heldRows(after)
				if !slices.Equal(order, want) {
					t.Errorf("%s: the list has %v, want %v", where, order, want)
				}
				if action.becomes != "held" { // the next one is open, and marked in the list (T11's U5)
					var marked []string
					for _, one := range order {
						if strings.Contains(rows[one].body, `aria-current="true"`) {
							marked = append(marked, one)
						}
					}
					if len(marked) != 1 || tt.next != "" && marked[0] != tt.next {
						t.Errorf("GRD-AC48 %s: the list marks %q as open, want %q", where, marked, tt.next)
					} else if got, want := sender(heldPanel(t, after)), "Person "+strings.Repeat("0", 5-len(marked[0][3:]))+marked[0][3:]; got != want {
						t.Errorf("GRD-AC48 %s: the message of %q is open, want that of %q, which the list marks", where, got, want)
					}
				}
				if action.becomes == "held" && sender(heldPanel(t, after)) != name {
					t.Errorf("%s: the message of %q is open after it, want that of %q", where, sender(heldPanel(t, after)), name)
				}
				if notices(after) == "" || noLongerHeld.MatchString(after.words) {
					t.Errorf("%s: it says %q", where, notices(after))
				}
				var rules []string
				if action.rule != "" {
					rules = []string{strings.ReplaceAll(action.rule, "%s", id)}
				}
				if got := rulesOf(t, s); !slices.Equal(got, rules) && len(got)+len(rules) > 0 {
					t.Errorf("GRD-D8 %s: the rules are %q, want %q", where, got, rules)
				}
			}
		})
	}
}

func TestAnActionOfTheQuarantineLeadsNowhereElse(t *testing.T) { // GRD-R20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	evil := url.QueryEscape("//evil.example/a")
	n := 0
	for _, query := range []string{
		"page=999&size=25", "page=-1&size=-50", "page=99999999999999999999", "page=" + evil + "&size=" + evil, "from=" + evil + "&sel=" + evil,
		"back=" + evil + "&next=" + evil + "&return=" + evil, "page=2%0d%0aLocation:%20https://evil.example",
	} {
		for i, action := range heldActions {
			n++
			id := fmt.Sprintf("m%d", n)
			held(t, s, "f1", id, time.Minute, map[string]string{"name": "Ada", "email": id + "@example.com"})
			// As the page has it, opened with such an address.
			answers := []answer{press(t, v, must(t, v.get("/admin/quarantine?sel="+id+"&"+query), 200), openedAt, action.button)}
			// And sent there by hand, about a message in the inbox, one that is gone and one still held.
			if i < 3 {
				answers = append(answers,
					v.post("/admin/quarantine/"+id+"/report?"+query, nil), v.post("/admin/quarantine/"+id+"/restore?"+query, nil),
					v.post("/admin/quarantine/delete?"+query, url.Values{"ids": {id}}), v.post("/admin/quarantine/delete?"+query, nil), v.post("/admin/rules/none/delete?"+query, nil),
					v.post("/admin/rules?"+query, url.Values{"kind": {"block"}, "type": {"email"}, "value": {id + "x@example.com"}, "back": {"//evil.example"}}))
			}
			for _, a := range answers {
				if a.status == 404 || a.status == 200 { // it is gone by then; or the page of the rules itself
					continue
				}
				to, err := url.Parse(a.to)
				if err != nil || to.Host != "" || to.Scheme != "" || to.Path != "/admin/quarantine" && to.Path != "/admin/rules" {
					t.Errorf("GRD-R20 %q with %q: %s leads to %q (%d)", action.button, query, a.path, a.to, a.status)
				}
			}
			if _, err := s.DB().Exec("DELETE FROM submissions; DELETE FROM filter_rules"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestOnlyTheButtonsThatCanDoSomethingAreThere(t *testing.T) { // GRD-D8, GRD-AC23
	t.Parallel()
	const spam, remove, ip, sender, allow, report = "Not spam", "Delete", "Block this IP address", "Block this sender", "Always allow this sender", "Report a mistake"
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	for name, tt := range map[string]struct {
		ip     string
		fields map[string]string
		want   []string
		rules  []string // made by all of them but the first two
	}{
		"both": {"203.0.113.5", map[string]string{"email": "Ada@Example.com"}, []string{spam, remove, ip, sender, allow, report},
			[]string{"allow email ada@example.com", "block email ada@example.com", "block ip 203.0.113.5"}},
		"an address of the new kind, and a name beside the email": {"2001:db8::7", map[string]string{"Email": "Ada Lind <ada@example.com>"}, []string{spam, remove, ip, sender, allow, report},
			[]string{"allow email ada@example.com", "block email ada@example.com", "block ip 2001:db8::7"}},
		"no email":                      {"203.0.113.5", map[string]string{"name": "Ada"}, []string{spam, remove, ip, report}, []string{"block ip 203.0.113.5"}},
		"an email that is none":         {"203.0.113.5", map[string]string{"email": "call me"}, []string{spam, remove, ip, report}, []string{"block ip 203.0.113.5"}},
		"an email in another field":     {"203.0.113.5", map[string]string{"website": "ada@example.com", "": "ada@example.com"}, []string{spam, remove, ip, report}, []string{"block ip 203.0.113.5"}},
		"two emails, from before 1.3.0": {"203.0.113.5", map[string]string{"email": "ada@example.com", "Email": "eve@example.com"}, []string{spam, remove, ip, report}, []string{"block ip 203.0.113.5"}},
		"two emails, one of them empty": {"203.0.113.5", map[string]string{"email": " ", "Email": "ada@example.com"}, []string{spam, remove, ip, report}, []string{"block ip 203.0.113.5"}},
		"no IP address":                 {"", map[string]string{"email": "ada@example.com"}, []string{spam, remove, sender, allow, report}, []string{"allow email ada@example.com", "block email ada@example.com"}},
		"no email and no IP address":    {"", map[string]string{"rating": "5"}, []string{spam, remove, report}, []string{}},
	} {
		sub := written(t, "f1", "a", time.Hour, tt.fields)
		sub.IP = tt.ip
		if err := s.CreateHeldSubmission(sub, 8, 6, markup); err != nil {
			t.Fatal(err)
		}
		heldBothWays(t, v, "/admin/quarantine?sel=a", func(where string, a answer) {
			got, want := slices.Sorted(slices.Values(buttonsOf(a))), slices.Sorted(slices.Values(tt.want))
			if who, address := slices.Index(buttonsOf(a), sender), slices.Index(buttonsOf(a), ip); who > address && address >= 0 {
				t.Errorf("T11 U11 %s, %s: the buttons are %q, want that for the sender before that for the IP address", name, where, buttonsOf(a))
			}
			if !slices.Equal(got, want) {
				t.Errorf("GRD-D8 %s, %s: the buttons are %q, want %q", name, where, got, want)
			}
		})
		page := must(t, v.get("/admin/quarantine?sel=a"), 200)
		for _, button := range tt.want[2:] {
			if panel := heldPanel(t, page); slices.Contains(buttonsOf(panel), button) {
				said(t, v, press(t, v, page, openedAt, button))
			}
		}
		if got := rulesOf(t, s); !slices.Equal(got, tt.rules) {
			t.Errorf("GRD-D8 %s: the buttons make the rules %q, want %q", name, got, tt.rules)
		}
		if got := whereIs(t, s, "a"); got != "held" {
			t.Errorf("GRD-D8 %s: the message is %s, want it still held", name, got)
		}
		if _, err := s.DB().Exec("DELETE FROM submissions; DELETE FROM filter_rules"); err != nil {
			t.Fatal(err)
		}
	}
}

// A button makes its rule for whoever wrote the message, however they wrote their
// address, or it is not there (T11's A3).
func TestAButtonAboutTheSenderIsForThatSender(t *testing.T) { // GRD-D8, GRD-AC23
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v, stranger := admin(t, r), newVisitor(t, r)
	// catches says whether the one rule there is catches a message by email.
	catches := func(email string) bool {
		t.Helper()
		hits := func() (n int) {
			if err := s.DB().QueryRow("SELECT hits FROM filter_rules").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		before := hits()
		a := stranger.post("/f/f1", url.Values{"name": {"Someone"}, "email": {email}, "message": {"Please call me about the boxes"}})
		return a.status >= 400 || hits() > before // no form takes it, or it is caught
	}
	ada := []string{"Ada@Example.com", "Ada Lind <ada@example.com>", `"ada"@example.com`, "ada@example.com.", "Ada Lind <ada@example.com.>"} // the same person in each
	plain, offered := []string{"ada@example.com", "a@example.com", "b@example.com", "ab@example.com"}, 0
	for _, email := range append(ada,
		`"\"ada\""@example.com`, `"(a note)ada"@example.com`, `"a\\b"@example.com`, `"a b"@example.com`,
		"a\u00a0b@example.com", "a\u2003b@example.com", "a\tb@example.com", "a\x01b@example.com", "a\x7fb@example.com",
		"@example.com", "ada@example..com", "ada@example.com,", // F4-3
	) {
		blank := strings.ContainsFunc(strings.ReplaceAll(email, "Ada Lind", ""), func(r rune) bool { return r > 0x7e || r < 0x20 })
		for _, button := range []string{"Block this sender", "Always allow this sender"} {
			held(t, s, "f1", "a", time.Hour, map[string]string{"name": "Someone", "email": email})
			page := must(t, v.get("/admin/quarantine?sel=a"), 200)
			there := slices.Contains(buttonsOf(heldPanel(t, page)), button)
			if there && blank {
				t.Errorf("GRD-D8 %q is there for %q, which has a blank or a control character in it", button, email)
			}
			if !there && slices.Contains(ada, email) {
				t.Errorf("F4-3 %q is not there for %q", button, email)
			}
			if there {
				offered++
				must(t, said(t, v, press(t, v, page, openedAt, button)), 200)
				if rules := rulesOf(t, s); len(rules) != 1 {
					t.Errorf("GRD-D8 %q for %q makes the rules %q, want one", button, email, rules)
				}
				if rules, err := s.ListFilterRules(); err != nil || len(screen.CheckRules(rules)) > 0 {
					t.Errorf("F4-3 %q for %q makes a rule that the page of the rules calls useless: %+v (%v)", button, email, rules, err)
				}
				if button == "Block this sender" {
					if !catches(email) {
						t.Errorf("GRD-D8 %q for %q does not catch the next message of that sender", button, email)
					}
					for _, other := range plain {
						if catches(other) && !(other == plain[0] && slices.Contains(ada, email)) {
							t.Errorf("GRD-D8 %q for %q catches a message of %s", button, email, other)
						}
					}
				}
			}
			if _, err := s.DB().Exec("DELETE FROM submissions; DELETE FROM filter_rules"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if offered < 4 {
		t.Errorf("GRD-D8 only %d times there was a button", offered)
	}
}

func TestARuleThatIsThereAlreadyIsNotMadeTwice(t *testing.T) { // GRD-AC24
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	held(t, s, "f1", "a", time.Hour, map[string]string{"email": "Ada@example.com"})
	v := admin(t, r)
	for _, button := range []string{"Block this sender", "Block this IP address", "Always allow this sender"} {
		page := must(t, v.get("/admin/quarantine?sel=a"), 200)
		if a := said(t, v, press(t, v, page, openedAt, button)); strings.Contains(a.words, "already exists") {
			t.Errorf("GRD-AC24 %q, the first time: %q", button, notices(a))
		}
		before := rulesOf(t, s)
		a := press(t, v, page, openedAt, button)
		if a.to == "" {
			t.Errorf("GRD-R20 %q again answers %d and does not lead back to the quarantine", button, a.status)
		} else if a = said(t, v, a); !strings.HasPrefix(a.path, "/admin/quarantine") {
			t.Errorf("GRD-R20 %q again leads to %s", button, a.path)
		}
		if !strings.Contains(notices(a), "already exists") {
			t.Errorf("GRD-AC24 %q again says %q, want that the rule already exists", button, notices(a))
		}
		if got := rulesOf(t, s); !slices.Equal(got, before) {
			t.Errorf("GRD-AC24 %q again: the rules are %q, were %q", button, got, before)
		}
	}
	for _, rule := range []url.Values{
		{"kind": {"block"}, "type": {"domain"}, "value": {"Spam.Example"}}, {"kind": {"block"}, "type": {"cidr"}, "value": {"45.155.204.0/24"}},
		{"kind": {"block"}, "type": {"keyword"}, "value": {"guest post"}}, {"kind": {"allow"}, "type": {"email"}, "value": {"eve@example.com"}, "note": {"a customer"}},
	} {
		if a := said(t, v, v.post("/admin/rules", rule)); !strings.HasPrefix(a.path, "/admin/rules") {
			t.Errorf("GRD-AC24 a rule added on the page of the rules leads to %s", a.path)
		}
		before := rulesOf(t, s)
		again := url.Values{"kind": rule["kind"], "type": rule["type"], "value": {" " + strings.ToLower(rule.Get("value")) + " "}}
		a := v.post("/admin/rules", again)
		if a.to != "" {
			a = said(t, v, a)
		}
		if a.status != 200 || !strings.Contains(notices(a), "already exists") || mainHeadings(a) != 1 {
			t.Errorf("GRD-AC24 %v again: %d, %q, want that the rule already exists", rule, a.status, notices(a))
		}
		if got := rulesOf(t, s); !slices.Equal(got, before) {
			t.Errorf("GRD-AC24 %v again: the rules are %q, were %q", rule, got, before)
		}
	}
}

func TestTwoPeopleWithTheSameHeldMessage(t *testing.T) { // GRD-R20, GRD-AC23
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	put := func(id string) string {
		held(t, s, "f1", id, time.Minute, map[string]string{"name": "Ada"})
		return id
	}
	const release, remove = "UPDATE submissions SET is_held = 0 WHERE id = ? AND is_held = 1", "DELETE FROM submissions WHERE id = ? AND is_held = 1"
	tellsOfIt := regexp.MustCompile(`(?i)\b(?:already|no longer (?:held|exists|there))\b`)
	// theOther is what a page must say when another person was first.
	theOther := func(where string, a answer, id, did string) {
		t.Helper()
		if want := map[string]string{release: "inbox, unread", remove: "gone"}[did]; whereIs(t, s, id) != want {
			t.Errorf("%s: the message is %s, want %s as the other person made it", where, whereIs(t, s, id), want)
		}
		if a.status == 404 {
			inTheLook(t, where, a, 404, "Page not found")
			return
		}
		says := notices(must(t, said(t, v, a), 200))
		if countDeleted.MatchString(says) || onItsWay.MatchString(says) || !tellsOfIt.MatchString(says) {
			t.Errorf("%s: it says %q, want that another person was first", where, says)
		}
		if did == remove && regexp.MustCompile(`(?i)in the inbox|unread`).MatchString(says) {
			t.Errorf("%s: it says %q, and the message is gone", where, says)
		}
	}
	// Before it was pressed.
	for i, did := range []string{release, remove} {
		for _, button := range []string{"Not spam", "Delete"} {
			id := put(fmt.Sprintf("%s-%d", strings.ToLower(button[:3]), i))
			page := must(t, v.get("/admin/quarantine?sel="+id), 200)
			if _, err := s.DB().Exec(did, id); err != nil {
				t.Fatal(err)
			}
			theOther(fmt.Sprintf("GRD-AC23 %q after %.6s", button, did), press(t, v, page, openedAt, button), id, did)
		}
	}

	// And while the answer is made.
	other, err := s.DB().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	q := watchQueries(t, s)
	for i, did := range []string{release, remove} {
		id := func(n int) string { return fmt.Sprintf("at-%d-%d", i, n) }
		for n := range 51 {
			put(id(n))
		}
		byOther, first := false, 0
		q.eachTime(t, func(n int) answer { return v.post("/admin/quarantine/"+id(n)+"/restore", nil) }, func(n int) {
			res, err := other.ExecContext(t.Context(), did, id(n))
			if err != nil {
				t.Errorf("the other person: %v", err)
				return
			}
			gone, _ := res.RowsAffected()
			byOther = gone == 1
		}, func(where string, n int, a answer) {
			if byOther {
				first++
				theOther("GRD-AC23 "+where, a, id(n), did)
				return
			}
			if says := notices(must(t, said(t, v, a), 200)); whereIs(t, s, id(n)) != "inbox, unread" || !strings.Contains(says, "Contact") {
				t.Errorf("GRD-AC23 %s: the message is %s, and it says %q", where, whereIs(t, s, id(n)), says)
			}
		})
		if first < 3 {
			t.Errorf("the other person was first only %d times", first)
		}
	}
}

func TestAHeldMessageThatIsGoneIsNeverBareText(t *testing.T) { // GRD-AC23, T5's decisions
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	held(t, s, "f1", "stays", time.Hour, map[string]string{"name": "Ada"})
	v := admin(t, r)
	for _, id := range []string{"never-was", "%3Cscript%3Ealert(1)%3C%2Fscript%3E"} {
		for _, what := range []string{"restore", "report"} {
			a := v.post("/admin/quarantine/"+id+"/"+what, nil)
			where := "GRD-AC23 " + a.path
			if a.status != 303 && a.status != 302 {
				inTheLook(t, where, a, 404, "Page not found")
				continue
			}
			page := must(t, said(t, v, a), 200)
			if !strings.Contains(page.body, "notice-error") && !strings.Contains(page.body, "notice-warning") {
				t.Errorf("%s: it says %q, and not as something that went wrong", where, notices(page))
			}
			onlyWords(t, where, page)
		}
	}
	if got := whereIs(t, s, "stays"); got != "held" {
		t.Errorf("GRD-AC23 another message is %s", got)
	}
}

func TestWhatCouldNotBeDoneInTheQuarantineIsNeverSaidToBeDone(t *testing.T) { // GRD-AC23, GRD-AC24
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	for _, id := range []string{"a", "b", "c", "d"} {
		held(t, s, "f1", id, time.Hour, map[string]string{"name": "Ada"})
	}
	rule, err := s.AddFilterRule("block", "ip", "203.0.113.9", "")
	if err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	q := watchQueries(t, s)
	is := func(id, want string) func() bool { return func() bool { return whereIs(t, s, id) == want } }
	for _, tt := range []struct {
		what, path string
		form       url.Values
		done       func() bool
	}{
		{"not spam", "/admin/quarantine/a/restore", nil, is("a", "inbox, unread")},
		{"delete", "/admin/quarantine/delete", url.Values{"ids": {"b"}}, is("b", "gone")},
		{"empty", "/admin/quarantine/empty", nil, is("c", "gone")},
		{"block", "/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"ada@example.com"}}, func() bool { return slices.Contains(rulesOf(t, s), "block email ada@example.com") }},
		{"remove a rule", "/admin/rules/" + rule.ID + "/delete", nil, func() bool { return !slices.Contains(rulesOf(t, s), "block ip 203.0.113.9") }},
	} {
		refused := 0
		if tt.what == "empty" {
			_, tt.form = emptyForm(must(t, v.get("/admin/quarantine"), 200))
		}
		for n := 1; n < 50; n++ {
			session := v.cookie("formward_session")
			var a answer
			if asked := q.during(func(at int) bool { return at >= n }, func() { a = v.post(tt.path, tt.form) }); asked < n {
				break
			}
			v.hold("formward_session", session)
			if strings.HasPrefix(a.to, "/admin/login") {
				continue
			}
			refused++
			where := fmt.Sprintf("GRD-AC23 %s, query %d refused", tt.what, n)
			if tt.done() {
				t.Fatalf("%s: it was done, and the answer is %d", where, a.status)
			}
			if a.to == "" {
				inTheLook(t, where, a, 500, "Something went wrong")
				continue
			}
			page := must(t, said(t, v, a), 200)
			if !strings.Contains(page.body, "notice-error") || countDeleted.MatchString(notices(page)) {
				t.Errorf("%s: it says %q", where, notices(page))
			}
		}
		if refused == 0 || !tt.done() {
			t.Errorf("GRD-AC23 %s: refused %d times, and done at last: %v", tt.what, refused, tt.done())
		}
		v.get("/admin/quarantine") // Shows what was said of it, so that the next one does not.
	}
	q.eachRefused(v, func() answer { return v.get("/admin/rules") }, func(where string, a answer) {
		if a.status != 200 {
			inTheLook(t, "GRD-AC24 "+where, a, 500, "Something went wrong")
		} else if !strings.Contains(a.words, notAll) || !strings.Contains(a.words, "ada@example.com") {
			t.Errorf("GRD-AC24 %s: the rules are not there, or there is no warning", where)
		}
	})
}
