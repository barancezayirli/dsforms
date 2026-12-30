package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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

// The round of every night (T13 of phase 2). The driver is in background_test.go.

// TestTheRoundReachesWhoeverNobodyOpened: old ones go, a database from before is brought up
// to date, and only a few are open at one moment.
func TestTheRoundReachesWhoeverNobodyOpened(t *testing.T) { // ORG-AC23, ORG-AC30, E12, E14
	t.Parallel()
	const many, open = 12, 3
	f := newFolder(t, many)
	for n := range many {
		f.comes(n, 0, night.AddDate(0, -3, 0), "m-old")
		f.holds(n, night.AddDate(0, -3, 0), store.Allow(night.AddDate(0, -3, 0), 9, 9, theirDays), "h-old")
		f.comes(n, theirMessages, night.AddDate(0, -3, 0), "m-in")
		f.sql(n, "DROP TABLE filter_rules", "DELETE FROM tally")
		f.excepts(n, plan.Change{Messages: new(int)})
	}
	var most atomic.Int32
	var r *running
	r = f.starts(setup{open: open, nightly: []hosted.Nightly{{Name: "zz-look", Do: func(context.Context, *orgs.Org) error {
		now, _ := r.orgs.Count()
		most.Store(max(most.Load(), int32(now)))
		return nil
	}}}})
	r.round()
	for n := range many {
		f.is(fmt.Sprintf("ORG-AC23 organization %d after months has", n), f.where(n), "m-in in")
		f.is("E14 its table from before", f.list(n, "SELECT count(*) FROM filter_rules"), "0")
	}
	if got := most.Load(); got == 0 || got > open {
		t.Errorf("E12 %d were open at one moment, want at most %d", got, open)
	}
	f.roundWas("after it", night)
	if words := strings.Fields(r.opened()); len(words) != many || strings.Contains(r.opened(), "x2") {
		t.Errorf("ORG-AC23 these were opened, and how many times: %s; want each once", r.opened())
	}
}

// TestTheRoundLetsInBeforeItDeletes: what has room is not deleted, though its month is over,
// and it counts in the month in which it began to wait. The rest whose month is over goes.
func TestTheRoundLetsInBeforeItDeletes(t *testing.T) { // ORG-AC20, ORG-AC23, ORG-AC27, ORG-D4, E9, E11
	t.Parallel()
	f := newFolder(t, 1)
	// Long ago, as after months without a round: it counts in the month it began to wait in.
	october := time.Date(2026, time.October, 28, 10, 0, 0, 0, time.UTC)
	f.comes(0, 1, october, "m-first")
	f.comes(0, 1, october.Add(time.Hour), "m-a")
	f.comes(0, 1, october.Add(2*time.Hour), "s-b")
	f.comes(0, 1, october.Add(3*time.Hour), "m-c")
	f.comes(0, 0, night.Add(-day), "m-new")
	f.excepts(0, plan.Change{Messages: number(3)})
	f.fills(0, func(s *store.Store) error { // this month has none left
		for i := range 3 {
			id := fmt.Sprint("m-x", i)
			_, err := s.TakeSubmission(message(0, id, night.Add(-2*day)), store.Allow(night.Add(-2*day), 3, 9, theirDays))
			if err := errors.Join(err, wasTold(s, id)); err != nil {
				return err
			}
		}
		return nil
	})
	r := f.starts(setup{})
	r.round()
	f.is("ORG-AC20 after the round there is", f.where(0), "m-a in, m-first in, m-new waits, m-x0 in, m-x1 in, m-x2 in, s-b in")
	own, main := f.counted(0)
	f.is("ORG-AC27 it counted", own, "2026-10: 3 and 0, 2027-03: 3 and 0")
	f.is("ORG-AC27 the service has", main, own)
	f.hasTold("ORG-AC20 of what was let in", append(both(0, "m-a"), welcomed("s-b")...)...)
	r.round()
	f.hasTold("ORG-AC20 after another round", append(both(0, "m-a"), welcomed("s-b")...)...)
}

func number(n int) *int { return &n }

