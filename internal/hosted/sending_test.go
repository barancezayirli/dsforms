package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// What becomes of a notice that breaks, that may have arrived, or that a stop cut off
// (ORG-AC20, E4, E13). The driver is in background_test.go.

// ways are each way a notice goes, by the begin of its line.
var ways = []string{"email 0@", "chat", "email s"}

// oneWaits has m1 and s1 wait, and m1 is held instead where a person is to give it back.
func oneWaits(t *testing.T, who string) (f *folder, want []string) {
	t.Helper()
	if who == byHand || who == install {
		f = newFolder(t, 1)
		f.holds(0, night.Add(-day), store.Allow(night.Add(-day), 9, 9, theirDays), "m1")
		return f, both(0, "m1")
	}
	f = waiting(t, "m1", "s1")
	f.allows(0, 5)
	return f, append(both(0, "m1"), welcomed("s1")...)
}

// sendsBy has whoever it is send what oneWaits left.
func (r *running) sendsBy(who string) {
	r.t.Helper()
	if who == byHand || who == install {
		r.givesBack(0, who == install, "m1")
	} else {
		r.begins(who)
	}
	r.settled()
}

// brokenHere is what a mailer does that breaks on what a visitor typed.
func brokenHere() { panic(errors.New("zz-panic zz-visitor@example.org")) }

// TestTheLogOfANoticeThatBreaks says where that was. On the hosted service it has the type of
// what broke and not its words, which can be a visitor's. Everything else goes out.
func TestTheLogOfANoticeThatBreaks(t *testing.T) { // E14, ORG-AC20
	if ownprocess.Is(t) { // it reads the log
		breaks(t, look, round)
	}
}

// TestTheLogOfANoticeThatBreaksForAPage, of the service and of an install.
func TestTheLogOfANoticeThatBreaksForAPage(t *testing.T) { // E14, T15-AC2, ORG-AC20
	if ownprocess.Is(t) {
		breaks(t, byHand, install)
	}
}

func breaks(t *testing.T, all ...string) {
	for _, who := range all {
		for _, way := range ways {
			if way == "email s" && (who == byHand || who == install) {
				continue // of a sign-up nothing is done by hand
			}
			f, want := oneWaits(t, who)
			broke := 0
			f.answersInTurn(func(line string) error {
				if strings.HasPrefix(line, way) && broke == 0 {
					broke++
					brokenHere()
				}
				return nil
			})
			r := f.starts(setup{})
			said := ownprocess.Logged(func() { r.sendsBy(who) })
			what := fmt.Sprintf("%s, %q", who, way)
			if broke != 1 || !strings.Contains(said, "brokenHere") || !strings.Contains(said, "sending_test.go") {
				t.Errorf("E14 %s: the log doesn't say where it broke:\n%s", what, said)
			}
			if who == install {
				if !strings.Contains(said, "zz-panic") {
					t.Errorf("T15-AC2 %s: the log of an install doesn't say what broke:\n%s", what, said)
				}
			} else if strings.Contains(said, "zz-") || !strings.Contains(said, "errorString") {
				t.Errorf("E14 %s: the log has the words of what broke, or lacks its type:\n%s", what, said)
			}
			if got := len(f.asTold()); got != len(want)-1 {
				t.Errorf("ORG-AC20 %s: beside it %d notices went out, want %d", what, got, len(want)-1)
			}
			r.stops()
		}
	}
}

