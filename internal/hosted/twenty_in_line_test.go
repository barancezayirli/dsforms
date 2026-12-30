package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// While visitors have every usual place, the runs of a Twenty have one place together with all lists of
// emails (design E12, E17). It is never left empty while one of them is due. The clock is synctest's.

// givenUpAfter is how long whoever asks a Twenty that hangs waits for it.
const givenUpAfter = 10 * time.Second

// inTheLine is a service whose one usual place is a visitor's, where organizations 1 to slow have so many
// messages each for a Twenty that hangs, and more organizations have none.
func inTheLine(t *testing.T, slow, messages, more int, do func(s *slowTwenty, r *running)) {
	synctest.Test(t, func(t *testing.T) {
		s := newSlowTwenty(t, 1+slow+more)
		for n := 1; n <= slow; n++ {
			key := s.KeyWithout()
			s.hangs[key] = true
			s.saves(n, key)
			s.waits(n, inTwenty, manyIDs("t", messages)...)
		}
		r := s.starts(setup{open: 1, behind: 5, atOnce: places, polls: day, turns: &twenty.Turns{Guard: s.Guard()}})
		leave := r.stays(r.orgs.Use, 0)
		do(s, r)
		close(s.goOn)
		leave()
		r.stops()
	})
}

// TestThePlaceForWhatTakesLongIsNeverLeftEmpty: four organizations have messages for a Twenty that hangs.
// One of them is asked as soon as the one before was given up, minute after minute, also beside a list.
func TestThePlaceForWhatTakesLongIsNeverLeftEmpty(t *testing.T) { // ACT-AC20, ORG-AC30, PAY-AC19, E12, E17
	t.Parallel()
	const slow, list, minutes = 4, 5, 40
	const full = int(time.Minute / givenUpAfter)
	for what, tc := range map[string]struct {
		people int
		then   func(f *folder) // after ten minutes
	}{
		"without a list":     {0, nil},
		"beside a short one": {1, nil},
		"beside a long one":  {40, nil},
		"beside one that has no emails left before its end": {400, func(f *folder) { f.hasEmails(list, 0) }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			inTheLine(t, slow, 30, 1, func(s *slowTwenty, r *running) {
				if tc.people > 0 {
					s.writes(list, tc.people)
					s.due(s.now(), list)
				}
				for n := 1; n <= slow; n++ {
					s.must(r.base.StepsDue(s.ids[n], s.now()))
				}
				goes, end := context.WithCancel(context.Background())
				defer end()
				go func() {
					for goes.Err() == nil {
						r.SendMail(goes)
						select {
						case <-goes.Done():
						case <-time.After(45 * time.Second):
						}
					}
				}()
				support.Passes(time.Minute) // until all have come to the line
				var each []int
				least, all := full, 0
				for minute := range minutes {
					if minute == 10 && tc.then != nil {
						tc.then(s.folder)
					}
					before := s.asked.Load()
					support.Passes(time.Minute)
					now := int(s.asked.Load() - before)
					each, least, all = append(each, now), min(least, now), all+now
				}
				// Every now and then one is asked right after a minute and not before its end.
				if least < full-2 || all < minutes*full*9/10 {
					t.Errorf("E17 of %d organizations Twenty was asked so often in each minute: %v, want %d times", slow, each, full)
				}
				if tc.then == nil {
					s.is("ORG-AC20 meanwhile the list had", s.toldNews(), allNews(tc.people, list))
				}
			})
		})
	}
}