// TestAWaitingOneIsKeptAMonthAndNotADayLess: by the calendar in UTC. After a week without a
// round it goes with the next.
func TestAWaitingOneIsKeptAMonthAndNotADayLess(t *testing.T) { // ORG-AC23, ORG-AC20, E11
	t.Parallel()
	for name, tc := range map[string]struct{ came, stays, goes string }{
		"to the end of a short month":  {"2027-01-31 03:00:00", "2027-02-28 02:59:59", "2027-02-28 03:30:00"},
		"in a leap year":               {"2028-01-31 12:00:00", "2028-02-29 11:59:59", "2028-03-01 03:30:00"},
		"into the next year":           {"2027-12-20 03:29:59", "2028-01-20 03:29:58", "2028-01-20 03:30:00"},
		"after a week without a round": {"2027-02-10 23:59:59", "2027-03-10 03:30:00", "2027-03-18 03:30:00"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := func(when string) time.Time {
				moment, err := time.Parse(time.DateTime, when)
				if err != nil {
					t.Fatal(err)
				}
				return moment
			}
			f := newFolder(t, 1)
			f.comes(0, 0, at(tc.came), "m1", "s1")
			f.excepts(0, plan.Change{Messages: number(0)})
			f.later(at(tc.stays))
			r := f.starts(setup{})
			r.round()
			f.is("ORG-AC23 at "+tc.stays, f.where(0), "m1 waits, s1 waits")
			f.later(at(tc.goes))
			if at(tc.goes).Sub(at(tc.stays)) < day {
				f.roundAt(at(tc.goes).Add(-day)) // the night before had its round
			}
			r.round()
			f.is("ORG-AC23 at "+tc.goes, f.where(0), "")
			f.hasTold("ORG-AC23 of what was never let in")
		})
	}
}

// TestALetInOneIsNotDeletedAsItsMonthEnds: the same round finds it at its last moment.
func TestALetInOneIsNotDeletedAsItsMonthEnds(t *testing.T) { // ORG-AC20
	t.Parallel()
	f := newFolder(t, 1)
	f.comes(0, 0, night.AddDate(0, -1, 0).Add(-time.Second), "m1", "s1")
	r := f.starts(setup{})
	r.round()
	f.is("ORG-AC20 with room there is", f.where(0), "m1 in, s1 in")
	r.round()
	f.is("ORG-AC20 the night after there is", f.where(0), "m1 in, s1 in")
}

// TestHeldOnesGoAfterTheDaysOfThePlan: of the plan as they were held. One that was held
// while the plan could not be read has no days of its own, and is kept as an install keeps it.
func TestHeldOnesGoAfterTheDaysOfThePlan(t *testing.T) { // ORG-AC23, ORG-R14, E10
	t.Parallel()
	f := newFolder(t, 1)
	of := func(at time.Time, days int) store.Allowance { return store.Allow(at, 9, 9, days) }
	old, young := night.Add(-theirDays*day-time.Second), night.Add(-theirDays*day+time.Minute)
	f.holds(0, old, of(old, theirDays), "h-old")
	f.holds(0, young, of(young, theirDays), "h-young")
	f.holds(0, old, of(old, theirDays+3), "h-longer")
	f.holds(0, night.Add(-usualDays*day+time.Minute), store.Allowance{}, "h-unread")
	f.holds(0, night.Add(-usualDays*day-time.Minute), store.Allowance{}, "h-unread-old")
	f.excepts(0, plan.Change{HeldDays: number(1)})
	f.starts(setup{}).round()
	f.is("ORG-AC23 after the round there is", f.where(0), "h-longer held, h-unread held, h-young held")
	f.hasTold("ORG-AC23 of held ones")
}

