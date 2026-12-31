package main

import (
	"context"
	"fmt"
	"github.com/barancezayirli/formward/internal/config"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Nobody who uses the hosted service can set a variable, read a log or start a program again
// (T12 of phase 2). So no page, email or tool of it speaks of that, whatever state it is in.
// An install's words are for whoever runs it, and stay.

// ofTheRunner are words for what only whoever runs the service can do or see.
var ofTheRunner = regexp.MustCompile(`\b[A-Z][A-Z0-9]*_[A-Z0-9_]+\b` + // SPAM_THRESHOLD
	`|(?i:\binstances?\b|\bservers?\b|\bserver's\b|\brestart\w*|\boperators?\b|\bself-host\w*|\bdocker\b|\bcontainers?\b|\.env\b` +
	`|\bsqlite\b|\bdatabases?\b|\bdata file\b|\bdata folder\b|\benvironment variables?\b|\bconfig(?:uration)? file\b|\bthe logs?\b|\blog file\b` +
	`|\bcommand line\b|\bmailer\b|\bsmtp\b|\bformward (?:serve|plan|backup|restore|user|org)\b)`)

// mayBeSaid are the sentences with such a word that are for whoever reads them, and why.
var mayBeSaid = map[string]string{
	"The mail server said: ":              "why somebody's address was refused, in the words of the server it is at: whoever wrote to them can correct it",
	"their mail server said to try later": "why people wait for their next try: it is the server that their addresses are at",
	"its mail server said to try later":   "the same of one person",
}

// speaksOfTheRunner names what a text says that only whoever runs the service could use. Its links
// are left out: what stands in one is made by chance, and can look like a setting.
func speaksOfTheRunner(text string) (found []string) {
	text = someLink.ReplaceAllString(text, "")
	for said, why := range mayBeSaid {
		if why == "" {
			found = append(found, fmt.Sprintf("%q is let through, and nobody said why", said))
		}
		text = strings.ReplaceAll(text, said, "")
	}
	for _, at := range ofTheRunner.FindAllStringIndex(text, -1) {
		found = append(found, fmt.Sprintf("%q in %q", text[at[0]:at[1]], text[max(0, at[0]-60):min(len(text), at[1]+40)]))
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// shown is everything of a page that somebody can read, hear or be asked: its words, and what
// stands in its attributes.
func shown(a answer) string {
	all := []string{a.words}
	for _, el := range a.elements {
		for _, one := range el.attrs {
			if slices.Contains([]string{"title", "aria-label", "placeholder", "alt", "content"}, one.name) || strings.HasPrefix(one.name, "data-confirm") {
				all = append(all, one.value)
			}
		}
	}
	return strings.Join(all, "\n")
}

// TestTheRunnersWordsAreKnown: the check itself, on what the pages of an install say.
func TestTheRunnersWordsAreKnown(t *testing.T) { // ORG-AC29
	t.Parallel()
	for _, said := range []string{"The instance default is 6, set with SPAM_THRESHOLD.", "Check the server log.", "Set MCP_ENABLED=true to turn it on.", "It goes on, also after a restart.",
		"Email sending isn't set up on this server.", "a self-hosted Formward instance",
		"Open https://forms.example/leave/x-A_MEIZPA-9, or set MCP_ENABLED."} {
		if len(speaksOfTheRunner(said)) == 0 {
			t.Errorf("%q is taken for words that somebody of the service can use", said)
		}
	}
	names := map[string]bool{}
	files, err := filepath.Glob("internal/config/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		for _, m := range regexp.MustCompile(`"([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)"`).FindAllStringSubmatch(contentOf(t, file), -1) {
			names[m[1]] = true
		}
	}
	if len(names) < 20 {
		t.Errorf("%d settings are found in internal/config, so this looks at few", len(names))
	}
	for name := range names {
		if len(speaksOfTheRunner("It is set with "+name+".")) == 0 {
			t.Errorf("the setting %s is taken for a word that somebody of the service can use", name)
		}
	}
	for _, said := range []string{"The default is 6. Each form can have its own.", "Some data could not be loaded, so counts here may be wrong or missing.", "Default · 6", "Email sending is off just now.",
		"To leave: https://forms.example/leave/x-A_MEIZPA-9 at any time."} { // T58: what stands in a link is made by chance
		if found := speaksOfTheRunner(said); len(found) > 0 {
			t.Errorf("%q is taken for the runner's: %v", said, found)
		}
	}
}

// whatever is how the service may be set up, and what may have happened in an organization.
var whatever = map[string]struct {
	change func(t *testing.T, d *hostedDeps)
	then   func(h *hosted)
}{
	"as it is meant to run":     {func(t *testing.T, d *hostedDeps) { withAppsAndContact(d); d.sendsTo(postbox.Open(t)) }, nil},
	"with no emails, no agents": {func(_ *testing.T, d *hostedDeps) { withContact(d) }, nil},
	"with emails that are refused": {func(t *testing.T, d *hostedDeps) {
		withAppsAndContact(d)
		d.sendsTo(postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { return "550 5.1.1 zz-refused" }}))
	}, nil},
	"with emails that reach nobody": {func(_ *testing.T, d *hostedDeps) {
		withAppsAndContact(d)
		d.cfg.SMTPHost, d.cfg.SMTPPort, d.cfg.SMTPFrom = "127.0.0.1", 1, "Formward <hello@forms.example>"
	}, func(h *hosted) { h.letterIsGivenUp() }},
	"with everything full": {func(_ *testing.T, d *hostedDeps) { withAppsAndContact(d) }, func(h *hosted) {
		no := false
		h.letterIsOver() // on a plan without emails it would wait for another one
		h.allows(plan.Change{Forms: number(1), Users: number(1), Messages: number(0), Agents: &no, Emails: number(0)})
		h.puts()
		h.hides()
	}},
}

// letterIsGivenUp lets more time go by after each try of the email to Acme's waitlist than it waits for the next one, until none is
// left (internal/hosted/lists_later_test.go).
func (h *hosted) letterIsGivenUp() {
	h.t.Helper()
	tried := 0
	if err := support.Until("the email that reaches nobody to be given up", func() (over bool, last string, err error) {
		h.in(h.acme, func(s *store.Store) {
			var tries int
			var stands string
			if err = s.DB().QueryRow("SELECT sum(attempts), min(status) || ' ' || max(status) FROM deliveries").Scan(&tries, &stands); err != nil {
				return
			}
			if tries > tried {
				tried = tries
				h.later(31 * time.Minute)
				h.behind.SendMail(context.Background())
			}
			over, last = stands == "failed failed", fmt.Sprintf("%s after %d tries in all", stands, tries)
		})
		return over, last, err
	}); err != nil {
		h.t.Fatal(err)
	}
}

// TestNoPageSpeaksToWhoeverRunsTheService opens every page there is, with its panels, however
// the service is set up, as an owner, who is offered the most.
func TestNoPageSpeaksToWhoeverRunsTheService(t *testing.T) { // ORG-R1, ORG-AC29
	t.Parallel()
	// As many as there were in phase 6.
	opens := map[string]int{"as it is meant to run": 80, "with no emails, no agents": 76, "with emails that are refused": 80, "with emails that reach nobody": 80, "with everything full": 77}
	for when, state := range whatever {
		if opens[when] == 0 {
			t.Errorf("nobody says how many pages there are %s", when)
		}
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			h := theService(t, func(d *hostedDeps) { state.change(t, d) })
			if state.then != nil {
				state.then(h)
			}
			h.letterIsOver()
			ada, pages, all := h.as(h.ada, h.acme), 0, map[string]bool{}
			look := func(path string, a answer) {
				for _, one := range speaksOfTheRunner(shown(a)) {
					if !all[one] {
						all[one] = true
						t.Errorf("%s says %s", strings.TrimPrefix(path, ada.root), one)
					}
				}
			}
			eachPageOf(t, ada, func(string) bool { return true }, func(path, _ string, a answer) {
				pages++
				look(path, a)
				if strings.Contains(path, "/submissions/") || strings.Contains(path, "sel=") || strings.HasSuffix(path, "/new") {
					look(path+" (the panel)", opened(ada, path))
				}
			})
			for _, path := range []string{"/admin/zz-nothing", "/admin/forms/zz-nothing", "/admin/tokens/new", "/admin/waitlists/zz-acme-w/broadcast", "/admin/waitlists/zz-acme-w/broadcasts/zz-acme-b", "/admin/organizations/new"} {
				look(path, ada.get(ada.root+path))
			}
			for _, path := range []string{"/f/zz-nothing", "/f/zz-acme-f", "/w/zz-nothing", "/zz-nothing", "/invite", "/verify", "/oauth/authorize"} {
				look(path, h.browser().get(path))
			}
			for path, fields := range map[string]string{"/f/zz-nothing": "message=zz", "/f/zz-acme-f": "", "/w/zz-acme-w": "email=nobody"} {
				look(path+", sent", writes(t, h, 9, path, chrome, fields))
			}
			if pages < opens[when] {
				t.Errorf("%d pages were opened, so this looks at little", pages)
			}
		})
	}
}

