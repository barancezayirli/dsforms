package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// An address outside of an organization ends the emails about its messages by itself (T45 of phase
// 4; after-a-submit.md R22 and AC47, design E40 and E41). From outside as hosted_notify_test.go is,
// with its driver: the email that arrives is opened, its link too, and the button is pressed. What
// is kept is in internal/service/notice_ending_test.go; what may go wrong, and what no log and no
// copy has, in hosted_notify_end_wrong_test.go.

const (
	endThem   = "End these emails" // the link in the foot, and the button of its page
	endAsks   = "End these emails?"
	endedThem = "You get no more emails"
	belongs   = "You belong to " + acmeName
	saidNo    = stranger + " said no to these emails."
	whySaidNo = "The address said no to these emails"
	endAt     = "/notify/end/"
	inCapital = "SALES@LIND.example" // the same address
)

// endLink is the path of the link that ends the emails, in an email that has it as its only one,
// last in both versions.
func endLink(t *testing.T, e postbox.Email) string {
	t.Helper()
	links := e.Page.Links()
	if len(links) != 1 || !regexp.MustCompile(`^`+regexp.QuoteMeta(site+endAt)+`[A-Za-z0-9_-]{22,}$`).MatchString(links[0]) {
		t.Fatalf("ACT-AC47 the email %q leads to %q, want only the link that ends these emails", e.Subject, links)
	}
	if !strings.HasSuffix(strings.TrimSpace(e.Text), "\n"+endThem+": "+links[0]) {
		t.Errorf("ACT-AC47 the plain version does not end with the link:\n%.900s", e.Text)
	}
	return strings.TrimPrefix(links[0], site)
}

// agreed has Acme's forms write to an address, which says yes.
func (w *writesTo) agreed(v *visitor, address string, forms ...string) {
	w.t.Helper()
	for _, form := range forms {
		w.saves(v, w.form(w.acme, form), address)
	}
	n := w.to(address)
	w.saysYes(w.link(address, n))
}

// newest is the path of the link that ends the emails, in the newest email to an address.
func (w *writesTo) newest(address string) string {
	w.t.Helper()
	return endLink(w.t, w.letter(address, w.to(address)))
}

// ends opens the link of an email and presses its button.
func (w *writesTo) ends(path string) answer {
	w.t.Helper()
	v, page := w.question(path)
	after := plainly(v.lands(v.press(must(w.t, page, http.StatusOK), endThem, nil)))
	w.settled()
	must(w.t, after, http.StatusOK)
	asSaid(w.t, "ACT-AC47", "the page after the button", after.reads(), endedThem)
	return after
}

// saysOfNo fails unless both pages that name the address of a form's first step say that it said no,
// or neither does.
func (w *writesTo) saysOfNo(when string, v *visitor, form string, want bool) {
	w.t.Helper()
	for what, page := range map[string]answer{"the step's page": v.opensStep(form, 1), "Basics": w.settings(v, form)} {
		if got := strings.Contains(strings.ToLower(page.reads()), "said no"); got != want || want && !strings.Contains(page.reads(), saidNo) {
			w.t.Errorf("ACT-AC47 %s %s of %q says that the address said no: %v, want %v: %.900s", when, what, form, got, want, page.reads())
		}
	}
}

// gets fails unless a new message to a form is emailed so many times.
func (w *writesTo) gets(when, form string, want int) {
	w.t.Helper()
	word := fmt.Sprintf("zz-gets-%d.", w.n)
	w.message(form, word)
	if n := w.told(word); n != want {
		w.t.Errorf("ACT-R22 %s a message to %q has %d emails, want %d", when, form, n, want)
	}
}

