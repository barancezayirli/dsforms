package main

import (
	"context"
	"fmt"
	"go/ast"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The emails of a month as the whole service sends them, from a page to a mail server (T19 of
// phase 3, PAY-R17, PAY-R18). How they are counted is tested in internal/hosted
// (mail_count_test.go) and internal/service. What is expected comes from
// planning/specs/payments.md and the epic's T19. Every number of a plan is made up.

// emailsLeft has Acme use an email and gives the plan as many a month as leave so many. It says
// how many that is, with those that the folder's own letter used.
func (h *hosted) emailsLeft(left int) (has int) {
	h.t.Helper()
	used, err := h.main.EmailsUsed(h.acme)
	if err != nil {
		h.t.Fatal(err)
	}
	h.allows(plan.Change{Emails: number(used + 1)})
	if _, ok, err := h.main.TakeEmail(h.acme); err != nil || !ok {
		h.t.Fatalf("one of Acme's %d emails was left: %v, %v", used+1, ok, err)
	}
	h.allows(plan.Change{Emails: number(used + 1 + left)})
	return used + 1 + left
}

// staysInMonth has the test's clock stay in one month for so long, on whatever day the test runs: near
// the end of a month it goes on to the next one. The counts begin at 0 there, so it is for a
// test that moves the clock and then says what is counted, before it looks at the count.
func (h *hosted) staysInMonth(long time.Duration) {
	if next := plan.NextMonth(h.now()); !h.now().Add(long).Before(next) {
		h.later(next.Sub(h.now()))
	}
}

// emailsUsed fails unless so many of Acme's emails are counted.
func (h *hosted) emailsUsed(what string, want int) {
	h.t.Helper()
	if got, err := h.main.EmailsUsed(h.acme); err != nil || got != want {
		h.t.Errorf("%s: %d emails are counted (%v), want %d", what, got, err, want)
	}
}

// TestTenPeopleAndFourEmails: the page says how many got it, and the other six get it when an
// extra is paid for. The emails are in the plan all the while.
func TestTenPeopleAndFourEmails(t *testing.T) { // PAY-AC19, PAY-AC17, PAY-R18
	t.Parallel()
	h, box, _ := goesOut(t, 100)
	h.letterIsOver()
	h.addsWaitlist(h.acme, store.Waitlist{ID: "ten", Name: "Ten"})
	h.in(h.acme, func(s *store.Store) {
		for n := range 10 {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("ten-", n), WaitlistID: "ten", Email: fmt.Sprintf("qq-%d@example.org", n), RawData: "{}", CreatedAt: h.now()}, store.Allow(h.now(), 100, 100, 14)); err != nil {
				t.Fatal(err)
			}
		}
	})
	has := h.emailsLeft(4)
	ada := h.as(h.ada, h.acme)
	sent := must(t, sendsLetter(t, ada, ada.at("/waitlists/ten/broadcast"), url.Values{"subject": {"zz-doors"}, "body": {"They are open."}}), http.StatusFound)
	got := func(want int) {
		t.Helper()
		if err := support.Until(fmt.Sprintf("%d people to have it", want), func() (bool, string, error) {
			n := emailed(box, "zz-doors")
			return n >= want, fmt.Sprint(n), nil
		}); err != nil {
			t.Error(err)
		}
	}
	got(4)
	var page answer
	reads := func(want string) {
		t.Helper()
		if err := support.Until("the page to say "+want, func() (bool, string, error) {
			page = must(t, v200(ada, sent.to), http.StatusOK)
			return strings.Contains(page.reads(), want), mainOf(page).words, nil
		}); err != nil {
			t.Error(err)
		}
	}
	reads("4 of 10 people got it")
	asSaid(t, "PAY-AC19", "the page of an email that stopped", page.reads(), fmt.Sprintf("The %d emails of %s are used", has, h.now().UTC().Format("January")), "goes on by itself")
	notSaid(t, "PAY-AC19", "the page of an email that stopped", page.reads(), "not in your plan")
	h.behind.SendMail(context.Background())
	h.behind.Round(context.Background())
	h.settled()
	if n := emailed(box, "zz-doors"); n != 4 {
		t.Errorf("PAY-AC19 after a night %d people have it, want still 4", n)
	}
	h.emailsUsed("PAY-AC19 while it waits", has)

	if err := support.HasExtra(h.main.DB(), h.acme, "email", plan.Extra{Emails: 50}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	h.behind.LookAtChanges(context.Background())
	h.behind.SendMail(context.Background())
	got(10)
	reads("10")
	notSaid(t, "PAY-AC19", "the page of an email that all have", page.reads(), "goes on by itself", "are used", "of 10 people got it")
	for n := range 10 {
		if all := len(lettersTo(box, fmt.Sprintf("qq-%d@example.org", n))); all != 1 {
			t.Errorf("PAY-AC19 person %d has it %d times, want once", n+1, all)
		}
	}
	h.emailsUsed("PAY-AC19 in the end", has+6)
}

// v200 opens an address that a page led to.
func v200(v *visitor, to string) answer { return v.lands(v.get(to)) }

// TestASignUpWhenAllEmailsAreUsed is on the list. No confirmation goes out, not later either, and
// the visitor is promised none.
func TestASignUpWhenAllEmailsAreUsed(t *testing.T) { // PAY-AC19, PAY-AC18, PAY-D9
	t.Parallel()
	h, box, said := goesOut(t, 100)
	h.letterIsOver()
	has := h.emailsLeft(0)
	promises := regexp.MustCompile(`(?i)\be-?mail|\binbox\b|confirm|\bsent\b`)
	signs := func(n int, accept string) answer {
		return writes(t, h, n, "/w/w1", accept, fmt.Sprintf("email=qq-%d%%40example.org", n))
	}
	page := signs(1, chrome)
	thanked(t, "a sign-up", page)
	if words := h.browser().lands(h.browser().get(page.to)).reads(); promises.MatchString(words) {
		t.Errorf("PAY-AC19 the page after a sign-up promises an email: %q", words)
	}
	if script := signs(2, "application/json"); script.status != http.StatusOK || promises.MatchString(script.body) {
		t.Errorf("PAY-AC19 a script that signs somebody up is answered %d %q, want no promise of an email", script.status, script.body)
	}
	thanked(t, "a message", writes(t, h, 3, "/f/f1", chrome, "message=qq-over."))
	h.settled()
	h.allows(plan.Change{Emails: number(50)})
	h.behind.LookAtChanges(context.Background())
	h.behind.Round(context.Background())
	h.behind.SendMail(context.Background())
	h.settled()
	if n := emailed(box, "qq-"); n != 0 {
		t.Errorf("PAY-AC18 %d emails went out of what came when all were used, want none, also not later", n)
	}
	if on, wait := h.joined(h.acme, "qq-"); on != 2 || wait != 0 {
		t.Errorf("PAY-AC19 on the list are %d of the two who signed up, and %d wait", on, wait)
	}
	if h.fate(h.acme, "qq-over") != (fate{In: 1}) || strings.Count(said(), "qq-over.") != 1 {
		t.Errorf("PAY-AC18 the message is %+v, and the chat was told %q; want it in the inbox and told once", h.fate(h.acme, "qq-over"), said())
	}
	h.emailsUsed("PAY-AC18 of what was left out", has)
}

// TestTheServicesOwnEmailsAreNoneOfThePlans: a new account, a new password, a new address, an
// invite and a limit are written about whatever number the plan has. None of them is counted. An
// address outside of the organization is asked for its yes when all emails are used; on a plan
// without any it is not asked (TestWithoutEmailsInThePlanNoLinkGoes).
func TestTheServicesOwnEmailsAreNoneOfThePlans(t *testing.T) { // PAY-AC22, PAY-R17
	t.Parallel()
	for name, some := range map[string]bool{"none in the plan": false, "all used": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			w.letterIsOver()
			used := w.emailsLeft(0)
			if !some {
				w.allows(plan.Change{Emails: number(0)})
			}
			for what, does := range map[string]struct {
				to  string
				how func()
			}{
				"a new account":  {ivy, func() { w.waiting(w.mails, ivy, hers) }},
				"a new password": {w.ada.Username, func() { w.browser().asksForReset(w.ada.Username) }},
				"a new address":  {hersNext, func() { w.as(w.ada, w.acme).asksForEmail(hersNext, theirPassphrase) }},
				"an invite":      {"invited@people.example", func() { w.hosted.invited(w.mails, w.as(w.ada, w.acme), "invited@people.example", string(roles.Member)) }},
			} {
				before := w.to(does.to)
				does.how()
				if n := w.to(does.to) - before; n != 1 {
					t.Errorf("PAY-AC22 with %s, about %s %d emails went out, want one", name, what, n)
				}
			}
			if some {
				w.saves(w.as(w.ada, w.acme), w.form(w.acme, "quotes"), stranger)
				if n := w.to(stranger); n != 1 {
					t.Errorf("PAY-AC22 with %s an outside address was asked for its yes %d times, want once", name, n)
				}
			}
			w.allows(plan.Change{Messages: number(0)})
			thanked(t, "a message", writes(t, w.hosted, 900, "/f/f1", chrome, "message=zz-waits."))
			w.settled()
			told := 0
			for _, m := range w.mails.Got() {
				if slices.Contains(m.To, w.ada.Username) && strings.Contains(m.Open(t).Subject, "waiting for you") {
					told++
				}
			}
			if told != 1 {
				t.Errorf("PAY-AC22 with %s the owner has %d emails about messages that wait, want one", name, told)
			}
			w.emailsUsed("PAY-AC22 with "+name, used)
		})
	}
}