// TestARunThatWaitsBeginsAsSoonAsItMay: its organization is open for other work as the run is due, and
// something else that takes long has the place. It is begun once that has gone, at no new look at what is
// due, and a stop does not wait for it.
func TestARunThatWaitsBeginsAsSoonAsItMay(t *testing.T) { // ACT-AC20, ORG-AC30, E12, E13, E17
	t.Parallel()
	const waits, has = 1, 2
	for what, goes := range map[string]func(work, long func()){
		"the other work has gone before":         func(work, long func()) { work(); support.Passes(time.Minute); long() },
		"the other work stays":                   func(_, long func()) { long() },
		"the other work goes as the place does":  func(work, long func()) { long(); work() },
		"the place is free after a quarter hour": func(_, long func()) { support.Passes(15 * time.Minute); long() },
		"the program stops":                      nil,
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			inTheLine(t, waits, 1, 1, func(s *slowTwenty, r *running) {
				long := r.stays(r.orgs.UseToStay, has)
				work := r.stays(r.orgs.UseBehind, waits)
				defer func() { long(); work() }()
				s.must(r.base.StepsDue(s.ids[waits], s.now()))
				r.SendMail(context.Background())
				support.Passes(time.Second)
				if n := s.asked.Load(); n != 0 {
					t.Fatalf("Twenty is asked %d times while the place is another's, so this tests nothing", n)
				}
				if goes == nil {
					began, stopped := time.Now(), make(chan time.Duration, 1)
					go func() {
						r.stops()
						stopped <- time.Since(began)
					}()
					support.Passes(time.Second)
					long()
					work()
					support.Passes(time.Minute)
					select {
					case took := <-stopped:
						if took > 5*time.Second {
							t.Errorf("E13 a stop takes %v while a run waits for its place", took)
						}
					default:
						t.Error("E13 a stop is not over after a minute while a run waits for its place")
					}
					if n := s.asked.Load(); n != 0 {
						t.Errorf("E13 after a stop has begun Twenty is asked %d times", n)
					}
					return
				}
				goes(work, long)
				support.Passes(time.Second)
				if n := s.asked.Load(); n != 1 {
					t.Errorf("E17 a second after the place is free Twenty is asked %d times, want once", n)
				}
				if tries := s.list(waits, "SELECT max(tries) FROM runs WHERE kind = '"+string(store.StepTwenty)+"'"); tries != "1" {
					t.Errorf("E17 the run has %s tries, want the one", fmt.Sprint(tries))
				}
			})
		})
	}
}

// TestARunKeepsItsTurnBesideAListWhoseMonthIsUsedUp: eight organizations have long lists, which go on in
// turns. One more has a message for its Twenty, and a list that may send nothing any more. The message
// waits for one email of each other list, and not until those are through.
func TestARunKeepsItsTurnBesideAListWhoseMonthIsUsedUp(t *testing.T) { // ACT-AC20, ORG-AC30, PAY-AC19, E12, E17
	t.Parallel()
	const lists, people, one = 8, 60, 1
	for what, full := range map[string]bool{"without a list": false, "with one that may send nothing": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newSlowTwenty(t, 2+lists)
				s.saves(one, s.KeyWithout())
				for n := 2; n < 2+lists; n++ {
					s.writes(n, people)
					s.due(s.now(), n)
				}
				if full {
					s.writes(one, 1)
					s.hasEmails(one, 0)
					s.due(s.now(), one)
				}
				s.answersInTurn(func(line string) error {
					if strings.HasSuffix(line, " News") {
						time.Sleep(oneTakes)
					}
					return nil
				})
				r := s.starts(setup{clock: time.Now, open: 1, behind: 5, atOnce: 2, polls: day, turns: &twenty.Turns{Guard: s.Guard()}})
				leave := r.stays(r.orgs.Use, 0)
				r.Start()
				support.Passes(3 * time.Minute)
				s.waits(one, inTwenty, "m1")
				s.must(r.base.StepsDue(s.ids[one], time.Now()))
				// The next look at what is due, and then a turn of each.
				support.Passes(theLooks + (lists+1)*(oneTakes+time.Second))
				if len(s.Live(twentytest.People)) == 0 {
					t.Errorf("E17 Twenty has nothing of the message, and %d of %d emails to lists went out", len(s.newsInTurn()), lists*people)
				}
				leave()
				r.stops()
			})
		})
	}
}
