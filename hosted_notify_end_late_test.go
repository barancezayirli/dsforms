package main

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// noWhenCounted has the address say no at the last moment before an email to it is handed over: with
// the write that counts the email, which waits its turn behind other writes, and so behind a no. Not with
// an email of the other organization: whose comes first is chance.
func (w *writesTo) noWhenCounted(address string) {
	w.t.Helper()
	dbfail.WhenCounted(w.t, w.main.DB(), fmt.Sprintf(`UPDATE notice_addresses SET said_no = '2027-01-01 00:00:00', said_yes = NULL, link_hash = NULL, until = NULL, sent_hash = NULL
		WHERE email = '%s' AND organization_id = '%s' AND NEW.organization_id = organization_id`, address, w.acme))
}

// TestNoEmailGoesAfterTheNoWasAnswered, in whichever way it goes out: whoever pressed the button has read
// "You get no more emails". One that was counted by then is left out as after any no, and not counted.
func TestNoEmailGoesAfterTheNoWasAnswered(t *testing.T) { // ACT-R22, ACT-AC47, E41
	t.Parallel()
	const word = "zz-late."
	// before is all until the address is to say no, and then sends the email.
	for way, tc := range map[string]struct {
		before, then func(w *writesTo, ada *visitor, says func(string))
	}{
		"a message comes": {func(*writesTo, *visitor, func(string)) {}, func(w *writesTo, _ *visitor, _ func(string)) { w.message("f1", word) }},
		"\"Not spam\"": {func(w *writesTo, _ *visitor, _ func(string)) {
			thanked(w.t, "a message that looks like spam", writes(w.t, w.hosted, 90, "/f/f1", chrome, spam+word))
			w.settled()
			if got := w.fate(w.acme, word); got != (fate{Held: 1}) {
				w.t.Fatalf("a message that looks like spam is %+v, want it held", got)
			}
		}, func(w *writesTo, ada *visitor, _ func(string)) {
			ada.lands(ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {w.idOf(word)}}))
		}},
		"one that waits": {func(w *writesTo, _ *visitor, _ func(string)) {
			w.renames("notice_addresses", "away")
			w.message("f1", word)
			w.renames("away", "notice_addresses")
		}, func(w *writesTo, _ *visitor, _ func(string)) { w.later(time.Hour); w.runs() }},
		"one that is tried again": {func(w *writesTo, _ *visitor, says func(string)) {
			says("451 later")
			w.message("f1", word)
			says("")
		}, func(w *writesTo, _ *visitor, _ func(string)) { w.later(24 * time.Hour); w.runs() }},
		"\"Try again\"": {func(w *writesTo, _ *visitor, says func(string)) {
			says("550 no")
			w.message("f1", word)
			says("")
		}, func(w *writesTo, ada *visitor, _ func(string)) {
			f := &tellsAcme{hosted: w.hosted, mails: w.mails}
			again := f.opens(ada, w.idOf(word)).lineOf(w.t, "ACT-R22", 1, 1).again
			if again == nil {
				w.t.Fatal("an email that failed has no \"Try again\", so this tests nothing")
			}
			ada.lands(ada.post(again.action, again.values))
		}},
	} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			w, says := answersMail(t)
			w.t = t
			ada := w.as(w.ada, w.acme)
			w.agreed(ada, stranger, "f1") // by the clock of the computer, as is when a message came
			w.staysInMonth(2 * 24 * time.Hour)
			tc.before(w, ada, says)
			w.settled()
			used, err := w.main.EmailsUsed(w.acme)
			if err != nil {
				t.Fatal(err)
			}
			had := w.to(stranger)
			w.noWhenCounted(stranger)
			tc.then(w, ada, says)
			w.settled()
			if !w.saysNo(w.acme, stranger) {
				t.Fatal("no email was counted, so nobody said no and this tests nothing")
			}
			if n := w.to(stranger) - had; n != 0 {
				t.Errorf("ACT-AC47 after the no was answered %d emails went, want none", n)
			}
			f := &tellsAcme{hosted: w.hosted, mails: w.mails}
			if is := f.ofAcme("SELECT state || ' ' || why FROM runs WHERE submission_id = ?", w.idOf(word)); is != "left_out said_no" {
				t.Errorf("ACT-R22 its step is %q, want it left out for the no", is)
			}
			w.emailsUsed("ACT-R22 after an email that was left out", used)
		})
	}

	t.Run("a test", func(t *testing.T) {
		t.Parallel()
		w := newWritesTo(t)
		ada := w.as(w.ada, w.acme)
		w.agreed(ada, stranger, "tests")
		page := ada.opensStep("tests", 1)
		used, err := w.main.EmailsUsed(w.acme)
		if err != nil {
			t.Fatal(err)
		}
		had := w.to(stranger)
		w.noWhenCounted(stranger)
		after := plainly(must(t, ada.lands(ada.press(page, sendATest, nil)), http.StatusOK))
		w.settled()
		if !w.saysNo(w.acme, stranger) {
			t.Fatal("no email was counted, so nobody said no and this tests nothing")
		}
		if n := w.to(stranger) - had; n != 0 {
			t.Errorf("ACT-AC47 after the no was answered %d tests went, want none", n)
		}
		asSaid(t, "ACT-R22", "a test that the no came before", after.reads(), "This address said no to these emails, so it gets no test.")
		w.emailsUsed("ACT-R22 after a test that was left out", used)
	})
}
