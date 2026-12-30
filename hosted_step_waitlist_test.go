package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A step that puts the person of a message on a waitlist, on the service (T37 of phase 4; AC21,
// AC22, design E24, E25, and E15 and E16 of the plan): what is the same at an install is in
// step_waitlist_test.go. Every number of a plan is made up.

// joinsAcme is the service with a form j1 of Acme that puts people on the waitlist w1 and does no
// more. Two are on it, and the list confirms.
type joinsAcme struct {
	*hosted
	box *postbox.Box
	n   int
}

const lena = "lena@example.org"

func newJoinsAcme(t *testing.T, messages int, more ...func(*hostedDeps)) *joinsAcme {
	t.Helper()
	f := &joinsAcme{}
	f.hosted, f.box, _ = goesOut(t, messages, more...)
	f.letterIsOver()
	f.spring("p1@example.org", "p2@example.org")
	f.addsForm(f.acme, store.Form{ID: "j1", Name: "Quotes"})
	f.in(f.acme, func(s *store.Store) { ofSteps(t, s, "j1", "waitlist w1") })
	return f
}

// asks has somebody write to j1 as "Lena", and waits until all that this begins is over.
func (f *joinsAcme) asks(email string) (id string) {
	f.t.Helper()
	f.n++
	thanked(f.t, "a message", writes(f.t, f.hosted, 300+f.n, "/f/j1", chrome, url.Values{"name": {"Lena"}, "email": {email}, "message": {"Is there a place left?"}}.Encode()))
	f.settled()
	return f.ofAcme("SELECT id FROM submissions WHERE form_id = 'j1' ORDER BY rowid DESC LIMIT 1")
}

func (f *joinsAcme) ofAcme(query string, args ...any) (is string) {
	f.t.Helper()
	f.in(f.acme, func(s *store.Store) { is = value(f.t, s.DB(), query, args...) })
	return is
}

// hasOn fails unless these are behind the two who were on a list first, or on another one alone.
func (f *joinsAcme) hasOn(item, list string, want ...string) {
	f.t.Helper()
	var all []string
	f.in(f.acme, func(s *store.Store) { all = peopleOf(f.t, s, list) })
	if list == "w1" {
		all = all[min(2, len(all)):]
	}
	if !slices.Equal(all, want) {
		f.t.Errorf("%s on %s there are %q, want %q", item, list, all, want)
	}
}

// reads fails unless the nth line of a message is of one that is done, with these words, and says
// nothing of a plan, of a server or of an address.
func (f *joinsAcme) reads(item, id string, n, of int, words string) {
	f.t.Helper()
	ada := f.as(f.ada, f.acme)
	one := happenedOn(mainOf(must(f.t, ada.get(ada.root+"/admin/forms/j1/submissions/"+id), http.StatusOK))).lineOf(f.t, item, n, of)
	if !one.done || one.again != nil || !strings.Contains(one.words, words) || strings.Contains(one.words, unconfirmed) != strings.Contains(words, unconfirmed) {
		f.t.Errorf("%s the line reads %q (done: %v, \"Try again\": %v), want %q", item, one.words, one.done, one.again != nil, words)
	}
}

func withoutOne(n int) string { return numberOn(n) + ", " + unconfirmed }

// TestAPersonJoinsWithoutAConfirmationWhereThePlanHasNone: it has no emails, or those of the month
// are used up. None comes later, when there are emails again.
func TestAPersonJoinsWithoutAConfirmationWhereThePlanHasNone(t *testing.T) { // ACT-AC21, PAY design E15
	t.Parallel()
	for what, none := range map[string]func(f *joinsAcme){
		"the plan has none": func(f *joinsAcme) { f.allows(plan.Change{Emails: number(0)}) },
		"they are used up":  func(f *joinsAcme) { f.emailsLeft(0) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newJoinsAcme(t, 100)
			none(f)
			id := f.asks(lena)
			f.hasOn("ACT-AC21", "w1", "3 "+lena+" Lena")
			f.reads("ACT-AC21", id, 1, 1, withoutOne(3))

			f.allows(plan.Change{Emails: number(1000)})
			f.behind.LookAtChanges(context.Background())
			for range 2 {
				f.later(25 * time.Hour)
				f.behind.SendMail(context.Background())
				f.behind.Round(context.Background())
				f.settled()
			}
			if n := len(lettersTo(f.box, lena)); n != 0 {
				t.Errorf("ACT-AC21 once there are emails again she gets %d confirmations, want none", n)
			}
			f.reads("ACT-AC21 two days later", id, 1, 1, withoutOne(3))
			// The next one has theirs, and is counted.
			f.asks("next@example.org")
			if n := len(lettersTo(f.box, "next@example.org")); n != 1 {
				t.Errorf("ACT-AC21 whoever comes then gets %d confirmations, want one", n)
			}
		})
	}
}

