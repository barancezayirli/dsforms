package main

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// What is the first of an organization (T69 of phase 6; LCH-R6, E15), where it isn't plain: a message that waits, that a person
// lets in or that comes twice, an organization from before anything was counted, a second one, and one whose maker is gone.

// blocks has the messages of an address held from now on.
func (c *counting) blocks(email string) (rule string) {
	c.t.Helper()
	c.in(c.acme, func(s *store.Store) {
		_, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, email, "")
		c.must(err)
		rule = value(c.t, s.DB(), "SELECT id FROM filter_rules WHERE value = ?", email)
	})
	return rule
}

// TestAMessageThatIsLetInByAPersonIsNoFirstMessage: "Not spam" says what a person did, and not that somebody wrote.
func TestAMessageThatIsLetInByAPersonIsNoFirstMessage(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	form := c.makesForm(v, "Quotes")
	c.blocks("eve@evil.example")
	thanked(t, "a visitor", writes(t, c, 1, "/f/"+form, chrome, "email=eve@evil.example&message=zz-lead"))
	var id string
	c.in(c.acme, func(s *store.Store) { id = value(t, s.DB(), "SELECT id FROM submissions WHERE is_held = 1") })
	must(t, v.post(v.root+"/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
	if is := c.fate(c.acme, "zz-lead"); is.In != 1 {
		t.Fatalf("after \"Not spam\" the message is %+v, so this tests nothing", is)
	}
	c.areTold("E15", "after \"Not spam\"", signedUp, firstForm)
	c.isWritten(form, 2)
	c.areTold("E15", "with a message that came in by itself", signedUp, firstForm, firstOne)
}

// TestAMessageOverThePlanHasArrived: somebody wrote, and it waits. That it is let in later is no second one.
func TestAMessageOverThePlanHasArrived(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	form := c.makesForm(v, "Quotes")
	c.except(c.acme, plan.Change{Messages: number(0)})
	c.isWritten(form, 1)
	if is := c.fate(c.acme, "zz-tea"); is.Wait != 1 || is.In != 0 {
		t.Fatalf("over the plan the message is %+v, so this tests nothing", is)
	}
	c.areTold("E15", "with a message that waits", signedUp, firstForm, firstOne)
	c.buys(v, "big")
	c.except(c.acme, plan.Change{Messages: number(100)})
	c.behind.LookAtChanges(t.Context())
	c.behind.Round(t.Context())
	c.isWritten(form, 2)
	c.areTold("LCH-R6", "with room for it", signedUp, firstForm, firstOne, "plan_started Big")
}

// TestAFilledInFormThatIsSentTwiceIsNoArrival: a browser tries the same one again. The first try is held, so that nothing was told.
func TestAFilledInFormThatIsSentTwiceIsNoArrival(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	c.clock.Store(time.Now().UnixNano()) // a message is stored with the computer's, and a try is known for a day
	v := c.comesIn(c.someone(), olive)
	form := c.makesForm(v, "Quotes")
	rule := c.blocks("eve@evil.example")
	const filledIn = "_sent=zz-one-filled-in-form&email=eve@evil.example&message=zz-lead"
	thanked(t, "a visitor", writes(t, c, 1, "/f/"+form, chrome, filledIn))
	c.in(c.acme, func(s *store.Store) {
		if gone, err := s.DeleteFilterRule(rule); err != nil || !gone {
			t.Fatal(gone, err)
		}
	})
	thanked(t, "the same one again", writes(t, c, 1, "/f/"+form, chrome, filledIn))
	if is := c.fate(c.acme, "zz-lead"); is != (fate{Held: 1}) {
		t.Fatalf("sent twice the message is %+v, want it once and held, or this tests nothing", is)
	}
	c.areTold("E15", "with one that came twice", signedUp, firstForm)
}

// TestWhatAnOldOrganizationHadIsNotToldAsItsFirst: of one from before anything was counted the main database notes nothing. Its
// forms and its messages say which steps are over; those that are not are told as anybody's.
func TestWhatAnOldOrganizationHadIsNotToldAsItsFirst(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	for what, one := range map[string]struct {
		had, writes bool // a form and a message from before
		held        bool // which was held
		next        string
		want        []string
	}{
		"nothing, and makes a form":                  {next: "form", want: []string{firstForm, firstOne}},
		"a form, and makes another":                  {had: true, next: "form", want: []string{firstOne}},
		"a form, and gets a message":                 {had: true, next: "message", want: []string{firstOne}},
		"a form and a message, and makes more":       {had: true, writes: true, next: "form"},
		"a form and a message, and gets more":        {had: true, writes: true, next: "message"},
		"a form and one that is held, and gets more": {had: true, writes: true, held: true, next: "message", want: []string{firstOne}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := thatCounts(t)
			v := c.comesIn(c.someone(), olive)
			var form string
			if one.had {
				form = c.makesForm(v, "Old")
			}
			if one.held {
				c.blocks("eve@evil.example")
				thanked(t, "a spammer", writes(t, c, 1, "/f/"+form, chrome, "email=eve@evil.example&message=zz-offer"))
			} else if one.writes {
				c.isWritten(form, 1)
			}
			c.panelForgets()
			for _, table := range []string{"counted_accounts", "counted_organizations"} {
				_, err := c.main.DB().Exec("DELETE FROM " + table)
				c.must(err)
			}
			c.startsAgain(c.asBefore)
			if one.next == "form" {
				form = c.makesForm(v, "New")
			}
			c.isWritten(form, 2)
			c.isWritten(form, 3)
			c.makesForm(v, "Another")
			c.settled()
			c.startsAgain(c.asBefore)
			c.isWritten(form, 4)
			n := len(lettersTo(c.letters, olive)) // a new password by a link signs nobody up who has long been in
			c.someone().asksForReset(olive)
			c.someone().resets(linkAt(t, c.site, mailTo(t, c.letters, olive, n+1)), theirs)
			haveOneNumber(t, "E15", c.areTold("E15", "of an old one with "+what, one.want...), "")
			c.mayAllBeSent()
		})
	}
}

// TestASecondOrganizationHasFirstsOfItsOwn, with the number of whoever made both.
func TestASecondOrganizationHasFirstsOfItsOwn(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.buys(v, "small") // since nobody has two free ones
	c.isWritten(c.makesForm(v, "Quotes"), 1)
	want := []string{signedUp, startedSmall, firstForm, firstOne}
	c.areTold("E15", "with the first organization", want...)
	first := c.acme
	must(t, v.lands(v.post(v.root+"/admin/organizations/new", url.Values{"name": {"A second one"}})), http.StatusOK)
	if c.acme = c.organizationNamed(olive, "A second one"); c.acme == first {
		t.Fatal("there is no second organization, so this tests nothing")
	}
	c.areTold("E15", "with a second one that is empty", want...)
	v.root = rootOf(c.acme)
	form := c.makesForm(v, "Tours")
	c.areTold("E15", "with a form in the second", append(want, firstForm)...)
	c.isWritten(form, 2)
	c.isWritten(form, 3)
	c.makesForm(v, "More")
	haveOneNumber(t, "E15", c.areTold("E15", "with messages in it", append(want, firstForm, firstOne)...), c.visits()[0].Number)
}

// TestOfAnOrganizationWhoseMakerIsGoneNothingIsTold: what is done there was told by the number of an account that is deleted.
// Everything goes on for whoever is left.
func TestOfAnOrganizationWhoseMakerIsGoneNothingIsTold(t *testing.T) { // LCH-R7, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	guest := c.someone()
	guest.lands(guest.joinsBy(guest.opens(c.invited(c.letters, v, percy, "admin"))))
	guest.root = v.root
	c.must(c.main.SetRole(c.acme, c.account(percy), "owner", c.ada.ID))
	v.deletes(hers)
	c.isGone("LCH-R7", olive)
	c.ada.ID, c.ada.Username = c.account(percy), percy
	want := []string{signedUp, signedUp}
	c.isWritten(c.makesForm(guest, "Quotes"), 1)
	c.areTold("LCH-R7", "with a form and a message", want...)
	c.buys(guest, "small")
	c.upgrades(guest, "big")
	c.is("PAY-R7 with nobody to count, the payment has", c.has(c.acme), onBig)
	c.cancels(guest)
	c.goesTo(utc(time.April, 5, 12, 0))
	c.is("PAY-R7 with nobody to count, the end has", c.has(c.acme), onStart)
	c.areTold("LCH-R7", "with a plan that began, changed and ended", want...)
	c.mayAllBeSent()
}

// TestAVisitorWaitsNoLongerForAFirstMessage than for any other: that it is counted is nothing to them. Somebody else has the turn
// to write to the main database, for which each message waits as it is, a second at a time (hosted.Limits.StepsDue). The quickest of
// three is looked at, since a computer may be slow at any moment; where the count is waited for, none of them is quick.
func TestAVisitorWaitsNoLongerForAFirstMessage(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	c := thatCounts(t)
	var forms []string // of an organization each
	for n := range 4 {
		forms = append(forms, c.makesForm(c.comesIn(c.someone(), fmt.Sprintf("olive-%d@people.example", n)), "Quotes"))
	}
	had := forms[3]
	c.isWritten(had, 1)
	c.panelForgets()
	letGo := dbfail.HoldTurn(t, filepath.Join(c.dir, "service.db"))
	takes := func(form string, n int) time.Duration {
		began := time.Now()
		c.isWritten(form, n)
		return time.Since(began)
	}
	var first, later []time.Duration
	for n, form := range forms[:3] {
		first, later = append(first, takes(form, 10+n)), append(later, takes(had, 20+n))
	}
	letGo()
	c.areTold("LCH-R6", "once the turn is free", firstOne, firstOne, firstOne)
	if slices.Min(first) > slices.Min(later)+time.Second/2 {
		t.Errorf("E16 while another has the turn to write, first messages take %v, and later ones %v", first, later)
	}
}

// TestAFormThatIsNotMadeIsNoFirstForm, and one that can't be noted for the count is made all the same.
func TestAFormThatIsNotMadeIsNoFirstForm(t *testing.T) { // LCH-R6, E15, E16
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.settled()
	c.in(c.acme, func(s *store.Store) {
		_, err := s.DB().Exec("CREATE TRIGGER zz_full BEFORE INSERT ON forms BEGIN SELECT RAISE(ABORT, 'zz-full'); END")
		c.must(err)
	})
	must(t, v.post(v.root+"/admin/forms/new", url.Values{"name": {"Quotes"}}), http.StatusInternalServerError)
	c.areTold("E15", "with a form that couldn't be made", signedUp)
	c.in(c.acme, func(s *store.Store) {
		_, err := s.DB().Exec("DROP TRIGGER zz_full")
		c.must(err)
	})
	breaks := func(as string) {
		_, err := c.main.DB().Exec(as)
		c.must(err)
	}
	breaks("CREATE TRIGGER zz_count BEFORE UPDATE ON counted_organizations BEGIN SELECT RAISE(ABORT, 'zz-count'); END")
	form := c.makesForm(v, "Quotes")
	c.isWritten(form, 1)
	c.areTold("E16", "with a count that is broken", signedUp)
	breaks("DROP TRIGGER zz_count")
	c.makesForm(v, "Tours")
	c.isWritten(form, 2)
	c.areTold("E15", "once it is whole again", signedUp, firstForm, firstOne)
}
