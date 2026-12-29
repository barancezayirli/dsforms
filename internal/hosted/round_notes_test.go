package hosted_test

import (
	"context"
	"database/sql/driver"
	"fmt"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The notes that steps are due, which a round makes for those it lets in (T32 of phase 4).

// whileWritten is told what a trigger says, before the write that the trigger is of has ended.
var whileWritten atomic.Pointer[func(says string)]

func init() {
	sqlite.MustRegisterScalarFunction("zz_while_written", 1, func(_ *sqlite.FunctionContext, says []driver.Value) (driver.Value, error) {
		if do := whileWritten.Load(); do != nil {
			(*do)(fmt.Sprint(says[0]))
		}
		return int64(0), nil
	})
}

// TestTheRoundNotesTheStepsOfManyAtOnce: visitors wait for the same turn to write to the main database, and
// a write of each organization would have the round wait behind them again and again. Each is noted before
// anything of it is let in: a program that ends right then is started again, and knows whom to tell.
func TestTheRoundNotesTheStepsOfManyAtOnce(t *testing.T) { // T32, ORG-AC30, E12, ACT-AC14
	const many, few = 130, 13
	f := newFolder(t, many)
	for n := range many {
		f.comes(n, 0, night.Add(-day), "m1")
		f.sql(n, "CREATE TRIGGER zz_in AFTER UPDATE OF is_held ON submissions BEGIN SELECT zz_while_written('in "+f.ids[n]+"'); END")
	}
	r := f.starts(setup{still: true})
	for _, when := range []string{"INSERT", "UPDATE"} {
		f.sql(-1, "CREATE TRIGGER zz_noted_"+when+" AFTER "+when+" ON steps_due BEGIN SELECT zz_while_written('noted '||NEW.organization_id); END")
	}
	other, err := support.Open(f.file(-1))
	f.must(err)
	defer other.Close()
	other.SetMaxOpenConns(1) // which has a number of its own for how often somebody else wrote
	var mu sync.Mutex
	writes, noted, in := map[int]bool{}, map[string]bool{}, map[string]bool{}
	look := func(says string) {
		mu.Lock()
		defer mu.Unlock()
		what, id, _ := strings.Cut(says, " ")
		if what == "noted" {
			var before int
			if err := other.QueryRow("PRAGMA data_version").Scan(&before); err != nil {
				t.Error(err)
			}
			writes[before], noted[id] = true, true
			return
		}
		var there int
		if err := other.QueryRow("SELECT count(*) FROM steps_due WHERE organization_id = ?", id).Scan(&there); err != nil {
			t.Error(err)
		}
		if in[id] = true; there == 0 {
			t.Errorf("ACT-AC14 a message of %s is let in, and nobody could know yet that its steps are due", id)
		}
	}
	whileWritten.Store(&look)
	defer whileWritten.Store(nil)
	r.round()
	mu.Lock()
	defer mu.Unlock()
	if len(in) != many || len(noted) != many {
		t.Errorf("of %d organizations %d had a message let in and %d were noted, want all", many, len(in), len(noted))
	}
	if len(writes) > few {
		t.Errorf("E12 the notes of %d organizations are %d writes, want %d at most", many, len(writes), few)
	}
}

// TestTheRoundLetsNobodyInWhoCanNotBeNoted: what waits goes on waiting there, and is let in and told of by
// the next round that can note it. It keeps no other organization out.
func TestTheRoundLetsNobodyInWhoCanNotBeNoted(t *testing.T) { // T32, ACT-AC14, ORG-AC27, ORG-AC20
	t.Parallel()
	for what, refused := range map[string][]int{"one": {1}, "all": {0, 1, 2}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 3)
			var all, told []string
			for n := range 3 {
				f.comes(n, 0, night.Add(-day), "m1")
				all = append(all, both(n, "m1")...)
				if !slices.Contains(refused, n) {
					told = append(told, both(n, "m1")...)
				}
			}
			r := f.starts(setup{})
			for _, n := range refused {
				for _, when := range []string{"INSERT", "UPDATE"} {
					f.sql(-1, fmt.Sprintf("CREATE TRIGGER zz_%s_%d BEFORE %s ON steps_due WHEN NEW.organization_id = '%s' BEGIN SELECT RAISE(ABORT, 'no room'); END", when, n, when, f.ids[n]))
				}
			}
			r.round()
			for n := range 3 {
				want := "m1 in"
				if slices.Contains(refused, n) {
					want = "m1 waits"
				}
				f.is(fmt.Sprint("ACT-AC14 of organization ", n), f.where(n), want)
			}
			f.hasTold("ACT-AC14 while they can't be noted", told...)
			for _, n := range refused {
				f.sql(-1, fmt.Sprintf("DROP TRIGGER zz_INSERT_%d", n), fmt.Sprintf("DROP TRIGGER zz_UPDATE_%d", n))
			}
			r.round()
			for n := range 3 {
				f.is(fmt.Sprint("ORG-AC20 once it can be noted, of organization ", n), f.where(n), "m1 in")
			}
			f.hasTold("ORG-AC20 once they can be noted", all...)
		})
	}
}

