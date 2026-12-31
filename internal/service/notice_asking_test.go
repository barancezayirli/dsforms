package service_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How often an address that said no is asked again (T73 of phase 6; ready-to-launch.md R19 and AC18,
// design E41 of phase 4): once in 24 hours, counted from the last link that was sent since, and after
// three without a yes no more. With the driver of notice_ending_test.go.

// presses asks an address by the button: a link goes, and is sent, or none is made for the no, and
// none of the emails of the day is taken.
func (w *world) presses(when, id, address string, goes bool) (link service.NoticeLink) {
	w.t.Helper()
	taken := 0
	link, err := w.NewNoticeLink(id, address, w.now.Add(7*day), true, func() (func(), bool) { taken++; return func() {}, true })
	switch {
	case goes && (err != nil || taken != 1):
		w.t.Fatalf("LCH-R19 %s the button makes no link for %s: %v, with %d emails taken", when, address, err, taken)
	case goes:
		w.must(link.Sent())
	case !errors.Is(err, service.ErrNotAskedNow) || link.Secret != "" || taken != 0:
		w.t.Errorf("LCH-R19 %s the button answers for %s with a link: %v, %v and %d emails taken; want none, ErrNotAskedNow", when, address, link.Secret != "", err, taken)
	}
	return link
}

// byItself fails if a save of a form makes a link.
func (w *world) byItself(when, id, address string) {
	w.t.Helper()
	if link, err := w.NewNoticeLink(id, address, w.now.Add(7*day), false, oneMore); !errors.Is(err, service.ErrNoLinkDue) || link.Secret != "" {
		w.t.Errorf("LCH-R19 %s a save makes a link for %s: %v, want that none is due", when, address, err)
	}
}

// mayAsk fails unless an address may be asked again then, where zero is now, or never. The question for
// many addresses says the same.
func (w *world) mayAsk(when, id, address string, again time.Time, never bool) {
	w.t.Helper()
	one, err := w.NoticeAddress(id, address)
	w.must(err)
	all, err := w.NoticeAddresses(id, []string{address})
	w.must(err)
	for how, a := range map[string]service.NoticeAddress{"alone": one, "among others": all[address]} {
		if !a.AskAgain.Equal(again) || a.NeverAgain != never {
			w.t.Errorf("LCH-R19 %s %s, read %s, may be asked again at %v, never: %v; want %v, never: %v", when, address, how, a.AskAgain, a.NeverAgain, again, never)
		}
	}
}

// itsThree asks an address three times, a day apart, and then not a fourth time.
func (w *world) itsThree(when, id, address string) {
	w.t.Helper()
	for n := range 3 {
		w.mayAsk(fmt.Sprintf("%s, before link %d", when, n+1), id, address, time.Time{}, false)
		w.presses(fmt.Sprintf("%s, link %d", when, n+1), id, address, true)
		w.now = w.now.Add(day)
	}
	w.mayAsk(when+", after three links", id, address, time.Time{}, true)
	w.presses(when+", after three links", id, address, false)
}

func TestAfterANoAnAddressIsAskedOnceInADay(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	w.saysNo(w.endsAt(id, sales))
	w.mayAsk("right after the no", id, sales, time.Time{}, false)
	first := w.now
	second := first.Add(30 * time.Hour)
	for _, at := range []struct {
		since time.Duration // the first link
		goes  bool
		again time.Time // before the press
	}{
		{0, true, time.Time{}},
		{time.Hour, false, first.Add(day)},
		{day - time.Minute, false, first.Add(day)},
		{day - time.Second, false, first.Add(day)},
		{30 * time.Hour, true, time.Time{}},
		{2 * day, false, second.Add(day)}, // two days after the first, and less than one after the last
		{30*time.Hour + day - time.Second, false, second.Add(day)},
		{30*time.Hour + day, true, time.Time{}},
	} {
		w.now = first.Add(at.since)
		when := fmt.Sprintf("%v after the first link", at.since)
		w.mayAsk(when, id, sales, at.again, false)
		w.byItself(when, id, sales)
		w.presses(when, id, sales, at.goes)
	}
}

// TestAfterThreeLinksAnAddressIsAskedNoMore, however long ago the last one was and however often the
// program is started. The yes of the last link still counts.
func TestAfterThreeLinksAnAddressIsAskedNoMore(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	w.saysNo(w.endsAt(id, sales))
	var last service.NoticeLink
	for n := range 3 {
		w.now = w.now.Add(day)
		last = w.presses(fmt.Sprintf("link %d", n+1), id, sales, true)
	}
	asked := w.now
	for _, since := range []time.Duration{0, day, 6 * day, 8 * day, 366 * day, 3660 * day} {
		w.now = asked.Add(since)
		when := fmt.Sprintf("%v after the third link", since)
		w.mayAsk(when, id, sales, time.Time{}, true)
		w.presses(when, id, sales, false)
		w.byItself(when, id, sales)
	}
	w.must(w.Close())
	w.Main = w.opened()
	w.mayAsk("after the next start", id, sales, time.Time{}, true)
	w.presses("after the next start", id, sales, false)

	w.now = asked.Add(6 * day)
	w.must(third(w.SayYes(last.Secret)))
	w.hasSaid("after a yes by the third link", id, sales, false, true)
}

// TestWhichLinkAfterANoCounts: one that was sent and one that may have been, and none that surely was not
// or that was never made. What did not count leaves the address as it was.
func TestWhichLinkAfterANoCounts(t *testing.T) { // LCH-R19
	t.Parallel()
	made := func(w *world, id string) service.NoticeLink {
		link, err := w.NewNoticeLink(id, sales, w.now.Add(7*day), true, oneMore)
		w.must(err)
		return link
	}
	for what, tc := range map[string]struct {
		tries  func(w *world, id, key string)
		counts bool
	}{
		"that was sent": {func(w *world, id, _ string) { w.must(made(w, id).Sent()) }, true},
		// The program ended before it could say what became of it.
		"that may have been sent": {func(w *world, id, _ string) { made(w, id) }, true},
		"that surely was not sent": {func(w *world, id, _ string) {
			for range 4 {
				w.must(made(w, id).Undo())
			}
		}, false},
		"that surely was not sent, with another no meanwhile": {func(w *world, id, key string) {
			link := made(w, id)
			w.saysNo(key)
			w.must(link.Undo())
			if a, err := w.NoticeAddress(id, sales); err != nil || a.LinkOut {
				w.t.Errorf("ACT-R22 taking back a link brings back the one that the no had ended: %+v, %v", a, err)
			}
		}, false},
		"for which none of the emails of the day was left": {func(w *world, id, _ string) {
			_, err := w.NewNoticeLink(id, sales, w.now.Add(7*day), true, func() (func(), bool) { return nil, false })
			is(w.t.(*testing.T), "LCH-R19 with no email left for the day the button", err, service.ErrNoMoreLinks)
		}, false},
	} {
		for before := range 3 {
			t.Run(fmt.Sprintf("one %s, after %d", what, before), func(t *testing.T) {
				t.Parallel()
				w, id, _ := ofLind(t, sales)
				key := w.endsAt(id, sales)
				w.saysNo(key)
				for range before {
					w.presses("a link before it", id, sales, true)
					w.now = w.now.Add(day)
				}
				tc.tries(w, id, key)
				had := before
				if tc.counts {
					had++
				}
				switch {
				case !tc.counts:
					w.mayAsk("after it", id, sales, time.Time{}, false)
				case had == 3:
					w.mayAsk("after it", id, sales, time.Time{}, true)
				default:
					w.mayAsk("after it", id, sales, w.now.Add(day), false)
					w.now = w.now.Add(day)
				}
				for n := had; n < 3; n++ {
					w.presses(fmt.Sprintf("after it, link %d", n+1), id, sales, true)
					w.now = w.now.Add(day)
				}
				w.mayAsk("in the end", id, sales, time.Time{}, true)
				w.presses("in the end", id, sales, false)
			})
		}
	}
}

// TestTwoPressesAtOnceMakeOneLink, each from a program of its own, and count as one.
func TestTwoPressesAtOnceMakeOneLink(t *testing.T) { // LCH-R19
	t.Parallel()
	for before := range 3 {
		w, id, _ := ofLind(t, sales)
		w.saysNo(w.endsAt(id, sales))
		for range before {
			w.presses("a link before them", id, sales, true)
			w.now = w.now.Add(day)
		}
		var taken atomic.Int64
		press := func(m *service.Main) error {
			return second(m.NewNoticeLink(id, sales, noon.Add(30*day), true, func() (func(), bool) { taken.Add(1); return func() {}, true }))
		}
		oneOf(t, fmt.Sprintf("LCH-R19 of two presses at once, after %d links", before), w.atOnce(press, press), service.ErrNotAskedNow)
		if n := taken.Load(); n != 1 {
			t.Errorf("LCH-R19 two presses at once take %d emails of the day, want one", n)
		}
		if before == 2 {
			w.mayAsk("after two at once", id, sales, time.Time{}, true)
			continue
		}
		w.mayAsk("after two at once", id, sales, w.now.Add(day), false)
		for range 2 - before {
			w.now = w.now.Add(day)
			w.presses("the days after two at once", id, sales, true)
		}
		w.mayAsk("after those", id, sales, time.Time{}, true)
	}
}

// TestAYesSetsTheCountBack, after however many links, and a no after it has its own three.
func TestAYesSetsTheCountBack(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	for links := 1; links <= 3; links++ {
		w, id, _ := ofLind(t, sales)
		key := w.endsAt(id, sales)
		w.saysNo(key)
		var last service.NoticeLink
		for range links {
			w.now = w.now.Add(day)
			last = w.presses("a link before the yes", id, sales, true)
		}
		w.now = w.now.Add(time.Minute)
		w.must(third(w.SayYes(last.Secret)))
		w.mayAsk("after the yes", id, sales, time.Time{}, false)
		if _, err := w.NewNoticeLink(id, sales, w.now.Add(day), true, oneMore); !errors.Is(err, service.ErrNoLinkDue) {
			t.Errorf("LCH-R19 after the yes the button answers %v, want that no link is due", err)
		}
		w.now = w.now.Add(time.Minute)
		w.saysNo(key)
		w.itsThree(fmt.Sprintf("after a yes to link %d and another no", links), id, sales)
	}
}

// TestAnotherNoSetsNothingBack: neither the button of an old email, nor whoever has the address joining
// the organization and leaving it.
func TestAnotherNoSetsNothingBack(t *testing.T) { // LCH-R19, ACT-R22
	t.Parallel()
	w, id, ada := ofLind(t, "mia@x.example")
	mia := w.account("mia")
	key := w.endsAt(id, mia.Username)
	w.saysNo(key)
	w.presses("the first link", id, mia.Username, true)
	first := w.now
	w.now = w.now.Add(time.Hour)
	w.saysNo(key)
	w.mayAsk("after another no", id, mia.Username, first.Add(day), false)
	w.presses("after another no", id, mia.Username, false)

	w.now = first.Add(day)
	w.presses("the second link", id, mia.Username, true)
	then := w.now
	w.joins(id, ada, mia, service.Member)
	w.mayAsk("as a member", id, mia.Username, time.Time{}, false)
	w.must(w.RemoveMember(id, mia.ID, mia.ID))
	w.hasSaid("once its member left", id, mia.Username, true, false)
	w.mayAsk("once its member left", id, mia.Username, then.Add(day), false)
	w.presses("once its member left", id, mia.Username, false)
	w.now = then.Add(day)
	w.presses("the third link", id, mia.Username, true)
	w.saysNo(key)
	w.now = w.now.Add(day)
	w.mayAsk("after the third link and another no", id, mia.Username, time.Time{}, true)
	w.presses("after the third link and another no", id, mia.Username, false)
}

// TestAnAddressThatNeverSaidNoIsAskedAsBefore: nothing but its emails of the day holds it back, and what it
// was asked before its yes counts for no later no.
func TestAnAddressThatNeverSaidNoIsAskedAsBefore(t *testing.T) { // LCH-R19, ORG-AC36
	t.Parallel()
	w, id, _ := ofLind(t)
	var last service.NoticeLink
	for range 5 {
		last = w.presses("before any answer", id, sales, true)
		w.mayAsk("before any answer", id, sales, time.Time{}, false)
		w.now = w.now.Add(time.Minute)
	}
	w.must(third(w.SayYes(last.Secret)))
	w.saysNo(w.endsAt(id, sales))
	w.itsThree("after its first no", id, sales)
}

func TestEachOrganizationCountsForItself(t *testing.T) { // LCH-R19
	t.Parallel()
	w, id, _ := ofLind(t, sales, other)
	box := w.organization("Boxworks", w.account("ben"))
	w.saysYes(box, sales)
	for _, one := range []struct{ id, address string }{{id, sales}, {box, sales}, {id, other}} {
		w.saysNo(w.endsAt(one.id, one.address))
	}
	w.itsThree("in the one", id, sales)
	w.mayAsk("in the other", box, sales, time.Time{}, false)
	w.mayAsk("in the one, of another address", id, other, time.Time{}, false)
	w.itsThree("in the other", box, sales)
	w.itsThree("of the other address", id, other)
}

// TestANoFromBeforeTheUpdateCountsFromNone, also where a link was out, and may be asked at once.
func TestANoFromBeforeTheUpdateCountsFromNone(t *testing.T) { // LCH-R19
	t.Parallel()
	w := ofPhase2(t)
	db, err := support.Open(filepath.Join(w.dir, "service.db"))
	w.must(err)
	hash := access.LinkHash("made-up")
	for _, one := range []string{ // as the version before this one has the table
		"ALTER TABLE notice_addresses ADD COLUMN said_no DATETIME",
		"ALTER TABLE notice_addresses ADD COLUMN end_key TEXT",
		"INSERT INTO notice_addresses (organization_id, email, said_no) SELECT id, '" + sales + "', '2027-03-14 11:59:00' FROM organizations WHERE name = 'on both'",
		"INSERT INTO notice_addresses (organization_id, email, said_no, link_hash, sent_hash, until) SELECT id, '" + other + "', '2027-03-14 11:00:00', '" + hash + "', '" + hash +
			"', '2027-03-21 11:30:00' FROM organizations WHERE name = 'on both'",
	} {
		_, err := db.Exec(one)
		w.must(err)
	}
	w.must(db.Close())
	w.Main = w.opened()
	id := w.named("on both")
	if a, err := w.NoticeAddress(id, other); err != nil || !a.LinkOut || !a.SaidNo {
		t.Fatalf("after the update the address stands as %+v, %v, want its no and a link out", a, err)
	}
	for _, address := range []string{sales, other} {
		w.hasSaid("after the update", id, address, true, false)
		w.itsThree("after the update", id, address)
	}
}

// The spellings of one mailbox (sender.Mailbox): at Gmail neither a dot nor what stands behind a "+"
// makes another, and elsewhere what stands behind a "+" does not.
const (
	vic       = "vic.tim@gmail.com"
	vicTagged = "victim+news@gmail.com"
	vicOther  = "v.i.c.t.i.m@googlemail.com"
	salesJobs = "sales+jobs@lind.example"
	salesDot  = "sa.les@lind.example" // another address
)

// answered fails unless an address has a no and a yes as wanted, read alone and among others.
func (w *world) answered(when, id, address string, saidNo, yes bool) {
	w.t.Helper()
	one, err := w.NoticeAddress(id, address)
	w.must(err)
	all, err := w.NoticeAddresses(id, []string{"nobody@lind.example", address})
	w.must(err)
	for how, a := range map[string]service.NoticeAddress{"alone": one, "among others": all[address]} {
		if a.SaidNo != saidNo || a.SaidYes.IsZero() == yes || a.Gets(w.now.Add(time.Second)) != yes {
			w.t.Errorf("LCH-R19 %s %s, read %s, stands as %+v; want a no: %v, and a yes that brings its emails: %v", when, address, how, a, saidNo, yes)
		}
	}
}

// TestANoHoldsForTheWholeMailbox: whichever spelling a form writes to, a save sends nothing, and the button
// sends one link in 24 hours and three in all, over all of them together.
func TestANoHoldsForTheWholeMailbox(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	for name, box := range map[string][]string{"at Gmail": {vic, vicTagged, vicOther}, "elsewhere": {sales, salesJobs, "sales+a+b@lind.example"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id, _ := ofLind(t, box[0], salesDot)
			boxworks := w.organization("Boxworks", w.account("ben"))
			w.saysNo(w.endsAt(id, box[0]))
			every := func(when string, again time.Time, never bool) {
				t.Helper()
				for _, one := range box {
					w.answered(when, id, one, true, false)
					w.mayAsk(when, id, one, again, never)
					w.byItself(when, id, one)
				}
			}
			every("after the no", time.Time{}, false)
			// First one that no link has gone to.
			for n, asked := range []string{box[1], box[2], box[0]} {
				w.presses(fmt.Sprintf("link %d", n+1), id, asked, true)
				if n == 2 {
					break
				}
				again := w.now.Add(day)
				w.now = again.Add(-time.Second)
				when := fmt.Sprintf("a second before the day after link %d is over", n+1)
				every(when, again, false)
				for _, one := range box {
					w.presses(when, id, one, false)
				}
				w.now = again
				every(fmt.Sprintf("a day after link %d", n+1), time.Time{}, false)
			}
			for _, later := range []time.Duration{0, day, 400 * day} {
				w.now = w.now.Add(later)
				every("after three links", time.Time{}, true)
				for _, one := range box {
					w.presses("after three links", id, one, false)
				}
			}
			// A dot elsewhere is another address, and so is the box in another organization.
			w.answered("beside it", id, salesDot, false, true)
			w.presses("in another organization", boxworks, box[1], true)
			w.mayAsk("in another organization", boxworks, box[0], time.Time{}, false)
		})
	}
}

