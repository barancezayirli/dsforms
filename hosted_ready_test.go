package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The ready-made form on the hosted service (T39 of phase 4). Who may set one up is in
// hosted_fields_test.go, with every section, and a form without an address in
// hosted_no_address_test.go.

// TestWhatBecomesOfAMessageIsNoBusinessOfItsVisitor: accepted, held, trapped or waiting for room, it
// gets the same thanks, and tried again it takes no second place of the month.
func TestWhatBecomesOfAMessageIsNoBusinessOfItsVisitor(t *testing.T) { // ACT-AC28, ACT-AC30, ORG-AC19
	t.Parallel()
	h, box, said := goesOut(t, 1)
	n := 0
	sends := func(message, trap string) (first answer) {
		t.Helper()
		form := filledInOnce(t, newVisitor(t, h), "f1", message)
		form.Set(usualTrap, trap)
		n++
		for i, accept := range []string{asJSON, asJSON, chrome} {
			a := writes(t, h, n, "/f/f1", accept, form.Encode())
			switch {
			case accept == chrome:
				thanked(t, message, a)
			case i == 0:
				first = a
			default:
				if differs := sameAnswer(a, first); differs != "" {
					t.Errorf("ACT-AC30 %s, tried again, is answered in another way: %s", message, differs)
				}
			}
		}
		return first
	}
	in := sends("zz-in.", "")
	h.counts("ACT-AC30 one message, tried three times", h.acme, service.Tally{Accepted: 1})
	for what, a := range map[string]answer{"one that waits": sends("zz-waits.", ""), "one that is held": sends("casino zz-acme zz-held.", ""), "a robot's": sends("zz-robot.", "x")} {
		if differs := sameAnswer(a, in); differs != "" {
			t.Errorf("ACT-AC28 %s is answered in another way than one that is let in: %s", what, differs)
		}
	}
	for word, want := range map[string]fate{"zz-in.": {In: 1}, "zz-waits.": {Wait: 1}, "zz-held.": {Held: 1}, "zz-robot.": {}} {
		if got := h.fate(h.acme, word); got != want {
			t.Errorf("ACT-AC30 %s, sent three times, is %+v, want %+v", word, got, want)
		}
	}
	h.settled()
	if emails := emailed(box, "zz-in."); emails > 1 || strings.Count(said(), "zz-in.") > 1 {
		t.Errorf("ACT-AC30 one message is in %d emails and %d words to the chat", emails, strings.Count(said(), "zz-in."))
	}
}

// TestAReadyMadeFormIsFoundWhoseverItIs: at the front door, as every form, with nothing of the
// organization in it. One that is nobody's, or has lost its address, is closed.
func TestAReadyMadeFormIsFoundWhoseverItIs(t *testing.T) { // ACT-AC28, ACT-AC29, ORG-AC31
	t.Parallel()
	h := lostAddresses(t)
	h.addsForm(h.acme, store.Form{ID: "ours", Name: "zz-private"})
	h.addsForm(h.box, store.Form{ID: "theirs", Name: "zz-private"})
	saysReady(t, h.as(h.ada, h.acme), "ours", readyWords("Ask Acme", "", "", colourLight))
	saysReady(t, h.as(h.ben, h.box), "theirs", readyWords("Ask the others", "", "", colourDark))
	v := newVisitor(t, h)
	for id, title := range map[string]string{"ours": "Ask Acme", "theirs": "Ask the others"} {
		a, _ := readyForm(t, v, id)
		if !strings.Contains(a.words, title) {
			t.Errorf("ACT-AC28 the form %s says %q, want %q", id, a.words, title)
		}
		for _, private := range []string{"zz-private", h.acme, h.box, "/o/", "Boxworks"} {
			if strings.Contains(a.body, private) {
				t.Errorf("ACT-AC28 the form %s has %q", id, private)
			}
		}
		publicHeaders(t, "ACT-AC28 the form "+id, a)
	}
	must(t, v.get("/embed.js"), http.StatusOK)

	never := v.get("/f/never/form")
	if never.status != http.StatusNotFound || !strings.Contains(never.words, isClosed) {
		t.Fatalf("ACT-AC29 one that never was: %d %q, want 404 and %q", never.status, never.words, isClosed)
	}
	h.in(h.acme, func(s *store.Store) {
		if err := s.DeleteForm("ours"); err != nil {
			t.Fatal(err)
		}
	})
	for _, id := range []string{"ours", "zz-bare-w", strings.Repeat("a", 3000), "%22%3E%3Cb%3E"} { // the third is a waitlist
		if differs := sameAnswer(v.get("/f/"+id+"/form"), never); differs != "" {
			t.Errorf("ACT-AC29 %.40s is answered in another way than one that never was: %s", id, differs)
		}
	}

	// Whose it is can't be read: that is not the same as closed.
	said := 0
	var a answer
	asked := dbfail.Watch(t, h.main.DB()).Each(t, func() { a = v.get("/f/theirs/form") }, func(refused string) {
		if a.status == http.StatusOK && strings.Contains(a.words, "Ask the others") {
			return
		}
		said++
		if a.status < 500 || !strings.Contains(a.words, notShownNow) || strings.Contains(strings.ToLower(a.words), "closed") {
			t.Errorf("ACT-AC29 %s: %d %q, want that it %s", refused, a.status, a.words, notShownNow)
		}
		publicHeaders(t, "ACT-AC29 "+refused, a)
	})
	if asked == 0 || said == 0 {
		t.Errorf("ACT-AC29 of %d queries %d say that it can't be shown, so this tests nothing", asked, said)
	}
}