// TestAnAddressOutsideEndsTheEmailsOfAllForms of one organization, by the link in an email of one
// of them. Another organization that writes to it goes on, and says nothing of it.
func TestAnAddressOutsideEndsTheEmailsOfAllForms(t *testing.T) { // ACT-AC47, ACT-R22, E41, ORG-AC36
	t.Parallel()
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.as(w.ben, w.box)
	w.agreed(ada, stranger, "one")
	w.saves(ada, w.form(w.acme, "two"), inCapital)
	w.saves(ben, w.form(w.box, "theirs"), stranger)
	w.saysYes(w.link(stranger, w.to(stranger)))
	w.message("theirs", "zz-of-ben.")
	other := w.newest(stranger)
	w.message("one", "zz-of-ada.")
	link := w.newest(stranger)
	if link == other {
		t.Fatalf("ACT-R22 the emails of two organizations have one link, %q", link)
	}

	// A program that looks at every link of an email, and then the person, again and again.
	v, first := w.question(link)
	at, fields := v.fills(must(t, first, http.StatusOK), endThem, nil)
	for range 2 {
		_, page := w.question(link)
		page = plainly(must(t, page, http.StatusOK))
		asSaid(t, "ACT-R22", "the page before the button", page.reads(), endAsks, "all forms of "+acmeName)
		notSaid(t, "ACT-R22", "the page before the button", page.reads(), stranger, endedThem)
		if got := buttonsOf(page); !slices.Equal(got, []string{endThem}) {
			t.Errorf("ACT-AC47 the page has the buttons %q, want the one", got)
		}
		v.lands(v.get(at + "?" + fields.Encode()))
	}
	w.gets("after looks at the link", "one", 1)
	w.gets("after looks at the link", "two", 1)
	w.saysOfNo("after looks at the link", ada, "one", false)

	w.ends(link)
	for _, form := range []string{"one", "two"} {
		w.gets("after the no", form, 0)
	}
	w.saysOfNo("after the no", ada, "one", true)
	for what, page := range map[string]answer{"the step's page": ada.opensStep("two", 1), "Basics": w.settings(ada, "two")} {
		if says := strings.ToLower(page.reads()); !strings.Contains(says, strings.ToLower(stranger)+" said no to these emails.") {
			t.Errorf("ACT-R22 %s of the form with the address in capitals does not say that it said no: %.900s", what, says)
		}
	}
	done := v.lands(v.get(link))
	asSaid(t, "ACT-AC47", "the link once it was used", must(t, done, http.StatusOK).reads(), endedThem)
	if got := buttonsOf(done); len(got) != 0 {
		t.Errorf("ACT-R22 the link that ends the emails has the buttons %q once they ended, want none: it never says yes", got)
	}

	w.gets("after a no to another organization", "theirs", 1)
	w.saysOfNo("after a no to another organization", ben, "theirs", false)
	_, page := w.question(other)
	asSaid(t, "ACT-R22", "the page of the other organization", plainly(page).reads(), endAsks)
}

// TestTwoMessagesAtOnceHaveOneLink: to an address that said yes before the update, which has none yet.
func TestTwoMessagesAtOnceHaveOneLink(t *testing.T) { // ACT-R22
	t.Parallel()
	w := newWritesTo(t)
	if _, err := w.main.DB().Exec("INSERT INTO notice_addresses (organization_id, email, said_yes) VALUES (?, ?, '2020-01-01 00:00:00')", w.acme, stranger); err != nil {
		t.Fatal(err)
	}
	w.form(w.acme, "old")
	w.namesOn("old", stranger)
	var all sync.WaitGroup
	for n := range 4 {
		all.Go(func() {
			thanked(t, "a message", writes(t, w.hosted, 50+n, "/f/old", chrome, fmt.Sprintf("message=zz-at-once-%d.", n)))
		})
	}
	all.Wait()
	letters := w.letters(stranger)
	if len(letters) != 4 {
		t.Fatalf("ACT-R22 of four messages at once %d emails went", len(letters))
	}
	var links []string
	for _, m := range letters {
		links = append(links, endLink(t, m.Open(t)))
	}
	if slices.Sort(links); len(slices.Compact(links)) != 1 {
		t.Errorf("ACT-R22 four emails at once have the links %q, want one", links)
	}
	w.ends(links[0])
	w.gets("after the no", "old", 0)
}

