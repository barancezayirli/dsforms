package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the service sends to whom somebody else names: test messages to a chat, counted for the
// organization, and confirmations of sign-ups, counted for who gets them.

const (
	testsInAMinute = 10
	welcomesInADay = 10 // to one address
	tooManyTests   = "Too many tries. Try again in a few minutes."
)

// TestAnOrganizationSendsSoManyTestMessages, whichever of its forms and its people they are of. The
// next is refused in the words of the other limits, and sends nothing.
func TestAnOrganizationSendsSoManyTestMessages(t *testing.T) { // ORG-AC30, ORG-AC28, E16
	t.Parallel()
	// Room for one: whoever comes to Boxworks has Acme closed, which begins no count anew.
	h, _, said := goesOut(t, 100, func(d *hostedDeps) { d.limits.Open = 1 })
	for id, form := range map[string]string{h.acme: "f2", h.box: "f3"} {
		h.addsForm(id, store.Form{ID: form, Name: "Another", WebhookURL: "http://hook.example/y", WebhookFormat: "slack"})
	}
	h.becomes(h.mia, h.acme, roles.Admin)
	people, forms := []*visitor{h.as(h.ada, h.acme), h.as(h.mia, h.acme)}, []string{"f1", "f2"}
	arrived := func() int { return strings.Count(said(), "This is a test from Formward") }
	tries := func(v *visitor, form, accept string) answer {
		t.Helper()
		req := httptest.NewRequest("POST", site+v.root+"/admin/forms/"+form+"/test-webhook", nil)
		req.Header.Set("Accept", accept)
		return v.send(req)
	}
	goes := func(when string, v *visitor, form string) {
		t.Helper()
		if words := v.lands(tries(v, form, chrome)).words; !strings.Contains(words, "Delivered.") {
			t.Errorf("ORG-AC30 %s a test message is not sent: %.300q", when, words)
		}
	}
	ben := h.as(h.ben, h.box)
	for n := range testsInAMinute {
		goes(fmt.Sprintf("after %d others", n), people[n%2], forms[n/2%2])
		if n == testsInAMinute/2 {
			must(t, ben.get(ben.root+"/admin/forms"), http.StatusOK)
			if n := h.opens(func() { must(t, people[0].get(people[0].root+"/admin/forms"), http.StatusOK) }); n != 1 {
				t.Errorf("Acme was not closed meanwhile (%d), so this tests less than it says", n)
			}
		}
	}
	refused := func(when string) {
		t.Helper()
		before := arrived()
		for n, v := range people {
			a := tries(v, forms[n], chrome)
			if page := v.lands(a); a.status != http.StatusSeeOther || !strings.Contains(page.words, tooManyTests) || strings.Contains(page.words, "Delivered") {
				t.Errorf("ORG-AC30 %s one more is answered %d, and the page says %.300q; want %q", when, a.status, page.words, tooManyTests)
			}
			var is struct {
				Success bool
				Error   string
			}
			a = tries(v, forms[n], asJSON)
			if err := json.Unmarshal([]byte(a.body), &is); err != nil || a.status != http.StatusTooManyRequests || is.Success || is.Error != tooManyTests {
				t.Errorf("ORG-AC30 %s one more by a script is answered %d %.200q (%v), want 429 and %q", when, a.status, a.body, err, tooManyTests)
			}
		}
		if n := arrived() - before; n != 0 {
			t.Errorf("ORG-AC30 %s %d were refused and sent", when, n)
		}
	}
	refused("after ten")
	if n := arrived(); n != testsInAMinute {
		t.Errorf("ORG-AC30 %d test messages arrived, want %d", n, testsInAMinute)
	}
	goes("in another organization, after ten in Acme,", ben, "f3")
	// And it holds up no message.
	before := strings.Count(said(), "zz-real")
	thanked(t, "a message", writes(t, h, 1, "/f/f1", chrome, "message=zz-real"))
	h.settled()
	if n := strings.Count(said(), "zz-real") - before; n != 1 {
		t.Errorf("ORG-AC30 the chat is told of a message %d times, want once", n)
	}
	h.later(time.Minute)
	for n := range testsInAMinute {
		goes(fmt.Sprintf("a minute later, after %d others,", n), people[n%2], "f1")
	}
	refused("a minute later, after ten")
}