// TestATaskThatFailsKeepsNoOtherFromRunning, of the same organization or of another, and the
// log says of each that failed.
func TestATaskThatFailsKeepsNoOtherFromRunning(t *testing.T) { // E14, the place of T9 and T14
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	f := newFolder(t, 2)
	done := map[string]int{}
	task := func(name string, does func() error) hosted.Nightly {
		return hosted.Nightly{Name: name, Do: func(_ context.Context, o *orgs.Org) error { done[name]++; return does() }}
	}
	r := f.starts(setup{nightly: []hosted.Nightly{
		task("zz-one", func() error { return errors.New("zz-first") }),
		task("zz-two", func() error { panic("zz-second") }),
		task("zz-three", func() error { return errors.New("zz-third") }),
		task("zz-four", func() error { return nil }),
	}})
	said := ownprocess.Logged(r.round)
	if want := map[string]int{"zz-one": 2, "zz-two": 2, "zz-three": 2, "zz-four": 2}; !maps.Equal(done, want) {
		t.Errorf("E14 of two organizations these tasks were done: %v, want %v", done, want)
	}
	for _, word := range []string{"zz-one", "zz-first", "zz-two", "zz-three", "zz-third"} {
		if got := strings.Count(said, word); got != 2 {
			t.Errorf("E14 the log says %q %d times, want it of both organizations:\n%s", word, got, said)
		}
	}
	if !strings.Contains(said, "organizations 2, failed 2,") {
		t.Errorf("E14 the line of the night doesn't say that two failed:\n%s", said)
	}
}

// unsure is what a mailer says of an email that was handed over and never confirmed.
type unsure struct{}

func (unsure) Error() string       { return "zz-no answer" }
func (unsure) Unconfirmed() string { return "zz" }

// TestANoticeThatMayHaveArrivedIsNotSentAgain, not by a round, and not when the message is
// marked as spam and given back.
func TestANoticeThatMayHaveArrivedIsNotSentAgain(t *testing.T) { // ORG-AC20, ORG-R13
	if ownprocess.Is(t) { // it reads the log
		mayHaveArrived(t, unsure{})
	}
}

// TestANoticeCutOffTooLateIsNotSentAgain: a stop came as it was handed over already.
func TestANoticeCutOffTooLateIsNotSentAgain(t *testing.T) { // ORG-AC20, ORG-R13, E13
	if ownprocess.Is(t) {
		mayHaveArrived(t, errors.Join(context.Canceled, unsure{}))
	}
}

func mayHaveArrived(t *testing.T, err error) {
	for _, who := range []string{look, round, byHand, install} {
		f, want := oneWaits(t, who)
		handed := map[string]int{}
		f.answersInTurn(func(line string) error {
			handed[line]++
			return fmt.Errorf("zz: %w", err)
		})
		r := f.starts(setup{})
		said := ownprocess.Logged(func() { r.sendsBy(who) })
		if who == round && !strings.Contains(said, fmt.Sprintf("sent 0, to be tried again 0, given up 0, unsure %d", len(want))) {
			t.Errorf("the line of the night doesn't say that %d are unsure:\n%s", len(want), said)
		}
		for n := range 2 {
			f.later(night.Add(time.Duration(n+1) * day))
			if who != install {
				r.round()
			}
			r.marks(0, "m1")
			r.givesBack(0, who == install, "m1")
			r.settled()
		}
		for _, line := range want {
			if handed[line] != 1 {
				t.Errorf("ORG-AC20 %s: %q was handed over %d times, and may have arrived the first time; want once", who, line, handed[line])
			}
		}
		r.stops()
	}
}

// TestAnInstallTriesAsOftenAsItIsAsked: whoever gives a message back once more asks for its
// notices, until they were tried as often as a step is (ACT-AC6, ACT-AC12).
func TestAnInstallTriesAsOftenAsItIsAsked(t *testing.T) { // ORG-AC29, GRD-AC23
	t.Parallel()
	f, want := oneWaits(t, install)
	f.answers(func(string) error { return errors.New("not now") })
	r := f.starts(setup{})
	r.sendsBy(install)
	for range triedAtMost - 2 { // the one before and the one after are the others
		r.marks(0, "m1")
		r.sendsBy(install)
	}
	f.hasTold("GRD-AC23 while nothing arrives")
	f.answers(nil)
	r.marks(0, "m1")
	r.sendsBy(install)
	f.hasTold("GRD-AC23 asked once more", want...)
}

