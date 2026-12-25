package hosted_test

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The clock of a computer can be wrong for a while: far ahead, everything looks old. What
// people sent must not go for that (ORG-AC23, E11). The driver is in background_test.go.

// roundAt writes when the last round was, as a program with another clock did.
func (f *folder) roundAt(at time.Time) {
	f.t.Helper()
	at = at.Truncate(time.Second) // as it is kept
	f.sql(-1, "DELETE FROM rounds")
	f.by(func(m *service.Main) error { return m.RoundDone(at) })
	f.roundWas("as it begins", at)
}

// TestAfterALongTimeAwayNothingIsDeletedForOneNight: a round that comes more than eight days
// after the last, or before it, may go by a clock that jumped. It does all but delete. The
// next deletes as always.
func TestAfterALongTimeAwayNothingIsDeletedForOneNight(t *testing.T) { // ORG-AC23, ORG-AC20, E11
	t.Parallel()
	none := time.Time{}
	for name, tc := range map[string]struct {
		last    time.Time
		deletes bool
	}{
		"never":                        {none, true},
		"a week ago":                   {night.Add(-7 * day), true},
		"eight days ago":               {night.Add(-8 * day), true},
		"a little over eight days ago": {night.Add(-8*day - time.Minute), false},
		"two months ago":               {night.AddDate(0, -2, 0), false},
		"twelve hours ago":             {night.Add(-12 * time.Hour), true},
		"a little under twelve":        {night.Add(-12*time.Hour + time.Minute), false},
		"in a minute":                  {night.Add(time.Minute), false},
		"in a year":                    {night.AddDate(1, 0, 0), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 2)
			long := night.AddDate(0, -2, 0)
			f.comes(0, 0, long, "m-old", "s-old")
			f.holds(0, long, store.Allow(long, 9, 9, theirDays), "h-old")
			f.comes(0, 9, long, "m-in")
			f.excepts(0, plan.Change{Messages: number(0)})
			f.comes(1, 0, night.Add(-day), "m1", "s1")
			if !tc.last.IsZero() {
				f.roundAt(tc.last)
			}
			var asked []string
			r := f.starts(setup{nightly: []hosted.Nightly{{Name: "zz", Do: func(_ context.Context, o *orgs.Org) error {
				asked = append(asked, o.ID)
				return nil
			}}}})
			told := append(both(1, "m1"), welcomed("s1")...)
			const kept, gone = "h-old held, m-in in, m-old waits, s-old waits", "m-in in"

			first := kept
			if tc.deletes {
				first = gone
			}
			r.round()
			f.is("ORG-AC23 after the round there is", f.where(0), first)
			f.is("ORG-AC20 it lets in all the same", f.where(1), "m1 in, s1 in")
			f.hasTold("ORG-AC20 and tells of it", told...)
			if len(asked) != 2 {
				t.Errorf("the rest of the night was done for %d organizations, want 2", len(asked))
			}
			f.roundWas("E11 after it", night)

			f.later(night.Add(day))
			r.round()
			f.is("ORG-AC23 the night after there is", f.where(0), gone)
			f.is("ORG-AC23 the night after the other has", f.where(1), "m1 in, s1 in")
			f.hasTold("ORG-AC20 after two nights", told...)
			f.roundWas("the night after", night.Add(day))
		})
	}
}

// TestTheLogSaysThatNothingWasDeleted for that one night, and on no other.
func TestTheLogSaysThatNothingWasDeleted(t *testing.T) { // ORG-AC23, E11
	if !ownprocess.Is(t) {
		return
	}
	f := newFolder(t, 1)
	r := f.starts(setup{})
	for i, one := range []struct {
		last time.Duration
		says bool
	}{{-day, false}, {-9 * day, true}, {day, true}, {-8 * day, false}} {
		f.roundAt(night.Add(one.last))
		said := ownprocess.Logged(r.round)
		if strings.Contains(said, "nothing deleted") != one.says {
			t.Errorf("E11 with the last round at %v (%d.) the log should say that there was nothing deleted: %v. It says:\n%s", night.Add(one.last), i+1, one.says, said)
		}
	}
}

