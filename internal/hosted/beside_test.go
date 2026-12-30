package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// One organization with many notices to send, each of which takes its time, holds up
// no other: not what is let in there, not its notices, and no visitor (ORG-AC20, ORG-AC30,
// E9, E12). The clock is synctest's, and the driver is in background_test.go.

// each is how many messages a busy organization has to tell of, each in two ways.
const each = 60

// busyWith is a service whose first busy organizations have been sending notices for a minute,
// by the look or by the round, each of which takes two seconds. The next has nothing yet.
func busyWith(t *testing.T, by string, busy int, s setup) (f *folder, r *running) {
	t.Helper()
	f = newFolder(t, busy+1)
	for n := range busy + 1 {
		f.allows(n, 0)
	}
	f.from(night.Add(-10 * time.Minute))
	f.by(func(m *service.Main) error { return m.RoundDone(f.now().Add(-23 * time.Hour)) })
	f.answers(func(string) error { time.Sleep(2 * time.Second); return nil })
	s.polls = day
	r = f.starts(s)
	r.Start()
	if by == round { // with its room there for hours and no change noted, only the night finds it
		time.Sleep(5 * time.Minute)
		for n := range busy {
			f.allows(n, 2*each)
		}
		time.Sleep(2 * time.Minute) // the look has seen the change by then
	}
	for n := range busy {
		f.comes(n, 0, f.now(), "m1")
		f.many(n, each-1, "m1")
	}
	if by == round {
		time.Sleep(time.Until(night))
	} else { // all are there before there is room: a look in between would let the one in that is copied
		for n := range busy {
			f.allows(n, 2*each+1)
		}
		time.Sleep(time.Minute)
	}
	time.Sleep(time.Minute)
	if got := len(f.asTold()); got < 5 || got > 100*busy {
		t.Fatalf("a minute after it began %d notices were told, so this tests something else", got)
	}
	return f, r
}

// TestNoticesOfOneHoldUpNoOther: more room is there within the minute, and the first notice of
// the other goes out before the last of the many.
func TestNoticesOfOneHoldUpNoOther(t *testing.T) { // ORG-AC20, ORG-AC30, ORG-R10, E9
	t.Parallel()
	for _, by := range []string{look, round} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f, r := busyWith(t, by, 1, setup{atOnce: 1})
				f.comes(1, 0, f.now(), "m1", "s1")
				f.allows(1, 5)
				support.Passes(time.Minute)
				f.is("ORG-AC20 a minute after there is more room the other has", f.where(1), "m1 in, s1 in")
				time.Sleep(10 * time.Minute)
				told, last := f.asTold(), 0
				for i, line := range told {
					if strings.Contains(line, "0@people") || strings.Contains(line, "hook.example/0") {
						last = i
					}
				}
				for _, line := range append(both(1, "m1"), welcomed("s1")...) {
					if at := slices.Index(told, line); at < 0 || at > last {
						t.Errorf("ORG-AC20 %q is number %d of what was told, want it before the last of the many, number %d", line, at, last)
					}
				}
				if len(told) != 2*each+3 {
					t.Errorf("ORG-AC20 %d notices were told, want each of %d once", len(told), 2*each+3)
				}
				r.stops()
			})
		})
	}
}

// TestInOneRoundTheNoticesTakeTurns, and what the round does of the others waits for none.
func TestInOneRoundTheNoticesTakeTurns(t *testing.T) { // ORG-AC20, ORG-AC23, ORG-AC30
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const many = 70
		f := newFolder(t, 3)
		f.from(night)
		f.comes(0, 0, f.now().Add(-day), "m1")
		f.many(0, many-1, "m1")
		f.allows(0, 2*many)
		f.comes(1, 0, f.now().Add(-day), "m1", "s1")
		f.allows(2, 0)
		f.comes(2, 0, f.now().AddDate(0, -2, 0), "m-old")
		f.answers(func(string) error { time.Sleep(2 * time.Second); return nil })
		r := f.starts(setup{atOnce: 1, polls: day})
		go r.Round(context.Background())
		support.Passes(time.Minute)
		f.is("ORG-AC20 a minute later the second has", f.where(1), "m1 in, s1 in")
		f.is("ORG-AC23 a minute later the third has", f.where(2), "")
		time.Sleep(15 * time.Minute)
		told := f.asTold()
		for _, line := range append(both(1, "m1"), welcomed("s1")...) {
			if at := slices.Index(told, line); at < 0 || at > 50 {
				t.Errorf("ORG-AC20 %q is number %d of %d, want them to take turns", line, at, len(told))
			}
		}
		if len(told) != 2*many+3 {
			t.Errorf("ORG-AC20 %d notices were told, want %d", len(told), 2*many+3)
		}
		r.stops()
	})
}

