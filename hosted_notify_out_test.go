package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the settings say of a link, whose an address is, and whom saving a form waits for (T17 of
// phase 2, from its strict review).

// slow is a mail server that says so when it has an email to the stranger, and then waits to be
// told what to answer. Anybody else's it takes.
type slow struct {
	asked  atomic.Int64
	answer chan string
}

func newSlow(t *testing.T) (*writesTo, *slow) {
	t.Helper()
	s := &slow{answer: make(chan string, 10)}
	box := postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if !slices.Contains(m.To, stranger) {
			return ""
		}
		s.asked.Add(1)
		return <-s.answer
	}})
	t.Cleanup(func() { close(s.answer) }) // before the box closes: whoever still waits goes on
	return &writesTo{hosted: theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d) }), t: t, mails: box, deaf: true}, s
}

// waitsAt waits until so many emails wait for an answer, or had one.
func (s *slow) waitsAt(t *testing.T, n int64) {
	t.Helper()
	if err := support.Until("the mail server is asked", func() (bool, string, error) {
		is := s.asked.Load()
		return is >= n, "too few times", nil
	}); err != nil {
		t.Fatal(err)
	}
}

// saysNoLinkIsOut fails unless the settings of a form offer to send the first link.
func (w *writesTo) saysNoLinkIsOut(v *visitor, form, when string) {
	w.t.Helper()
	page := w.settings(v, form)
	asSaid(w.t, "ORG-AC36", "the settings "+when, page.reads(), getsNone)
	notSaid(w.t, "ORG-AC36", "the settings "+when, page.reads(), "We sent a link")
	if page.buttonOf(sendLink) == nil || page.buttonOf(sendAgain) != nil {
		w.t.Errorf("ORG-AC36 the settings %s have not the button %q alone: %.700s", when, sendLink, page.reads())
	}
}

// TestTwoLinksThatBothFail while they were under way together leave nothing that says "sent".
func TestTwoLinksThatBothFail(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w, server := newSlow(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	ada.lands(ada.press(ada.at("/forms/"+form+"/edit"), "Save changes", typing{"Send an email to": stranger}))
	server.waitsAt(t, 1)
	page := w.settings(ada, form)
	if page.buttonOf(sendAgain) == nil {
		t.Fatalf("ORG-AC36 while a link is on its way there is no button %q: %.700s", sendAgain, page.reads())
	}
	ada.lands(ada.press(page, sendAgain, nil))
	for n := range int64(2) {
		server.waitsAt(t, n+1) // side by side, or one after the other
		server.answer <- "550 no such person"
	}
	w.settled()
	if n := w.to(stranger); n != 0 {
		t.Fatalf("%d emails were taken, so this tests nothing", n)
	}
	w.saysNoLinkIsOut(ada, form, "after two links that both failed")

	server.answer <- ""
	w.saves(ada, form, stranger)
	if n := w.to(stranger); n != 1 {
		t.Errorf("ORG-AC36 saved again after two links that failed, %d go, want one", n)
	}
	asSaid(t, "ORG-AC36", "the settings once one went", w.settings(ada, form).reads(), weSent)
}

// TestALinkIsOutThoughAnotherWasRefused: two are asked for, one after the other or while the first
// is under way, and the mail server takes one of them. That one is out and works.
func TestALinkIsOutThoughAnotherWasRefused(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	const refused = "550 no such person"
	for what, c := range map[string]struct {
		together bool
		answers  [2]string // to the first and to the second
	}{
		"the second, later":          {false, [2]string{"", refused}},
		"the second, while together": {true, [2]string{"", refused}},
		"the first, while together":  {true, [2]string{refused, ""}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, server := newSlow(t)
			ada := w.as(w.ada, w.acme)
			form := w.form(w.acme, "quotes")
			ada.lands(ada.press(ada.at("/forms/"+form+"/edit"), "Save changes", typing{"Send an email to": stranger}))
			server.waitsAt(t, 1)
			if !c.together {
				server.answer <- c.answers[0]
				w.settled()
			}
			ada.lands(ada.press(w.settings(ada, form), sendAgain, nil))
			if c.together {
				server.answer <- c.answers[0] // whoever has waited longest gets it
			}
			server.waitsAt(t, 2)
			server.answer <- c.answers[1]
			w.settled()

			page := w.settings(ada, form)
			asSaid(t, "ORG-AC36", "the settings with one link that went", page.reads(), weSent)
			if page.buttonOf(sendAgain) == nil {
				t.Errorf("ORG-AC36 a link went, and there is no button %q", sendAgain)
			}
			w.saysYes(w.link(stranger, 1))
			server.answer <- "" // to the message
			w.message(form, "zz-yes.")
			if n := w.told("zz-yes."); n != 1 {
				t.Errorf("ORG-AC36 after the yes by the link that went the address has %d emails of a message, want one", n)
			}
		})
	}
}