// TestTheCountsAreRightTheNextMorning: the service missed what was counted, in this month and
// in the one before, and some of it was deleted meanwhile.
func TestTheCountsAreRightTheNextMorning(t *testing.T) { // ORG-AC27, ORG-AC19, ORG-R12, E4
	t.Parallel()
	f := newFolder(t, 2)
	f.later(time.Date(2027, time.April, 1, 3, 30, 0, 0, time.UTC))
	march, april := f.now().Add(-4*time.Hour), f.now().Add(-time.Hour)
	f.comes(0, 9, march, "m1", "m2", "s1")
	f.holds(0, march, store.Allow(march, 9, 9, 40), "h1", "h2")
	f.comes(0, 9, april, "m3")
	f.comes(1, 9, march, "m1")
	f.fills(0, func(s *store.Store) error { return errors.Join(s.DeleteSubmission("m1"), s.DeleteSubmission("m2")) })
	f.by(func(m *service.Main) error {
		return m.CopyTally(f.ids[0], "2027-03", service.Tally{Accepted: 1, Held: 2})
	})
	r := f.starts(setup{})
	r.round()
	own, main := f.counted(0)
	f.is("ORG-R12 it counted", own, "2027-03: 3 and 2, 2027-04: 1 and 0")
	f.is("ORG-AC27 next morning the service has", main, own)
	_, main = f.counted(1)
	f.is("ORG-AC27 of the other one", main, "2027-03: 1 and 0")
	r.round()
	_, main = f.counted(0)
	f.is("ORG-AC27 another round changes nothing", main, own)
}

// TestAnAddressWithoutAFormIsTakenBack once it is over an hour old: a form that is being made
// keeps its own. What is taken back counts no more, and stays the organization's.
func TestAnAddressWithoutAFormIsTakenBack(t *testing.T) { // ORG-AC19, ORG-AC18, E4
	t.Parallel()
	f := newFolder(t, 2)
	adds := func(n int, at time.Time, form, list string) {
		f.later(at)
		f.by(func(m *service.Main) error {
			return errors.Join(m.AddAddress(f.ids[n], service.AForm, form), m.AddAddress(f.ids[n], service.AWaitlist, list))
		})
	}
	adds(0, night.Add(-time.Hour-time.Second), "zz-f-old", "zz-w-old")
	adds(0, night.Add(-time.Hour+time.Second), "zz-f-new", "zz-w-new")
	f.later(night)
	r := f.starts(setup{})
	r.round()
	addresses := func(n int) string {
		return f.list(-1, "SELECT id FROM addresses WHERE organization_id = ? AND gone = 0 ORDER BY id", f.ids[n])
	}
	f.is("ORG-AC19 these are there", addresses(0), "f0, w0, zz-f-new, zz-w-new")
	f.is("ORG-AC19 of the other one", addresses(1), "f1, w1")
	f.is("ORG-AC19 whose the old one is", f.list(-1, "SELECT organization_id FROM addresses WHERE id = 'zz-f-old'"), f.ids[0])

	// Where its forms can't be read none is taken for missing.
	f.later(night.Add(day))
	f.sql(0, "ALTER TABLE waitlists RENAME TO zz_waitlists", "CREATE VIEW waitlists AS SELECT * FROM zz_none")
	r.round()
	f.is("ORG-AC19 with waitlists that can't be read", f.list(-1, "SELECT id FROM addresses WHERE organization_id = ? AND kind = 'waitlist' AND gone = 0 ORDER BY id", f.ids[0]), "w0, zz-w-new")
}

// TestAnAddressOfWhatIsThereComesBack in the round, where it counted as gone. Where that can't
// be read or written, the night goes no further there: nothing is let in and nothing deleted, the
// other organization has its round, and the next night does it all.
func TestAnAddressOfWhatIsThereComesBack(t *testing.T) { // ORG-AC19, ORG-AC18, E4, E15
	t.Parallel()
	for name, c := range map[string]struct{ breaks, mends string }{
		"as it should":         {"", ""},
		"it can't be written":  {"CREATE TRIGGER zz_no BEFORE UPDATE OF gone ON addresses WHEN NEW.id = 'f0' BEGIN SELECT RAISE(ABORT, 'zz-no'); END", "DROP TRIGGER zz_no"},
		"none of them is read": {"ALTER TABLE addresses RENAME COLUMN gone TO zz_gone", "ALTER TABLE addresses RENAME COLUMN zz_gone TO gone"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 2)
			for n := range 2 {
				f.comes(n, 0, night.AddDate(0, -2, 0), "m-old")
				f.comes(n, 0, night.Add(-day), "m-new")
				f.allows(n, 1)
			}
			f.by(func(m *service.Main) error { return m.AddAddress(f.ids[0], service.AForm, "zz-deleted") })
			f.sql(-1, "UPDATE addresses SET gone = 1 WHERE id IN ('f0', 'w0', 'zz-deleted')")
			gone := func() string { return f.list(-1, "SELECT id FROM addresses WHERE gone = 1 ORDER BY id") }
			before := f.where(0)
			r := f.starts(setup{})
			if c.breaks != "" {
				f.sql(-1, c.breaks)
				r.round()
				f.sql(-1, c.mends)
				if is := gone(); !strings.Contains(is, "f0") || !strings.Contains(is, "zz-deleted") {
					t.Errorf("E15 while %s these are gone: %q, want f0 still", name, is)
				}
				f.is("E15 while "+name+" there is", f.where(0), before)
				f.later(night.Add(day))
			}
			r.round()
			f.is("ORG-AC19 what is not there stays gone, and no more:", gone(), "zz-deleted")
			if is := f.where(0); is == before {
				t.Errorf("E15 after the round nothing was let in or deleted: %q", is)
			}
			f.is("ORG-AC19 beside it there is", f.where(1), f.where(0))
		})
	}
}

