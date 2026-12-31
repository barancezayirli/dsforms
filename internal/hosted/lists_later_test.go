package hosted_test

import (
	"fmt"
	"slices"
	"sync"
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
