package hosted_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A mail server refuses an email for now (ORG-AC20, E13): it is tried three times, and between two tries
// of one all others of its list are, whatever place the list is sent in. internal/broadcaster/refused_test.go
// has the same for an install.

var errForNow = errors.New("421 try again later")

// refusesNews has the mail server take a second for each email to a list, and refuse the first so many
// that it is asked for. asked is for whom of each list it was asked, in turn.
func (f *folder) refusesNews(first int) (asked func() map[int][]string) {
	var mu sync.Mutex
	all := map[int][]string{}
	f.answers(func(line string) error {
		address, is := strings.CutSuffix(line, " News")
		if !is {
			return nil
		}
		time.Sleep(time.Second)
		mu.Lock()
		defer mu.Unlock()
		address = strings.TrimPrefix(address, "email ")
		var person, of int
		if _, err := fmt.Sscanf(address, "p%d@%d.example.org", &person, &of); err != nil {
			f.t.Errorf("an email to %q: %v", address, err)
		}
		all[of] = append(all[of], address)
		if first--; first >= 0 {
			return errForNow
		}
		return nil
	})
	return func() map[int][]string {
		mu.Lock()
		defer mu.Unlock()
		return maps.Clone(all)
	}
}

// TestAnEmailThatIsRefusedForNowIsTriedBehindAllOthers, so that a mail server which refuses the first ones
// costs nobody theirs.
func TestAnEmailThatIsRefusedForNowIsTriedBehindAllOthers(t *testing.T) { // ORG-AC20, ORG-AC30, PAY-AC18, E12, E13
	t.Parallel()
	const people = 60                              // more than are read at once
	for _, refused := range []int{3, 2 * people} { // nobody is refused three times where the others come between
		for where, tc := range map[string]struct {
			lists int
			full  bool // a visitor is in each usual place
		}{
			"one list alone behind":   {1, true},
			"two in turns behind":     {2, true},
			"two in the usual places": {2, false},
		} {
			t.Run(fmt.Sprintf("the first %d, %s", refused, where), func(t *testing.T) {
				t.Parallel()
				byTheClock(t, visited+tc.lists, func(t *testing.T, f *folder) {
					queued := map[int][]string{}
					for _, n := range theLists(tc.lists) {
						f.writes(n, people)
						f.due(f.now(), n)
						f.fills(n, func(s *store.Store) error {
							all, err := s.NextPendingDeliveries(2 * people)
							for _, d := range all {
								queued[n] = append(queued[n], d.Email)
							}
							return err
						})
					}
					asked := f.refusesNews(refused)
					var r *running
					if tc.full {
						r = f.startsFull().running
					} else {
						r = f.starts(setup{clock: time.Now, open: visited + tc.lists, behind: 5, polls: day})
					}
					r.Start()
					support.Passes(time.Hour)
					f.is("ORG-AC20 an hour later the lists had", f.toldNews(), allNews(people, theLists(tc.lists)...))
					for _, n := range theLists(tc.lists) {
						all := asked()[n]
						// The queue, and once more from its first for as many as were refused.
						if want := slices.Repeat(queued[n], 3)[:min(len(all), 3*people)]; !slices.Equal(all, want) {
							t.Errorf("E13 of list %d the mail server was asked for %v, want each of the others between two tries of one: %v", n, all, want)
						}
						var on store.BroadcastSummary
						f.fills(n, func(s *store.Store) (err error) {
							on, err = s.GetBroadcastSummary(news(n).ID)
							return err
						})
						if on.Status != "done" || on.Sent != people || on.Failed != 0 || on.Pending != 0 {
							t.Errorf("E13 the page of list %d says %q with %d sent, %d failed and %d waiting, want all %d sent", n, on.Status, on.Sent, on.Failed, on.Pending, people)
						}
						f.countsEmails(fmt.Sprint("PAY-AC18 for list ", n), n, people)
					}
				})
			})
		}
	}
}