// TestAYesOfOneSpellingEndsTheNoOfTheMailbox, and brings the emails to that spelling alone.
func TestAYesOfOneSpellingEndsTheNoOfTheMailbox(t *testing.T) { // LCH-R19, LCH-AC18, ORG-AC36
	t.Parallel()
	w, id, _ := ofLind(t, vic, vicTagged)
	for _, one := range []string{vic, vicTagged} {
		w.saysNo(w.endsAt(id, one)) // both say it themselves
	}
	var last service.NoticeLink
	for range 3 {
		last = w.presses("before the yes", id, vicOther, true)
		w.now = w.now.Add(day)
	}
	w.must(third(w.SayYes(last.Secret)))
	w.now = w.now.Add(time.Minute)
	w.answered("after its yes", id, vicOther, false, true)
	for _, one := range []string{vic, vicTagged} {
		w.answered("after the yes of another spelling", id, one, false, false)
		w.mayAsk("after the yes of another spelling", id, one, time.Time{}, false)
		if _, err := w.NewNoticeLink(id, one, w.now.Add(day), false, oneMore); err != nil {
			t.Errorf("LCH-R19 after the yes of another spelling a save asks %s as one that never said no: %v", one, err)
		}
	}
	w.saysNo(w.endsAt(id, vicOther))
	w.itsThree("after another no", id, vicTagged)
	w.mayAsk("after the three of another spelling", id, vic, time.Time{}, true)
}