// TestEveryWayToSendAnEmailAsksTheOnePlace: each function of the program that hands an email to
// a mail server is named here, with why it may. One that comes later fails, and is named.
func TestEveryWayToSendAnEmailAsksTheOnePlace(t *testing.T) { // PAY-R17, ORG-R16
	t.Parallel()
	ways := map[string]string{
		"internal/hosted/plan_mail.go":        "the one place: a message, a confirmation",
		"internal/handler/owed.go":            "a message and a confirmation, by whatever sender it is given: on the service the one place",
		"internal/handler/form_step_edit.go":  "the test of a step, by the sender that its messages have: on the service the one place (TestATestEmailGoesOnlyWhereSomebodySaidYes)",
		"internal/mail/steps.go":              "the mail server's side: a run is done by it where whoever sends is the mail server itself, which the service never is",
		"internal/broadcaster/broadcaster.go": "to a waitlist: on the service it asks the one place before each",
		"internal/hosted/letters.go":          "about an account, an invite, a limit: never counted (PAY-AC22)",
		"internal/handler/digest.go":          "an install's digest: it has no plan",
		"internal/handler/admin_branding.go":  "signs an email to a visitor and hands it on: the sender it was given asks",
	}
	names := []string{"SendLetter", "SendNotification", "SendNotificationOutside", "Sending", "SendingOutside", "SendingLetter"}
	sends := astcheck.Detector{
		Name: "an email that is handed over",
		Match: anyNode(func(n ast.Node) bool {
			of, ok := n.(*ast.SelectorExpr)
			return ok && slices.Contains(names, of.Sel.Name)
		}),
		Positive: map[string]string{
			"a letter":                 inside("m.SendLetter(to, subject, l)"),
			"a message":                inside("err := h.Mailer.SendNotification(form, sub)"),
			"to somebody outside":      inside("return p.emails.SendNotificationOutside(form, sub, name)"),
			"one that is handed on":    inside("send := m.SendNotification"),
			"in a function of its own": inside("work.Go(func() { _ = m.SendLetter(to, subject, l) })"),
			"a message, with an end":   inside("return ending(ends.Sending(ctx))"),
			"outside, with an end":     inside("return e.ends.SendingOutside(e.ctx)(form, sub, name, ends)"),
			"a letter, with an end":    inside("return endingLetter(of.SendingLetter(ctx))"),
		},
		Negative: map[string]string{
			"a sender":            "package p\nfunc (m *Mailer) SendLetter(to string) error { return nil }",
			"what one has to do":  "package p\ntype Mailer interface { SendLetter(to string) error }",
			"a word to a chat":    inside("w.Send(form, sub)"),
			"the queue of emails": inside("b.SendMail(ctx)"),
			"who sends now":       inside("b.sending[id] = true"),
			"one that has an end": "package p\nfunc (m *Mailer) SendingLetter(ctx context.Context) func(to string) error { return nil }",
		},
	}
	// Every way that the mail server's sender has is looked for: one that is added later is named above.
	const byARun = "Do" // a run of a step, which internal/steps does: its doers are in step_doers_guard_test.go
	for _, way := range waysOfTheSender() {
		if way != byARun && !slices.Contains(names, way) {
			t.Errorf("PAY-R17 the sender has the way %s, and nobody looks for who goes it: add it to the names above", way)
		}
	}
	found := whereFound(t, sends)
	for _, file := range found {
		if ways[file] == "" {
			t.Errorf("PAY-R17 %s sends an email, and nothing says that it asks whether one is left: have it go through internal/hosted's Mail, or name it here with why not", file)
		}
	}
	for file, why := range ways {
		if !slices.Contains(found, file) {
			t.Errorf("%s sends nothing any more: take it off the list (%s)", file, why)
		}
	}

	counts := func(name string) astcheck.Detector {
		return astcheck.Detector{
			Name: "a call of " + name,
			Match: anyNode(func(n ast.Node) bool {
				of, ok := n.(*ast.SelectorExpr)
				return ok && of.Sel.Name == name
			}),
			Positive: map[string]string{"a call": inside("m." + name + "(x)")},
			Negative: map[string]string{"the function": "package p\nfunc (m *Main) " + name + "() {}"},
		}
	}
	for _, name := range []string{"TakeEmail", "GiveEmailBack"} {
		if in := whereFound(t, counts(name)); len(in) != 1 || !strings.HasPrefix(in[0], "internal/hosted/") {
			t.Errorf("PAY-R17 %s is called in %q, want one file of internal/hosted alone", name, in)
		}
	}

	// Whoever is given the sender itself, and not the one place's, could go around it.
	raw := whereFound(t, astcheck.Detector{
		Name: "a sender that is made",
		Match: func(f *ast.File) bool {
			names := astcheck.ImportedAs(f, "github.com/barancezayirli/formward/internal/mail")
			return anyNode(func(n ast.Node) bool {
				of, ok := n.(*ast.SelectorExpr)
				if !ok {
					return false
				}
				from, ok := of.X.(*ast.Ident)
				return ok && names[from.Name] && (of.Sel.Name == "New" || of.Sel.Name == "Mailer")
			})(f)
		},
		Positive: map[string]string{
			"made":         "package p\nimport \"github.com/barancezayirli/formward/internal/mail\"\nvar m = mail.New(c)",
			"written out":  "package p\nimport \"github.com/barancezayirli/formward/internal/mail\"\nvar m = &mail.Mailer{}",
			"another name": "package p\nimport post \"github.com/barancezayirli/formward/internal/mail\"\nvar m = post.New(c)",
		},
		Negative: map[string]string{
			"another package": "package p\nimport \"net/mail\"\nvar m = mail.Address{}",
			"its other words": "package p\nimport \"github.com/barancezayirli/formward/internal/mail\"\nvar m = mail.Reason(err)",
		},
	})
	if len(raw) == 0 {
		t.Error("nobody makes a sender, so this looks for the wrong thing")
	}
	for _, file := range raw {
		if !strings.Contains(file, "/") {
			continue // the program that puts itself together
		}
		t.Errorf("PAY-R17 %s makes a sender of its own, which asks nobody whether an email is left", file)
	}
}

