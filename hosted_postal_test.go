package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The postal address of an organization of the hosted service (T72 of phase 6): it is asked for before the first email
// to a waitlist, and none is written without. The rest is as on an install (waitlist_postal_test.go).

const (
	joinedSpring = "You get this because you joined Spring"
	toSpring     = "/waitlists/w1/broadcast"
)

// newsHere is how many emails to its waitlists an organization has, but for the folder's own.
func (h *hosted) newsHere(id string) (n int) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT count(*) FROM broadcasts WHERE id <> ?", h.letters[h.markOf(id)]).Scan(&n); err != nil {
			h.t.Fatal(err)
		}
	})
	return n
}

// keepsPostal fails unless this is the address that an organization keeps.
func (h *hosted) keepsPostal(item, id, want string) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if got, err := s.Postal(); err != nil || got != want {
			h.t.Errorf("%s the address that %s keeps is %q (%v), want %q", item, h.markOf(id), got, err, want)
		}
	})
}

// TestTheFirstEmailOfAnOrganizationAsksForItsPostalAddress, as drawn, says at the field that it is missing, keeps it and
// has it in every email from then on, to any of its waitlists.
func TestTheFirstEmailOfAnOrganizationAsksForItsPostalAddress(t *testing.T) { // LCH-AC16, LCH-R17, E21, waitlist.write.address
	t.Parallel()
	h, box, _ := goesOut(t, 100)
	h.letterIsOver()
	const who = "hannah@example.org"
	h.spring(who)
	ada := h.as(h.ada, h.acme)
	path := ada.root + "/admin" + toSpring
	page := must(t, ada.at(toSpring), http.StatusOK)
	page.saysAll(t, "waitlist.write.address", "Subject", "Text", whereTheyWrite, whyAnAddress+" "+theLawAsks, "Postal address", aBoxIsFine)
	page.saysNone(t, "waitlist.write.address", mayStayEmpty, typeAnAddress)
	if !asksForPostal(page) {
		t.Fatalf("LCH-AC16 the page of the first email doesn't ask for an address: %+v", page.fieldNamed("postal"))
	}
	focusOn(t, "waitlist.write.address", page, "subject")
	typed := writtenOn("zz-doors")
	for name, postal := range map[string][]string{"left empty": {""}, "blanks": {" \r\n\u3000"}, "a page from before the update": nil} {
		sent := merged(merged(filled(t, page, path), typed), map[string][]string{"postal": postal})
		if postal == nil {
			sent.Del("postal")
		}
		a := must(t, ada.post(path, sent), http.StatusOK)
		where := "waitlist.write.address.errors " + name
		saysWhy(t, where, a, map[string]string{"postal": typeAnAddress})
		a.saysNone(t, where, aBoxIsFine) // the reason stands in its place
		focusOn(t, where, a, "postal")
		sameFields(t, where, filled(t, a, path), typed)
	}
	// All that is missing is said at once.
	a := must(t, ada.post(path, merged(filled(t, page, path), writtenOn("", ""))), http.StatusOK)
	saysWhy(t, "waitlist.write.address.errors with no subject either", a, map[string]string{"subject": "Type a subject.", "postal": typeAnAddress})
	focusOn(t, "waitlist.write.address.errors with no subject either", a, "subject")
	if n := h.newsHere(h.acme); n != 0 {
		t.Errorf("LCH-AC16 without an address %d emails were made", n)
	}
	h.keepsPostal("LCH-AC16 without one,", h.acme, "")

	sent := func(at, subject string, letter map[string][]string) {
		t.Helper()
		must(t, ada.post(ada.root+"/admin"+at, merged(filled(t, must(t, ada.at(at), http.StatusOK), ada.root+"/admin"+at), letter)), http.StatusFound)
	}
	sent(toSpring, "zz-doors", writtenOn("zz-doors", strings.ReplaceAll(aPostalAddress, "\n", "\r\n")))
	hasAtItsFoot(t, "LCH-AC16 the first,", mailTo(t, box, who, 1), joinedSpring, acmeName, "1 Sample Street", "00000 Exampletown")
	h.keepsPostal("LCH-AC16 the first,", h.acme, aPostalAddress)

	next := must(t, ada.at(toSpring), http.StatusOK)
	if el := next.fieldNamed("postal"); el == nil || el.text != aPostalAddress {
		t.Errorf("LCH-AC16 the page of the next email has %+v, want the address as it is kept", el)
	}
	sent(toSpring, "zz-next", writtenOn("zz-next"))
	hasAtItsFoot(t, "LCH-R17 the next,", mailTo(t, box, who, 2), joinedSpring, acmeName, "1 Sample Street", "00000 Exampletown")

	// The same for another of its waitlists, and changed there for all of them.
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w9", Name: "Autumn"})
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.TakeEntry(store.WaitlistEntry{ID: "zz-autumn", WaitlistID: "w9", Email: "elif@example.org", RawData: "{}", CreatedAt: h.now()}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	})
	sent("/waitlists/w9/broadcast", "zz-autumn", writtenOn("zz-autumn"))
	hasAtItsFoot(t, "LCH-R17 of another waitlist,", mailTo(t, box, "elif@example.org", 1), "You get this because you joined Autumn", acmeName, "1 Sample Street", "00000 Exampletown")
	sent("/waitlists/w9/broadcast", "zz-moved", writtenOn("zz-moved", anotherPostal))
	sent(toSpring, "zz-last", writtenOn("zz-last"))
	hasAtItsFoot(t, "LCH-R17 once it was changed,", mailTo(t, box, who, 3), joinedSpring, acmeName, "PO Box 12", "00000 Otherville")

	// It can be another one, and not none.
	for _, emptied := range []string{"", " \r\n\t"} {
		must(t, ada.post(path, merged(filled(t, must(t, ada.at(toSpring), http.StatusOK), path), writtenOn("zz-none", emptied))), http.StatusOK).saysAll(t, "LCH-AC16 emptied", typeAnAddress)
		h.keepsPostal("LCH-AC16 emptied,", h.acme, anotherPostal)
	}

	// Nobody else has it.
	h.keepsPostal("LCH-R17 of the other organization,", h.box, "")
	if other := must(t, h.as(h.ben, h.box).at("/waitlists/zz-box-w/broadcast"), http.StatusOK); !asksForPostal(other) || strings.Contains(other.body, "Otherville") {
		t.Errorf("LCH-R17 the other organization is shown %+v", other.fieldNamed("postal"))
	}
}

