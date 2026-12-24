package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A stop of the program cuts off what it is sending, and a kill leaves it. What was owed goes
// out soon after the next start, once (ORG-AC20, E4, E13). The driver is in background_test.go.

// TestWhatAStopCutOffGoesOutAfterTheStart: the program is stopped as it hands a notice over,
// and started a minute later. One that was cut off was not tried, however often that happens.
func TestWhatAStopCutOffGoesOutAfterTheStart(t *testing.T) { // ORG-AC20, ORG-R13, E4, E13
	t.Parallel()
	cutOff(t, look)
}

// TestWhatAStopCutOffOfTheNightOrAPage: what a person had sent goes out with the next night.
func TestWhatAStopCutOffOfTheNightOrAPage(t *testing.T) { // ORG-AC20, ORG-R13, E4, E13
	t.Parallel()
	cutOff(t, round, byHand)
}

func cutOff(t *testing.T, all ...string) {
	for _, who := range all {
		for _, way := range []string{"email 0@", "chat", "email s"} {
			if who == byHand && way == "email s" {
				continue // of a sign-up nothing is done by hand
			}
			t.Run(who+", "+strings.Trim(way, "@"), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					f := newFolder(t, 1)
					f.from(night.Add(-time.Minute))
					f.by(func(m *service.Main) error { return m.RoundDone(f.now().Add(-day + time.Minute)) })
					want := both(0, "m1")
					if who == byHand {
						f.holds(0, f.now(), store.Allow(f.now(), 9, 9, theirDays), "m1")
					} else {
						f.comes(0, 0, f.now(), "m1", "s1")
						f.allows(0, 5)
						want = append(want, welcomed("s1")...)
					}
					const cuts = store.SendTries // as many as would give it up
					var cut atomic.Int32
					var r *running
					f.answers(func(line string) error {
						if strings.HasPrefix(line, way) && cut.Load() < cuts {
							cut.Add(1)
							r.work.Stop()
							return fmt.Errorf("zz: %w", context.Canceled)
						}
						return nil
					})
					r = f.starts(setup{polls: day})
					if who == byHand {
						r.givesBack(0, false, "m1")
					} else {
						r.begins(who)
					}
					r.settled()
					r.stops()
					for n := range cuts { // each start is stopped as it sends, but the last
						if who == byHand { // the next night does it at the latest
							time.Sleep(day)
						}
						time.Sleep(time.Minute)
						r = f.starts(setup{polls: day})
						r.Start()
						support.Passes(2 * time.Minute)
						r.stops()
						if int(cut.Load()) < min(n+2, cuts) {
							t.Errorf("ORG-AC20 after start %d it was tried %d times in all, want once at each", n+1, cut.Load())
							break
						}
					}
					f.hasTold("ORG-AC20 after the starts", want...)
					time.Sleep(day)
					r = f.starts(setup{polls: day})
					r.round()
					r.looks()
					r.stops()
					f.hasTold("ORG-AC20 a day later", want...)
				})
			})
		}
	}
}

// TestANoteStaysWhileSomebodyIsAtIt: a program was killed as it handed a notice over. For a
// while the next one can't know that, and tries nothing. The note of the change stays until
// then, so that no night is needed.
func TestANoteStaysWhileSomebodyIsAtIt(t *testing.T) { // ORG-AC20, ORG-R13, E4
	t.Parallel()
	for _, way := range []string{"email 0@", "chat", "email s"} {
		t.Run(strings.Trim(way, "@"), func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "s1")
			f.allows(0, 5)
			r := f.starts(setup{ends: -1})
			f.answers(func(line string) error {
				if strings.HasPrefix(line, way) {
					r.life.mu.Lock()
					defer r.life.mu.Unlock()
					r.life.ends = r.life.at + 1 // this is not handed over any more
				}
				return nil
			})
			r.lives(func() { r.LookAtChanges(context.Background()) })
			if !r.life.ended {
				t.Fatalf("nothing went by %q, so this tests nothing", way)
			}
			f.answers(nil)
			for _, after := range []time.Duration{time.Minute, 11 * time.Minute, 12 * time.Minute} {
				f.later(night.Add(after))
				r = f.starts(setup{})
				r.looks()
				r.stops()
			}
			f.hasTold("ORG-AC20 minutes after the kill", append(both(0, "m1"), welcomed("s1")...)...)
			f.is("ORG-AC20 then still to be looked at are", f.list(-1, "SELECT count(*) FROM to_look_at"), "0")
		})
	}
}