// TestTheGuideOfTheServiceHasTheNumberOfEmails and the command of an exception, and none of the
// words from before. An extra is what somebody pays for beside a plan.
func TestTheGuideOfTheServiceHasTheNumberOfEmails(t *testing.T) { // PAY-R17, PAY-AC17, design §3
	t.Parallel()
	raw, err := os.ReadFile("docs/hosted.md")
	if err != nil {
		t.Fatal(err)
	}
	guide := string(raw)
	for _, want := range []string{"| `emails` |", "emails=", "formward org exception <organization>"} {
		if !strings.Contains(guide, want) {
			t.Errorf("PAY-R17 the guide does not have %q", want)
		}
	}
	for _, not := range []string{"org extra", "notices=", "`notices`", "waitlist-mail"} {
		if strings.Contains(guide, not) {
			t.Errorf("PAY-AC17 the guide has %q still", not)
		}
	}
}

// TestEveryEmailIsWrittenWhereItsDirectionIsAsked: each of these places has a test that writes its emails with a name that is
// written from right to left (Email.RunsRight).
func TestEveryEmailIsWrittenWhereItsDirectionIsAsked(t *testing.T) { // T10-S1, ORG-AC32
	t.Parallel()
	const of = "package p\nimport \"github.com/barancezayirli/formward/internal/letter\"\n"
	found := whereFound(t, astcheck.Detector{
		Name: "an email that is written",
		Match: func(f *ast.File) bool {
			names := astcheck.ImportedAs(f, "github.com/barancezayirli/formward/internal/letter")
			return anyNode(func(n ast.Node) bool {
				made, ok := n.(*ast.CompositeLit)
				if !ok {
					return false
				}
				if own, ok := made.Type.(*ast.Ident); ok {
					return f.Name.Name == "letter" && own.Name == "Letter" && len(made.Elts) > 0
				}
				what, ok := made.Type.(*ast.SelectorExpr)
				if !ok {
					return false
				}
				from, ok := what.X.(*ast.Ident)
				return ok && names[from.Name] && what.Sel.Name == "Letter" && len(made.Elts) > 0
			})(f)
		},
		Positive: map[string]string{
			"another package": of + "var l = letter.Letter{Title: x}",
			"its address":     of + "var l = &letter.Letter{Title: x}",
			"its own":         "package letter\nfunc a() Letter { return Letter{Title: x} }",
		},
		Negative: map[string]string{"none": of + "func a() letter.Letter { return letter.Letter{} }", "a button": of + "var l = letter.Link{Text: x}"},
	})
	want := []string{"internal/handler/digest.go", "internal/hosted/letters.go", "internal/letter/letter.go", "internal/mail/new_message.go"}
	if !slices.Equal(found, want) {
		t.Errorf("T10-S1 emails are written in %q, want %q: give another place a test with RunsRight, and name it here", found, want)
	}
}
