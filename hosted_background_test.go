package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the service does when nobody asks (T13 of phase 2), where a page, a mail server or
// the whole program has a part in it. All else of it is tested in internal/hosted
// (round_test.go and the files beside it).

// TestTheChatIsToldOnceHoweverOftenAMessageIsGivenBack: what was sent is noted for the chat by
// itself, whether the form has an address for emails or the email could not be sent.
func TestTheChatIsToldOnceHoweverOftenAMessageIsGivenBack(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	for name, withoutEmail := range map[string]bool{"a chat alone": true, "a mail server that is gone": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, box, said := goesOut(t, 9)
			if withoutEmail {
				h.in(h.acme, func(s *store.Store) {
					if _, err := s.DB().Exec("UPDATE forms SET email_to = '' WHERE id = 'f1'"); err != nil {
						t.Fatal(err)
					}
				})
			} else if err := box.Close(); err != nil {
				t.Fatal(err)
			}
			id := h.holdsFor(1)[0]
			ada := h.as(h.ada, h.acme)
			for n := range 3 {
				must(t, ada.post(ada.root+"/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
				h.settled()
				if is := h.at(id); is != "in" {
					t.Fatalf("given back it is %q", is)
				}
				if times := strings.Count(said(), id+"."); times != 1 {
					t.Errorf("ORG-AC20 given back %d times, the chat was told %d times, want once", n+1, times)
				}
				h.in(h.acme, func(s *store.Store) {
					if _, err := s.HoldByHand(id, "ada", store.Allow(time.Now(), 9, 9, 14)); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

// TestTheServiceLetsInWhatWaitsAndTellsOfIt: the exception is given by a command beside it, and
// nobody opens a page. The emails and the chat are as those of a message that just came.
func TestTheServiceLetsInWhatWaitsAndTellsOfIt(t *testing.T) { // ORG-AC20, ORG-R13, E9
	t.Parallel()
	h, box, said := goesOut(t, 0)
	thanked(t, "a message", writes(t, h, 0, "/f/f1", chrome, "message=zz-late."))
	thanked(t, "a sign-up", writes(t, h, 1, "/w/w1", chrome, "email=zz-late@example.org"))
	h.settled()
	if got := h.fate(h.acme, "zz-late"); got != (fate{Wait: 1}) || emailed(box, "") != 0 {
		t.Fatalf("the message is %+v and %d emails went out, so this tests nothing", got, emailed(box, ""))
	}
	beside, err := service.Open(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	more, err := plan.NewException(plan.Change{Messages: number(5)}, time.Now().AddDate(1, 0, 0))
	if err = errors.Join(err, beside.SetException(service.Exception{Organization: h.acme, Exception: more, Why: "a test"}), beside.Close()); err != nil {
		t.Fatal(err)
	}
	h.behind.LookAtChanges(context.Background())
	mailTo(t, box, "one@people.example", 1).Says(t, "zz-late.")
	mailTo(t, box, "zz-late@example.org", 1).Says(t, "Thank you.")
	h.settled()
	if on, wait := h.joined(h.acme, "zz-late"); h.fate(h.acme, "zz-late") != (fate{In: 1}) || on != 1 || wait != 0 {
		t.Errorf("ORG-AC20 the message is %+v; %d sign-ups are on the list and %d wait", h.fate(h.acme, "zz-late"), on, wait)
	}
	h.behind.Round(context.Background())
	h.settled()
	if got := emailed(box, ""); got != 2 || strings.Count(said(), "zz-late.") != 1 {
		t.Errorf("ORG-AC20 after the round %d emails went out and the chat was told %q, want each once", got, said())
	}
	h.counts("after it", h.acme, service.Tally{Accepted: 2})
}

// TestTheRoundTakesOffTheFormsWhoeverIsOut: the program ended between putting somebody out of
// an organization and taking their address off its forms. They get no email after the round.
func TestTheRoundTakesOffTheFormsWhoeverIsOut(t *testing.T) { // ORG-AC14, ORG-R9, ORG-AC27
	t.Parallel()
	h, box := withMail(t)
	h.tells(h.acme, "Hers", h.mia.Username)
	h.tells(h.acme, "Of Ada", h.ada.Username)
	write := func(n int) {
		t.Helper()
		for i, form := range []string{"form-hers", "form-of-ada"} {
			thanked(t, "a visitor", writes(t, h, 2*n+i, "/f/"+form, chrome, "message=A+question"))
		}
		h.settled()
	}
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	write(1)
	mailTo(t, box, h.ada.Username, 1)
	// Whether an email goes there until then is another matter: hosted_notify_test.go.
	if on := h.toldBy(h.acme); !strings.Contains(on, h.mia.Username) {
		t.Fatalf("before the round the forms write to %s, not to whoever is out, so this tests nothing", on)
	}
	before := len(lettersTo(box, h.mia.Username))
	h.behind.Round(context.Background())
	h.settled()
	write(2)
	mailTo(t, box, h.ada.Username, 2)
	if on := h.toldBy(h.acme); strings.Contains(on, h.mia.Username) || !strings.Contains(on, h.ada.Username) {
		t.Errorf("ORG-AC14 after the round the forms write to %s, want Ada and nobody who is out", on)
	}
	if n := len(lettersTo(box, h.mia.Username)) - before; n != 0 {
		t.Errorf("ORG-AC14 whoever is out got %d emails after the round, want none", n)
	}
	if left, err := h.main.Leavers(h.acme); err != nil || len(left) != 0 {
		t.Errorf("ORG-AC14 after the round %d are still to be taken off the forms, %v", len(left), err)
	}
}

// TestAnEmailToAWaitlistThatCanNotBeNotedIsNotSent: whoever wrote it keeps what they typed. The
// next one is noted, goes out, and is noted no more.
func TestAnEmailToAWaitlistThatCanNotBeNotedIsNotSent(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	h, box := withMail(t)
	ada := h.as(h.ada, h.acme)
	written := func() (n string) {
		h.in(h.acme, func(s *store.Store) { n = value(t, s.DB(), "SELECT count(*) FROM broadcasts") })
		return n
	}
	noted := func() string { return value(t, h.main.DB(), "SELECT count(*) FROM mail_due") }
	page := ada.get(ada.root + "/admin/waitlists/zz-acme-w/broadcast")
	letter := url.Values{"subject": {"Doors zz-open"}, "body": {"Come zz-in"}}
	before := written()
	again := refuses(t, h.main.DB(), "INSERT ON mail_due")
	a := sendsLetter(t, ada, page, letter)
	if a.status != http.StatusInternalServerError || !strings.Contains(a.body, "Doors zz-open") || !strings.Contains(a.body, "Come zz-in") {
		t.Errorf("ORG-AC30 an email that can't be noted is answered %d, with what was typed: %v", a.status, strings.Contains(a.body, "zz-in"))
	}
	if got := written(); got != before {
		t.Errorf("ORG-AC30 it is queued all the same: %s before and %s now", before, got)
	}
	again()
	must(t, sendsLetter(t, ada, ada.get(ada.root+"/admin/waitlists/zz-acme-w/broadcast"), letter), http.StatusFound)
	if err := support.Until("the email to both, and no note", func() (bool, string, error) {
		n := emailed(box, "Doors zz-open")
		return n == 2 && noted() == "0", fmt.Sprintf("%d emails, %s notes", n, noted()), nil
	}); err != nil {
		t.Errorf("ORG-AC30 %v", err)
	}
}

// TestTheServiceSendsForWhoeverNobodyOpened: after a start, from the organization's own address,
// and nobody else is opened.
func TestTheServiceSendsForWhoeverNobodyOpened(t *testing.T) { // ORG-AC30, ORG-AC20
	t.Parallel()
	h, box := withMail(t)
	if err := h.main.MailDue(h.acme, h.now()); err != nil {
		t.Fatal(err)
	}
	if n := h.opens(func() {
		h.behind.SendMail(context.Background())
		if err := support.Until("both emails", func() (bool, string, error) {
			got := 0
			for _, m := range box.Got() {
				got += strings.Count(m.Raw, "Subject: News zz-acme")
			}
			return got == 2, fmt.Sprint(got), nil
		}); err != nil {
			t.Errorf("ORG-AC30 %v", err)
		}
	}); n != 1 {
		t.Errorf("ORG-AC30 %d organizations were opened, want the one with something to send", n)
	}
	for _, m := range box.Got() {
		if strings.Contains(m.Raw, "zz-box") {
			t.Errorf("ORG-AC30 an email of the other one went out, which was not noted:\n%s", m.Raw)
		}
	}
}

// TestTheServiceThatIsStartedDoesItsRound by itself, when none was done before.
func TestTheServiceThatIsStartedDoesItsRound(t *testing.T) { // ORG-AC27, ORG-AC23, ORG-AC20
	t.Parallel()
	p := newProgram(t, patient.path(t))
	ids := p.aFolderOfMany(t, 2)
	all := orgs.New(orgs.Options{Dir: p.data(), Limits: orgs.Usual, Work: new(underway.Work)})
	for i, id := range ids {
		if err := all.Use(context.Background(), id, func(o *orgs.Org) error {
			_, err := o.Store.TakeSubmission(store.Submission{ID: "m1", FormID: fmt.Sprint("form-", i), RawData: `{"message":"zz-waits"}`}, store.Allow(time.Now(), 0, 0, 14))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := all.Close(); err != nil {
		t.Fatal(err)
	}
	p.last = p.hosting()
	site := p.start(t)
	p.until(t, "each message that waited to be in", func() (bool, string) {
		in := 0
		for _, id := range ids {
			db := openRead(t, p.data("orgs", id+".db"))
			if value(t, db, "SELECT is_held FROM submissions WHERE id = 'm1'") == "0" {
				in++
			}
			db.Close()
		}
		return in == len(ids), fmt.Sprint(in)
	})
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	p.closedAll(t)
}
