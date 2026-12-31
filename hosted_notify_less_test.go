package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/date"
)

// After a no an address is asked less (T73 of phase 6; ready-to-launch.md R19 and AC18, design E41 of
// phase 4): the button on the pages of a form, over the days, from outside as in
// hosted_notify_end_test.go. The count is in internal/service/notice_asking_test.go, and each sentence
// in internal/handler/consent_test.go.

const (
	askedNoMore = stranger + " said no to these emails, and we asked three times since. It is not asked again."
	theLastLink = weSent + " It is not asked again after this." // while it is out
)

// saysOfAsking fails unless both pages that name the address of a form's first step say this of it, and
// have this button that sends a link and no other, or none where it is "".
func (w *writesTo) saysOfAsking(when string, v *visitor, form, says, button string) {
	w.t.Helper()
	for what, page := range map[string]answer{"the step's page": v.opensStep(form, 1), "Basics": w.settings(v, form)} {
		asSaid(w.t, "LCH-AC18", what+" "+when, page.reads(), says)
		got := slices.DeleteFunc([]string{sendLink, sendAgain}, func(one string) bool { return page.buttonOf(one) == nil })
		if (button == "") != (len(got) == 0) || button != "" && !slices.Equal(got, []string{button}) {
			w.t.Errorf("LCH-AC18 %s %s has the buttons %q, want %q", what, when, got, button)
		}
	}
}

func TestAfterANoAnAddressIsAskedOnceADayAndThreeTimes(t *testing.T) { // LCH-R19, LCH-AC18, E41
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	w.message("quotes", "zz-first.")
	link := w.newest(stranger)
	w.ends(link)
	had := w.links()
	went := func(when string, want int) {
		t.Helper()
		if n := w.links() - had; n != want {
			t.Fatalf("LCH-AC18 %s %d links went since the no, want %d", when, n, want)
		}
	}
	// So long later, with a session that still works.
	passes := func(d time.Duration) { w.later(d); ada = w.as(w.ada, w.acme) }
	w.later(time.Minute - w.now().Sub(w.now().Truncate(time.Minute))) // at a whole minute, as a page says one
	w.saysOfAsking("after the no", ada, "quotes", saidNo, sendLink)

	// Two pages that stay open, whose buttons are pressed again and again.
	open := map[string]answer{"the step's page": ada.opensStep("quotes", 1), "Basics": w.settings(ada, "quotes")}
	sendsNone := func(when, says string) {
		t.Helper()
		before := w.links() - had
		for what, page := range open {
			after := w.honest(func() answer { return ada.press(page, sendLink, nil) }, ada)
			asSaid(t, "LCH-AC18", what+", pressed "+when+",", notices(after), says)
			notSaid(t, "LCH-AC18", what+", pressed "+when+",", notices(after), claims, noneNow, tooMany)
		}
		went(when, before)
	}
	askAgain := func() string {
		return " You can ask again on " + date.WithTime(w.now().Add(24*time.Hour)) + " UTC."
	}

	after := w.honest(func() answer { return ada.press(open["the step's page"], sendLink, nil) }, ada)
	asSaid(t, "LCH-AC18", "the first press", notices(after), "We sent a link to "+stranger+".")
	went("after the first press", 1)
	first := saidNo + askAgain()
	w.saysOfAsking("while the first link is out", ada, "quotes", weSent+askAgain(), "")
	passes(time.Hour)
	sendsNone("an hour later", first)

	// Somebody there says no once more, by a page that was open: the link is out no more.
	if _, err := w.main.SayNo(strings.TrimPrefix(link, endAt)); err != nil {
		t.Fatal(err)
	}
	w.saysOfAsking("after another no", ada, "quotes", first, "")
	if row := ada.stepAt(ada.theList("quotes"), 1); !strings.Contains(row.says, "said no to these emails") || !slices.Contains(row.tags, looksFailing) {
		t.Errorf("LCH-R19 after another no the list says %q with the tags %q, want that it said no", row.says, row.tags)
	}
	passes(22*time.Hour + 59*time.Minute)
	sendsNone("a minute before the day is over", first)
	passes(time.Minute)
	w.saysOfAsking("a day after the first link", ada, "quotes", saidNo, sendLink)

	asSaid(t, "LCH-AC18", "the second press", notices(w.asksAgain(ada, "quotes", sendLink)), "We sent a link to "+stranger+".")
	w.saysOfAsking("while the second link is out", ada, "quotes", weSent+askAgain(), "")
	sendsNone("right after the second link", saidNo+askAgain())
	passes(24 * time.Hour)
	w.saysOfAsking("a day after the second link", ada, "quotes", weSent, sendAgain)
	notSaid(t, "LCH-AC18", "the settings a day after the second link", w.settings(ada, "quotes").reads(), "You can ask again", "not asked again")
	asSaid(t, "LCH-AC18", "the third press", notices(w.asksAgain(ada, "quotes", sendAgain)), "We sent a link to "+stranger+".")
	went("after the third press", 3)

	w.saysOfAsking("while the third link is out", ada, "quotes", theLastLink, "")
	sendsNone("while the third link is out", askedNoMore)
	passes(8 * 24 * time.Hour)
	w.saysOfAsking("once the third link is too old", ada, "quotes", askedNoMore, "")
	sendsNone("once the third link is too old", askedNoMore)
	w.saves(ada, "quotes", stranger)
	w.saves(ada, w.form(w.acme, "more"), stranger)
	w.saysOfAsking("on another form", ada, "more", askedNoMore, "")
	passes(366 * 24 * time.Hour)
	sendsNone("a year later", askedNoMore)
	w.saysOfAsking("a year later", ada, "quotes", askedNoMore, "")
	went("in the end", 3)
}