// TestAYesOutlivesTheNoOfAnotherSpelling, and its own no later gives the mailbox no three more.
func TestAYesOutlivesTheNoOfAnotherSpelling(t *testing.T) { // LCH-R19, ACT-R22
	t.Parallel()
	w, id, _ := ofLind(t, sales, salesJobs)
	w.now = w.now.Add(time.Minute)
	w.saysNo(w.endsAt(id, sales))
	w.answered("after the no of another spelling", id, salesJobs, false, true)
	w.mayAsk("after the no of another spelling", id, salesJobs, time.Time{}, false)
	if _, err := w.NewNoticeLink(id, salesJobs, w.now.Add(day), true, oneMore); !errors.Is(err, service.ErrNoLinkDue) {
		t.Errorf("LCH-R19 the button for a spelling that said yes answers %v, want that no link is due", err)
	}
	for range 2 {
		w.presses("before the second no", id, sales, true)
		w.now = w.now.Add(day)
	}
	w.saysNo(w.endsAt(id, salesJobs))
	for _, one := range []string{sales, salesJobs} {
		w.answered("after the second no", id, one, true, false)
	}
	w.presses("the third link of the mailbox", id, salesJobs, true)
	w.now = w.now.Add(day)
	for _, one := range []string{sales, salesJobs} {
		w.mayAsk("after the third link of the mailbox", id, one, time.Time{}, true)
		w.presses("after the third link of the mailbox", id, one, false)
	}
}