// TestAnAddressGetsItsConfirmationsOfTheDayAndNoMore, however many lists a step puts it on: somebody
// else may have typed it. It is on all of them.
func TestAnAddressGetsItsConfirmationsOfTheDayAndNoMore(t *testing.T) { // ACT-AC21, ORG design E16
	t.Parallel()
	f := newJoinsAcme(t, 100)
	f.staysInMonth(2 * 24 * time.Hour)
	for n := range welcomesOfOne {
		list := fmt.Sprint("more", n)
		f.addsWaitlist(f.acme, store.Waitlist{ID: list, Name: "Autumn", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
		f.in(f.acme, func(s *store.Store) { ofSteps(t, s, "j1", "waitlist "+list) })
	}
	used, err := f.main.EmailsUsed(f.acme)
	if err != nil {
		t.Fatal(err)
	}
	id := f.asks(lena)
	f.hasOn("ACT-AC21", "w1", "3 "+lena+" Lena")
	f.reads("ACT-AC21 the first", id, 1, 1+welcomesOfOne, numberOn(3))
	for n := range welcomesOfOne {
		f.hasOn("ACT-AC21", fmt.Sprint("more", n), "1 "+lena+" Lena")
		want := numberOn(1)
		if n == welcomesOfOne-1 {
			want = withoutOne(1)
		}
		f.reads(fmt.Sprintf("E16 number %d", n+2), id, n+2, 1+welcomesOfOne, want)
	}
	f.later(25 * time.Hour)
	f.behind.SendMail(context.Background())
	f.behind.Round(context.Background())
	f.settled()
	if n := len(lettersTo(f.box, lena)); n != welcomesOfOne {
		t.Errorf("E16 a day later she has %d confirmations, want the %d of the first day", n, welcomesOfOne)
	}
	f.emailsUsed("PAY-R17 the emails that went out", used+welcomesOfOne)
}

// TestAStepTakesNothingOfTheMonth: with the last message of the month its person is on the list at
// once, and the month's number stays as the message left it. One that waits puts nobody on it until
// it is let in.
func TestAStepTakesNothingOfTheMonth(t *testing.T) { // ACT-AC21, E25, E1
	t.Parallel()
	f := newJoinsAcme(t, 1)
	id := f.asks(lena)
	f.hasOn("E25", "w1", "3 "+lena+" Lena")
	if waits := f.ofAcme("SELECT waits_until FROM waitlist_entries WHERE email = ?", lena); waits != "" {
		t.Errorf("E25 she waits until %s, and her message was let in", waits)
	}
	f.reads("E25", id, 1, 1, numberOn(3))
	f.counts("E25 after a message whose step put somebody on a list", f.acme, service.Tally{Accepted: 1})

	late := f.asks("late@example.org")
	if n := f.ofAcme("SELECT is_held FROM submissions WHERE id = ?", late); n != "2" {
		t.Fatalf("the message after it has is_held %s, want that it waits", n)
	}
	f.hasOn("E1 while the next message waits,", "w1", "3 "+lena+" Lena")
	if n := len(lettersTo(f.box, "late@example.org")); n != 0 {
		t.Errorf("E1 of a message that waits %d confirmations went out", n)
	}

	f.allows(plan.Change{Messages: number(5)})
	f.behind.LookAtChanges(context.Background())
	mailTo(t, f.box, "late@example.org", 1).Says(t, "Thank you.")
	f.settled()
	f.hasOn("E1 once it was let in,", "w1", "3 "+lena+" Lena", "4 late@example.org Lena")
	f.reads("E1 once it was let in,", late, 1, 1, numberOn(4))
	f.counts("E25 after both", f.acme, service.Tally{Accepted: 2})
}

// waitForRoom has two sign up over the month's limit, she as the second, so that number 3 is taken. Then a
// held message of hers, in capitals, is given back: it is the one message there is room for, and its step
// adds her.
func (f *joinsAcme) waitForRoom() {
	f.t.Helper()
	for n, who := range []string{"other@example.org", lena} {
		thanked(f.t, "a sign-up", writes(f.t, f.hosted, n+1, "/w/w1", chrome, "email="+who+"&name=Hers"))
	}
	f.settled()
	if n := f.ofAcme("SELECT count(*) FROM waitlist_entries WHERE waits_until <> ''"); n != "2" {
		f.t.Fatalf("%s sign-ups wait, want both", n)
	}
	f.in(f.acme, func(s *store.Store) {
		held(f.t, s, "j1", "hers", time.Minute, map[string]string{"name": "Lena", "email": "LENA@example.org", "message": "look"})
	})
	f.except(f.acme, plan.Change{Messages: number(1)})
	ada := f.as(f.ada, f.acme)
	ada.lands(ada.post(ada.root+"/admin/quarantine/hers/restore", nil))
	f.settled()
	if is := f.ofAcme("SELECT is_held FROM submissions WHERE id = 'hers'"); is != "0" {
		f.t.Fatalf("her message has is_held %s, want it in the inbox", is)
	}
}

// TestWhoWaitsForRoomIsOnTheListByTheirMessage: their own sign-up came over the month's limit, and then a
// message of theirs is counted whose step puts them on that list. They are on it from then on, with the
// place that they had and with their confirmation, and take nothing more of the month. Else they were told
// nothing, and were deleted a month later as one who waits.
func TestWhoWaitsForRoomIsOnTheListByTheirMessage(t *testing.T) { // ACT-AC22, ACT-AC21, E12, E25
	t.Parallel()
	f := newJoinsAcme(t, 0)
	f.waitForRoom()
	f.hasOn("ACT-AC22", "w1", "4 "+lena+" Hers")
	f.reads("ACT-AC22", "hers", 1, 1, numberOn(4))
	if who := f.ofAcme("SELECT group_concat(email) FROM waitlist_entries WHERE waits_until <> ''"); who != "other@example.org" {
		t.Errorf("ACT-AC22 there wait %s, want the other one alone", who)
	}
	has := func(when string, letters int) {
		t.Helper()
		if n := len(lettersTo(f.box, lena)) + len(lettersTo(f.box, "LENA@example.org")); n != letters {
			t.Errorf("ACT-AC21 %s she has %d confirmations, want %d", when, n, letters)
		}
	}
	has("on the list by her message", 1)
	f.counts("E25 her message alone", f.acme, service.Tally{Accepted: 1})

	// With more room the other one comes in and is counted, and nothing more of her is.
	f.except(f.acme, plan.Change{Messages: number(5)})
	f.behind.LookAtChanges(context.Background())
	mailTo(t, f.box, "other@example.org", 1)
	f.settled()
	has("once the other one was let in", 1)
	f.counts("E25 once the other one was let in", f.acme, service.Tally{Accepted: 2})
	f.later(62 * 24 * time.Hour)
	for range 2 {
		f.behind.Round(context.Background())
		f.behind.SendMail(context.Background())
		f.settled()
	}
	f.hasOn("ACT-AC22 two months later", "w1", "3 other@example.org Hers", "4 "+lena+" Hers")
	has("two months later", 1)
}

// TestWhoWaitedIsConfirmedThoughTheStepBrokeOff between putting them on the list and the email: the next
// try finds them on it, and they still have had no email.
func TestWhoWaitedIsConfirmedThoughTheStepBrokeOff(t *testing.T) { // ACT-AC22, ACT-AC21, E4, E5
	t.Parallel()
	f := newJoinsAcme(t, 0)
	// The link to leave that stands in the email can't be made.
	f.in(f.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("CREATE TRIGGER zz_full BEFORE UPDATE OF leave_key ON waitlist_entries WHEN new.email LIKE 'lena@%' BEGIN SELECT RAISE(ABORT, 'zz-disk'); END"); err != nil {
			t.Fatal(err)
		}
	})
	f.waitForRoom()
	f.hasOn("ACT-AC22 after the first try", "w1", "4 "+lena+" Hers")
	if n := len(lettersTo(f.box, lena)); n != 0 {
		t.Fatalf("she has %d emails without a link to leave", n)
	}
	f.in(f.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("DROP TRIGGER zz_full"); err != nil {
			t.Fatal(err)
		}
	})
	for range 3 {
		f.later(11 * time.Minute)
		f.behind.SendMail(context.Background())
		f.settled()
	}
	if n := len(lettersTo(f.box, lena)); n != 1 {
		t.Errorf("ACT-AC21 after the next tries she has %d confirmations, want one", n)
	}
	f.reads("ACT-AC22 after the next tries", "hers", 1, 1, numberOn(4))
	f.counts("E25", f.acme, service.Tally{Accepted: 1})
}

