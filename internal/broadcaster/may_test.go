package broadcaster

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// Whether an email to a waitlist may go out is asked right before each, and can change while
// one is on its way to many (T14 of phase 2, ORG-AC25, ORG-R16).

var people = []string{"p1@example.com", "p2@example.com", "p3@example.com", "p4@example.com", "p5@example.com"}

// untouched fails unless so many wait as if nobody had tried to send to them.
func untouched(t *testing.T, s *troubled, when string, want int) {
	t.Helper()
	var n int
	if err := s.DB().QueryRow("SELECT count(*) FROM deliveries WHERE status = ? AND attempts = 0", store.DeliveryStatusPending).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Errorf("ORG-AC25 %s %d wait with no try counted, want %d", when, n, want)
	}
}

// TestAnEmailStopsWhereEmailsAreSwitchedOffAndGoesOn: after those that are out, and with the
// rest when they are back. Nobody gets it twice, and none of it is a failure.
func TestAnEmailStopsWhereEmailsAreSwitchedOffAndGoesOn(t *testing.T) { // ORG-AC25
	t.Parallel()
	for name, no := range map[string]error{"switched off": nil, "nobody can say": errors.New("the plan can't be read")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, s, box := atWork(t, len(people))
			w.BatchSize = 50
			writes(t, s, "b1")
			off, asked := false, 0
			w.May = func() (bool, error) {
				asked++
				if off {
					return false, no
				}
				return true, nil
			}
			box.says = func(string) error { off = len(box.to) == 1; return nil } // as the second goes out
			for range 3 {
				if _, err := w.RunOnce(); err != nil && no == nil {
					t.Fatal(err)
				}
			}
			if len(box.to) != 2 {
				t.Errorf("ORG-AC25 while they are off the email went to %q, want the two who had it before", box.to)
			}
			untouched(t, s, "while they are off", 3)
			if is := statusOf(t, s, "b1"); is != store.BroadcastStatusSending {
				t.Errorf("ORG-AC25 while they are off the email is %q, want it under way still", is)
			}
			if asked < 3 {
				t.Errorf("ORG-AC25 it was asked %d times whether one may go out, want before each", asked)
			}
			off, box.says = false, nil
			if _, err := w.RunOnce(); err != nil {
				t.Fatal(err)
			}
			box.each(t, "ORG-AC25 with emails back", people...)
			if is := statusOf(t, s, "b1"); is != store.BroadcastStatusDone {
				t.Errorf("ORG-AC25 when all have it the email is %q", is)
			}
		})
	}
}

// TestAWorkerThatMayNotSendWaitsItsUsualTime: it looks again as often as with an empty queue,
// and holds no turn that another could have.
func TestAWorkerThatMayNotSendWaitsItsUsualTime(t *testing.T) { // ORG-AC25, ORG-AC20
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		turns, box := NewTurns(1), &slowPost{}
		box.takes(nil)
		w, other := sharing(t, turns, box, "A", 3), sharing(t, turns, box, "B", 2)
		asked := 0
		w.May = func() (bool, error) { asked++; return false, nil }
		w.Start()
		other.Start()
		time.Sleep(3*idle + time.Minute)
		synctest.Wait()
		for _, to := range box.got() {
			if strings.HasPrefix(to, "A") {
				t.Errorf("ORG-AC25 %s got an email that may not go out", to)
			}
		}
		if n := len(box.got()); n != 2 {
			t.Errorf("ORG-AC20 beside it %d emails went out, want the 2 of the other", n)
		}
		if asked == 0 || asked > 5 {
			t.Errorf("ORG-AC25 in three hours it was asked %d times, want once an hour", asked)
		}
	})
}