// TestSavingAsksOnceWhileALinkIsOnItsWay.
func TestSavingAsksOnceWhileALinkIsOnItsWay(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w, server := newSlow(t)
	ada := w.as(w.ada, w.acme)
	for _, form := range []string{w.form(w.acme, "one"), w.form(w.acme, "two")} {
		ada.lands(ada.press(ada.at("/forms/"+form+"/edit"), "Save changes", typing{"Send an email to": stranger}))
		server.waitsAt(t, 1)
	}
	server.answer <- ""
	server.answer <- ""
	w.settled()
	if n := w.to(stranger); n != 1 {
		t.Errorf("ORG-AC36 two forms were saved while the first link was on its way, and %d went, want one", n)
	}
}

// TestALinkThatWasKeptAndNeverSent, as when the program stops between the two: nothing says that
// it is out, saving again sends one, and so does the button.
func TestALinkThatWasKeptAndNeverSent(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	for how, again := range map[string]func(w *writesTo, v *visitor, form string){
		"saved again":  func(w *writesTo, v *visitor, form string) { w.saves(v, form, stranger) },
		"by a button":  func(w *writesTo, v *visitor, form string) { w.asksAgain(v, form, sendLink) },
		"another form": func(w *writesTo, v *visitor, form string) { w.saves(v, w.form(w.acme, "more"), stranger) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			w.tells(w.acme, "Quotes", "")
			ada := w.as(w.ada, w.acme)
			const form = "form-quotes"
			w.keepsALink(stranger)
			w.namesOn(form, stranger)
			w.saysNoLinkIsOut(ada, form, "with a link that was never sent")
			again(w, ada, form)
			if n := w.to(stranger); n != 1 {
				t.Fatalf("ORG-AC36 %d links went, want one", n)
			}
			asSaid(t, "ORG-AC36", "the settings once it went", w.settings(ada, form).reads(), weSent)
			w.saysYes(w.link(stranger, 1))
			w.message(form, "zz-after.")
			if n := w.told("zz-after."); n != 1 {
				t.Errorf("ORG-AC36 after the yes the address has %d emails of a message, want one", n)
			}
		})
	}
	// It did arrive, and the program stopped before it could note that.
	t.Run("it arrived all the same", func(t *testing.T) {
		t.Parallel()
		w := newWritesTo(t)
		asSaid(t, "ORG-AC36", "a link that arrived", w.saysYes(w.keepsALink(stranger)).reads(), "You get the new messages of")
	})
}

// keepsALink has the main database keep a link for an address of Acme, which nobody sends.
func (w *writesTo) keepsALink(address string) (path string) {
	w.t.Helper()
	link, err := w.main.NewNoticeLink(w.acme, address, w.now().Add(time.Hour), true, func() (func(), bool) { return func() {}, true })
	if err != nil {
		w.t.Fatal(err)
	}
	return "/notify/" + link.Secret
}

// namesOn puts an address on a form as the settings do, but asks it nothing.
func (w *writesTo) namesOn(form, address string) {
	w.t.Helper()
	w.in(w.acme, func(s *store.Store) {
		f, err := s.GetForm(form)
		if err == nil {
			f.EmailTo = address
			err = savedform.Save(s, f)
		}
		if err != nil {
			w.t.Fatal(err)
		}
	})
}