// TestALinkToOneSpellingThatWasNotSent gives its count back to the whole mailbox.
func TestALinkToOneSpellingThatWasNotSent(t *testing.T) { // LCH-R19
	t.Parallel()
	w, id, _ := ofLind(t, vic, vicTagged)
	for _, one := range []string{vic, vicTagged} {
		w.saysNo(w.endsAt(id, one))
	}
	for _, asked := range []string{vic, vicOther, vicTagged} {
		for range 2 {
			link, err := w.NewNoticeLink(id, asked, w.now.Add(7*day), true, oneMore)
			w.must(err)
			w.mayAsk("while it is on its way", id, vicTagged, w.now.Add(day), false)
			w.must(link.Undo())
		}
		for _, one := range []string{vic, vicTagged, vicOther} {
			w.mayAsk("after links that were not sent", id, one, time.Time{}, false)
		}
	}
	w.itsThree("after links that were not sent", id, vic)
	w.mayAsk("after three that were", id, vicOther, time.Time{}, true)
}

// TestTwoSpellingsAtOnceMakeOneLink, each asked from a program of its own.
func TestTwoSpellingsAtOnceMakeOneLink(t *testing.T) { // LCH-R19
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	w.saysNo(w.endsAt(id, sales))
	press := func(address string) func(m *service.Main) error {
		return func(m *service.Main) error {
			return second(m.NewNoticeLink(id, address, noon.Add(7*day), true, oneMore))
		}
	}
	oneOf(t, "LCH-R19 of presses for two spellings at once", w.atOnce(press(sales), press(salesJobs)), service.ErrNotAskedNow)
	w.mayAsk("after two at once", id, "sales+third@lind.example", w.now.Add(day), false)
}