// TestInTroubleNoPageSpeaksToWhoeverRunsTheService: with a question refused, as a page says
// that something is missing, and with all of them, as it says that something went wrong.
func TestInTroubleNoPageSpeaksToWhoeverRunsTheService(t *testing.T) { // ORG-R1, ORG-AC29
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { withAppsAndContact(d) })
	h.puts()
	h.letterIsOver()
	ada := h.as(h.ada, h.acme)
	paths := []string{"", "/forms", "/forms/zz-acme-f", "/forms/zz-acme-f/edit", "/waitlists/zz-acme-w", "/quarantine", "/rules", "/tokens", "/skills", "/members", "/plan"}
	for _, path := range paths {
		_ = ada.get(ada.root + "/admin" + path)
	}
	h.settled()
	all := map[string]bool{}
	h.in(h.acme, func(s *store.Store) {
		q, missing, wrong := dbfail.Watch(t, s.DB()), 0, 0
		for _, path := range paths {
			for _, from := range []int{1, 3} {
				var a answer
				_ = q.During(func(at int) bool { return at >= from }, func() { a = ada.get(ada.root + "/admin" + path) })
				if strings.Contains(a.words, notAll) {
					missing++
				}
				if a.status >= 500 {
					wrong++
				}
				for _, one := range speaksOfTheRunner(shown(a)) {
					if !all[one] {
						all[one] = true
						t.Errorf("%s (%d) says %s", path, a.status, one)
					}
				}
			}
		}
		if missing < 3 || wrong < 3 {
			t.Errorf("%d pages said that something is missing and %d that something went wrong, so this looks at little", missing, wrong)
		}
	})
	h.settled()
	session, wrong := ada.cookie("formward_session"), 0
	q := dbfail.Watch(t, h.main.DB()) // which the pages of the whole service ask too
	for _, path := range []string{ada.root + "/admin/plan", ada.root + "/admin/organization", "/admin", "/invite/zz-none", "/reset/zz-none", "/f/zz-acme-f"} {
		for _, from := range []int{1, 3} {
			ada.hold("formward_session", session)
			var a answer
			_ = q.During(func(at int) bool { return at >= from }, func() { a = ada.get(path); h.settled() })
			if a.status >= 500 {
				wrong++
			}
			for _, one := range speaksOfTheRunner(shown(a)) {
				if !all[one] {
					all[one] = true
					t.Errorf("%s (%d) says %s", path, a.status, one)
				}
			}
		}
	}
	if wrong < 3 {
		t.Errorf("%d pages said that something went wrong while the main database can't be read, so this looks at little", wrong)
	}
}