// TestAConfirmationOfAStepGoesLaterWithNobodyThere: it was refused for now, and the service tries
// again by itself. It is hers once, with the number that she had.
func TestAConfirmationOfAStepGoesLaterWithNobodyThere(t *testing.T) { // ACT-AC21, E4
	t.Parallel()
	var busy atomic.Bool
	box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string {
		if busy.Load() {
			return "451 zz-later"
		}
		return ""
	}})
	f := newJoinsAcme(t, 100, func(d *hostedDeps) { d.sendsTo(box) })
	busy.Store(true)
	id := f.asks(lena)
	f.hasOn("ACT-AC21 after the first try", "w1", "3 "+lena+" Lena")
	if is := f.ofAcme("SELECT state || ' ' || tries FROM runs WHERE submission_id = ?", id); is != "waits 1" {
		t.Errorf("E4 after the first try the step is %q, want that it waits for the next", is)
	}
	busy.Store(false)
	f.asks("next@example.org")
	f.later(2 * time.Minute)
	f.behind.SendMail(context.Background())
	if err := support.Until("the step to be done", func() (bool, string, error) {
		is := f.ofAcme("SELECT state || ' ' || tries FROM runs WHERE submission_id = ?", id)
		return is == "done 2", is, nil
	}); err != nil {
		t.Errorf("E4 %v", err)
	}
	f.settled()
	f.hasOn("ACT-AC21 after the second", "w1", "3 "+lena+" Lena", "4 next@example.org Lena")
	f.reads("ACT-AC21 after the second", id, 1, 1, numberOn(3))
	if all := lettersTo(box, lena); len(all) != 1 {
		t.Errorf("ACT-AC21 she has %d confirmations, want one", len(all))
	} else {
		all[0].Open(t).WayOut(t, f.site) // also of one that went with nobody at a page
	}
}

