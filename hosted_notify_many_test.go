package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
)

// Our mail server asks whomever somebody types for a yes, so these links are slowed as invites
// are (T17 of phase 2, design E17, ORG-D17): twenty a day of one organization, and of one person.
// What is said then is not of the address, which got nothing.
const (
	linksADay = 20
	oneMore   = 24 * time.Hour / linksADay // until there is one more
)

// asksNew has somebody save a new form of an organization that writes to a new address, and
// says whether a link went there. The form is saved either way.
func (w *writesTo) asksNew(v *visitor, of string) bool {
	w.t.Helper()
	w.n++
	id := fmt.Sprintf("new-%d", w.n)
	to := id + "@lind.example"
	before := w.links()
	after := w.saves(v, w.form(of, id), to)
	asSaid(w.t, "ORG-AC36", "the settings of a form that was saved", w.settings(v, id).reads(), to+" gets no emails yet.")
	went := w.links() - before
	if went > 1 {
		w.t.Fatalf("design E17 one address had %d links", went)
	}
	if !w.deaf {
		asSaid(w.t, "ORG-AC36", "saving a form", notices(after), map[bool]string{true: claims + to + ".", false: tooMany}[went == 1])
		notSaid(w.t, "design E17", "saving a form with an address that got nothing", notices(after), noneNow)
	}
	return went == 1
}

// asksMany is asksNew so many times, each of which has to go.
func (w *writesTo) asksMany(v *visitor, of string, n int) {
	w.t.Helper()
	for i := range n {
		if !w.asksNew(v, of) {
			w.t.Fatalf("design E17 of %d links to new addresses number %d does not go", n, i+1)
		}
	}
}

// TestAnOrganizationAsksSoManyAddressesADay, whoever of it asks and by whichever button.
func TestAnOrganizationAsksSoManyAddressesADay(t *testing.T) { // ORG-AC36, design E17, ORG-D17
	t.Parallel()
	w := newWritesTo(t)
	w.becomes(w.mia, w.acme, roles.Admin)
	ada, mia, ben := w.as(w.ada, w.acme), w.as(w.mia, w.acme), w.as(w.ben, w.box)
	w.asksMany(ada, w.acme, linksADay/2)
	w.asksMany(mia, w.acme, linksADay/2)

	for who, v := range map[string]*visitor{"the owner": ada, "an admin": mia} {
		if w.asksNew(v, w.acme) {
			t.Errorf("design E17 link number %d of a day goes for %s", linksADay+1, who)
		}
	}
	before := w.links()
	form := w.form(w.acme, "late")
	w.saves(ada, form, stranger)
	for range 5 {
		asSaid(t, "ORG-AC36", "the button once none is left", notices(w.asksAgain(ada, form, sendLink)), tooMany)
	}
	made := plainly(ada.lands(ada.press(ada.at("/forms/new"), "Create form", typing{"Name": "Made late", "Send an email to": stranger})))
	asSaid(t, "ORG-AC36", "a new form once none is left", notices(made), "Form created.", tooMany)
	if !strings.Contains(w.toldBy(w.acme), "Made late="+stranger) {
		t.Errorf("ORG-AC36 the form that was made once none is left is not there: %s", w.toldBy(w.acme))
	}
	if n := w.links() - before; n != 0 {
		t.Fatalf("design E17 once none is left %d links go", n)
	}

	// Invites are counted by themselves: as many can still be sent.
	for n := range linksADay {
		who := fmt.Sprintf("invited-%d@people.example", n)
		if ada.invites(who, "member"); !slices.Contains(w.invited(w.acme), who) {
			t.Fatalf("ORG-D17 after %d links invite number %d is not sent", linksADay, n+1)
		}
	}

	// What was refused used up nothing of the address: another organization has its three.
	theirs := w.form(w.box, "theirs")
	w.saves(ben, theirs, stranger)
	for range 2 {
		w.asksAgain(ben, theirs, sendAgain)
	}
	if n := w.links() - before; n != 3 {
		t.Errorf("design E17 another organization sends the same address %d links, want three", n)
	}

	w.later(25 * time.Hour)
	if !w.asksNew(w.as(w.ada, w.acme), w.acme) {
		t.Error("design E17 the next day no link goes")
	}
}