// TestTheRowsOfAMailboxAreReadTogether where they differ, as a version before this one left them: the
// highest count and the latest moment of those with a no. One of a spelling without a no counts nothing.
func TestTheRowsOfAMailboxAreReadTogether(t *testing.T) { // LCH-R19
	t.Parallel()
	w, id, _ := ofLind(t, vic, vicTagged, vicOther)
	for _, one := range []string{vic, vicTagged} {
		w.saysNo(w.endsAt(id, one))
	}
	w.now = noon.Add(10 * day)
	for address, had := range map[string][2]any{vic: {2, "2027-03-20 12:00:00"}, vicTagged: {1, "2027-03-24 11:00:00"}, vicOther: {3, "2027-03-24 11:30:00"}} {
		_, err := w.DB().Exec("UPDATE notice_addresses SET asked_since_no = ?, asked_at = ? WHERE organization_id = ? AND email = ?", had[0], had[1], id, address)
		w.must(err)
	}
	asked := time.Date(2027, 3, 24, 11, 0, 0, 0, time.UTC)
	w.answered("with a count from before its yes", id, vicOther, false, true)
	for _, one := range []string{vic, vicTagged, "victim@gmail.com"} {
		w.mayAsk("with rows that differ", id, one, asked.Add(day), false)
		w.presses("with rows that differ", id, one, false)
	}
	w.now = asked.Add(day)
	w.presses("the third link", id, vicTagged, true)
	w.now = w.now.Add(day)
	for _, one := range []string{vic, vicTagged, "victim@gmail.com"} {
		w.mayAsk("after the third link", id, one, time.Time{}, true)
	}
}