// TestALinkThatMayHaveArrivedIsOut: the mail server took the whole email and said nothing.
func TestALinkThatMayHaveArrivedIsOut(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { return "end" }})
	w := &writesTo{hosted: theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d) }), t: t, mails: box, deaf: true}
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	page := w.settings(ada, form)
	asSaid(t, "ORG-AC36", "the settings after a link that may have arrived", page.reads(), weSent)
	if page.buttonOf(sendAgain) == nil {
		t.Errorf("ORG-AC36 a link may have arrived, and there is no button %q", sendAgain)
	}
}

// TestAnAddressThatSomebodyElseHasNow is no more the organization's because a member had it once.
func TestAnAddressThatSomebodyElseHasNow(t *testing.T) { // ORG-AC36, ORG-D15, ORG-R20
	t.Parallel()
	for what, joined := range map[string]bool{"who was never there": false, "who joined and was put out": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			ada := w.as(w.ada, w.acme)
			old := w.mia.Username
			form := w.form(w.acme, "quotes")
			w.saves(ada, form, old)
			w.moves(w.mia, "mia.new@people.example")
			w.message(form, "zz-hers.")
			if n := w.told("zz-hers."); n != 1 {
				t.Fatalf("ORG-AC36 a member's address of before has %d emails of a message, want one", n)
			}
			next, _, _ := w.outsider(old, "")
			if joined {
				w.joins(next, w.acme, w.ada)
				w.message(form, "zz-in.")
				if n := w.told("zz-in."); n != 1 {
					t.Errorf("ORG-R20 a member has %d emails of a message, want one", n)
				}
				ada.sendsTo("/members/"+next.ID+"/remove", nil)
				w.settled()
			} else {
				w.message(form, "zz-theirs.")
				if n := w.told("zz-theirs."); n != 0 {
					t.Errorf("ORG-AC36 somebody took the address a member had, and has %d emails of a message", n)
				}
			}
			before := w.links()
			w.saves(ada, form, old)
			asSaid(t, "ORG-AC36", "the settings with an address that is somebody else's now", w.settings(ada, form).reads(), old+" gets no emails yet.")
			if n := w.links() - before; n != 1 {
				t.Errorf("ORG-AC36 saved with an address that is somebody else's now, %d links go, want one", n)
			}
			w.message(form, "zz-gone.")
			if n := w.told("zz-gone."); n != 0 {
				t.Errorf("ORG-AC36 the address is somebody else's now, and has %d emails of a message without a yes", n)
			}
		})
	}
}

// TestASignUpThatWaitsTakesNoAddress: whoever signs up with an address that a member had, and has
// not opened the link that was sent there, showed nothing. It is the organization's until then.
func TestASignUpThatWaitsTakesNoAddress(t *testing.T) { // ORG-AC36, ORG-AC1, ORG-R20
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	old := w.mia.Username
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, old)
	w.moves(w.mia, "mia.new@people.example")
	_, link, err := w.main.SignUp(old, theirPassphrase, "2027-01", w.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	before := w.links()
	after := w.saves(ada, form, old)
	notSaid(t, "ORG-AC36", "saving while a sign-up waits", notices(after)+" "+w.settings(ada, form).reads(), "gets no emails yet", "We sent a link")
	if n := w.links() - before; n != 0 {
		t.Errorf("ORG-AC36 while a sign-up waits %d links ask an address of the organization, want none", n)
	}
	w.message(form, "zz-waits.")
	if n := w.told("zz-waits."); n != 1 {
		t.Errorf("ORG-AC36 while a sign-up waits the address has %d emails of a message, want one", n)
	}

	if _, err := w.main.Verify(link); err != nil {
		t.Fatal(err)
	}
	asSaid(t, "ORG-AC36", "the settings once the address is somebody else's", w.settings(ada, form).reads(), old+" gets no emails yet.")
	w.message(form, "zz-theirs.")
	if n := w.told("zz-theirs."); n != 0 {
		t.Errorf("ORG-AC36 the address is somebody else's now, and has %d emails of a message", n)
	}
}