// answersMail is newWritesTo with a mail server that says this of whoever an email is for, or "".
func answersMail(t *testing.T) (w *writesTo, answer func(string)) {
	t.Helper()
	var mu sync.Mutex
	says := ""
	box := postbox.Open(t, &postbox.Box{Step: func(step string) string {
		mu.Lock()
		defer mu.Unlock()
		if step == "RCPT" {
			return says
		}
		return ""
	}})
	w = &writesTo{hosted: theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d) }), t: t, mails: box}
	return w, func(s string) { mu.Lock(); defer mu.Unlock(); says = s }
}

// TestAnEmailThatIsOwedWhenTheNoComesIsLeftOut: one that waits, one that is to be tried again and
// one that failed. It is not counted, says why, and "Try again" sends nothing.
func TestAnEmailThatIsOwedWhenTheNoComesIsLeftOut(t *testing.T) { // ACT-R22, E41, E13
	t.Parallel()
	for what, tc := range map[string]struct {
		breaks, mends func(w *writesTo, says func(string))
		state         string // of the step when the no comes
	}{
		"that waits": {func(w *writesTo, _ func(string)) { w.renames("notice_addresses", "away") },
			func(w *writesTo, _ func(string)) { w.renames("away", "notice_addresses") }, "waits"},
		"that is to be tried again": {func(_ *writesTo, says func(string)) { says("451 later") }, func(_ *writesTo, says func(string)) { says("") }, "waits"},
		"that failed":               {func(_ *writesTo, says func(string)) { says("550 no") }, func(_ *writesTo, says func(string)) { says("") }, "failed"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, says := answersMail(t)
			ada := w.as(w.ada, w.acme)
			w.agreed(ada, stranger, "f1") // by the clock of the computer, as is when a message came
			w.staysInMonth(3 * 24 * time.Hour)
			w.message("f1", "zz-first.")
			link := w.newest(stranger)
			tc.breaks(w, says)
			w.message("f1", "zz-owed.")
			tc.mends(w, says)
			f := &tellsAcme{hosted: w.hosted, mails: w.mails}
			id := w.idOf("zz-owed.")
			stands := func() string { return f.ofAcme("SELECT state || ' ' || why FROM runs WHERE submission_id = ?", id) }
			if is := stands(); !strings.HasPrefix(is, tc.state) || w.told("zz-owed.") != 0 {
				t.Fatalf("the step is %q and %d emails went, want %s and none", is, w.told("zz-owed."), tc.state)
			}
			used, err := w.main.EmailsUsed(w.acme)
			if err != nil {
				t.Fatal(err)
			}
			w.ends(link)
			if tc.state == "failed" {
				again := f.opens(ada, id).lineOf(t, "ACT-R22", 1, 1).again
				if again == nil {
					t.Fatal("an email that failed has no \"Try again\", so this tests nothing")
				}
				asSaid(t, "ACT-R22", "\"Try again\" after the no", notices(ada.lands(ada.post(again.action, again.values))), "Tried again.")
			}
			for range 2 {
				w.runs()
				w.later(24 * time.Hour)
			}
			if is := stands(); is != "left_out said_no" || w.told("zz-owed.") != 0 {
				t.Errorf("ACT-R22 after the no the step is %q and %d emails went; want it left out for the no, and none", is, w.told("zz-owed."))
			}
			w.emailsUsed("ACT-R22 after an email that was left out", used)
			one := f.opens(ada, id).lines
			if len(one) != 1 || one[0].done || one[0].again != nil || !strings.Contains(one[0].words, whySaidNo) {
				t.Errorf("ACT-R22 the line of the step is %+v, want that it was not sent and why, and no button", one)
			}
			// The button of a page that was open all the while.
			run := f.ofAcme("SELECT id FROM runs WHERE submission_id = ?", id)
			asSaid(t, "ACT-R22", "\"Try again\" of a page from before", notices(ada.lands(ada.post(againAt(ada.root, "f1", id, run), nil))), "Nothing was sent.")
			w.runs()
			if is := stands(); is != "left_out said_no" || w.told("zz-owed.") != 0 {
				t.Errorf("ACT-R22 pressed once more the step is %q and %d emails went", is, w.told("zz-owed."))
			}
		})
	}
}