// TestAStepReachesNoWaitlistOfAnother organization, whatever its target says: to Acme there is none.
func TestAStepReachesNoWaitlistOfAnother(t *testing.T) { // ACT-R11, ORG-AC9
	t.Parallel()
	f := newJoinsAcme(t, 100)
	f.addsWaitlist(f.hosted.box, store.Waitlist{ID: "theirs", Name: "zz-theirs", ConfirmSubject: "zz-theirs", ConfirmBody: "zz-theirs"})
	f.in(f.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE steps SET target = 'theirs' WHERE form_id = 'j1'"); err != nil {
			t.Fatal(err)
		}
	})
	id := f.asks(lena)
	if is := f.ofAcme("SELECT state || ' ' || tries FROM runs WHERE submission_id = ?", id); is != "failed 1" {
		t.Errorf("ACT-R11 a step whose list is another organization's is %q, want that it failed at once", is)
	}
	f.in(f.hosted.box, func(s *store.Store) {
		if all := peopleOf(t, s, "theirs"); len(all) != 0 {
			t.Errorf("ORG-AC9 on the other organization's list there are %q", all)
		}
	})
	if n := len(lettersTo(f.box, lena)); n != 0 {
		t.Errorf("ORG-AC9 she gets %d confirmations of a list of theirs", n)
	}
	ada := f.as(f.ada, f.acme)
	for _, path := range []string{"/forms/j1/submissions/" + id, "/forms/j1/after", "/forms/j1/after/" + f.ofAcme("SELECT id FROM steps WHERE form_id = 'j1'")} {
		if page := ada.at(path); strings.Contains(page.body, "zz-theirs") {
			t.Errorf("ORG-AC9 %s names the other organization's list", page.path)
		}
	}
}