// TestNoEmailSpeaksToWhoeverRunsTheService: of each kind that goes out.
func TestNoEmailSpeaksToWhoeverRunsTheService(t *testing.T) { // ORG-R1, ORG-AC29
	t.Parallel()
	h, box := withMail(t)
	ada := h.as(h.ada, h.acme)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact", EmailTo: "one@people.example"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	h.browser().signsUp("new@people.example", theirPassphrase)
	h.browser().signsUp(h.ada.Username, theirPassphrase) // there is one already
	h.browser().asksForReset(h.ada.Username)
	h.invited(box, ada, "ivy@people.example", "member")
	thanked(t, "a message", writes(t, h, 1, "/f/f1", chrome, "message=zz-one&email=zz-one@example.org"))
	thanked(t, "a sign-up", writes(t, h, 2, "/w/w1", chrome, "email=zz-one@example.org"))
	ada.asksForEmail("ada2@people.example", theirPassphrase)
	ada.confirms(linkIn(t, mailTo(t, box, "ada2@people.example", 1)), "Use the new address", theirPassphrase)
	mailTo(t, box, h.ada.Username, 3) // the last one, after "you have an account" and the reset
	const kinds = 8
	if err := support.Until("an email of each kind", func() (bool, string, error) {
		all := newLetters(box)
		return len(all) >= kinds, fmt.Sprint(len(all), " emails"), nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range newLetters(box) {
		e, err := postbox.Read(m.Raw)
		if err != nil {
			t.Fatal(err)
		}
		if found := speaksOfTheRunner(withoutTheTerms(t, e)); len(found) > 0 {
			t.Errorf("the email %q to %s says %s", e.Subject, m.To, found)
		}
	}
}

// withoutTheTerms is what an email says besides the legal texts in full: those name the servers and who runs them, since
// they are what is agreed on. The legal text alone goes, and only as the page has it: all else that the email says stays.
func withoutTheTerms(t *testing.T, e postbox.Email) string {
	t.Helper()
	pages, err := legalPages(config.Config{Hosted: runBySomebody(""), BaseURL: site})
	if err != nil {
		t.Fatal(err)
	}
	inOneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	rest, whole := inOneLine(allOf(e)), inOneLine(allOf(e))
	for _, page := range pages {
		for _, said := range []string{page.Text, legalWords(t, page)} {
			for _, line := range strings.Split(said, "\n") {
				if line = inOneLine(strings.TrimPrefix(line, "- ")); len(line) > 30 {
					rest = strings.ReplaceAll(rest, line, "")
				}
			}
		}
	}
	if e.Subject == "Verify your email" && (len(rest) > len(whole)/3 || !strings.Contains(rest, "Verify my email")) {
		t.Errorf("of the %d letters of the email %q are left %d without the terms: %.600s", len(whole), e.Subject, len(rest), rest)
	}
	return rest
}

// allOf is what an email says, in its subject and in both of its parts.
func allOf(e postbox.Email) string {
	return e.Subject + "\n" + e.Text + "\n" + e.Page.Text()
}

// TestTheDaysInTheQuarantineAreThePlans: a plan that keeps a held message for 12 days, and no
// page or tool that says the 30 of an install.
func TestTheDaysInTheQuarantineAreThePlans(t *testing.T) { // ORG-AC29
	t.Parallel()
	h := theService(t, withAppsAndContact)
	h.allows(plan.Change{HeldDays: number(12)})
	h.puts()
	h.hides()
	h.letterIsOver()
	token := h.token(h.ada, h.acme)
	theirs, anInstalls := 0, regexp.MustCompile(`(?i)\b(?:delet|kept|keep|held|hold|stay|gone)\w*(?:\W+\w+){0,5}\W+(?:30|thirty)[- ]days?\b|\b(?:30|thirty)[- ]days?\b(?:\W+\w+){0,5}\W+(?:delet|kept|keep|held|hold|stay|gone)\w*`)
	look := func(where, text string) {
		theirs += strings.Count(text, "12 days")
		for _, said := range anInstalls.FindAllString(text, -1) {
			t.Errorf("ORG-AC29 %s says %q, and the plan has 12 days", where, said)
		}
	}
	ada, pages := h.as(h.ada, h.acme), 0
	eachPageOf(t, ada, func(string) bool { return true }, func(path, _ string, a answer) {
		pages++
		look(path, shown(a))
	})
	look("the greeting", h.calls("203.0.113.9", token).Body.String())
	list := httptest.NewRecorder()
	h.ServeHTTP(list, mcpRequest(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, token))
	look("the list of the tools", list.Body.String())
	for _, one := range toolsOf(t, h, token) {
		look("the answer of "+one.Name, h.asks(token, one.Name, one.args()))
	}
	if pages < 82 || theirs == 0 { // as many as there were in phase 6
		t.Errorf("%d pages were opened and the days of the plan said %d times, so this looks at little", pages, theirs)
	}
}

// TestNoToolSpeaksToWhoeverRunsTheService: what an agent is told of the service and of each
// tool, and what each tool answers, asked rightly and not.
func TestNoToolSpeaksToWhoeverRunsTheService(t *testing.T) { // ORG-R1, ORG-AC29
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { withAppsAndContact(d) })
	h.letterIsOver()
	token := h.token(h.ada, h.acme)
	check := func(what, text string) {
		t.Helper()
		if found := speaksOfTheRunner(text); len(found) > 0 {
			t.Errorf("%s says %s", what, strings.Join(found, "\n\t"))
		}
	}
	check("the greeting", h.calls("203.0.113.9", token).Body.String())
	list := httptest.NewRecorder()
	h.ServeHTTP(list, mcpRequest(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, token))
	check("the list of the tools", list.Body.String())
	tools := toolsOf(t, h, token)
	if len(tools) < 12 {
		t.Errorf("there are %d tools, so this asks few", len(tools))
	}
	for _, one := range tools {
		check("the tool "+one.Name, h.asks(token, one.Name, one.args()))
		check("the tool "+one.Name+", asked wrongly", h.asks(token, one.Name, map[string]any{"form_id": "zz-nothing", "submission_id": "zz-nothing", "waitlist_id": "zz-nothing"}))
	}
	h.agentsIn(false)
	check("the refusal of a plan without agents", h.asks(token, "list_forms", nil))
	check("the refusal of a token that is none", h.calls("203.0.113.9", "zz-none").Body.String())
}

// TestTheThresholdIsNamedByItsNumber: the page of the rules says the one that is in force, and
// the settings of a form have it as their first choice.
func TestTheThresholdIsNamedByItsNumber(t *testing.T) { // ORG-R1, ORG-AC29
	t.Parallel()
	for _, one := range []struct{ set, inForce int }{{8, 8}, {0, 6}} {
		h := theService(t, func(d *hostedDeps) { d.cfg.SpamThreshold = one.set })
		ada := h.as(h.ada, h.acme)
		rules := mainOf(ada.at("/rules"))
		rules.saysAll(t, "ORG-AC29", "Score threshold", fmt.Sprintf("The default is %d", one.inForce), "Lenient · 9", "Balanced · 6", "Strict · 4")
		if !regexp.MustCompile(`(?i)each form can (?:set|have) its own\b`).MatchString(rules.reads()) {
			t.Errorf("ORG-AC29 the page of the rules does not say that each form can set its own: %.900s", rules.reads())
		}
		form := mainOf(ada.at("/forms/zz-acme-f/spam"))
		var choices []string
		for _, label := range strings.Split(form.body, `<label class="field-choice-opt">`)[1:] {
			label, _, _ = strings.Cut(label, "</label>")
			_, words := readHTML(label)
			choices = append(choices, words)
		}
		if is, want := strings.Join(choices, ", "), fmt.Sprintf("Default · %d, Lenient · 9, Balanced · 6, Strict · 4", one.inForce); is != want {
			t.Errorf("ORG-AC29 the strictness of a form is one of %q, want %q", is, want)
		}
	}
}
