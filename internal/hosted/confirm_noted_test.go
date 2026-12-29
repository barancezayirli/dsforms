package hosted_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A confirmation went out in a night, and that can't be written (T40 of phase 4, the second look: D1).
// An install's are in leave_sent_test.go at the root.

// TestANightSendsAConfirmationOnceHoweverItsNoteFails: it is written as long as the claim lasts, as
// what came of a step is. Where it never can be, each of the few tries there are was one.
func TestANightSendsAConfirmationOnceHoweverItsNoteFails(t *testing.T) { // D1; ACT-R20, ACT-AC14, ORG-AC20, E5
	t.Parallel()
	const notWritten = "CREATE TRIGGER zz BEFORE UPDATE OF confirm_owed ON waitlist_entries WHEN OLD.id = 's1' AND NEW.confirm_owed = 0 BEGIN SELECT RAISE(ABORT, 'zz-full'); END"
	const forGood = 1000 * time.Hour
	for _, held := range []time.Duration{time.Millisecond, 5 * time.Second, 9 * time.Minute, forGood} {
		name := fmt.Sprintf("it fails for %v", held)
		if held == forGood {
			name = "it fails for good"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.comes(0, 9, f.now(), "s1", "s2")
				f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 1", notWritten)
				r := f.starts(setup{clock: time.Now, still: true})
				over := make(chan struct{})
				go func() { defer close(over); r.Round(context.Background()) }()
				for n := 0; len(f.emailsOut()) == 0; n++ {
					if n == 600 {
						t.Fatal("a minute after the night began no confirmation was handed over")
					}
					support.Passes(100 * time.Millisecond)
				}
				if held != forGood {
					support.Passes(held)
					f.sql(0, "DROP TRIGGER zz")
				}
				support.Passes(store.SendingFor + time.Minute)
				select {
				case <-over:
				default:
					t.Fatal("D1 the night is not over as the claim is")
				}
				f.hasTold("D1 after the night", welcomed("s1", "s2")...)
				if held != forGood {
					f.is("D1 after the night there are owed", f.list(0, "SELECT count(*) FROM waitlist_entries WHERE confirm_owed = 1"), "0")
				}
				for range 5 {
					support.Passes(day)
					r.Round(context.Background())
				}
				support.Passes(time.Hour)
				if held != forGood {
					f.hasTold("D1 five nights later", welcomed("s1", "s2")...)
				} else if n := len(f.emailsOut()) - 1; n > mailedAtMost {
					t.Errorf("D1 in six nights it was handed over %d times, want no more than the %d tries there are", n, mailedAtMost)
				}
				r.stops()
			})
		})
	}
}