// comesIn are the ways in which a message of organizations 0 and 1 is let in: the note that its steps are
// due is made before, and a piece of a round takes its time from there to the last of them.
var comesIn = map[string]func(r *running){
	"the night":     func(r *running) { r.Round(context.Background()) },
	"a bigger plan": func(r *running) { r.LookAtChanges(context.Background()) },
	"a page":        func(r *running) { r.arrives(0, "zz-word"); r.arrives(1, "zz-word") },
}

// meanwhile are the ways in which a note of steps is moved or taken away.
var meanwhile = map[string]struct {
	older bool // each has a step of an older message, to be tried again in six hours
	do    func(r *running, id string)
}{
	"the look of a minute, with an older step for later": {true, func(r *running, _ string) { r.SendMail(context.Background()) }},
	"the look of a minute, with nothing else there":      {false, func(r *running, _ string) { r.SendMail(context.Background()) }},
	"a step of another message ends": {false, func(r *running, id string) {
		if err := r.orgs.Use(context.Background(), id, func(o *orgs.Org) error { r.Limits(o).Ran(); return nil }); err != nil {
			r.t.Error(err)
		}
	}},
}

// aPieceComes is a folder with two organizations, each with a message that waits and has room now. Only
// for a bigger plan is it noted that they are to be looked at, which after a stop brings somebody too.
func aPieceComes(t *testing.T, way string, older bool) *folder {
	t.Helper()
	f := newFolder(t, 2)
	for n := range 2 {
		if older {
			f.comes(n, 9, night.Add(-2*day), "m0")
			f.sql(n, "UPDATE runs SET state = 'waits', tries = 4, said = 'It was not taken', not_before = '"+
				night.Add(6*time.Hour).Format(time.DateTime)+"' WHERE submission_id = 'm0' AND place = 1")
		}
		f.comes(n, 0, night.Add(-day), "m1")
		if way == "a bigger plan" {
			f.allows(n, 9)
		}
		for _, when := range []string{"INSERT", "UPDATE OF is_held"} {
			f.sql(n, "CREATE TRIGGER zz_"+when[:6]+" AFTER "+when+" ON submissions BEGIN SELECT zz_while_written('"+f.ids[n]+"'); END")
		}
	}
	return f
}

// whileOneComes lets in, and as each message is written, before that write has ended, two minutes go by
// and does is done to its end. It gives says the organization, before and after that.
func (r *running) whileOneComes(in func(r *running), does func(r *running, id string), says func(id, when string)) {
	label := "zz " + r.t.Name()
	comes := func(id string) {
		says(id, "as it is let in")
		r.later(r.now().Add(2 * time.Minute))
		pprof.Do(context.Background(), pprof.Labels("zz", label), func(context.Context) { does(r, id) })
		if err := support.Until("what goes on meanwhile to end", func() (bool, string, error) {
			return !support.StandsIn(label, ".(*Work).InTurn.func1"), "it is under way", nil
		}); err != nil {
			r.t.Error(err)
		}
		says(id, "two minutes later, while it is let in")
	}
	whileWritten.Store(&comes)
	defer whileWritten.Store(nil)
	in(r)
}

// TestNoNoteIsMovedWhileAMessageComes: the note says when its steps are due from before it is let in until
// it is stored. Whatever is done about the note meanwhile leaves it there and makes it no later, or a
// program that ends right after has nobody who tells of the message in time.
func TestNoNoteIsMovedWhileAMessageComes(t *testing.T) { // T32, ACT-AC14, ACT-AC12, E5
	for way, in := range comesIn {
		for what, one := range meanwhile {
			t.Run(way+", "+what, func(t *testing.T) {
				f := aPieceComes(t, way, one.older)
				r := f.starts(setup{still: true})
				other, err := support.Open(f.file(-1))
				f.must(err)
				defer other.Close()
				looked := map[string]bool{}
				r.whileOneComes(in, one.do, func(id, when string) {
					looked[id] = true
					var due string
					err := other.QueryRow("SELECT coalesce((SELECT CAST(due AS TEXT) FROM steps_due WHERE organization_id = ?), 'never')", id).Scan(&due)
					if last := f.now().Add(time.Minute).Format(time.DateTime); err != nil || due > last { // "never" too
						t.Errorf("ACT-AC14 %s its steps are noted for %s, %v, want %s or before", when, due, err, last)
					}
				})
				r.settled()
				if len(looked) != 2 {
					t.Errorf("of %d organizations a message was let in, want 2", len(looked))
				}
			})
		}
	}
}