// TestAStopSaysWhatItLeaves: each notice counts while it is under way, by what it is, and
// one that the stop cut off counts as given up.
func TestAStopSaysWhatItLeaves(t *testing.T) { // E13, ORG-AC20
	t.Parallel()
	for _, who := range []string{look, round, byHand} {
		for _, way := range ways {
			if way == "email s" && who == byHand {
				continue
			}
			t.Run(who+", "+strings.Trim(way, "@"), func(t *testing.T) {
				t.Parallel()
				f, _ := oneWaits(t, who)
				var r *running
				var under map[string]int
				f.answersInTurn(func(line string) error {
					if !strings.HasPrefix(line, way) || under != nil {
						return nil
					}
					over, cancel := context.WithCancel(context.Background())
					cancel()
					under = r.work.Wait(over)
					r.work.Stop()
					return fmt.Errorf("zz: %w", context.Canceled)
				})
				r = f.starts(setup{})
				r.sendsBy(who)
				kind := "email"
				if way == "chat" {
					kind = "webhook"
				}
				if under[kind] < 1 {
					t.Errorf("E13 with one %s under way %v is said to be", kind, under)
				}
				if got := r.work.GivenUp(); !maps.Equal(got, map[string]int{kind: 1}) {
					t.Errorf("E13 a stop cut one %s off, and says %v", kind, got)
				}
			})
		}
	}
}

// TestAfterAStopNothingMoreIsDeleted: the program is stopped at every third step of a round. It ends
// after the write it is at, and the round is none.
func TestAfterAStopNothingMoreIsDeleted(t *testing.T) { // E13, ORG-AC23, ORG-AC27
	t.Parallel()
	f := newFolder(t, 1)
	old := night.AddDate(0, -2, 0)
	f.comes(0, 0, old, "m-old")
	f.holds(0, old, store.Allow(old, 9, 9, theirDays), "h-old")
	f.holds(0, old, store.Allowance{}, "u-old")
	f.allows(0, 0)
	stopped := func(at int) (steps, writes, tasks int, early bool, c *folder) { // early: before its task began
		c = f.copied(t)
		r := c.starts(setup{ends: -1, nightly: []hosted.Nightly{{Name: "zz", Do: func(context.Context, *orgs.Org) error { tasks++; return nil }}}})
		gone := func() (n int) {
			f.must(r.aside[1].QueryRow("SELECT 3 - count(*) FROM submissions").Scan(&n))
			return n
		}
		before := -1 // until the stop
		r.life.each = func() {
			if r.life.at == at {
				before, early = gone(), tasks == 0
				r.work.Stop()
			}
		}
		steps = r.lives(func() { r.Round(context.Background()) })
		if at > steps { // it was done sooner this time
			return steps, 0, tasks, false, c
		}
		return steps, gone() - max(before, 0), tasks, early, c
	}
	steps, all, tasks, _, _ := stopped(0)
	if all != 3 || tasks != 1 || steps < 10 {
		t.Fatalf("with no stop %d are deleted in %d steps, and %d tasks are done; want 3 and 1", all, steps, tasks)
	}
	for at := steps; at > 0; at -= 3 {
		_, gone, tasks, early, c := stopped(at)
		if gone > 1 {
			t.Errorf("E13 stopped at step %d of %d it still deletes %d times, want once at most", at, steps, gone)
		}
		if early && (tasks > 0 || !c.lastRound().IsZero()) {
			t.Errorf("ORG-AC27 stopped at step %d of %d, before its task, the round was whole at %v, and %d tasks were done; want none", at, steps, c.lastRound(), tasks)
		}
	}
}

// TestAStopEndsTheDeletingOfMany after the piece it is at: hundreds go in many writes.
func TestAStopEndsTheDeletingOfMany(t *testing.T) { // E13, ORG-AC23
	t.Parallel()
	const waits, piece = 450, 100
	f := newFolder(t, 1)
	f.allows(0, 0)
	f.comes(0, 0, night.AddDate(0, -2, 0), "m1")
	f.many(0, waits-1, "m1")
	r := f.starts(setup{ends: -1})
	before := 0 // that were gone as it was stopped
	r.life.each = func() {
		if before > 0 || !r.written() {
			return
		}
		f.must(r.aside[1].QueryRow("SELECT ? - count(*) FROM submissions", waits).Scan(&before))
		if before > 0 {
			r.work.Stop()
		}
	}
	r.lives(func() { r.Round(context.Background()) })
	left := f.list(0, "SELECT count(*) FROM submissions")
	if before == 0 || before > piece {
		t.Fatalf("it was stopped with %d gone, so this tests nothing", before)
	}
	if least := waits - before - piece; left != fmt.Sprint(waits-before) && left != fmt.Sprint(least) {
		t.Errorf("E13 stopped with %d of %d deleted, %s are left; want %d or more", before, waits, left, least)
	}
}