// TestAfterANoOnlyTheButtonSendsALink: no save does, of whichever form and however much later, and
// the button does within what one address gets in a day.
func TestAfterANoOnlyTheButtonSendsALink(t *testing.T) { // ACT-R22, E41, ORG-AC36
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	w.message("quotes", "zz-first.")
	w.ends(w.newest(stranger))
	w.later(25 * time.Hour) // the link that asked is none of today's
	had := w.links()
	none := func(when string, after answer) {
		t.Helper()
		notSaid(t, "ACT-R22", when, notices(after), "We sent a link", "Too many", noneNow)
		if n := w.links() - had; n != 0 {
			t.Fatalf("ACT-R22 %s %d links went by themselves", when, n)
		}
	}
	none("saving the form again", w.saves(ada, "quotes", stranger))
	none("saving it in other letters", w.saves(ada, "quotes", "Sales <"+inCapital+">"))
	none("taking the address off", w.saves(ada, "quotes", ""))
	none("putting it back", w.saves(ada, "quotes", stranger))
	none("on another form", w.saves(ada, w.form(w.acme, "more"), stranger))
	none("on a new form", plainly(ada.lands(ada.press(ada.at("/forms/new"), "Create form", typing{"Name": "Made now", "Send an email to": stranger}))))
	w.form(w.acme, "stepped")
	none("as a new step", plainly(ada.lands(ada.press(ada.adds("stepped", kindNamed(store.StepEmail)), saveAction, typing{"To": stranger}))))
	w.later(30 * 24 * time.Hour)
	ada = w.as(w.ada, w.acme)
	none("saving it a month later", w.saves(ada, "quotes", stranger))
	for _, form := range []string{"quotes", "more", "stepped"} {
		w.saysOfNo("on each form", ada, form, true)
	}

	// The button of the step, and that of Basics.
	page := ada.opensStep("stepped", 1)
	after := w.honest(func() answer { return ada.press(page, sendLink, nil) }, ada)
	asSaid(t, "ACT-R22", "the button of the step", notices(after), "We sent a link to "+stranger+".")
	asSaid(t, "ACT-R22", "the step while the link is out", ada.opensStep("stepped", 1).reads(), "We sent a link there.")
	w.saysOfNo("while the link is out", ada, "stepped", false)
	w.gets("while the link is out", "quotes", 0)
	for range 2 {
		w.asksAgain(ada, "quotes", sendAgain)
	}
	if n := w.links() - had; n != 3 {
		t.Errorf("ACT-R22 the button sent %d links of three", n)
	}
	for range 3 {
		asSaid(t, "ACT-R22", "the button after three links", notices(w.asksAgain(ada, "quotes", sendAgain)), noneNow)
	}
	if n := w.links() - had; n != 3 {
		t.Errorf("ACT-R22 an address that said no got %d links in a day, want three at most", n)
	}
	// Nobody said yes, and the links are over.
	w.later(8 * 24 * time.Hour)
	ada, had = w.as(w.ada, w.acme), w.links()
	none("saving it once the links are too old", w.saves(ada, "quotes", stranger))
	w.saysOfNo("once the links are too old", ada, "quotes", true)
}

