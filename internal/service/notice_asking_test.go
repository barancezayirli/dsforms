package service_test

import (
	"errors"
	"fmt"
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