// TestAnAddressThatCameBackIsLookedAtOnceMore: right after it was given back the round looks
// whether its form was deleted meanwhile. Where that can't be read the form keeps its address,
// and the night goes no further there.
func TestAnAddressThatCameBackIsLookedAtOnceMore(t *testing.T) { // ORG-AC19, ORG-AC18, E4, E15
	t.Parallel()
	f := newFolder(t, 2)
	for n := range 2 {
		f.comes(n, 0, night.AddDate(0, -2, 0), "m-old")
		f.comes(n, 0, night.Add(-day), "m-new")
		f.allows(n, 1)
	}
	f.sql(-1, "UPDATE addresses SET gone = 1 WHERE id IN ('f0', 'w0')")
	gone := func() string { return f.list(-1, "SELECT id FROM addresses WHERE gone = 1 ORDER BY id") }
	before := f.where(0)
	r := f.starts(setup{ends: -1, still: true})
	refused := 0
	// The first question to the organization's own file once f0 is back is that second look.
	r.asks[1].During(func(int) bool {
		if refused > 0 || gone() != "w0" {
			return false
		}
		refused++
		return true
	}, r.round)
	if refused != 1 {
		t.Fatalf("%d questions were refused, so this tests nothing", refused)
	}
	f.is("E15 after a second look that failed these are gone:", gone(), "w0")
	f.is("E15 after a second look that failed there is", f.where(0), before)
	if f.where(1) == before {
		t.Error("ORG-AC20 the other organization had no round")
	}
	f.later(night.Add(day))
	r.round()
	f.is("ORG-AC19 after the next night these are gone:", gone(), "")
	f.is("E15 after the next night there is", f.where(0), f.where(1))
}

// TestTheAddressesOfWhatIsThereStay, however old they are.
func TestTheAddressesOfWhatIsThereStay(t *testing.T) { // ORG-AC19, ORG-AC18
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	for _, after := range []time.Duration{2 * time.Hour, day, 300 * day} {
		f.later(night.Add(after))
		r.round()
		f.is(fmt.Sprintf("ORG-AC19 after %v these are there", after), f.list(-1, "SELECT kind || ' ' || id FROM addresses WHERE gone = 0 ORDER BY id"), "form f0, waitlist w0")
	}
}

// TestAPlanThatCanNotBeReadLosesNothing: nothing is let in or deleted there, and the others
// have their round.
func TestAPlanThatCanNotBeReadLosesNothing(t *testing.T) { // ORG-AC23, ORG-AC20, E15
	t.Parallel()
	f := newFolder(t, 3)
	for n := range 3 {
		old := night.AddDate(0, -2, 0)
		f.comes(n, 0, old, "m-old")
		f.comes(n, 0, night.Add(-day), "m-new")
		f.holds(n, old, store.Allow(old, 9, 9, theirDays), "h-old")
		f.excepts(n, plan.Change{Messages: number(0)})
	}
	f.sql(-1, fmt.Sprintf("UPDATE exceptions SET last_day = 'zz' WHERE organization_id = '%s'", f.ids[1]))
	r := f.starts(setup{})
	r.round()
	f.is("E15 with a plan that can't be read there is", f.where(1), "h-old held, m-new waits, m-old waits")
	for _, n := range []int{0, 2} {
		f.is("E15 beside it there is", f.where(n), "m-new waits")
	}
	f.excepts(1, plan.Change{Messages: number(1)})
	f.later(night.Add(day))
	r.round()
	f.is("E15 once it can be read there is", f.where(1), "m-new in, m-old in")
}