func TestNoticesByTheLookLeaveRoomForWhoeverAsks(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	leavesRoom(t, look)
}

func TestNoticesByTheRoundLeaveRoomForWhoeverAsks(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	leavesRoom(t, round)
}

// leavesRoom: as many organizations as may be open have many notices each. A visitor of
// another is answered, and more room there is seen within the minute.
func leavesRoom(t *testing.T, by string) {
	synctest.Test(t, func(t *testing.T) {
		const open = 2
		f, r := busyWith(t, by, open, setup{open: open})
		began := time.Now()
		r.must(r.orgs.Use(context.Background(), f.ids[open], func(*orgs.Org) error { return nil }))
		if waited := time.Since(began); waited > 5*time.Second {
			t.Errorf("ORG-AC30 a visitor waited %v for the notices of others", waited)
		}
		f.comes(open, 0, f.now(), "m1")
		f.allows(open, 5)
		support.Passes(time.Minute)
		f.is("ORG-AC20 a minute after there is more room it has", f.where(open), "m1 in")
		time.Sleep(10 * time.Minute)
		if got := len(f.asTold()); got != 2*(each*open+1) {
			t.Errorf("ORG-AC20 %d notices were told, want %d", got, 2*(each*open+1))
		}
		r.stops()
	})
}

// TestWhoeverWaitsForATurnOpensNothing: the places of the work behind are as many as its turns,
// the round and the look (design E12), so what waits for a turn may take none. The one turn is
// held by an email that is not answered; the round goes through all the others meanwhile. It
// looks at each, and comes back to those with somebody to let in once their notes are written:
// each of them is opened by it alone, twice, and once where nobody waits.
func TestWhoeverWaitsForATurnOpensNothing(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const many, quiet = 12, 2
		f := newFolder(t, many+quiet)
		f.from(night)
		for n := range many + quiet {
			f.allows(n, 5)
			if n < many {
				f.comes(n, 0, f.now().Add(-day), "m1")
			}
		}
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		// Later at each look, so that the one closed for the next is the one that is idle longest: the clock of this
		// test stands still for a whole round, and one of the first time might be open still at the second.
		var looks atomic.Int64
		later := func() time.Time { return f.now().Add(time.Duration(looks.Add(1))) }
		r := f.starts(setup{open: 2, atOnce: 1, polls: day, clock: later}) // one for the turn and one for the round
		f.is("before the round these were opened", r.opened(), "")
		go r.Round(context.Background())
		support.Passes(time.Minute)
		for n := range many {
			f.is("ORG-AC30 while an email is not answered the round has been at each", f.where(n), "m1 in")
		}
		var twice, once []string
		for n := range many + quiet {
			if n < many {
				twice = append(twice, fmt.Sprint(n, "x2"))
			} else {
				once = append(once, fmt.Sprint(n, "x1"))
			}
		}
		// The one with the turn is opened for it once more, where the round has closed it by then.
		got, turns := strings.Fields(r.opened()), 0
		for i, one := range got {
			if n, is := strings.CutSuffix(one, "x3"); is && turns == 0 {
				got[i] = n + "x2"
				turns++
			}
		}
		if want := slices.Concat(twice, once); !slices.Equal(got, want) {
			t.Errorf("E12 while an email is not answered these were opened: %s; want each with somebody to let in twice, one of them once more for the one turn, and each other once: %s", r.opened(), strings.Join(want, " "))
		}
		let()
		support.Passes(time.Minute)
		if got := len(f.asTold()); got != 2*many {
			t.Errorf("ORG-AC20 %d notices were told, want %d", got, 2*many)
		}
		r.stops()
	})
}

