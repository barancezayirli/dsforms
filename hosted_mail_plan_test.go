package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// That the whole service has what internal/hosted does with emails (T14 of phase 2): the owners
// hear of a limit, and each way of sending goes by the plan. What each does is tested there, in
// limit_mail_test.go and plan_mail_test.go.

// TestTheServiceTellsItsOwnersOfALimit through a visitor's message: Ada owns Acme, and Mia is
// a member of it.
func TestTheServiceTellsItsOwnersOfALimit(t *testing.T) { // ORG-AC24, ORG-R13
	t.Parallel()
	h, box, _ := goesOut(t, 1)
	for n := range 3 {
		thanked(t, "a message", writes(t, h, n, "/f/f1", chrome, "message=zz-word"))
		h.settled()
	}
	var to []string
	for _, came := range newLetters(box) {
		one := came.Open(t)
		if strings.Contains(one.Subject, "waiting for you") || strings.Contains(one.Subject, "left this month") {
			to = append(to, one.To.Address+": "+one.Subject)
			if strings.Contains(one.Raw, "zz-word") || !strings.Contains(one.Text, "mailto:hello@forms.example?subject=") {
				t.Errorf("ORG-AC24 the email has a visitor's word in it, or doesn't say whom to ask for more: %q", one.Text)
			}
		}
	}
	if len(to) != 1 || !strings.Contains(to[0], h.ada.Username) || !strings.HasSuffix(to[0], ": 1 message is waiting for you") {
		t.Errorf("ORG-AC24 with a message a month, of which two more came, these were told: %q; want Ada alone, once, that one waits", to)
	}
}

// TestTheServiceSendsNoEmailThatAPlanDoesNotHave, by any of the ways through its pages.
func TestTheServiceSendsNoEmailThatAPlanDoesNotHave(t *testing.T) { // ORG-AC25, ORG-R16
	t.Parallel()
	h, box, said := goesOut(t, 100)
	no := false
	h.allows(plan.Change{Notices: &no, WaitlistMail: &no})
	h.holdsFor(1)
	ada := h.as(h.ada, h.acme)
	thanked(t, "a message", writes(t, h, 1, "/f/f1", chrome, "message=zz-new"))
	writes(t, h, 2, "/w/w1", chrome, "email=zz-new@example.org")
	if a := ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"zz-lead-1"}}); a.status != 303 && a.status != 302 {
		t.Fatalf("\"Not spam\" is answered %d", a.status)
	}
	h.settled()
	if n := emailed(box, "zz-"); n != 0 {
		t.Errorf("ORG-AC25 %d emails went out on a plan without them", n)
	}
	for _, word := range []string{"zz-new", "zz-lead-1"} {
		if strings.Count(said(), word) != 1 {
			t.Errorf("ORG-AC25 the chat was told of %s %d times, want once whatever the plan: %q", word, strings.Count(said(), word), said())
		}
	}
	before := 0
	h.in(h.acme, func(s *store.Store) {
		all, err := s.ListBroadcasts("w1")
		if err != nil {
			t.Fatal(err)
		}
		before = len(all)
	})
	if a := ada.post(ada.root+"/admin/waitlists/w1/broadcast", url.Values{"subject": {"zz-news"}, "body": {"Hello."}, "people": {"1"}}); a.status != 200 {
		t.Errorf("ORG-AC25 an email to the waitlist is answered %d, want the page that says why not", a.status)
	}
	h.in(h.acme, func(s *store.Store) {
		if all, err := s.ListBroadcasts("w1"); err != nil || len(all) != before {
			t.Errorf("ORG-AC25 %d emails to the waitlist were queued (%v)", len(all)-before, err)
		}
	})
}