// TestKilledAfterTheNoteAMessageIsToldOfInAMinute, whatever step was the last, though the look of a minute
// came between the note and the letting in, and found an older step for later.
func TestKilledAfterTheNoteAMessageIsToldOfInAMinute(t *testing.T) { // T32, ACT-AC14, ACT-AC12, E5
	const ofM1 = "SELECT count(*) FROM runs r JOIN submissions m ON m.id = r.submission_id WHERE m.id = 'm1' AND m.is_held = 0 AND r.state = 'waits'"
	for _, way := range []string{"the night", "a bigger plan"} {
		t.Run(way, func(t *testing.T) {
			one := meanwhile["the look of a minute, with an older step for later"]
			var owed atomic.Int32
			t.Cleanup(func() {
				if owed.Load() == 0 {
					t.Error("it was never killed between letting in and telling, so this tests nothing")
				}
			})
			killedAtEach(t, aPieceComes(t, way, true), func(r *running) {
				first := true
				r.whileOneComes(comesIn[way], func(r *running, id string) {
					if first {
						first = false
						one.do(r, id)
					}
				}, func(string, string) {})
			}, func(t *testing.T, f *left) {
				var free []int // whose message is in, and nobody was telling of it
				for n := range 2 {
					if f.list(n, ofM1) != "0" && f.list(n, ofM1+" AND r.claimed_until <> ''") == "0" {
						free = append(free, n)
						owed.Add(1)
					}
				}
				r := f.starts(setup{})
				for range 2 {
					f.later(f.now().Add(time.Minute))
					r.dues()
				}
				for _, n := range free {
					f.is(fmt.Sprintf("ACT-AC14 two minutes after the start, steps of organization %d that wait", n), f.list(n, ofM1), "0")
				}
				if way == "a bigger plan" {
					for n := range 2 {
						f.is("ACT-AC7 after the start let in is", f.list(n, "SELECT count(*) FROM submissions WHERE id = 'm1' AND is_held = 0"), "1")
					}
				}
			})
		})
	}
}

// TestNotesThatGetNoTurnAreWrittenOnceMore: another program can have the turn to write for longer than a
// write waits, and those of a whole piece would wait for the next night.
func TestNotesThatGetNoTurnAreWrittenOnceMore(t *testing.T) { // T32, ORG-AC27, ORG-AC20, E15
	t.Parallel()
	for way, in := range map[string]func(r *running){"the night": comesIn["the night"], "a bigger plan": comesIn["a bigger plan"]} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 3)
			var all []string
			for n := range 3 {
				f.comes(n, 0, night.Add(-day), "m1")
				f.allows(n, 9)
				all = append(all, both(n, "m1")...)
			}
			r := f.starts(setup{})
			q := dbfail.Watch(t, r.base.DB())
			tried := 0
			q.During(func(int) bool {
				if !strings.Contains(string(debug.Stack()), ".StepsDueOfMany(") {
					return false
				}
				tried++
				return tried == 1
			}, func() { in(r); r.settled() })
			q.Unwatched(func() {
				for n := range 3 {
					f.is(fmt.Sprint("ORG-AC27 of organization ", n), f.where(n), "m1 in")
				}
				f.hasTold("ORG-AC20 in that round", all...)
			})
		})
	}
}

// TestTheRestOfANightNeedsNoNote: who can't be noted has nobody let in, and all else of the night. What
// has room and could not be let in is not deleted, though its last day is over.
func TestTheRestOfANightNeedsNoNote(t *testing.T) { // T32, ORG-AC27, ORG-AC23, ORG-AC20, E9
	t.Parallel()
	for what, refused := range map[string][]int{"one": {1}, "all": {0, 1, 2}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 3)
			long := night.AddDate(0, -3, 0)
			for n := range 3 {
				f.holds(n, long, store.Allow(long, 9, 9, theirDays), "h-old")
				f.comes(n, 0, long, "m-old")
				f.comes(n, 9, night.Add(-day), "m-in")
				f.sql(n, "UPDATE runs SET state = 'waits', tries = 1, said = 'It was not taken' WHERE submission_id = 'm-in' AND kind = 'email'")
				f.allows(n, 9)
			}
			f.sql(-1, "DELETE FROM usage")
			var mu sync.Mutex
			did := map[string]int{}
			r := f.starts(setup{nightly: []hosted.Nightly{{Name: "zz", Do: func(_ context.Context, o *orgs.Org) error {
				mu.Lock()
				defer mu.Unlock()
				did[o.ID]++
				return nil
			}}}})
			for _, n := range refused {
				for _, when := range []string{"INSERT", "UPDATE"} {
					f.sql(-1, fmt.Sprintf("CREATE TRIGGER zz_%s_%d BEFORE %s ON steps_due WHEN NEW.organization_id = '%s' BEGIN SELECT RAISE(ABORT, 'no room'); END", when, n, when, f.ids[n]))
				}
			}
			r.round()
			var told []string
			for n := range 3 {
				want := "m-in in, m-old in"
				if slices.Contains(refused, n) {
					want = "m-in in, m-old waits"
				} else {
					told = append(told, both(n, "m-old")...)
				}
				told = append(told, byEmail(n, "m-in")...)
				of := fmt.Sprintf(" of organization %d", n)
				f.is("ORG-AC23 all"+of, f.where(n), want)
				f.is("ORG-AC27 the other work of a night"+of, fmt.Sprint(did[f.ids[n]], " times"), "1 times")
				if _, main := f.counted(n); !strings.Contains(main, "2027-03: 1 and 0") {
					t.Errorf("ORG-AC27 the service has the count%s as %q, want that of this month", of, main)
				}
			}
			f.hasTold("ORG-AC20 that night", told...)
		})
	}
}
