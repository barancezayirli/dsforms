package hosted_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An email to a list that the mail server does not take for now waits about a minute, and then 10 minutes, for its next try
// (T71 of phase 6, LCH-R3). Meanwhile its organization is not kept open and holds no place, and the main database knows when to
// come back to it. That each try is spread is tested in internal/broadcaster/later_test.go; the driver is in
// background_test.go, whose senders try three times.

// refusesOne has the mail server refuse somebody for so many tries, and gives when it was asked for them, since now.
func (f *folder) refusesOne(who string, times int) (at func() []time.Duration) {
	var mu sync.Mutex
	var all []time.Duration
	began := time.Now()
	f.answers(func(line string) error {
		if line != "email "+who+" News" {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if all = append(all, time.Since(began)); len(all) <= times {
			return errForNow
		}
		return nil
	})
	return func() []time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(all)
	}
}

// triedAt fails unless these are the moments, each at the first look at what is due after it: a list is come back to at one.
func triedAt(t *testing.T, when string, got []time.Duration, want ...time.Duration) {
	t.Helper()
	ok := len(got) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = got[i] >= want[i] && got[i] <= want[i]+time.Duration(i+1)*theLooks // each look adds a little to the next
	}
	if !ok {
		t.Errorf("LCH-R3 %s the mail server was asked after %v, want after %v", when, got, want)
	}
}

// newsIs is how the email of an organization to its list stands.
func (f *folder) newsIs(when string, n int, want string) {
	f.t.Helper()
	var got string
	f.fills(n, func(s *store.Store) error {
		sum, err := s.GetBroadcastSummary(news(n).ID)
		got = fmt.Sprintf("%s: %d sent, %d failed, %d waiting", sum.Status, sum.Sent, sum.Failed, sum.Pending)
		return err
	})
	f.is("LCH-R3 "+when+" the page of list "+fmt.Sprint(n)+" says", got, want)
}

func TestAListThatWaitsForItsNextTryHoldsNoPlace(t *testing.T) { // LCH-R3, ORG-AC20, ORG-AC30, E12
	t.Parallel()
	const people, waits, other = 2, visited, visited + 1
	for refused, ends := range map[int]string{2: "done: 2 sent, 0 failed, 0 waiting", support.Plenty: "done: 1 sent, 1 failed, 0 waiting"} {
		t.Run(fmt.Sprintf("refused %d times", refused), func(t *testing.T) {
			t.Parallel()
			whileVisitorsStay(t, 2, people, 0, func(f *folder, r *running, _ func()) {
				asked := f.refusesOne(person(waits, 1), refused)
				r.Start()
				support.Passes(5 * time.Minute)
				f.newsIs("five minutes later", other, "done: 2 sent, 0 failed, 0 waiting")
				f.newsIs("five minutes later", waits, "sending: 1 sent, 0 failed, 1 waiting")
				triedAt(t, "five minutes later", asked(), 0, time.Minute)
				if open, _ := r.orgs.Count(); open != visited {
					t.Errorf("E12 while a list waits for its next try %d are open, want the %d of the visitors", open, visited)
				}
				f.is("LCH-R3 while it waits the main database knows of", f.noted(), fmt.Sprint(waits))
				support.Passes(2 * time.Hour)
				triedAt(t, "hours later", asked(), 0, time.Minute, 11*time.Minute)
				f.newsIs("hours later", waits, ends)
				f.is("ORG-AC30 hours later noted are", f.noted(), "")
			})
		})
	}
}

// TestASuspendedOrganizationTriesNothingMeanwhile: what waits for its next try is neither tried nor counted, and goes on, with
// the tries it had, once the organization is restored.
func TestASuspendedOrganizationTriesNothingMeanwhile(t *testing.T) { // LCH-R3, LCH-R14
	t.Parallel()
	whileVisitorsStay(t, 1, 2, 0, func(f *folder, r *running, _ func()) {
		asked := f.refusesOne(person(visited, 1), support.Plenty)
		r.Start()
		support.Passes(5 * time.Minute)
		f.suspends(visited)
		support.Passes(2 * time.Hour)
		triedAt(t, "while it is suspended", asked(), 0, time.Minute)
		f.newsIs("while it is suspended", visited, "sending: 1 sent, 0 failed, 1 waiting")
		f.restores(visited)
		support.Passes(2 * time.Hour)
		triedAt(t, "once it is restored", asked(), 0, time.Minute, 2*time.Hour+5*time.Minute)
		f.newsIs("once it is restored", visited, "done: 1 sent, 1 failed, 0 waiting")
		f.is("ORG-AC30 noted are", f.noted(), "")
	})
}

// TestARestartOfTheServiceLosesNeitherTheWaitNorTheCount of an email to a list.
func TestARestartOfTheServiceLosesNeitherTheWaitNorTheCount(t *testing.T) { // LCH-R3, ORG-AC30
	t.Parallel()
	for off, third := range map[time.Duration]time.Duration{time.Minute: 11 * time.Minute, 2 * time.Hour: 2*time.Hour + 5*time.Minute} {
		t.Run(fmt.Sprint("off for ", off), func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.writes(0, 2)
				f.due(f.now(), 0)
				asked := f.refusesOne(person(0, 1), support.Plenty)
				r := f.starts(setup{clock: time.Now, polls: day})
				r.Start()
				support.Passes(5 * time.Minute)
				r.stops()
				time.Sleep(off)
				r = f.starts(setup{clock: time.Now, polls: day})
				r.Start()
				support.Passes(3 * time.Hour)
				triedAt(t, "after the restart", asked(), 0, time.Minute, third)
				f.newsIs("after the restart", 0, "done: 1 sent, 1 failed, 0 waiting")
				f.is("ORG-AC30 noted are", f.noted(), "")
			})
		})
	}
}

