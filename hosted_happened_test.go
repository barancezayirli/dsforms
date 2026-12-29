package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "What happened next" of an organization's message (T35 of phase 4). What is the same at an
// install is in happened_test.go and happened_again_test.go, with the driver.

// tellsAcme is a service in which Acme has a form f1 that sends an email to one@people.example and
// tells a chat, and nothing that is sent leaves the test.
type tellsAcme struct {
	*others
	*hosted
	mails *postbox.Box
}

func newTellsAcme(t *testing.T, box *postbox.Box) *tellsAcme {
	t.Helper()
	f := &tellsAcme{others: &others{says: map[string]http.HandlerFunc{}, came: map[string]int{}}, mails: postbox.Open(t, box)}
	chat := ownnet.New(t)
	chat.Name("hook.example", "93.184.215.14")
	chat.Serve("93.184.215.14:80", f.hears)
	f.hosted = theService(t, func(d *hostedDeps) {
		withAgents(d)
		withContact(d)
		d.sendsTo(f.mails)
		d.guard.Lookup, d.guard.Connect = chat.Lookup, chat.Connect
		d.guard.Here = func() ([]net.Addr, error) { return nil, nil }
	})
	f.addsForm(f.acme, store.Form{ID: "f1", Name: "Contact", EmailTo: "one@people.example", WebhookURL: "http://hook.example/zz-chat", WebhookFormat: "slack"})
	return f
}

// ofAcme is one value of Acme's data.
func (f *tellsAcme) ofAcme(query string, args ...any) (is string) {
	f.t.Helper()
	f.in(f.acme, func(s *store.Store) { is = value(f.t, s.DB(), query, args...) })
	return is
}

// writes sends a message to the form, and gives its id once each step was tried.
func (f *tellsAcme) writes() (id string) {
	f.t.Helper()
	thanked(f.t, "a message", writes(f.t, f.hosted, 1, "/f/f1", chrome, "message=Tea+boxes"))
	f.settled()
	return f.ofAcme("SELECT id FROM submissions WHERE form_id = 'f1' ORDER BY rowid DESC LIMIT 1")
}

func (f *tellsAcme) opens(v *visitor, id string) happened {
	f.t.Helper()
	return happenedOn(mainOf(must(f.t, v.get(v.root+"/admin/forms/f1/submissions/"+id), http.StatusOK)))
}

// presses presses the button of the nth of the two steps, and gives the page it leads to.
func (f *tellsAcme) presses(v *visitor, id string, n int) answer {
	f.t.Helper()
	h := f.opens(v, id)
	to := h.lineOf(f.t, "ACT-AC13", n, 2).again
	if to == nil {
		f.t.Fatalf("ACT-AC13 step %d has no \"Try again\": %q", n, h.lines[n-1].words)
	}
	return v.lands(v.post(to.action, to.values))
}

// TestHostedSaysOnlyThatItCouldNotBeDelivered, on the page, to an agent and in the log: why is
// for whoever has the servers, and tells what stands behind an address.
func TestHostedSaysOnlyThatItCouldNotBeDelivered(t *testing.T) { // ACT-AC11, ACT-R6, ACT-R5, E14
	if !ownprocess.Is(t) {
		return
	}
	f := newTellsAcme(t, &postbox.Box{Answer: func(postbox.Mail) string {
		return "550 5.1.1 <one@people.example> <b>zz-mailed</b> http://zz-mails.example"
	}})
	f.answers("/zz-chat", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://zz-inside.example/zz-path")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, strangers)
	})
	ada := f.as(f.ada, f.acme)
	token := f.token(f.ada, f.acme)
	where := map[string]string{}
	where["the log"] = ownprocess.Logged(func() {
		id := f.writes()
		for _, stands := range strings.Split(f.ofAcme("SELECT group_concat(state) FROM runs"), ",") {
			if stands != "failed" {
				t.Fatalf("E14 a step is %s, want that both failed", stands)
			}
		}
		h := f.opens(ada, id)
		if one := h.lineOf(t, "ACT-R6", 1, 2); !regexp.MustCompile(`(?i)email.*refused`).MatchString(one.words) {
			t.Errorf("ACT-R6 of the email it says %q", one.words)
		}
		if one := h.lineOf(t, "E14", 2, 2); !strings.Contains(one.words, "could not be delivered") || regexp.MustCompile(`403|(?i)status|forbidden`).MatchString(one.words) {
			t.Errorf("E14 of the chat it says %q, want only that it could not be delivered", one.words)
		}
		where["the page"] = h.body
		where["the panel"] = happenedOn(must(t, opened(ada, ada.root+"/admin/forms/f1/submissions/"+id), http.StatusOK)).body
		where["an agent's answer"] = f.asks(token, "get_submission", map[string]any{"submission_id": id})
		// The reasons alone: an id or a time may have the same three digits.
		var reasons []string
		for _, one := range regexp.MustCompile(`reason\\*":\\*"([^"\\]*)`).FindAllStringSubmatch(where["an agent's answer"], -1) {
			reasons = append(reasons, one[1])
		}
		if said := strings.Join(reasons, "; "); !strings.Contains(said, "could not be delivered") || regexp.MustCompile(`403|(?i)status|forbidden`).MatchString(said) {
			t.Errorf("E14 an agent is told the reasons %q, want of the chat only that it could not be delivered", said)
		} else if names := regexp.MustCompile(`(?i)\bserver\b`); names.MatchString(said) || names.MatchString(h.words) {
			t.Errorf("ORG-AC29 the page says %q and an agent is told %q, and nobody here has a server", h.words, said)
		}
		page := f.presses(ada, id, 2)
		where["the page after \"Try again\""] = page.body
		f.settled()
	})
	for place, text := range where {
		nobodyMay := []string{"zz-chat", "zz-key", "zz-inside", "zz-path", "zz-markup", "zz()", "one@people.example", "hook.example", "93.184.215.14"}
		if place != "the log" { // which keeps why our own mail server refused, without who it was to (T13 of phase 2)
			nobodyMay = append(nobodyMay, "zz-mail", "5.1.1")
		}
		if text == "" {
			t.Errorf("ACT-R5 %s has nothing to look at", place)
		}
		for _, never := range nobodyMay {
			if strings.Contains(text, never) {
				t.Errorf("ACT-R5 %s has %q in it: %.900s", place, never, text)
			}
		}
	}
}

