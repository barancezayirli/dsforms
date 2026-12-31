package broadcaster

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// TestAnEmailThatIsRefusedForNowIsTriedBehindAllOthers: a mail server that refuses the first ones for now
// costs nobody theirs, also on a list of more than are read at once. How long one waits is in later_test.go.
func TestAnEmailThatIsRefusedForNowIsTriedBehindAllOthers(t *testing.T) { // T15-AC2, E13, LCH-R3
	t.Parallel()
	const people = 60
	for _, refused := range []int{3, 2 * people} { // nobody is refused three times where the others come between
		t.Run(fmt.Sprintf("the first %d", refused), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w, s, box := atWork(t, people)
				w.Idle = looks
				writes(t, s, "b1")
				ds, err := s.Store.NextPendingDeliveries(people)
				if err != nil || len(ds) != people {
					t.Fatalf("%d emails wait, %v, want %d", len(ds), err, people)
				}
				var list, asked []string
				for _, d := range ds {
					list = append(list, d.Email)
				}
				box.says = func(to string) error { // asked by one goroutine, one after another
					time.Sleep(time.Second)
					if asked = append(asked, to); len(asked) <= refused {
						return errors.New("421 try again later")
					}
					return nil
				}
				w.Start()
				time.Sleep(time.Hour)
				synctest.Wait()
				box.each(t, "E13 while a mail server refused some for now", slices.Sorted(slices.Values(list))...)
				if want := slices.Repeat(list, 3)[:people+refused]; !slices.Equal(asked, want) || statusOf(t, s, "b1") != "done" {
					t.Errorf("E13 the mail server was asked for %q, want each of the others between two tries of one: %q; the email to all is %q", asked, want, statusOf(t, s, "b1"))
				}
			})
		})
	}
}