// TestAnAddressThatSaysYesAgain gets the messages from then on, and none from between. The link in
// an old email ends them once more.
func TestAnAddressThatSaysYesAgain(t *testing.T) { // ACT-R22
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	w.message("quotes", "zz-first.")
	old := w.newest(stranger)
	w.ends(old)
	w.message("quotes", "zz-between.")
	w.dated("zz-between.", time.Hour)
	w.asksAgain(ada, "quotes", sendLink)
	w.saysYes(w.link(stranger, w.to(stranger)))
	w.saysOfNo("after the new yes", ada, "quotes", false)
	w.message("quotes", "zz-after.")
	if link := w.newest(stranger); link != old {
		t.Errorf("ACT-R22 the emails after the new yes have the link %q, and the old ones %q", link, old)
	}
	for range 2 {
		w.runs()
		w.later(24 * time.Hour)
	}
	if a, b := w.told("zz-between."), w.told("zz-after."); a != 0 || b != 1 {
		t.Errorf("ACT-R22 the message from between has %d emails and the one after the new yes %d; want 0 and 1", a, b)
	}
	w.ends(old)
	w.gets("after the second no", "quotes", 0)
	w.saysOfNo("after the second no", w.as(w.ada, w.acme), "quotes", true)
}

// TestTheListSaysWhichAddressSaidNo, in the words of the step's page and with the look of a step that
// fails, for as long as that page says so. Another step, and the list of another organization that writes
// to the same address, stay as they are.
func TestTheListSaysWhichAddressSaidNo(t *testing.T) { // ACT-R22, ACT-AC1, ACT-AC47, Q2 of the QA round
	t.Parallel()
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.as(w.ben, w.box)
	w.agreed(ada, stranger, "one")
	w.saves(ada, w.form(w.acme, "two"), inCapital)
	const other = "ops@else.example"
	w.in(w.acme, func(s *store.Store) { ofSteps(t, s, "one", "email "+other) })
	w.saves(ben, w.form(w.box, "theirs"), stranger)
	w.saysYes(w.link(stranger, w.to(stranger)))
	w.message("one", "zz-first.")
	link := w.newest(stranger)

	stand := func(when string, v *visitor, form, address string, no bool) {
		t.Helper()
		page := v.theList(form)
		row, says := v.stepAt(page, 1), address
		if no {
			says = address + " said no to these emails"
		}
		if got := strings.TrimSuffix(row.says, "."); !strings.EqualFold(got, says) || slices.Contains(row.tags, looksFailing) != no || !row.on {
			t.Errorf("Q2 %s the list of %q says %q with the tags %q (on: %v), want %q (failing: %v)", when, form, row.says, row.tags, row.on, says, no)
		}
		if form != "one" {
			return
		}
		if row := v.stepAt(page, 2); row.says != other || slices.Contains(row.tags, looksFailing) {
			t.Errorf("Q2 %s the next step says %q with the tags %q, want %q as it was", when, row.says, row.tags, other)
		}
	}
	all := func(when string, no bool) {
		t.Helper()
		stand(when, ada, "one", stranger, no)
		stand(when, ada, "two", inCapital, no)
		stand(when, ben, "theirs", stranger, false)
	}
	all("before the no", false)
	w.ends(link)
	all("after the no", true)

	w.renames("notice_addresses", "away")
	stand("while how it stands can't be read", ada, "one", stranger, false)
	w.renames("away", "notice_addresses")

	w.asksAgain(ada, "one", sendLink)
	w.saysOfNo("while a link is out", ada, "one", false)
	all("while a link is out", false)
	w.saysYes(w.link(stranger, w.to(stranger)))
	all("after the new yes", false)
}