// TestTryAgainGoesByThePlan: what the plan has no room for is left out and says so. While the
// plan can't be read the step waits, and is tried by itself once it can.
func TestTryAgainGoesByThePlan(t *testing.T) { // ACT-AC13, E12, E13
	t.Parallel()
	const breaks, mends = "PRAGMA legacy_alter_table = ON; ALTER TABLE plans RENAME TO zz_plans", "PRAGMA legacy_alter_table = ON; ALTER TABLE zz_plans RENAME TO plans"
	refusing := func(t *testing.T) (f *tellsAcme, ada *visitor, id string) {
		f = newTellsAcme(t, nil)
		ada, id = f.as(f.ada, f.acme), f.writes()
		f.in(f.acme, func(s *store.Store) {
			if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'refused', said = 'The mail server refused it' WHERE kind = 'email'"); err != nil {
				t.Fatal(err)
			}
		})
		return f, ada, id
	}
	t.Run("the emails of the month are used up", func(t *testing.T) {
		t.Parallel()
		f, ada, id := refusing(t)
		before := len(lettersTo(f.mails, "one@people.example"))
		uses, err := f.main.Usage(f.acme)
		if err != nil {
			t.Fatal(err)
		}
		f.allows(plan.Change{Emails: number(uses.Emails)})
		f.presses(ada, id, 1)
		f.settled()
		one := f.opens(ada, id).lineOf(t, "E13", 1, 2)
		if one.done || one.again != nil || !regexp.MustCompile(`(?i)emails.*(used|left)`).MatchString(one.words) {
			t.Errorf("E13 with no emails left the line reads %q (a button: %v), want that it was left out, and why", one.words, one.again != nil)
		}
		if n := len(lettersTo(f.mails, "one@people.example")); n != before {
			t.Errorf("E13 with no emails left %d went out", n-before)
		}
	})
	t.Run("the plan has none", func(t *testing.T) {
		t.Parallel()
		f, ada, id := refusing(t)
		f.allows(plan.Change{Emails: number(0)})
		f.presses(ada, id, 1)
		f.settled()
		if one := f.opens(ada, id).lineOf(t, "E12", 1, 2); one.done || one.again != nil || !regexp.MustCompile(`(?i)\bplan\b`).MatchString(one.words) {
			t.Errorf("E12 with a plan that has no emails the line reads %q (a button: %v), want that it was left out, and why", one.words, one.again != nil)
		}
	})
	t.Run("the plan can't be read", func(t *testing.T) {
		t.Parallel()
		f, ada, id := refusing(t)
		before := len(lettersTo(f.mails, "one@people.example"))
		f.settled()
		if _, err := f.main.DB().Exec(breaks); err != nil {
			t.Fatal(err)
		}
		f.presses(ada, id, 1)
		f.settled()
		one := f.opens(ada, id).lineOf(t, "E13", 1, 2)
		if is := f.ofAcme("SELECT state FROM runs WHERE kind = 'email'"); is != "waits" || one.done || one.again != nil || failedWords.MatchString(one.words) {
			t.Errorf("E13 while the plan can't be read the step is %s and reads %q (a button: %v), want that it waits", is, one.words, one.again != nil)
		}
		if !strings.Contains(one.words, "Waits to be tried") || strings.Contains(one.words, "Trying now") {
			t.Errorf("E13 while the plan can't be read nobody is at it, and it reads %q", one.words)
		}
		if _, err := f.main.DB().Exec(mends); err != nil {
			t.Fatal(err)
		}
		f.behind.SendMail(context.Background()) // as every minute
		support.Comes(t, "the email to go out by itself", func() (any, bool) {
			is := f.ofAcme("SELECT state FROM runs WHERE kind = 'email'")
			return is, is != "waits"
		})
		if one := f.opens(ada, id).lineOf(t, "E13", 1, 2); !one.done || len(lettersTo(f.mails, "one@people.example")) != before+1 {
			t.Errorf("E13 once the plan can be read %d emails went out, and the line reads %q; want one", len(lettersTo(f.mails, "one@people.example"))-before, one.words)
		}
	})
}