// TestAClockAYearAhead: the clock jumps a year between two nights, a start goes by it, and it
// is put right again before the next night. All that came is there, no night is left out after
// it, and what waits goes on the day it always would have.
func TestAClockAYearAhead(t *testing.T) { // ORG-AC23, ORG-AC27, E11
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 1)
		f.from(night.Add(12 * time.Hour)) // synctest's clock is the true one
		wrong := time.Duration(0)
		starts := func() *running {
			off := wrong
			r := f.starts(setup{polls: day, clock: func() time.Time { return time.Now().Add(off).UTC() }})
			r.Start()
			return r
		}
		came := f.now().AddDate(0, -1, 0).Add(59 * time.Hour) // it may wait two nights more
		f.comes(0, 0, came, "m1", "s1")
		f.holds(0, came, store.Allow(came, 9, 9, 99), "h1")
		f.excepts(0, plan.Change{Messages: number(0)})
		f.by(func(m *service.Main) error { return m.RoundDone(night) })
		const there = "h1 held, m1 waits, s1 waits"

		wrong = 365 * day
		r := starts()
		support.Passes(time.Hour)
		f.is("ORG-AC23 after a start by a clock a year ahead there is", f.where(0), there)
		r.stops()

		wrong = 0
		r = starts()
		support.Passes(time.Minute)
		if last := f.lastRound(); last.After(f.now()) || f.now().Sub(last) > 5*time.Minute {
			t.Errorf("E11 it is %v, and the last round was at %v, want one as the clock was put right", f.now(), last)
		}
		f.is("ORG-AC23 with the clock put right there is", f.where(0), there)
		for n := range 2 { // each night has its round, though the wrong date was later than all of them
			support.Passes(day)
			if last := f.lastRound(); last.After(f.now()) || f.now().Sub(last) > day {
				t.Errorf("ORG-AC27 %d days later the last round was at %v, want last night", n+1, last)
			}
		}
		f.is("ORG-AC23 two days later there is", f.where(0), there)
		support.Passes(day)
		f.is("ORG-AC23 a month after they came there is", f.where(0), "h1 held")
		r.stops()
	})
}

// TestADateInTheFutureMakesTheRoundDue at the start, as one of long ago does.
func TestADateInTheFutureMakesTheRoundDue(t *testing.T) { // ORG-AC27, E11
	t.Parallel()
	for name, tc := range map[string]struct {
		last time.Duration // after the start
		due  bool
	}{
		"an hour ago":         {-time.Hour, false},
		"over a day ago":      {-day - time.Minute, true},
		"in an hour":          {time.Hour, true},
		"in a hundred nights": {100 * day, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFolder(t, 1)
				f.from(night.Add(12 * time.Hour))
				began := f.now()
				f.roundAt(began.Add(tc.last))
				r := f.starts(setup{polls: day})
				r.Start()
				support.Passes(time.Minute)
				want := began.Add(tc.last)
				if got := f.lastRound(); tc.due && (got.Before(began) || got.After(f.now())) || !tc.due && !got.Equal(want) {
					t.Errorf("E11 a minute after a start at %v the last round was at %v, want that one is due: %v", began, got, tc.due)
				}
				r.stops()
			})
		})
	}
}

// TestTheRoundIsAtHalfPastThreeInUTCWhereverTheServerStands: once a day, also where it is
// another day by the clock on the wall.
func TestTheRoundIsAtHalfPastThreeInUTCWhereverTheServerStands(t *testing.T) { // ORG-AC27
	if !ownprocess.Is(t) { // it sets the time zone
		return
	}
	for _, hours := range []int{-11, 14} {
		time.Local = time.FixedZone("zz", hours*3600)
		synctest.Test(t, func(t *testing.T) {
			f := newFolder(t, 1)
			from := time.Date(2027, time.March, 1, 5, 0, 0, 0, time.UTC)
			time.Sleep(time.Until(from))
			f.by(func(m *service.Main) error { return m.RoundDone(from.Add(-90 * time.Minute)) })
			var got []string
			r := f.starts(setup{polls: day, clock: time.Now, nightly: []hosted.Nightly{{Name: "zz", Do: func(context.Context, *orgs.Org) error {
				got = append(got, time.Now().UTC().Format("2 15:04"))
				return nil
			}}}})
			r.Start()
			support.Passes(2 * day)
			if got := strings.Join(got, ", "); got != "2 03:30, 3 03:30" {
				t.Errorf("ORG-AC27 at a server %d hours from UTC the rounds were at %q, want each day at 03:30 UTC", hours, got)
			}
			r.stops()
		})
	}
}

// TestAStartShortlyBeforeTheNightIsNotASecondLook: after nine days away the program starts
// half an hour before the night's round. The clock may have jumped, and the two rounds go by
// the same one: nothing is deleted before a night later.
func TestAStartShortlyBeforeTheNightIsNotASecondLook(t *testing.T) { // ORG-AC23, E11
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 1)
		f.from(night.Add(-30 * time.Minute))
		long := night.AddDate(0, -2, 0)
		f.comes(0, 0, long, "m-old")
		f.excepts(0, plan.Change{Messages: number(0)})
		f.roundAt(f.now().Add(-9 * day))
		r := f.starts(setup{polls: day, clock: time.Now})
		r.Start()
		is := func(when, want string) {
			t.Helper()
			support.Passes(time.Second)
			f.is("ORG-AC23 "+when+" there is", f.where(0), want)
		}
		time.Sleep(time.Minute)
		is("after the start at 03:00", "m-old waits")
		time.Sleep(time.Hour)
		is("after the round at 03:30", "m-old waits")
		time.Sleep(day)
		is("after the round of the next night", "")
		r.stops()
	})
}