// TestAClockThatWasWrongPutsNothingOff: more than seven hours ahead (dbconn.FarAhead), as an email to a list or a step was not taken
// for now, and then put right, while the program runs or before it starts again. What the organization keeps and what the service has
// noted of it are both of that clock, and hold nothing back.
func TestAClockThatWasWrongPutsNothingOff(t *testing.T) { // LCH-R3, ACT-AC12, ORG-AC30
	t.Parallel()
	for _, wrong := range []time.Duration{365 * day, 8 * time.Hour} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("by %v, started again %v", wrong, again), func(t *testing.T) {
				t.Parallel()
				byTheClock(t, 2, func(t *testing.T, f *folder) {
					var off atomic.Int64
					clock := func() time.Time { return time.Now().Add(time.Duration(off.Load())).UTC() }
					starts := func() *running {
						r := f.starts(setup{clock: clock, polls: day})
						r.Start()
						return r
					}
					f.writes(0, 2)
					var mu sync.Mutex
					asked := map[string]int{}
					f.answers(func(line string) error {
						if !strings.HasPrefix(line, "email ") || line == "email "+person(0, 2)+" News" {
							return nil
						}
						mu.Lock()
						defer mu.Unlock()
						if asked[line]++; asked[line] == 1 {
							return errForNow
						}
						return nil
					})
					tries := func() (all []int) {
						mu.Lock()
						defer mu.Unlock()
						for _, n := range asked {
							all = append(all, n)
						}
						return all
					}
					off.Store(int64(wrong))
					f.due(clock(), 0) // as it is noted by that clock
					r := starts()
					support.Passes(10 * time.Second)
					each := func(n int) []int { return []int{n} }
					if wrong < day { // a message has the time of the computer, and would be too old for its steps by a clock of next year
						r.arrives(1, "zz-word")
						each = func(n int) []int { return []int{n, n} }
					}
					support.Passes(40 * time.Second)
					if got := tries(); !slices.Equal(got, each(1)) {
						t.Fatalf("by the wrong clock the email to the list, and that of the step, were tried %v times, want each once: this tests nothing", got)
					}
					if again {
						r.stops()
					}
					off.Store(0)
					if again {
						r = starts()
					}
					support.Passes(5 * time.Minute)
					if got := tries(); !slices.Equal(got, each(2)) {
						t.Errorf("LCH-R3 five minutes after the clock was put right they were tried %v times, want each twice", got)
					}
					f.newsIs("five minutes after the clock was put right", 0, "done: 2 sent, 0 failed, 0 waiting")
					if wrong < day {
						f.is("ACT-AC12 five minutes after the clock was put right the steps stand", f.ran(1), "email done 2, slack done 1")
					}
					f.is("ORG-AC30 noted are then", f.noted(), "")
					f.is("ORG-AC30 noted steps are then", f.notes(), "0")
				})
			})
		}
	}
}

// TestAWaitThatCanNotBeNotedIsNotAskedForOverAndOver: while the main database takes no writes its note stays due, and the list is
// looked at again with the next minute, not at once and without end. It goes on once writes are taken again.
func TestAWaitThatCanNotBeNotedIsNotAskedForOverAndOver(t *testing.T) { // LCH-R3, ORG-AC30, E12
	t.Parallel()
	for who, open := range map[string]bool{"with nobody there": false, "with a visitor who stays": true} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			waitIsNotNoted(t, open)
		})
	}
}

// waitIsNotNoted is that with nobody but the sender in the organization, or with it open all the time.
func waitIsNotNoted(t *testing.T, open bool) {
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		f.writes(0, 2)
		f.due(f.now(), 0)
		asked := f.refusesOne(person(0, 1), 1)
		var writable sync.Once
		takesWrites := func() { writable.Do(func() { f.sql(-1, "DROP TRIGGER full") }) }
		// How often the program asks for the time without any going by: a look asks for it a few times.
		var mu sync.Mutex
		var at time.Time
		n, most := 0, 0
		clock := func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			if now := time.Now(); !now.Equal(at) {
				at, n = now, 0
			}
			if n++; n > most {
				most = n
			}
			if n == 20_000 {
				go takesWrites() // or this never ends
			}
			return time.Now()
		}
		r := f.starts(setup{clock: clock, polls: day}) // which makes a table anew, and its trigger would go with it
		f.sql(-1, "CREATE TRIGGER full BEFORE UPDATE ON mail_due BEGIN SELECT RAISE(ABORT, 'zz-disk is full'); END")
		if open {
			defer r.stays(r.orgs.Use, 0)()
		}
		r.Start()
		support.Passes(5 * time.Minute)
		mu.Lock()
		if most >= 20_000 {
			t.Errorf("LCH-R3 while the main database takes no writes, a list that waits is looked at over and over: the time was asked for %d times in one moment", most)
		}
		mu.Unlock()
		takesWrites()
		support.Passes(20 * time.Minute)
		f.newsIs("once writes are taken", 0, "done: 2 sent, 0 failed, 0 waiting")
		if got := len(asked()); got != 2 {
			t.Errorf("LCH-R3 it was tried %d times, want 2", got)
		}
		f.is("ORG-AC30 noted are then", f.noted(), "")
	})
}