// TestLookingAtFormsOfTheServiceTakesNothingFromSending: whoever looks ten times in a minute can
// send as often as before, and a network of IPv6 that looks without an end is slowed down as one.
func TestLookingAtFormsOfTheServiceTakesNothingFromSending(t *testing.T) { // ACT-AC28, design §2, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
		at := func(network, n int) *visitor {
			return newVisitor(t, from{fmt.Sprintf("2001:db8:1:%x:%x::1", network, n), h})
		}
		for n := range 10 {
			must(t, at(1, n).get("/f/zz-acme-f/form"), http.StatusOK)
			must(t, at(1, n).get("/embed.js"), http.StatusOK)
		}
		for n := range 2 {
			thanked(t, "after ten looks", at(1, n).post("/f/zz-acme-f", url.Values{"message": {fmt.Sprint("hello ", n)}}))
		}
		if a := at(1, 9).post("/f/zz-acme-f", url.Values{"message": {"third"}}); a.status != http.StatusTooManyRequests {
			t.Errorf("ACT-AC28 the third message is answered %d, want the limit of today", a.status)
		}
		var a answer
		for looks := 0; a.status != http.StatusTooManyRequests; looks++ {
			if looks == 5000 {
				t.Fatal("ACT-AC28 looking 5000 times in no time comes to no limit")
			}
			a = at(1, looks).get("/f/zz-acme-f/form")
		}
		if !strings.Contains(a.words, notShownNow) {
			t.Errorf("ACT-AC29 whoever looks too often reads %q, want that it %s", a.words, notShownNow)
		}
		must(t, at(2, 1).get("/f/zz-acme-f/form"), http.StatusOK) // the network beside it
	})
}

// TestTheChoiceOfANewFormStandsAtTheLimit: whoever comes to it as they press keeps what they typed
// and chose, and goes on when there is room.
func TestTheChoiceOfANewFormStandsAtTheLimit(t *testing.T) { // ACT-AC51, form.new.limit
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "First"})
	has, err := h.main.Forms(h.acme)
	if err != nil {
		t.Fatal(err)
	}
	ada := h.as(h.ada, h.acme)
	at := ada.root + "/admin/forms/new"
	form := filled(t, must(t, ada.get(at), http.StatusOK), at)
	form.Set("name", "Quote request")
	form.Set("email_to", "ada@people.example")
	form.Set("start", readyMade)
	h.allows(plan.Change{Forms: number(has)}) // since the page was opened
	h.settled()
	full := must(t, ada.post(at, form), http.StatusOK)
	kept := filled(t, full, at)
	sameFields(t, "ACT-AC51 at the limit", kept, form)
	if !strings.Contains(full.words, "The forms you have keep working.") {
		t.Errorf("ACT-AC51 at the limit the page does not say why nothing was made: %q", mainOf(full).words)
	}
	if n, err := h.main.Forms(h.acme); n != has || err != nil {
		t.Errorf("ACT-AC51 at the limit there are %d forms, %v, want %d", n, err, has)
	}
	// Whoever opens the page now has nothing to choose: the box stands alone, as drawn.
	if a := must(t, ada.get(at), http.StatusOK); a.formTo("/admin/forms/new") != nil || !strings.Contains(a.words, "New form") {
		t.Errorf("form.new.limit there is something to fill in: %q", mainOf(a).words)
	}
	h.allows(plan.Change{Forms: number(has + 1)})
	newID(t, ada.post(at, kept), `^/o/[^/]+/admin/forms/([^/]+)/ready$`)
}