// TestAfterAStopNothingElseBegins: a notice is under way as the stop comes, or a task of the
// night. It is done to its end, no other message or task is begun, and the next start does the rest.
func TestAfterAStopNothingElseBegins(t *testing.T) { // E13, ORG-AC20
	t.Parallel()
	for _, who := range []string{look, round} {
		t.Run("a notice of "+who, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "m2", "m3", "s1", "s2")
			f.allows(0, 9)
			var r *running
			f.answers(func(string) error { r.work.Stop(); return nil })
			r = f.starts(setup{})
			r.sendsBy(who)
			if got := f.asTold(); len(got) == 0 || slices.ContainsFunc(got, func(line string) bool { return !strings.HasSuffix(line, " m1") }) {
				t.Errorf("E13 stopped with the first notice of m1 under way, these went out: %q, want none of another", got)
			}
			r.stops()
			f.answers(nil)
			f.later(night.Add(time.Minute))
			r = f.starts(setup{})
			r.looks()
			r.round()
			f.hasTold("ORG-AC20 after the next start", append(both(0, "m1", "m2", "m3"), welcomed("s1", "s2")...)...)
		})
	}
	t.Run("a task", func(t *testing.T) {
		t.Parallel()
		f := newFolder(t, 2)
		done := 0
		var r *running
		task := hosted.Nightly{Name: "zz", Do: func(context.Context, *orgs.Org) error { done++; r.work.Stop(); return nil }}
		r = f.starts(setup{nightly: []hosted.Nightly{task, task}})
		r.round()
		if done != 1 {
			t.Errorf("E13 stopped with the first task under way, %d were done, want it alone", done)
		}
		f.roundWas("ORG-AC27 one that was cut short is none:", time.Time{})
	})
}

// TestTheLogSaysOnceWhatALookCanNotDo: it looks each minute, and would say it each minute.
// Once that has gone well, the next time is news again.
func TestTheLogSaysOnceWhatALookCanNotDo(t *testing.T) { // E14, E15
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	f := waiting(t, "m1")
	f.allows(0, 5)
	r := f.starts(setup{})
	const breaks, ends = "ALTER TABLE tally RENAME TO zz_tally; CREATE VIEW tally AS SELECT * FROM zz_none", "DROP VIEW tally; ALTER TABLE zz_tally RENAME TO tally"
	says := func(when string, want int) {
		t.Helper()
		said := ownprocess.Logged(func() { r.looks(); r.looks(); r.looks() })
		if got := strings.Count(said, f.ids[0]); got != want {
			t.Errorf("E14 %s three looks say of the organization %d times what they can't do, want %d:\n%s", when, got, want, said)
		}
	}
	f.sql(0, breaks)
	says("with a database that can't be written", 1)
	f.sql(0, ends)
	says("with all well", 0)
	f.comes(0, 0, night.Add(-day), "m2")
	f.sql(0, breaks)
	f.allows(0, 6)
	says("when it can't be written again", 1)
}