// welcome is a waitlist that thanks whoever signs up.
func (h *hosted) welcome(id, list string) {
	h.t.Helper()
	h.addsWaitlist(id, store.Waitlist{ID: list, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
}

// welcomes is how many confirmations somebody got, however their address was written.
func welcomes(box *postbox.Box, who string) (n int) {
	for _, m := range newLetters(box) {
		if len(m.To) == 1 && strings.EqualFold(m.To[0], who) && strings.Contains(m.Raw, "You are in") {
			n++
		}
	}
	return n
}

// signedUp is on how many waitlists of an organization somebody is, and how many of these wait.
func (h *hosted) signedUp(id, who string) (all, wait int) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT count(*), coalesce(sum(waits_until <> ''), 0) FROM waitlist_entries WHERE lower(email) = lower(?)", who).Scan(&all, &wait); err != nil {
			h.t.Fatal(err)
		}
	})
	return all, wait
}

const fern = "zz-fern@example.org"

// TestOneAddressGetsSoManyConfirmations from all organizations together, however it is written.
// Beyond that the sign-up is kept and answered as ever, and nothing is sent of it, also not later.
func TestOneAddressGetsSoManyConfirmations(t *testing.T) { // ORG-AC30, ORG-AC7, E16
	t.Parallel()
	h, box, _ := goesOut(t, 1000)
	whose := []string{h.acme, h.box}
	written := []string{fern, "ZZ-Fern@Example.ORG", " zz-fern@example.org "}
	n := 0
	signsUp := func(who, accept string) answer {
		t.Helper()
		n++
		list := fmt.Sprint("list-", n)
		h.welcome(whose[n%2], list)
		return writes(t, h, n, "/w/"+list, accept, "email="+strings.ReplaceAll(who, " ", "+")+"&name=Fern")
	}
	for i := range welcomesInADay {
		thanked(t, fmt.Sprint("sign-up ", i+1), signsUp(written[i%len(written)], chrome))
	}
	h.settled()
	if got := welcomes(box, fern); got != welcomesInADay {
		t.Fatalf("ORG-AC30 %d confirmations of %d sign-ups on as many waitlists, want one of each", got, welcomesInADay)
	}
	for _, who := range written {
		for _, accept := range []string{chrome, asJSON} {
			more, fresh := signsUp(who, accept), signsUp(fmt.Sprintf("zz-other-%d@example.org", n), accept)
			if more.status != fresh.status || more.to != fresh.to || more.body != fresh.body {
				t.Errorf("ORG-AC30 beyond the ten a sign-up is answered %d %q %q, and that of anybody else %d %q %q",
					more.status, more.to, more.body, fresh.status, fresh.to, fresh.body)
			}
		}
	}
	h.settled()
	h.later(2 * time.Hour)
	h.behind.Round(context.Background()) // which sends what is owed
	h.settled()
	if got := welcomes(box, fern); got != welcomesInADay {
		t.Errorf("ORG-AC30 one address got %d confirmations in a day, want %d", got, welcomesInADay)
	}
	if got := emailed(box, "zz-other-"); got != 6 {
		t.Errorf("ORG-AC30 six others got %d confirmations, want one each", got)
	}
	in, _ := h.signedUp(h.acme, fern)
	of, _ := h.signedUp(h.box, fern)
	if in+of != welcomesInADay+6 {
		t.Errorf("ORG-AC19 one address is on %d waitlists, want on each of the %d where it signed up", in+of, welcomesInADay+6)
	}

	h.later(24 * time.Hour)
	thanked(t, "a day later", signsUp(fern, chrome))
	h.settled()
	h.behind.Round(context.Background())
	h.settled()
	if got := welcomes(box, fern); got != welcomesInADay+1 {
		t.Errorf("ORG-AC30 a day later there are %d confirmations, want the ten and the one of today", got)
	}
}