// invited is whom an organization waits for.
func (w *writesTo) invited(of string) (emails []string) {
	w.t.Helper()
	all, err := w.main.Invites(of)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, one := range all {
		emails = append(emails, one.Email)
	}
	return emails
}

// TestAPersonAsksSoManyAddressesADay in all their organizations together, and nobody else less.
func TestAPersonAsksSoManyAddressesADay(t *testing.T) { // ORG-AC36, design E17, ORG-D17
	t.Parallel()
	w := newWritesTo(t)
	w.joins(w.ada, w.box, w.ben)
	w.becomes(w.ada, w.box, roles.Admin)
	w.becomes(w.mia, w.acme, roles.Admin)
	here, there := w.as(w.ada, w.acme), w.as(w.ada, w.box)
	w.asksMany(here, w.acme, linksADay/2)
	w.asksMany(there, w.box, linksADay/2)
	for of, v := range map[string]*visitor{w.acme: here, w.box: there} {
		if w.asksNew(v, of) {
			t.Errorf("design E17 link number %d of one person's day goes in organization %s", linksADay+1, of)
		}
	}
	// What was refused used up nothing of the organizations either.
	w.asksMany(w.as(w.mia, w.acme), w.acme, linksADay/2)
	w.asksMany(w.as(w.ben, w.box), w.box, linksADay/2)
	w.later(25 * time.Hour)
	if !w.asksNew(w.as(w.ada, w.box), w.box) {
		t.Error("design E17 the next day no link goes")
	}
}

// TestALinkThatIsRefusedCountsForNothing: neither one more to an address that had its three, nor
// one that the mail server surely did not take.
func TestALinkThatIsRefusedCountsForNothing(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	var deaf atomic.Bool
	box := postbox.Open(t, &postbox.Box{Step: func(step string) string {
		if step == "RCPT" && deaf.Load() {
			return "550 no such person"
		}
		return ""
	}})
	h := theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d) })
	w := &writesTo{hosted: h, t: t, mails: box}
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	for range 2 {
		w.asksAgain(ada, form, sendAgain)
	}
	for range linksADay {
		asSaid(t, "ORG-AC36", "the button after three links", notices(w.asksAgain(ada, form, sendAgain)), noneNow)
	}
	w.deaf = true
	deaf.Store(true)
	for range linksADay {
		w.asksNew(ada, w.acme)
	}
	w.deaf = false
	deaf.Store(false)
	if n := w.links(); n != 3 {
		t.Fatalf("%d links went, want the first three, so this tests nothing", n)
	}
	w.asksMany(ada, w.acme, linksADay-3)
	if w.asksNew(ada, w.acme) {
		t.Errorf("design E17 link number %d of a day goes", linksADay+1)
	}
}

// TestTwoAtOnceAtTheLastLink: one goes, and one page says so.
func TestTwoAtOnceAtTheLastLink(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w := newWritesTo(t)
	w.becomes(w.mia, w.acme, roles.Admin)
	hands := []*visitor{w.as(w.ada, w.acme), w.as(w.mia, w.acme)}
	w.asksMany(hands[0], w.acme, linksADay/2)
	w.asksMany(hands[1], w.acme, linksADay/2-1)
	for round := range 5 {
		before := w.links()
		presses := make([]func() answer, len(hands))
		for n, v := range hands {
			id := w.form(w.acme, fmt.Sprintf("last-%d-%d", round, n))
			at, fields := v.fills(v.at("/forms/"+id+"/edit"), "Save changes", typing{"Send an email to": id + "@lind.example"})
			presses[n] = func() answer { return v.post(at, fields) }
		}
		after := make([]answer, len(hands))
		var both sync.WaitGroup
		for n, press := range presses {
			both.Go(func() { after[n] = press() })
		}
		both.Wait()
		said, none := 0, 0
		for n, v := range hands {
			says := notices(plainly(v.lands(after[n])))
			said += strings.Count(says, claims)
			none += strings.Count(says, tooMany)
		}
		if went := w.links() - before; went != 1 || said != 1 || none != 1 {
			t.Fatalf("design E17 two at once at the last link of a day: %d go, %d pages say that one did and %d that none does; want one of each", went, said, none)
		}
		w.later(oneMore)
	}
}