// TestTheLogNamesWhoseNoticesAreInTrouble: a message can't be claimed there, and so goes out
// to nobody. All else does, there and in the other organization, and it goes out itself once
// it can be claimed.
func TestTheLogNamesWhoseNoticesAreInTrouble(t *testing.T) { // E14, ORG-AC20
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, who := range []string{look, round} {
		f := newFolder(t, 2)
		for n := range 2 {
			f.comes(n, 0, night.Add(-day), "m1", "m2", "s1")
		}
		if who == look {
			f.allows(0, 5)
			f.allows(1, 5)
		}
		f.sql(0, "CREATE TRIGGER zz_no BEFORE UPDATE OF claimed_until ON runs WHEN NEW.submission_id = 'm1' AND NEW.kind = 'email' AND NEW.claimed_until <> '' BEGIN SELECT RAISE(ABORT, 'zz-no'); END")
		r := f.starts(setup{})
		said := ownprocess.Logged(func() { r.sendsBy(who); r.sendsBy(who) })
		times := map[string]int{look: 1, round: 2}[who] // a look says the same but once
		if got := strings.Count(said, "claim the email of submission m1"); got != times || strings.Count(said, f.ids[0]) != times || strings.Contains(said, f.ids[1]) {
			t.Errorf("E14 %s, twice: the log should name the organization that is in trouble %d times, and not the other:\n%s", who, times, said)
		}
		most := slices.Concat(byChat(0, "m1"), both(0, "m2"), welcomed("s1"), both(1, "m1", "m2"), welcomed("s1"))
		f.hasTold("ORG-AC20 "+who+", with m1 in trouble", most...)
		f.sql(0, "DROP TRIGGER zz_no")
		r.sendsBy(who)
		f.hasTold("ORG-AC20 "+who+", once it can be claimed", append(most, byEmail(0, "m1")...)...)
		r.stops()
	}
}

// TestTheLineOfTheNight has how much was done, of all organizations together.
func TestTheLineOfTheNight(t *testing.T) { // ORG-AC20, ORG-AC23, E14
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	f := newFolder(t, 2)
	f.comes(0, 0, night.Add(-day), "m1", "m2", "s1")
	old := night.AddDate(0, -2, 0)
	f.comes(1, 0, old, "m-old", "s-old")
	f.holds(1, old, store.Allow(old, 9, 9, theirDays), "h-old")
	f.allows(1, 0)
	f.answers(func(line string) error {
		if line == byChat(0, "m1")[0] {
			return errors.New("no answer")
		}
		return nil
	})
	r := f.starts(setup{})
	const want = "organizations 2, failed 0, let in 3, deleted 3, sent 4, to be tried again 1, given up 0, unsure 0"
	if said := ownprocess.Logged(r.round); !strings.Contains(said, want) {
		t.Errorf("the log says of the night:\n%s\nwant %q", said, want)
	}
}

// TestTheLogOfANoticeThatFailsForAPage has a line for each way of a message that somebody gave
// back, of the service and of an install. It has none for what a stop cut off, and none where
// all is well.
func TestTheLogOfANoticeThatFailsForAPage(t *testing.T) { // E14, GRD-AC23
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, who := range []string{byHand, install} {
		for what, tc := range map[string]struct {
			answer error
			full   bool // it can't be noted that it was told
			says   []string
		}{
			"all well":          {},
			"no answer":         {answer: errors.New("zz-no answer"), says: []string{"email failed for submission m1: zz-no answer", "webhook failed for submission m1: zz-no answer"}},
			"cut off":           {answer: fmt.Errorf("zz: %w", context.Canceled)},
			"it can't be noted": {full: true, says: []string{"note what was told"}},
		} {
			f, _ := oneWaits(t, who)
			over := f.now().Add(store.ClaimedFor)
			f.answers(func(string) error {
				if tc.full { // it is written once more, a second later, and then the claim is over
					f.later(over.Add(-2 * time.Second))
				}
				return tc.answer
			})
			if tc.full {
				f.sql(0, "CREATE TRIGGER zz_no BEFORE UPDATE OF state ON runs WHEN NEW.state = 'done' AND NEW.kind = 'email' BEGIN SELECT RAISE(ABORT, 'zz-no'); END")
			}
			r := f.starts(setup{})
			said := ownprocess.Logged(func() { r.sendsBy(who) })
			if got := strings.Count(said, "\n"); got != len(tc.says) {
				t.Errorf("E14 %s, %s: the log has %d lines, want %d:\n%s", who, what, got, len(tc.says), said)
			}
			for _, line := range tc.says {
				if !strings.Contains(said, line) {
					t.Errorf("E14 %s, %s: the log lacks %q:\n%s", who, what, line, said)
				}
			}
			r.stops()
		}
	}
}
