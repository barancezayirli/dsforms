package hosted_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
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
	}
	for n := range busy {
		f.allows(n, 2*each)
	}
	if by == round {
		time.Sleep(2 * time.Minute) // the look has seen the change by then
	}
	for n := range busy {
		f.comes(n, 0, f.now(), "m1")
		f.many(n, each-1, "m1")
	}
	if by == round {
		time.Sleep(time.Until(night))
	} else {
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
				time.Sleep(time.Minute)
				synctest.Wait()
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
		time.Sleep(time.Minute)
		synctest.Wait()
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
		time.Sleep(time.Minute)
		synctest.Wait()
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
// held by an email that is not answered; the round goes through all the others meanwhile, and
// each of them is opened by it and by nobody else.
func TestWhoeverWaitsForATurnOpensNothing(t *testing.T) { // ORG-AC30, ORG-AC20, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const many = 12
		f := newFolder(t, many)
		f.from(night)
		for n := range many {
			f.allows(n, 5)
			f.comes(n, 0, f.now().Add(-day), "m1")
		}
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		r := f.starts(setup{open: 2, atOnce: 1, polls: day}) // one for the turn and one for the round
		_, before := r.orgs.Count()
		go r.Round(context.Background())
		time.Sleep(time.Minute)
		synctest.Wait()
		for n := range many {
			f.is("ORG-AC30 while an email is not answered the round has been at each", f.where(n), "m1 in")
		}
		_, after := r.orgs.Count()
		if n := after - before; n > many+1 {
			t.Errorf("E12 %d organizations were opened %d times (%s), want once by the round and once more for the one turn", many, n, r.opened())
		}
		let()
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := len(f.asTold()); got != 2*many {
			t.Errorf("ORG-AC20 %d notices were told, want %d", got, 2*many)
		}
		r.stops()
	})
}