// TestAListUnderWayAtTheUpdateGoesOn: it was written before anybody was asked. What is tried again has the address once
// there is one.
func TestAListUnderWayAtTheUpdateGoesOn(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	var busy atomic.Bool
	var refused atomic.Int64
	box := postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if busy.Load() && slices.Contains(m.To, "later@example.org") {
			refused.Add(1)
			return "451 try again later"
		}
		return ""
	}})
	h := theService(t, func(d *hostedDeps) { d.sendsTo(box); d.cfg.BroadcastMaxAttempts = 1 << 30 })
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	h.letterIsOver()
	h.spring("hannah@example.org", "later@example.org")
	busy.Store(true)
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "zz-before", WaitlistID: "w1", Subject: "zz-before", Body: "Come in."}, nil); err != nil {
			t.Fatal(err)
		}
	})
	if err := h.main.MailDue(h.acme, h.now()); err != nil {
		t.Fatal(err)
	}
	h.behind.SendMail(context.Background())
	hasAtItsFoot(t, "LCH-R17 under way at the update,", mailTo(t, box, "hannah@example.org", 1), joinedSpring, acmeName)
	h.keepsPostal("LCH-R17 under way at the update,", h.acme, "")

	ada := h.as(h.ada, h.acme)
	must(t, sendsLetter(t, ada, ada.at(toSpring), writtenOn("zz-after", aPostalAddress)), http.StatusFound)
	// A try that was under way as the address was kept has read what stands at its foot before. One email goes after
	// another, so whatever is tried once one more was refused from here on has read it since.
	before := refused.Load()
	if err := support.Until("one more email to be refused once the address is kept", func() (bool, string, error) {
		h.behind.SendMail(context.Background())
		n := refused.Load()
		return n > before, fmt.Sprintf("%d refused, %d of them before", n, before), nil
	}); err != nil {
		t.Fatal(err)
	}
	busy.Store(false)
	var again *postbox.Email
	if err := support.Until("the email that was refused to be tried again and taken", func() (bool, string, error) {
		h.behind.SendMail(context.Background())
		var state string
		var err error
		h.in(h.acme, func(s *store.Store) {
			err = s.DB().QueryRow("SELECT group_concat(status || ' ' || attempts, ', ') FROM deliveries WHERE broadcast_id = 'zz-before' AND email = 'later@example.org'").Scan(&state)
		})
		return strings.HasPrefix(state, "sent"), fmt.Sprintf("%s, after %d were refused", state, refused.Load()), err
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range lettersTo(box, "later@example.org") {
		if e := m.Open(t); e.Subject == "zz-before" {
			again = &e // the last of them is the one that was taken
		}
	}
	if again == nil {
		t.Fatal("LCH-R17 the email that was refused never came again")
	}
	hasAtItsFoot(t, "LCH-R17 tried again,", *again, joinedSpring, acmeName, "1 Sample Street", "00000 Exampletown")
}

// TestWhoGivesAnOrganizationsAddress: whoever writes to its waitlists, an owner or an admin. A member neither gives it nor
// sees it.
func TestWhoGivesAnOrganizationsAddress(t *testing.T) { // LCH-R17, organizations.md 5a
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	h.letterIsOver()
	h.spring("hannah@example.org")
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	path := rootOf(h.acme) + "/admin" + toSpring
	form := merged(writtenOn("zz-doors", anotherPostal), map[string][]string{"people": {"1"}})
	mia := h.as(h.mia, h.acme)
	for method, a := range map[string]answer{"GET": mia.get(path), "POST": mia.post(path, form)} {
		if why := isRefusal(mia, method, a); why != "" {
			t.Errorf("LCH-R17 a member's %s of the page to write: %s", method, why)
		}
	}
	if n := h.newsHere(h.acme); n != 0 {
		t.Errorf("LCH-R17 after a member %d emails were made", n)
	}
	h.keepsPostal("LCH-R17 after a member,", h.acme, "")
	for i, one := range []struct {
		who    access.User
		postal string
	}{{h.ada, aPostalAddress}, {h.jon, anotherPostal}} {
		v := h.as(one.who, h.acme)
		must(t, sendsLetter(t, v, v.at(toSpring), writtenOn(fmt.Sprint("zz-news-", i), one.postal)), http.StatusFound)
		h.keepsPostal("LCH-R17 after "+one.who.Username+",", h.acme, one.postal)
	}
	for _, page := range []string{toSpring, "/waitlists", "/waitlists/w1", "/organization"} {
		if a := mia.get(rootOf(h.acme) + "/admin" + page); strings.Contains(a.body, "Otherville") {
			t.Errorf("LCH-R17 a member reads the address at %s", page)
		}
	}
}

// TestAPlanWithoutEmailsAsksForNoAddress: there is nothing to write, and what is sent from an open page is refused before
// the address is looked at.
func TestAPlanWithoutEmailsAsksForNoAddress(t *testing.T) { // LCH-R17, ORG-AC25, waitlist.write.plan
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	h.letterIsOver()
	h.spring("hannah@example.org")
	ada := h.as(h.ada, h.acme)
	page := must(t, ada.at(toSpring), http.StatusOK)
	h.allows(plan.Change{Emails: number(0)})
	if a := must(t, ada.at(toSpring), http.StatusOK); a.fieldNamed("postal") != nil || strings.Contains(a.words, whereTheyWrite) {
		t.Errorf("LCH-R17 without emails in the plan an address is asked for: %.300s", mainOf(a).words)
	}
	a := must(t, sendsLetter(t, ada, page, writtenOn("zz-doors", aPostalAddress)), http.StatusOK)
	if el := a.fieldNamed("postal"); el == nil || el.text != aPostalAddress {
		t.Errorf("LCH-R17 of what was typed the page has %+v, want the address", el)
	}
	a.saysNone(t, "LCH-R17", typeAnAddress)
	h.keepsPostal("LCH-R17 without emails in the plan,", h.acme, "")
}

// TestASuspendedOrganizationGivesNoAddress: its pages are closed, and what it had goes on when it is restored, with the
// address it had.
func TestASuspendedOrganizationGivesNoAddress(t *testing.T) { // LCH-R14, LCH-R17
	t.Parallel()
	h, box, _ := goesOut(t, 100)
	h.letterIsOver()
	const who = "hannah@example.org"
	h.spring(who)
	ada := h.as(h.ada, h.acme)
	h.staysInMonth(time.Hour)
	h.allows(plan.Change{Emails: number(0)}) // the email waits
	h.in(h.acme, func(s *store.Store) {
		kept := aPostalAddress
		if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "zz-waits", WaitlistID: "w1", Subject: "zz-waits", Body: "Come in.", Postal: &kept}, nil); err != nil {
			t.Fatal(err)
		}
	})
	if err := h.main.MailDue(h.acme, h.now()); err != nil {
		t.Fatal(err)
	}
	h.suspends(h.acme)
	h.allows(plan.Change{Emails: number(500)})
	form := merged(writtenOn("zz-doors", anotherPostal), map[string][]string{"people": {"1"}})
	if a := ada.post(ada.root+"/admin"+toSpring, form); !isSuspendedPage(a, acmeName) {
		t.Errorf("LCH-R14 whoever writes to a waitlist of it is answered %d: %.200q", a.status, saidBy(a))
	}
	h.behind.SendMail(context.Background())
	h.settled()
	if n := len(lettersTo(box, who)); n != 0 {
		t.Errorf("LCH-R14 while it is suspended %d emails go out", n)
	}
	h.restores(h.acme)
	h.keepsPostal("LCH-R17 restored,", h.acme, aPostalAddress)
	h.behind.LookAtChanges(context.Background())
	h.behind.SendMail(context.Background())
	hasAtItsFoot(t, "LCH-R17 restored,", mailTo(t, box, who, 1), joinedSpring, acmeName, "1 Sample Street", "00000 Exampletown")
}