// TestTheListAsksOnceForAllItsAddresses: how they stand is one question of the database, however many
// steps send an email.
func TestTheListAsksOnceForAllItsAddresses(t *testing.T) { // ORG-AC29, ACT-R22, Q2 of the QA round
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	for form, many := range map[string]int{"few": 1, "many": 9} {
		w.form(w.acme, form)
		w.in(w.acme, func(s *store.Store) {
			for n := range many {
				ofSteps(t, s, form, fmt.Sprintf("email sales%d@lind.example", n))
			}
		})
	}
	must(t, ada.theList("few"), http.StatusOK)
	asks := map[string]map[string]int{"the main database": {}, "that of the organization": {}}
	count := func(which string, db *sql.DB) {
		q := dbfail.Watch(t, db)
		q.OfTheRequestAlone()
		for form, many := range map[string]int{"few": 1, "many": 9} {
			asks[which][form] = q.During(nil, func() {
				if n := len(listOf(must(t, ada.theList(form), http.StatusOK))); n != many {
					t.Errorf("the list of %s has %d steps, want %d", form, n, many)
				}
			})
		}
	}
	count("the main database", w.main.DB())
	w.in(w.acme, func(s *store.Store) { count("that of the organization", s.DB()) })
	for which, of := range asks {
		if of["few"] == 0 || of["few"] != of["many"] {
			t.Errorf("ORG-AC29 %s is asked %d times for a list with one address, and %d times with nine; want the same", which, of["few"], of["many"])
		}
	}
}

// TestANoStaysWhenTheFormIsGone or writes to somebody else by now: a form that gets the address
// later says so, and asks nothing.
func TestANoStaysWhenTheFormIsGone(t *testing.T) { // ACT-R22
	t.Parallel()
	for what, goes := range map[string]func(w *writesTo, ada *visitor){
		"deleted": func(w *writesTo, _ *visitor) {
			w.in(w.acme, func(s *store.Store) {
				if err := s.DeleteForm("quotes"); err != nil {
					w.t.Fatal(err)
				}
			})
		},
		"writes elsewhere": func(w *writesTo, ada *visitor) { w.saves(ada, "quotes", w.mia.Username) },
		"writes to nobody": func(w *writesTo, ada *visitor) { w.saves(ada, "quotes", "") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			ada := w.as(w.ada, w.acme)
			w.agreed(ada, stranger, "quotes")
			w.message("quotes", "zz-first.")
			link := w.newest(stranger)
			goes(w, ada)
			w.settled()
			w.ends(link)
			had := w.links()
			w.saves(ada, w.form(w.acme, "later"), stranger)
			w.saysOfNo("on a form that gets the address later", ada, "later", true)
			w.gets("on a form that gets the address later", "later", 0)
			if n := w.links() - had; n != 0 {
				t.Errorf("ACT-R22 on a form that gets the address later %d links went by themselves", n)
			}
		})
	}
}

// TestWhoBelongsToTheOrganizationEndsNothingByAnOldLink: it says where the address is changed.
func TestWhoBelongsToTheOrganizationEndsNothingByAnOldLink(t *testing.T) { // ACT-R22
	t.Parallel()
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.ben.Username
	w.agreed(ada, ben, "quotes")
	w.message("quotes", "zz-first.")
	link := w.newest(ben)
	early, open := w.question(link) // before they joined
	at, fields := early.fills(must(t, open, http.StatusOK), endThem, nil)
	w.joins(w.ben, w.acme, w.ada)
	for what, page := range map[string]answer{"opened": early.get(link), "after the button of a page that was open": early.lands(early.post(at, fields)), "opened again": early.get(link)} {
		page = plainly(must(t, page, http.StatusOK))
		asSaid(t, "ACT-R22", "the link of a member, "+what, page.reads(), belongs, "in the form")
		notSaid(t, "ACT-R22", "the link of a member, "+what, page.reads(), endedThem, endAsks)
		if got := buttonsOf(page); len(got) != 0 {
			t.Errorf("ACT-R22 the link of a member, %s, has the buttons %q", what, got)
		}
	}
	w.message("quotes", "zz-joined.")
	if n := w.told("zz-joined."); n != 1 {
		t.Fatalf("ACT-R22 a member who used an old link has %d emails of a message, want one", n)
	}
	e := w.letter(ben, w.to(ben))
	e.Says(t, "Change it")
	e.NeverSays(t, endThem, endAt)
	w.saysOfNo("of a member", ada, "quotes", false)
}