// TestAnEmailIsSaidToBeOnItsWayOnlyWhereOneGoesOut: of one that was not tried yet, as after a stop. Where
// the plan has no email for it the line promises none, before it is left out and after.
func TestAnEmailIsSaidToBeOnItsWayOnlyWhereOneGoesOut(t *testing.T) { // PAY-AC18, PAY-R18, ACT-AC11, E12, E13
	t.Parallel()
	const promise = "on its way"
	for what, tc := range map[string]struct {
		emails func(used int) int
		goes   int
	}{
		"the plan has emails left":  {func(used int) int { return used + 5 }, 1},
		"the plan has none":         {func(int) int { return 0 }, 0},
		"those of a month are gone": {func(used int) int { return used }, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newTellsAcme(t, nil)
			ada, id := f.as(f.ada, f.acme), f.writes()
			before := len(lettersTo(f.mails, "one@people.example"))
			uses, err := f.main.Usage(f.acme)
			if err != nil {
				t.Fatal(err)
			}
			f.allows(plan.Change{Emails: number(tc.emails(uses.Emails))})
			f.in(f.acme, func(s *store.Store) {
				if _, err := s.DB().Exec("UPDATE runs SET state = 'waits', why = '', said = '', tries = 0, ended_at = '', claimed_until = '', not_before = '' WHERE kind = 'email'"); err != nil {
					t.Fatal(err)
				}
			})
			if one := f.opens(ada, id).lineOf(t, "PAY-AC18", 1, 2); strings.Contains(one.words, promise) != (tc.goes > 0) || one.done {
				t.Errorf("PAY-AC18 before it is tried the line reads %q (done: %v), and %d go out", one.words, one.done, tc.goes)
			}
			if err := f.main.StepsDue(f.acme, time.Now().Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
			f.behind.SendMail(context.Background()) // as every minute
			support.Comes(t, "the email to be tried", func() (any, bool) {
				is := f.ofAcme("SELECT state FROM runs WHERE kind = 'email'")
				return is, is != "waits"
			})
			f.settled()
			if n := len(lettersTo(f.mails, "one@people.example")) - before; n != tc.goes {
				t.Errorf("PAY-AC18 %d went out, want %d", n, tc.goes)
			}
			if one := f.opens(ada, id).lineOf(t, "PAY-AC18", 1, 2); strings.Contains(one.words, promise) || one.done != (tc.goes > 0) {
				t.Errorf("PAY-AC18 after it was tried the line reads %q (done: %v), and %d went out", one.words, one.done, tc.goes)
			}
		})
	}
}

// TestWhoMayMarkMayTryAgain: a member may, and somebody of another organization finds nothing.
func TestWhoMayMarkMayTryAgain(t *testing.T) { // ACT-AC13, ORG-E1, ORG-D1
	t.Parallel()
	f := newTellsAcme(t, nil)
	f.answers("/zz-chat", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	id := f.writes()
	run := f.ofAcme("SELECT id FROM runs WHERE kind = 'slack'")
	f.answers("/zz-chat", nil)
	f.becomes(f.mia, f.acme, roles.Member)
	told := f.times("/zz-chat")

	ben := f.as(f.ben, f.box)
	for what, root := range map[string]string{"in their own organization": rootOf(f.box), "in this one": rootOf(f.acme)} {
		at := againAt(root, "f1", id, run)
		if a, never := ben.lands(ben.post(at, nil)), ben.lands(ben.post(againAt(root, "f1", id, "never"), nil)); a.status != http.StatusNotFound || never.status != a.status {
			t.Errorf("ORG-E1 somebody of another organization who presses it %s is answered %d, and of one that never was %d; want 404", what, a.status, never.status)
		}
	}
	if is := f.ofAcme("SELECT state FROM runs WHERE kind = 'slack'"); is != "failed" || f.times("/zz-chat") != told {
		t.Errorf("ORG-E1 after they pressed the step is %s, and %d went out", is, f.times("/zz-chat")-told)
	}
	mia := f.as(f.mia, f.acme)
	f.presses(mia, id, 2)
	f.settled()
	if one := f.opens(mia, id).lineOf(t, "ACT-AC13", 2, 2); !one.done || f.times("/zz-chat") != told+1 {
		t.Errorf("ACT-AC13 after a member pressed it %d went out and the line reads %q; want one, and that it was done", f.times("/zz-chat")-told, one.words)
	}
}