// TestAConfirmationOfTheServiceNeedsNoAddress: a visitor who joins is told so, whether the organization ever wrote or not.
func TestAConfirmationOfTheServiceNeedsNoAddress(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	h, box, _ := goesOut(t, 100)
	h.letterIsOver()
	thanked(t, "a sign-up", writes(t, h, 1, "/w/w1", chrome, "email=hannah%40example.org"))
	before := footOf(mailTo(t, box, "hannah@example.org", 1))
	ada := h.as(h.ada, h.acme)
	must(t, sendsLetter(t, ada, ada.at(toSpring), writtenOn("zz-doors", aPostalAddress)), http.StatusFound)
	hasAtItsFoot(t, "LCH-R17 an email to everyone,", mailTo(t, box, "hannah@example.org", 2), joinedSpring, acmeName, "1 Sample Street", "00000 Exampletown")
	thanked(t, "a sign-up", writes(t, h, 2, "/w/w1", chrome, "email=elif%40example.org"))
	after := footOf(mailTo(t, box, "elif@example.org", 1))
	for when, foot := range map[string]string{"before": before, "after": after} {
		if !strings.HasPrefix(foot, joinedSpring+"\n") || strings.Contains(foot, "Sample Street") {
			t.Errorf("LCH-R17 a confirmation %s there is an address ends with %q, want it as it was", when, foot)
		}
	}
}