// TestATestIsNotSentToWhoSaidNo, and it says so. Saving would send no link either.
func TestATestIsNotSentToWhoSaidNo(t *testing.T) { // ACT-R22, E41
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	w.message("quotes", "zz-first.")
	w.ends(w.newest(stranger))
	had := w.to(stranger)
	page := plainly(ada.lands(ada.press(ada.opensStep("quotes", 1), sendATest, nil)))
	w.settled()
	asSaid(t, "ACT-R22", "a test to an address that said no", page.reads(), "This address said no to these emails, so it gets no test.")
	notSaid(t, "ACT-R22", "a test to an address that said no", page.reads(), "Save the action to send it a link", "The test email was sent")
	if n := w.to(stranger) - had; n != 0 {
		t.Errorf("ACT-R22 a test sent %d emails to an address that said no", n)
	}
}

// hasEndLink is a link of an address that said yes to Acme, made beside the pages.
func (h *hosted) hasEndLink(organization, address string) string {
	h.t.Helper()
	asked, err := h.main.NewNoticeLink(organization, address, h.now().Add(time.Hour), true, func() (func(), bool) { return func() {}, true })
	if err == nil {
		_, _, err = h.main.SayYes(asked.Secret)
	} else if errors.Is(err, service.ErrNoLinkDue) {
		err = nil // it said yes before
	}
	var key string
	if err == nil {
		key, err = h.main.NoticeEndKey(organization, address)
	}
	if err != nil {
		h.t.Fatal(err)
	}
	return endAt + key
}

// saysNo is whether an address said no to an organization, as it is kept.
func (h *hosted) saysNo(organization, address string) bool {
	h.t.Helper()
	a, err := h.main.NoticeAddress(organization, address)
	if err != nil {
		h.t.Fatal(err)
	}
	return a.SaidNo
}

// TestALinkThatEndsNothingSaysTheSame whatever is wrong with it, and the link that ends the emails
// says no yes at the address of the one that asks for it.
func TestALinkThatEndsNothingSaysTheSame(t *testing.T) { // ACT-R22, E40
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.saves(ada, w.form(w.acme, "quotes"), stranger)
	asked := w.link(stranger, 1)
	w.saysYes(asked)
	w.saves(ada, w.form(w.acme, "asks"), "other@lind.example")
	asks := w.link("other@lind.example", 1)
	link := w.hasEndLink(w.acme, stranger)
	key := strings.TrimPrefix(link, endAt)
	_, page := w.question(link)
	_, fields := newVisitor(t, w).fills(must(t, page, http.StatusOK), endThem, nil)
	_, cleo, id := w.outsider("cleo@people.example", "Cleos")
	gone := w.hasEndLink(id, stranger)
	cleo.removesIt("Cleos")
	w.settled()

	links := map[string]string{"cut": link[:len(link)-1], "with a letter more": link + "a", "that was changed": endAt + strings.Repeat("0", len(key)),
		"of a deleted organization": gone, "that asked for the yes": endAt + strings.TrimPrefix(asked, "/notify/"), "that asks for a yes": endAt + strings.TrimPrefix(asks, "/notify/"),
		"with a script": endAt + "%3Cscript%3E", "with a zero": link + "%00", "very long": endAt + strings.Repeat("a", 4000)}
	for how, ask := range map[string]func(path string) answer{
		"opened":        func(path string) answer { return newVisitor(t, w).get(path) },
		"by the button": func(path string) answer { return newVisitor(t, w).post(path, fields) },
	} {
		first := ask(endAt + strings.Repeat("a", len(key)))
		if first.status != http.StatusNotFound || first.to != "" || len(buttonsOf(first)) != 0 {
			t.Errorf("ACT-R22 %s, a link that never was is answered %d, to %q, with the buttons %q; want 404 alone", how, first.status, first.to, buttonsOf(first))
		}
		asSaid(t, "ACT-R22", "a link that never was, "+how, plainly(first).reads(), noLink)
		for what, path := range links {
			if is := sameAnswer(first, ask(path)); is != "" {
				t.Errorf("ACT-R22 %s, a link %s and one that never was: %s", how, what, is)
			}
		}
	}
	if w.saysNo(w.acme, stranger) || w.saysNo(w.acme, "other@lind.example") {
		t.Error("ACT-R22 a link that does not work said no")
	}

	w.ends(link)
	wrong := "/notify/" + key
	v, page := w.question(wrong)
	if got := buttonsOf(page); len(got) != 0 {
		t.Errorf("ACT-R22 as one that asks, the link that ends the emails has the buttons %q", got)
	}
	notSaid(t, "ACT-R22", "a yes by the link that ends the emails", plainly(v.lands(v.post(wrong, url.Values{}))).reads(), "You get the new messages")
	if !w.saysNo(w.acme, stranger) {
		t.Error("ACT-R22 the link that ends the emails said yes")
	}
}