// TestTheLastLookOfAChangeWaitsForItsTurn: once all of a change is told, one more look at the
// organization says whether the change is done with. The one turn is somebody else's by then, and
// whoever waits for a turn has nothing open.
func TestTheLastLookOfAChangeWaitsForItsTurn(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const visited, first, other = 0, 1, 2
		f := newFolder(t, 3)
		f.from(night)
		f.comes(first, 0, f.now().Add(-time.Hour), "s1")
		f.comes(other, 0, f.now().Add(-time.Hour), "m1")
		welcomed, others := make(chan struct{}), make(chan struct{})
		letWelcome, letOthers := sync.OnceFunc(func() { close(welcomed) }), sync.OnceFunc(func() { close(others) })
		defer letOthers()
		defer letWelcome()
		f.answers(func(line string) error {
			if strings.HasSuffix(line, " Welcome") {
				<-welcomed
			} else {
				<-others
			}
			return nil
		})
		r := f.starts(setup{open: 1, behind: 5, atOnce: 1, polls: day})
		defer r.stays(r.orgs.Use, visited)()
		f.allows(first, 5)
		r.LookAtChanges(context.Background())
		support.Passes(time.Minute) // the welcome has the turn
		f.allows(other, 5)
		r.LookAtChanges(context.Background())
		support.Passes(time.Minute) // the other waits for it
		before := r.opened()
		letWelcome()
		support.Passes(time.Minute)
		f.hasTold("the first change is told of, and the other's email has the turn:", "email s1@example.org Welcome")
		if was, is := strings.Fields(before)[1], strings.Fields(r.opened())[1]; was != is {
			t.Errorf("E12 while the turn is another's the first is opened again: %s, and before %s", is, was)
		}
		f.is("ORG-AC20 still to be looked at are", fmt.Sprint(f.changed()), fmt.Sprint([]int{first, other}))
		letOthers()
		support.Passes(time.Minute)
		f.is("ORG-AC20 in the end to be looked at are", fmt.Sprint(f.changed()), "[]")
		r.stops()
	})
}

// changed is which organizations have a change that is not done with.
func (f *folder) changed() (all []int) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		looks, err := m.ToLookAt()
		for _, one := range looks {
			all = append(all, slices.Index(f.ids, one.Organization))
		}
		return err
	})
	slices.Sort(all)
	return all
}

// TestAllOfALongListIsTold: more messages, and more sign-ups, than are read at once. Somebody else is
// sending all but those at the ends of each piece, so that many are listed and few are sent.
func TestAllOfALongListIsTold(t *testing.T) { // ORG-AC20
	t.Parallel()
	const many = store.Piece + 2
	ends := []int{1, store.Piece, store.Piece + 1, many}
	for _, by := range []string{look, round} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.comes(0, 0, night.Add(-time.Hour), "m1", "s1")
			f.many(0, many-1, "m1")
			f.many(0, many-1, "s1")
			free, until := strings.Trim(fmt.Sprint(ends), "[]"), dbconn.Timestamp(f.now().Add(store.SendingFor))
			free = strings.ReplaceAll(free, " ", ", ")
			f.sql(0, "CREATE TRIGGER zz_claimed AFTER INSERT ON runs WHEN (SELECT rowid FROM submissions WHERE id = NEW.submission_id) NOT IN ("+free+") BEGIN UPDATE runs SET claimed_until = '"+until+"' WHERE id = NEW.id; END",
				"UPDATE waitlist_entries SET sending_until = '"+until+"' WHERE rowid NOT IN ("+free+")")
			f.allows(0, 2*many)
			r := f.starts(setup{still: true})
			if by == look {
				r.looks()
			} else {
				r.round()
			}
			f.is("ORG-AC20 what still waits is", f.list(0, "SELECT id FROM submissions WHERE is_held <> 0 UNION ALL SELECT id FROM waitlist_entries WHERE waits_until <> ''"), "")
			told := map[string]int{}
			for _, line := range f.asTold() {
				told[line]++
			}
			for line, n := range told {
				if n != 1 {
					t.Errorf("ORG-AC20 %q was told %d times", line, n)
				}
			}
			if len(told) != 3*len(ends) {
				t.Errorf("ORG-AC20 %d notices were told, want an email and a chat message for each of %[2]d messages and an email for each of %[2]d sign-ups: %[3]v", len(told), len(ends), told)
			}
		})
	}
}