// TestSavingAFormWaitsForNobody where no link is due, while another program writes to the main
// database.
func TestSavingAFormWaitsForNobody(t *testing.T) { // ORG-AC36, ORG-AC19
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.saves(ada, w.form(w.acme, "said"), stranger)
	w.saysYes(w.link(stranger, 1))
	const asked = "other@lind.example" // whose link is out
	w.saves(ada, w.form(w.acme, "asked"), asked)
	n := 0
	for what, to := range map[string]string{"a member's": w.mia.Username, "one that said yes": stranger, "one whose link is out": asked, "none": ""} {
		n++
		form := w.form(w.acme, fmt.Sprint("form-", n))
		at, fields := ada.fills(ada.at("/forms/"+form+"/edit"), "Save changes", typing{"Send an email to": to})
		w.settled()
		letGo := dbfail.HoldTurn(t, filepath.Join(w.dir, "service.db"))
		after := soonAnswered(t, "saving a form with the address "+what, func() answer { return ada.post(at, fields) })
		letGo()
		if says := notices(ada.lands(after)); !strings.Contains(says, "Saved.") || strings.Contains(says, "We sent a link to") {
			t.Errorf("ORG-AC36 saving a form with the address %s says %q, want that it is saved and nothing of a link", what, says)
		}
	}
}

// TestAnAddressNoLinkCanGoTo says so, and has no button.
func TestAnAddressNoLinkCanGoTo(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	const inFull = "No email can be sent to this address. Check that it is written in full."
	for id, part := range map[string]string{"zz-part.": "sales@lind", "zz-name.": "postmaster"} {
		w.namesOn(form, part) // from before, for nobody can type it today
		after := w.saves(ada, form, part)
		page := w.settings(ada, form)
		asSaid(t, "ORG-AC36", "the settings with "+part, page.reads(), inFull)
		notSaid(t, "ORG-AC36", part, notices(after)+" "+page.reads(), "We sent a link", "gets no emails yet")
		if strings.Contains(page.body, `form="send-link"`) {
			t.Errorf("ORG-AC36 there is a button for a link that can't go to %s", part)
		}
		w.message(form, id)
		if n := w.told(id); n != 0 {
			t.Errorf("ORG-AC36 %s has %d emails of a message", part, n)
		}
	}
	w.saves(ada, form, w.mia.Username)
	notSaid(t, "ORG-AC36", "the settings with a member's address", w.settings(ada, form).reads(), "No email can be sent")
}

// TestAYesAfterLeavingIsKeptByARestore: whoever left and then said yes stays on the forms, and
// whoever left alone is taken off them.
func TestAYesAfterLeavingIsKeptByARestore(t *testing.T) { // ORG-AC36, ORG-AC31, ORG-D15
	t.Parallel()
	w := newWritesTo(t)
	jon := w.jon
	w.joins(jon, w.acme, w.ada)
	ada := w.as(w.ada, w.acme)
	said, left := w.form(w.acme, "said"), w.form(w.acme, "left")
	for _, who := range []string{w.mia.ID, jon.ID} {
		ada.sendsTo("/members/"+who+"/remove", nil)
	}
	w.settled()
	w.saves(ada, said, w.mia.Username)
	w.saysYes(w.link(w.mia.Username, 1))
	w.namesOn(left, jon.Username) // as a copy from before he left has it
	p, backups := w.beside()
	given := w.copies(p, backups)
	p.command(t, "org", "restore", w.acme, given)
	w.runs()

	if on := w.toldBy(w.acme); !strings.Contains(on, "Form said="+w.mia.Username) || strings.Contains(on, jon.Username) {
		t.Errorf("ORG-AC31 once it is put back the forms write to %q; want her who said yes after she left, and not him", on)
	}
	w.message(said, "zz-back.")
	if n := w.told("zz-back."); n != 1 {
		t.Errorf("ORG-AC36 once it is put back an address that said yes has %d emails of a message, want one", n)
	}
}