// TestANoAfterACountFromBeforeAYesBeginsAnew: a version that knew nothing of the count noted the yes, and
// left it there.
func TestANoAfterACountFromBeforeAYesBeginsAnew(t *testing.T) { // LCH-R19
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	_, err := w.DB().Exec("UPDATE notice_addresses SET asked_since_no = 3, asked_at = ? WHERE organization_id = ? AND email = ?", "2027-03-14 11:59:00", id, sales)
	w.must(err)
	w.mayAsk("while its yes stands", id, sales, time.Time{}, false)
	key := w.endsAt(id, sales)
	w.saysNo(key)
	w.itsThree("after the no", id, sales)
	w.saysNo(key)
	w.mayAsk("after another no, which sets nothing back", id, sales, time.Time{}, true)
}

// TestAMomentThatLiesAheadHoldsNothingBack: the clock ran ahead as a link went, and was put right. The
// count holds all the same.
func TestAMomentThatLiesAheadHoldsNothingBack(t *testing.T) { // LCH-R19
	t.Parallel()
	for _, ahead := range []time.Duration{time.Second, time.Hour, 3650 * day} {
		w, id, _ := ofLind(t, sales)
		w.saysNo(w.endsAt(id, sales))
		right := w.now
		w.now = right.Add(ahead)
		w.presses("with a clock that is ahead", id, sales, true)
		w.mayAsk("in the same moment", id, sales, w.now.Add(day), false)
		w.now = right
		for _, one := range []string{sales, salesJobs} {
			w.mayAsk(fmt.Sprintf("with a clock put right by %v", ahead), id, one, time.Time{}, false)
		}
		w.presses("with a clock put right", id, salesJobs, true)
		w.mayAsk("after a link by the right clock", id, sales, right.Add(day), false)
		w.presses("after a link by the right clock", id, sales, false)

		w.now = right.Add(5000 * day)
		w.presses("the third link, with a clock that is ahead", id, sales, true)
		w.now = right.Add(2 * day)
		w.mayAsk("after three links, with a clock put right", id, sales, time.Time{}, true)
		w.presses("after three links, with a clock put right", id, sales, false)
	}
}