// TestAYesToTheThirdLinkIsAYes: the messages come, and after another no there is a button again.
func TestAYesToTheThirdLinkIsAYes(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	link := w.hasEndLink(w.acme, stranger)
	w.ends(link)
	for _, button := range []string{sendLink, sendAgain, sendAgain} {
		w.later(24 * time.Hour)
		ada = w.as(w.ada, w.acme)
		w.asksAgain(ada, "quotes", button)
	}
	w.saysOfAsking("while the third link is out", ada, "quotes", theLastLink, "")
	w.saysYes(w.link(stranger, w.to(stranger)))
	w.saysOfNo("after the yes", ada, "quotes", false)
	w.ends(link)
	w.saysOfAsking("after another no", ada, "quotes", saidNo, sendLink)
	asSaid(t, "LCH-R19", "the button after another no", notices(w.asksAgain(ada, "quotes", sendLink)), "We sent a link to "+stranger+".")
}

// TestAnotherSpellingIsNoWayRoundANo: a form that writes to the same mailbox by another spelling. The
// button of the one is that of the other.
func TestAnotherSpellingIsNoWayRoundANo(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	const tagged = "sales+jobs@lind.example"
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	w.message("quotes", "zz-first.")
	w.ends(w.newest(stranger))
	w.later(25*time.Hour - w.now().Sub(w.now().Truncate(time.Minute))) // at a whole minute, on another day
	ada = w.as(w.ada, w.acme)
	had := w.links()
	notSaid(t, "LCH-R19", "saving a form with another spelling", notices(w.saves(ada, w.form(w.acme, "jobs"), tagged)), claims, noneNow, tooMany)
	if n := w.links() - had; n != 0 {
		t.Errorf("LCH-R19 saving a form with another spelling sent %d links", n)
	}
	ofTagged := strings.Replace(saidNo, stranger, tagged, 1)
	w.saysOfAsking("with another spelling", ada, "jobs", ofTagged, sendLink)
	if row := ada.stepAt(ada.theList("jobs"), 1); row.says != strings.TrimSuffix(ofTagged, ".") || !slices.Contains(row.tags, looksFailing) {
		t.Errorf("LCH-R19 the list of a form with another spelling says %q with the tags %q, want that it said no", row.says, row.tags)
	}
	asSaid(t, "LCH-R19", "the button for another spelling", notices(w.asksAgain(ada, "jobs", sendLink)), "We sent a link to "+tagged+".")
	w.saysOfAsking("after a link to another spelling", ada, "quotes", "You can ask again on "+date.WithTime(w.now().Add(24*time.Hour))+" UTC.", "")
	if n := w.links() - had; n != 1 {
		t.Errorf("LCH-R19 %d links went, want one", n)
	}
}