// TestAConfirmationOfWhoIsLetInCountsToo: they are sent when somebody is let in, by whatever
// lets them in.
func TestAConfirmationOfWhoIsLetInCountsToo(t *testing.T) { // ORG-AC30, ORG-AC20, E16
	t.Parallel()
	for how, does := range map[string]func(h *hosted){
		"a change":  func(h *hosted) { h.behind.LookAtChanges(context.Background()) },
		"the round": func(h *hosted) { h.behind.Round(context.Background()) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			h, box, _ := goesOut(t, 1000)
			h.except(h.acme, plan.Change{Messages: number(0)})
			const waiting = 3
			n := 0
			signsUp := func(id, who string) {
				t.Helper()
				n++
				list := fmt.Sprint("list-", n)
				h.welcome(id, list)
				thanked(t, "a sign-up", writes(t, h, n, "/w/"+list, chrome, "email="+who))
			}
			for range waiting {
				signsUp(h.acme, fern)
			}
			signsUp(h.acme, "zz-other@example.org")
			for range welcomesInADay - 1 {
				signsUp(h.box, fern)
			}
			h.settled()
			if all, wait := h.signedUp(h.acme, fern); all != waiting || wait != waiting || welcomes(box, fern) != welcomesInADay-1 {
				t.Fatalf("%d sign-ups, of which %d wait, and %d confirmations: this tests something else", all, wait, welcomes(box, fern))
			}
			h.except(h.acme, plan.Change{Messages: number(100)})
			for range 2 { // the second finds nothing to send
				does(h)
				h.settled()
				h.later(time.Hour)
			}
			if all, wait := h.signedUp(h.acme, fern); all != waiting || wait != 0 {
				t.Errorf("ORG-AC20 of %d sign-ups %d still wait", all, wait)
			}
			if got := welcomes(box, fern); got != welcomesInADay {
				t.Errorf("ORG-AC30 with nine confirmations and three more let in, one address got %d, want %d", got, welcomesInADay)
			}
			if got := welcomes(box, "zz-other@example.org"); got != 1 {
				t.Errorf("ORG-AC20 somebody else who was let in got %d confirmations, want one", got)
			}
		})
	}
}

// TestAnInstallSendsEachTestAndEachConfirmation, however many.
func TestAnInstallSendsEachTestAndEachConfirmation(t *testing.T) { // ORG-AC29
	t.Parallel()
	const many = 2*testsInAMinute + 5
	box, chat, work := postbox.Open(t), &toChats{}, new(underway.Work)
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "forms@forms.example", BaseURL: site}
	install, s := testRouterWith(t, func(d *serverDeps) { d.mailer, d.sendMailer, d.webhook, d.work = m, m, chat, work })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "http://hook.example/x", WebhookFormat: "slack"}); err != nil {
		t.Fatal(err)
	}
	ada := admin(t, install)
	for n := range many {
		list := fmt.Sprint("list-", n)
		if err := s.CreateWaitlist(store.Waitlist{ID: list, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
			t.Fatal(err)
		}
		thanked(t, "a sign-up", writes(t, install, n, "/w/"+list, chrome, "email="+fern))
		if words := ada.lands(ada.post("/admin/forms/f1/test-webhook", nil)).words; strings.Contains(words, "Too many") {
			t.Errorf("ORG-AC29 test message %d of an install is refused: %.200q", n+1, words)
		}
	}
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := work.Wait(ctx); len(left) > 0 {
		t.Fatalf("after %v these are under way: %v", support.Hangs, left)
	}
	if got := welcomes(box, fern); got != many || chat.sent.Load() != many {
		t.Errorf("ORG-AC29 an install sent %d confirmations and %d test messages, want %d of each", got, chat.sent.Load(), many)
	}
}

// toChats counts what is sent to chats.
type toChats struct{ sent atomic.Int64 }

func (c *toChats) Send(store.Form, store.Submission) error { c.sent.Add(1); return nil }