// TestAMainDatabaseThatCanNotBeReadLosesNothing, nor is that round one that was done.
func TestAMainDatabaseThatCanNotBeReadLosesNothing(t *testing.T) { // ORG-AC23, E15
	t.Parallel()
	for name, broken := range map[string]string{
		"none of it":   "ALTER TABLE organizations RENAME TO zz_organizations",
		"no plan":      "ALTER TABLE plans RENAME TO zz_plans",
		"no exception": "ALTER TABLE exceptions RENAME TO zz_exceptions",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			old := night.AddDate(0, -2, 0)
			f.comes(0, 0, old, "m-old")
			f.holds(0, old, store.Allow(old, 9, 9, theirDays), "h-old")
			r := f.starts(setup{})
			f.sql(-1, "PRAGMA legacy_alter_table = ON; "+broken)
			r.round()
			f.is("E15 there is", f.where(0), "h-old held, m-old waits")
			f.hasTold("E15 of it")
			if name != "none of it" {
				return
			}
			f.sql(-1, "PRAGMA legacy_alter_table = ON; ALTER TABLE zz_organizations RENAME TO organizations")
			f.roundWas("E15 a round that reached nobody is none:", time.Time{})
		})
	}
}

// TestNothingIsDeletedWhereTheLastRoundIsNotKnown: that it can't be read is not that there
// was none.
func TestNothingIsDeletedWhereTheLastRoundIsNotKnown(t *testing.T) { // ORG-AC23, E11, E15
	t.Parallel()
	f := newFolder(t, 1)
	old := night.AddDate(0, -2, 0)
	f.comes(0, 0, old, "m-old")
	f.holds(0, old, store.Allow(old, 9, 9, theirDays), "h-old")
	f.excepts(0, plan.Change{Messages: number(0)})
	r := f.starts(setup{})
	f.sql(-1, "ALTER TABLE rounds RENAME TO zz_rounds")
	r.round()
	f.is("E15 with a last round that can't be read there is", f.where(0), "h-old held, m-old waits")
	f.sql(-1, "ALTER TABLE zz_rounds RENAME TO rounds")
	r.round()
	f.is("ORG-AC23 once it can be read there is", f.where(0), "")
}

// TestWhatCanNotBeLetInIsNotDeleted: its month is over and it has room, and letting it in
// fails. The next round finds it.
func TestWhatCanNotBeLetInIsNotDeleted(t *testing.T) { // ORG-AC20, ORG-AC23
	t.Parallel()
	f := newFolder(t, 1)
	f.comes(0, 0, night.AddDate(0, -2, 0), "m-old", "s-old")
	f.sql(0, "CREATE TRIGGER zz_full BEFORE INSERT ON tally BEGIN SELECT RAISE(ABORT, 'zz-full'); END",
		"CREATE TRIGGER zz_full2 BEFORE UPDATE ON tally BEGIN SELECT RAISE(ABORT, 'zz-full'); END")
	r := f.starts(setup{})
	r.round()
	f.is("ORG-AC20 while nothing can be let in there is", f.where(0), "m-old waits, s-old waits")
	f.sql(0, "DROP TRIGGER zz_full", "DROP TRIGGER zz_full2")
	r.round()
	f.is("ORG-AC20 a night later there is", f.where(0), "m-old in, s-old in")
}

// TestWhatElseIsDoneAtNight: a task that others add is done of each organization, once a round.
func TestWhatElseIsDoneAtNight(t *testing.T) { // ORG-AC20, the place of T9 and T14
	t.Parallel()
	f := newFolder(t, 3)
	var mu sync.Mutex
	done := map[string]int{}
	task := func(name string) hosted.Nightly {
		return hosted.Nightly{Name: name, Do: func(_ context.Context, o *orgs.Org) error {
			mu.Lock()
			defer mu.Unlock()
			done[name+" "+o.ID]++
			return nil
		}}
	}
	r := f.starts(setup{nightly: []hosted.Nightly{task("one"), task("two")}})
	r.round()
	r.round()
	for _, name := range []string{"one", "two"} {
		for n, id := range f.ids {
			if got := done[name+" "+id]; got != 2 {
				t.Errorf("in two nights task %s was done %d times for organization %d, want 2", name, got, n)
			}
		}
	}
}