// TestTheLogHasNoPostalAddress: of one that is refused, one that can't be kept, and one that goes out.
func TestTheLogHasNoPostalAddress(t *testing.T) { // LCH-R17, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	h, box, _ := goesOut(t, 100)
	h.letterIsOver()
	h.spring("hannah@example.org")
	ada := h.as(h.ada, h.acme)
	page := must(t, ada.at(toSpring), http.StatusOK)
	must(t, sendsLetter(t, ada, page, writtenOn("zz-doors", aPostalAddress+"\nzz-street.example")), http.StatusOK)
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("CREATE TRIGGER no BEFORE INSERT ON settings BEGIN SELECT RAISE(ABORT, 'zz-refused'); END"); err != nil {
			t.Fatal(err)
		}
	})
	must(t, sendsLetter(t, ada, page, writtenOn("zz-doors", aPostalAddress)), http.StatusInternalServerError).saysAll(t, "LCH-R17", "Nothing was sent. Try again.")
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("DROP TRIGGER no"); err != nil {
			t.Fatal(err)
		}
	})
	must(t, sendsLetter(t, ada, page, writtenOn("zz-doors", aPostalAddress)), http.StatusFound)
	mailTo(t, box, "hannah@example.org", 1)
	h.settled()
	lines := said.String()
	if !strings.Contains(lines, "zz-refused") {
		t.Errorf("the log says nothing of what was refused, so this tests little: %s", lines)
	}
	for _, word := range []string{"Sample Street", "Exampletown", "zz-street"} {
		if strings.Contains(lines, word) {
			t.Errorf("LCH-R17 the log has %q of an address: %s", word, lines)
		}
	}
}