// TestTakingBackAnOlderLinkLeavesTheCountOfANewer, also where a yes and another no came in between. Its
// email was refused only then.
func TestTakingBackAnOlderLinkLeavesTheCountOfANewer(t *testing.T) { // LCH-R19
	t.Parallel()
	makes := func(w *world, id, address string) service.NoticeLink {
		link, err := w.NewNoticeLink(id, address, w.now.Add(7*day), true, oneMore)
		w.must(err)
		return link
	}
	for what, tc := range map[string]struct {
		before func(w *world, id, key string) (older service.NoticeLink) // and then the newer goes
		left   int                                                       // that may still go after both
	}{
		"with a day in between": {func(w *world, id, _ string) service.NoticeLink {
			older := makes(w, id, sales)
			w.now = w.now.Add(day)
			return older
		}, 1},
		"with a yes and a no in between": {func(w *world, id, key string) service.NoticeLink {
			older := makes(w, id, sales)
			w.now = w.now.Add(time.Hour)
			w.must(third(w.SayYes(older.Secret)))
			w.saysNo(key)
			return older
		}, 2},
		"with a yes and a no of another spelling in between": {func(w *world, id, _ string) service.NoticeLink {
			first := w.presses("the link that is said yes to", id, salesJobs, true)
			w.now = w.now.Add(day)
			older := makes(w, id, sales)
			w.must(third(w.SayYes(first.Secret)))
			w.now = w.now.Add(time.Hour)
			w.saysNo(w.endsAt(id, salesJobs))
			return older
		}, 2},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id, _ := ofLind(t, sales)
			key := w.endsAt(id, sales)
			w.saysNo(key)
			older := tc.before(w, id, key)
			w.presses("the newer link", id, sales, true)
			sent := w.now
			w.now = w.now.Add(time.Minute)
			w.must(older.Undo())
			w.mayAsk("after the older was taken back", id, sales, sent.Add(day), false)
			w.presses("after the older was taken back", id, sales, false)
			for n := range tc.left {
				w.now = w.now.Add(day)
				w.presses(fmt.Sprintf("after both, link %d", n+1), id, sales, true)
			}
			w.mayAsk("after three that count", id, sales, time.Time{}, true)
		})
	}
}

// TestALinkSaysWhetherAnotherCanGo: what its page tells once its time is over.
func TestALinkSaysWhetherAnotherCanGo(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	is := func(when string, link service.NoticeLink, over, never bool) {
		t.Helper()
		if q, err := w.LookAtNoticeLink(link.Secret); err != nil || q.Over != over || q.NeverAgain != never || q.Organization != id {
			t.Errorf("LCH-R19 %s the link says %+v, %v; want over: %v, never again: %v", when, q, err, over, never)
		}
	}
	first := w.presses("before any answer", id, other, true)
	w.now = w.now.Add(8 * day)
	is("of an address that never answered", first, true, false)

	w.saysNo(w.endsAt(id, sales))
	early := w.presses("the first link", id, sales, true)
	w.now = w.now.Add(day)
	second := w.presses("the second link", id, salesJobs, true)
	is("while another can go", second, false, false)
	w.now = w.now.Add(8 * day)
	is("once it is over, while another can go", second, true, false)
	last := w.presses("the third link", id, salesJobs, true)
	is("while the third is out", last, false, true)
	is("of another spelling, after the third", early, true, true)
	w.now = w.now.Add(8 * day)
	is("once the third is over", last, true, true)
}