// TestTheLogOfANight: one line, and one for each organization that failed, with its id and
// what failed: of a panic its type, with the place it came from below it. No other keeps it
// from its round, it comes again the next night, and nothing of a customer or a visitor is in
// it.
func TestTheLogOfANight(t *testing.T) { // ORG-AC23, ORG-AC27, E14
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const many = 5
	f := newFolder(t, many)
	for n := range many {
		f.comes(n, 0, night.Add(-day), "m1", "s1")
	}
	whole, err := os.ReadFile(f.file(1))
	f.must(err)
	breaks := true
	r := f.starts(setup{nightly: []hosted.Nightly{{Name: "zz-task", Do: func(_ context.Context, o *orgs.Org) error {
		switch {
		case breaks && o.ID == f.ids[2]:
			panic("zz-panic")
		case breaks && o.ID == f.ids[3]:
			return errors.New("zz-reason")
		}
		return nil
	}}}})
	f.must(os.WriteFile(f.file(1), []byte("zz this is no database, and long enough to be read as one"), 0o600))
	// What a mail server says of an address it doesn't know has the address in it.
	f.answers(func(line string) error {
		if strings.HasPrefix(line, "email 4@") {
			return errors.New("550 5.1.1 <4@people.example>: zz-visitor@example.org is unknown")
		}
		return nil
	})
	lines := func(said string) (all []string) {
		for line := range strings.Lines(said) {
			all = append(all, strings.TrimSpace(line))
		}
		return all
	}
	private := func(said string) {
		t.Helper()
		var own strings.Builder
		for line := range strings.Lines(said) {
			if !strings.Contains(line, ".go:") { // the place of a panic, which can have an @ in it
				own.WriteString(line)
			}
		}
		said = own.String()
		for _, word := range []string{"@", "example", "zz-name", "zz-word", "zz-form", "zz-list", "zz-ada", "zz-panic"} {
			if strings.Contains(said, word) {
				t.Errorf("the log has %q in it:\n%s", word, said)
			}
		}
	}
	said := ownprocess.Logged(r.round)
	private(said)
	about := func(n int) (found []string) {
		for _, line := range lines(said) {
			if strings.Contains(line, f.ids[n]) {
				found = append(found, line)
			}
		}
		return found
	}
	for n, reason := range map[int]string{1: "", 2: "string", 3: "zz-reason"} {
		if got := about(n); len(got) != 1 || !strings.Contains(got[0], reason) || n > 1 && !strings.Contains(got[0], "zz-task") {
			t.Errorf("E14 of organization %d, which failed, it says %q; want one line with what failed (%s)", n, got, reason)
		}
	}
	if !strings.Contains(said, "round_test.go") {
		t.Errorf("E14 of a panic it doesn't say where that was:\n%s", said)
	}
	if got := about(0); len(got) != 0 {
		t.Errorf("E14 of an organization with nothing wrong it says %q", got)
	}
	for _, n := range []int{0, 2, 3, 4} {
		f.is(fmt.Sprintf("E14 organization %d has", n), f.where(n), "m1 in, s1 in")
	}
	if !strings.Contains(said, "organizations 5, failed 3,") {
		t.Errorf("E14 of five one can't be opened and two fail, and the log says:\n%s", said)
	}
	f.roundWas("E14 with some that failed", night)

	breaks = false
	f.must(os.WriteFile(f.file(1), whole, 0o600))
	f.answers(nil)
	f.later(night.Add(day))
	said = ownprocess.Logged(r.round)
	private(said)
	if got := lines(said); len(got) != 1 || !strings.ContainsAny(got[0], "0123456789") {
		t.Errorf("a night in which all is well has these lines:\n%s\nwant one, with numbers", said)
	}
	f.is("E14 the one that could not be opened has the night after", f.where(1), "m1 in, s1 in")
}