// TestManyEndTheEmailsAtOnce: a double press, two tabs and a program that looks at links. Nobody is
// told that something broke, and the no is there.
func TestManyEndTheEmailsAtOnce(t *testing.T) { // ACT-R22
	t.Parallel()
	w := newWritesTo(t)
	link := w.hasEndLink(w.acme, stranger)
	v, page := w.question(link)
	at, fields := v.fills(must(t, page, http.StatusOK), endThem, nil)
	got := make(chan answer, 16)
	for n := range cap(got) {
		go func() {
			if one := newVisitor(t, w); n%4 == 0 {
				got <- one.lands(one.get(link))
			} else {
				got <- one.lands(one.post(at, fields))
			}
		}()
	}
	for range cap(got) {
		if a := <-got; a.status != http.StatusOK || a.posted && !strings.Contains(a.reads(), endedThem) {
			t.Errorf("ACT-R22 one of many at once is answered %d: %.300s", a.status, a.reads())
		}
	}
	if !w.saysNo(w.acme, stranger) {
		t.Error("ACT-R22 after many at once there is no no")
	}
	if a, err := w.main.NoticeAddress(w.acme, stranger); err != nil || a != (service.NoticeAddress{SaidNo: true}) {
		t.Errorf("ACT-R22 after many at once the address stands as %+v, %v", a, err)
	}
}

// TestAnAddressOutsideStaysAsLongAsTheOrganization, with its yes or its no, however long that is, and goes with it: the
// page about privacy says so.
func TestAnAddressOutsideStaysAsLongAsTheOrganization(t *testing.T) { // LCH-R3, ACT-R22
	t.Parallel()
	h := theService(t, nil)
	const agrees = "zz-agrees@lind.example"
	h.hasEndLink(h.acme, agrees)
	if _, err := h.main.SayNo(strings.TrimPrefix(h.hasEndLink(h.acme, stranger), endAt)); err != nil {
		t.Fatal(err)
	}
	h.later(5 * 365 * 24 * time.Hour)
	h.behind.Round(t.Context())
	if a, err := h.main.NoticeAddress(h.acme, agrees); err != nil || a.Needs() || !h.saysNo(h.acme, stranger) {
		t.Errorf("LCH-R3 years later %s stands as %+v, %v, and that %s said no: %v", agrees, a, err, stranger, h.saysNo(h.acme, stranger))
	}
	if err := h.main.DeleteOrganization(h.acme, acmeName, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	if left := dbfail.Holding(t, h.main.DB(), agrees, stranger); len(left) != 0 {
		t.Errorf("LCH-R3 without the organization %q still have an address outside of it", left)
	}
}