// TestNoMailboxIsAskedMoreOften, whatever its spellings answer and whichever is asked: made-up days of thirty
// mailboxes, beside what the rule says of each. One more address is another in the same organization.
func TestNoMailboxIsAskedMoreOften(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	type link struct {
		service.NoticeLink
		until time.Time
	}
	type mailbox struct {
		no    bool
		times int
		last  time.Time
	}
	w, id, _ := ofLind(t)
	seen := map[string]int{}
	for seed := range uint64(30) {
		var all []string
		for _, one := range []string{"vic.tim%d@gmail.com", "victim%d+news@gmail.com", "v.i.c.t.i.m%d@googlemail.com", "vic.tim%d@lind.example"} {
			all = append(all, fmt.Sprintf(one, seed))
		}
		by := rand.New(rand.NewPCG(seed, 73))
		gmail, dot := &mailbox{}, &mailbox{}
		of := map[string]*mailbox{all[0]: gmail, all[1]: gmail, all[2]: gmail, all[3]: dot}
		yes, out, keys := map[string]bool{}, map[string]link{}, map[string]string{}
		w.saysYes(id, all[0])
		yes[all[0]], keys[all[0]] = true, w.endsAt(id, all[0])
		for step := range 40 {
			w.now = w.now.Add([]time.Duration{time.Minute, time.Hour, 10 * time.Hour, day, 3 * day}[by.IntN(5)])
			one := all[by.IntN(len(all))]
			box, when := of[one], fmt.Sprintf("in made-up days %d, at step %d,", seed, step)
			held := box.no && (box.times == 3 || w.now.Before(box.last.Add(day)))
			had, isOut := out[one]
			isOut = isOut && w.now.Before(had.until)
			switch do := by.IntN(6); {
			case do < 3: // the button, whose link is refused now and then; or a save
				var want error
				switch {
				case yes[one], do == 2 && (box.no || isOut):
					want = service.ErrNoLinkDue
				case held:
					want = service.ErrNotAskedNow
				}
				if held && !yes[one] && do < 2 {
					seen[fmt.Sprintf("refused after %d", box.times)]++
				}
				until := w.now.Add(7 * day)
				made, err := w.NewNoticeLink(id, one, until, do < 2, oneMore)
				if !errors.Is(err, want) {
					t.Fatalf("LCH-R19 %s a link for %s, by a save: %v, is answered %v, want %v", when, one, do == 2, err, want)
				}
				if err != nil {
					break
				}
				if by.IntN(4) == 0 {
					w.must(made.Undo())
					break
				}
				w.must(made.Sent())
				out[one] = link{made, until}
				if box.no {
					box.times, box.last = box.times+1, w.now
				}
			case do == 3 && isOut:
				w.must(third(w.SayYes(had.Secret)))
				delete(out, one)
				yes[one] = true
				*box = mailbox{}
				keys[one] = w.endsAt(id, one)
			case do > 3 && keys[one] != "":
				w.saysNo(keys[one])
				delete(out, one)
				yes[one] = false
				if !box.no {
					*box = mailbox{no: true}
				}
			}
			for _, address := range all {
				box := of[address]
				saidNo := box.no && !yes[address]
				again, never := time.Time{}, saidNo && box.times == 3
				if saidNo && !never && w.now.Before(box.last.Add(day)) {
					again = box.last.Add(day)
				}
				w.answered(when, id, address, saidNo, yes[address])
				w.mayAsk(when, id, address, again, never)
			}
			if t.Failed() {
				return
			}
		}
	}
	if seen["refused after 1"] < 5 || seen["refused after 2"] < 5 || seen["refused after 3"] < 5 {
		t.Errorf("the made-up days refused %v, so they test little", seen)
	}
}
