package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
			f.answers(func(line string) error {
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
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, who := range []string{look, round, byHand, install} {
		f, want := oneWaits(t, who)
		handed := map[string]int{}
		f.answers(func(line string) error {
			handed[line]++
			return fmt.Errorf("zz: %w", unsure{})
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

// TestAnInstallTriesAsOftenAsItIsAsked: nothing there is sent by itself, so whoever gives a
// message back once more asks for its notices, however often they failed.
func TestAnInstallTriesAsOftenAsItIsAsked(t *testing.T) { // ORG-AC29, GRD-AC23
	t.Parallel()
	f, want := oneWaits(t, install)
	f.answers(func(string) error { return errors.New("not now") })
	r := f.starts(setup{})
	r.sendsBy(install)
	for range store.SendTries + 1 {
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
				f.answers(func(line string) error {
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

// TestAfterAStopNothingMoreIsDeleted: the program is stopped at each step of a round. It ends
// after the write it is at, and the round is none.
func TestAfterAStopNothingMoreIsDeleted(t *testing.T) { // E13, ORG-AC23, ORG-AC27
	t.Parallel()
	f := newFolder(t, 1)
	old := night.AddDate(0, -2, 0)
	f.comes(0, 0, old, "m-old")
	f.holds(0, old, store.Allow(old, 9, 9, theirDays), "h-old")
	f.holds(0, old, store.Allowance{}, "u-old")
	f.allows(0, 0)
	stopped := func(at int) (steps, writes, tasks int, c *folder) {
		c = f.copied(t)
		r := c.starts(setup{ends: -1, nightly: []hosted.Nightly{{Name: "zz", Do: func(context.Context, *orgs.Org) error { tasks++; return nil }}}})
		gone := func() (n int) {
			f.must(r.aside[1].QueryRow("SELECT 3 - count(*) FROM submissions").Scan(&n))
			return n
		}
		before := -1 // until the stop
		r.life.each = func() {
			if r.life.at == at {
				before = gone()
				r.work.Stop()
			}
		}
		steps = r.lives(func() { r.Round(context.Background()) })
		if at > steps { // it was done sooner this time
			return steps, 0, tasks, c
		}
		return steps, gone() - max(before, 0), tasks, c
	}
	steps, all, tasks, _ := stopped(0)
	if all != 3 || tasks != 1 || steps < 10 {
		t.Fatalf("with no stop %d are deleted in %d steps, and %d tasks are done; want 3 and 1", all, steps, tasks)
	}
	for at := steps; at > 0; at -= 2 {
		_, gone, tasks, c := stopped(at)
		if gone > 1 {
			t.Errorf("E13 stopped at step %d of %d it still deletes %d times, want once at most", at, steps, gone)
		}
		if !c.lastRound().IsZero() && at < steps-3 {
			t.Errorf("ORG-AC27 stopped at step %d of %d it is a whole round, with %d tasks done", at, steps, tasks)
		}
	}
}