// TestWhomAnOwnerRemovedStaysOffOnTheService: they are taken off by the button between two tries of the
// step, or after it was left out, and it comes back by itself, in the night, or by "Not spam". A new
// message adds them. Every state of a step is in step_waitlist_stays_off_test.go.
func TestWhomAnOwnerRemovedStaysOffOnTheService(t *testing.T) { // ACT-AC21, ACT-AC22, E4, E10
	t.Parallel()
	night := func(f *joinsAcme) { f.later(25 * time.Hour); f.behind.Round(context.Background()) }
	marks := func(f *joinsAcme, id string) {
		f.in(f.acme, func(s *store.Store) { isMarkedAsSpam(f.t, s, id) })
	}
	gives := func(f *joinsAcme, id string) {
		ada := f.as(f.ada, f.acme)
		must(f.t, ada.post(ada.root+"/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
	}
	for how, tc := range map[string]struct {
		before, after func(f *joinsAcme, id string)
	}{
		"its next try": {after: func(f *joinsAcme, _ string) {
			f.later(2 * time.Minute)
			f.behind.SendMail(context.Background())
		}},
		"the night":    {after: func(f *joinsAcme, _ string) { night(f) }},
		"\"Not spam\"": {before: marks, after: gives},
		"\"Not spam\" of one that was marked since": {after: func(f *joinsAcme, id string) { marks(f, id); gives(f, id) }},
		"a crash, and then the night": {before: func(f *joinsAcme, id string) {
			f.in(f.acme, func(s *store.Store) {
				until := f.now().UTC().Add(store.ClaimedFor).Format("2006-01-02 15:04:05")
				if _, err := s.DB().Exec("UPDATE runs SET said = '', not_before = '', claimed_until = ? WHERE submission_id = ?", until, id); err != nil {
					f.t.Fatal(err)
				}
			})
		}, after: func(f *joinsAcme, _ string) { night(f) }},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			var busy atomic.Bool
			box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string {
				if busy.Load() {
					return "451 zz-later"
				}
				return ""
			}})
			f := newJoinsAcme(t, 100, func(d *hostedDeps) { d.sendsTo(box) })
			busy.Store(true)
			id := f.asks(lena)
			f.hasOn("ACT-AC21 after the first try", "w1", "3 "+lena+" Lena")
			busy.Store(false)
			if tc.before != nil {
				tc.before(f, id)
			}
			ada := f.as(f.ada, f.acme)
			hers := f.ofAcme("SELECT id FROM waitlist_entries WHERE email = ?", lena)
			must(t, ada.post(ada.root+"/admin/waitlists/w1/entries/"+hers+"/delete", nil), http.StatusFound)
			tc.after(f, id)
			f.settled()
			for range 2 { // whatever is left to be done
				f.later(time.Hour)
				f.behind.SendMail(context.Background())
				f.settled()
			}

			f.hasOn("ACT-AC22", "w1")
			if n := len(lettersTo(box, lena)); n != 0 {
				t.Errorf("ACT-AC22 whom the owner removed gets %d confirmations, want none", n)
			}
			line := happenedOn(mainOf(must(t, ada.get(ada.root+"/admin/forms/j1/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-AC22", 1, 1)
			if line.done || !strings.Contains(line.words, ownerRemoved) {
				t.Errorf("ACT-AC22 the line reads %q (done: %v), want %q", line.words, line.done, ownerRemoved)
			}
			f.asks(lena)
			f.hasOn("ACT-AC22 after a new message", "w1", "3 "+lena+" Lena")
			if n := len(lettersTo(box, lena)); n != 1 {
				t.Errorf("ACT-AC22 after a new message she has %d confirmations, want one", n)
			}
		})
	}
}