// TestTheRoundGivesWay: no write of it is long. Between two of them whoever waits for the
// turn, a visitor or a page, has it. A write of 100 rows takes a few milliseconds.
func TestTheRoundGivesWay(t *testing.T) { // ORG-AC30, ORG-AC20, ORG-AC23
	t.Parallel()
	const many, short = 115, 100
	f := newFolder(t, 2)
	f.sql(0, "DELETE FROM steps", "UPDATE waitlists SET confirm_subject = ''") // nobody to tell
	f.comes(0, 0, night.Add(-day), "m1", "s1")
	f.many(0, many, "m1")
	f.many(0, 10, "s1")
	f.allows(0, 3*many)
	old := night.AddDate(0, -2, 0)
	f.comes(1, 0, old, "m1", "s1")
	f.holds(1, old, store.Allow(old, 0, many, theirDays), "h1")
	f.holds(1, old, store.Allowance{}, "u1")
	for _, id := range []string{"m1", "s1", "h1", "u1"} {
		f.many(1, many, id)
	}
	f.allows(1, 0)
	// Looked at from beside before each thing the round asks: what is fewer than before is
	// what the write between the two has changed.
	r := f.starts(setup{ends: -1})
	longest, before := 0, map[int]int{}
	looks := func() {
		for n := range 2 {
			var now int
			f.must(r.aside[n+1].QueryRow(`SELECT (SELECT count(*) FROM submissions WHERE is_held <> 0) +
				(SELECT count(*) FROM waitlist_entries WHERE waits_until <> '')`).Scan(&now))
			longest = max(longest, before[n]-now)
			before[n] = now
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if own := r.own[f.ids[0]]; own != nil && before[0] == 0 {
			own.SetMaxIdleConns(2) // all are in, and what else is asked for each is of no interest
		}
	}
	looks()
	if before[0] != many+12 || before[1] != 4*(many+1) {
		t.Fatalf("at first %v wait or are held, so this tests something else", before)
	}
	r.life.each = func() {
		if r.written() {
			looks()
		}
	}
	r.lives(func() { r.Round(context.Background()) })
	looks()
	if before[0] != 0 || before[1] != 0 {
		t.Errorf("ORG-AC20 after the round %d wait that have room, and %d are kept that are over", before[0], before[1])
	}
	if longest == 0 || longest > short {
		t.Errorf("the longest write of the round changed %d rows, want at most %d", longest, short)
	}
}

// TestAStopInTheMiddleOfARound: it ends after the piece it is at, is no whole round, and the
// program that is started next goes on with it. Nothing is lost, let in twice or told twice.
func TestAStopInTheMiddleOfARound(t *testing.T) { // ORG-AC20, ORG-AC27, E13
	t.Parallel()
	const many = 230 // of a form that has nobody to tell, and before them one that has
	f := newFolder(t, 3)
	f.comes(1, 0, night.Add(-2*day), "m1")
	f.fills(1, func(s *store.Store) error {
		if err := s.CreateForm(store.Form{ID: "quiet", Name: "zz-form"}); err != nil {
			return err
		}
		one := message(1, "m2", night.Add(-day))
		one.FormID = "quiet"
		_, err := s.TakeSubmission(one, store.Allow(night.Add(-day), 0, 0, theirDays))
		return err
	})
	f.many(1, many-2, "m2")
	f.allows(1, many)
	for _, n := range []int{0, 2} {
		f.comes(n, 0, night.Add(-day), "m1")
	}
	r := f.starts(setup{ends: -1})
	var once sync.Once
	var reached string // by the stop
	r.life.each = func() {
		var in int
		if err := r.aside[2].QueryRow("SELECT count(*) FROM submissions WHERE is_held = 0").Scan(&in); err == nil && in > 0 {
			once.Do(func() { reached = r.opened(); r.work.Stop() })
		}
	}
	r.lives(func() { r.Round(context.Background()) })
	in := strings.Count(f.where(1), " in")
	if in == 0 || in == many {
		t.Errorf("E13 stopped as the first were let in, %d of %d are; want it to end after the piece it is at", in, many)
	}
	f.is("E13 after the stop these were opened", r.opened(), reached)
	f.roundWas("E13 one that was cut short is none:", time.Time{})

	f.later(night.Add(time.Hour))
	r = f.starts(setup{})
	r.round()
	if in := strings.Count(f.where(1), " in"); in != many {
		t.Errorf("ORG-AC20 after the start %d of %d are in", in, many)
	}
	f.hasTold("ORG-AC20 after the start", append(both(1, "m1"), append(both(0, "m1"), both(2, "m1")...)...)...)
	own, main := f.counted(1)
	f.is("ORG-AC27 it counted", own, fmt.Sprintf("2027-03: %d and 0", many))
	f.is("ORG-AC27 the service has", main, own)
	f.roundWas("E13 the one that was whole:", night.Add(time.Hour))
}

// TestTwoRoundsAtOnceDoTheWorkOfOne: two programs with one folder, as while a new version
// takes over, and beside each what the service does each minute.
func TestTwoRoundsAtOnceDoTheWorkOfOne(t *testing.T) { // ORG-AC20, ORG-AC27
	t.Parallel()
	f := newFolder(t, 3)
	var want []string
	for n := range 3 {
		f.comes(n, 0, night.Add(-day-time.Hour), "s1")
		f.comes(n, 0, night.Add(-day), "m1", "m2", "m3")
		f.allows(n, 3)
		want = append(want, both(n, "m1", "m2")...)
		want = append(want, welcomed("s1")...)
	}
	rounds := []*running{f.starts(setup{}), f.starts(setup{})}
	var all sync.WaitGroup
	for _, r := range rounds {
		all.Go(func() { r.Round(context.Background()) })
		all.Go(func() { r.LookAtChanges(context.Background()) })
	}
	all.Wait()
	for _, r := range rounds {
		r.settled()
	}
	for n := range 3 {
		f.is("ORG-AC20 there is", f.where(n), "m1 in, m2 in, m3 waits, s1 in")
		own, main := f.counted(n)
		f.is("ORG-AC27 it counted", own, "2027-03: 3 and 0")
		f.is("ORG-AC27 the service has", main, own)
	}
	f.hasTold("ORG-AC20 by two at once", want...)
}

// TestWhenTheRoundIsDone: at half past three in UTC, and soon after a start when the last
// whole one is more than a day old. The clock is synctest's.
func TestWhenTheRoundIsDone(t *testing.T) { // ORG-AC27, ORG-AC23
	t.Parallel()
	at := func(day, hour, minute int) time.Time {
		return time.Date(2027, time.March, day, hour, minute, 0, 0, time.UTC)
	}
	for name, tc := range map[string]struct {
		last, start, until time.Time
		want               []time.Time // each may be a minute late
	}{
		"never before":           {start: at(1, 22, 0), until: at(3, 4, 0), want: []time.Time{at(1, 22, 0), at(2, 3, 30), at(3, 3, 30)}},
		"done last night":        {last: at(1, 3, 30), start: at(1, 22, 0), until: at(2, 4, 0), want: []time.Time{at(2, 3, 30)}},
		"missed last night":      {last: at(1, 3, 30), start: at(2, 21, 0), until: at(3, 4, 0), want: []time.Time{at(2, 21, 0), at(3, 3, 30)}},
		"off for a week":         {last: at(1, 3, 30), start: at(8, 12, 0), until: at(8, 14, 0), want: []time.Time{at(8, 12, 0)}},
		"started in the evening": {last: at(1, 20, 0), start: at(2, 20, 30), until: at(2, 23, 0), want: []time.Time{at(2, 20, 30)}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFolder(t, 1)
				if !tc.last.IsZero() {
					f.by(func(m *service.Main) error { return m.RoundDone(tc.last) })
				}
				time.Sleep(time.Until(tc.start))
				var mu sync.Mutex
				var got []time.Time
				r := f.starts(setup{clock: time.Now, nightly: []hosted.Nightly{{Name: "zz-when", Do: func(context.Context, *orgs.Org) error {
					mu.Lock()
					defer mu.Unlock()
					got = append(got, time.Now().UTC())
					return nil
				}}}})
				r.Start()
				support.Passes(time.Until(tc.until))
				mu.Lock()
				defer mu.Unlock()
				same := len(got) == len(tc.want)
				for i := 0; same && i < len(got); i++ {
					late := got[i].Sub(tc.want[i])
					same = late >= 0 && late <= time.Minute
				}
				if !same {
					t.Errorf("the rounds were at %v, want them at %v", got, tc.want)
				}
			})
		})
	}
}
