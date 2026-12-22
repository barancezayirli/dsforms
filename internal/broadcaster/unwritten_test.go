package broadcaster

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// F7, the last look: the mail server has answered, and the data did not take it. The
// worker keeps the answer for its next round, and a stop comes before that. It is tried
// once more then, or whoever has the email reads after the next start that it may have
// arrived.

// unwritten is a worker between two rounds that keeps the answer to its first email of
// two, which mail server gave with says.
func unwritten(t *testing.T, says error) (*Worker, *troubled, *post) {
	t.Helper()
	w, s, box := atWork(t, 2)
	writes(t, s, "b1")
	box.says = func(string) error { return says }
	s.breaksWhen(func(what string, _ int) error {
		if what == "answer" {
			return errFull
		}
		return nil
	})
	w.Start()
	synctest.Wait()
	if n, left := s.times("answer"), w.Work.Wait(gone()); n != 1 || len(left) != 0 {
		t.Fatalf("the answer was written %d times, and %v is under way: this is not between two rounds", n, left)
	}
	return w, s, box
}

// gone is a time that is up.
func gone() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestAnAnswerThatWasNotWrittenIsTriedOnceMoreAtAStop(t *testing.T) { // F7, last look
	t.Parallel()
	for name, tc := range map[string]struct {
		says             error
		status, why      string
		attempts, toCome int
	}{
		"it was taken":   {nil, store.DeliveryStatusSent, "", 0, 1},
		"it was refused": {errors.New("550 no such mailbox"), store.DeliveryStatusPending, "550 no such mailbox", 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w, s, box := unwritten(t, tc.says)
				s.breaksWhen(nil)
				asked := time.Now()
				w.Work.Stop()
				if left := w.Work.Wait(t.Context()); len(left) != 0 || len(w.Work.GivenUp()) != 0 || time.Since(asked) != 0 {
					t.Errorf("F7 after %s %v is left and %v was cut off; want nothing, at once", time.Since(asked), left, w.Work.GivenUp())
				}
				var status, why string
				var attempts int
				if err := s.DB().QueryRow("SELECT status, error, attempts FROM deliveries WHERE attempts > 0 OR status = 'sent'").Scan(&status, &why, &attempts); err != nil {
					t.Fatal(err)
				}
				if status != tc.status || why != tc.why || attempts != tc.attempts {
					t.Errorf("F7 the data says %q, %q after %d tries; want %q, %q after %d", status, why, attempts, tc.status, tc.why, tc.attempts)
				}
				if waits, err := s.Store.NextPendingDeliveries(9); err != nil || len(waits) != tc.toCome {
					t.Errorf("F7 %d are to come (%v), want %d: a stop begins no email", len(waits), err, tc.toCome)
				}
				if n := s.times("answer"); n != 2 || len(box.got()) > 1 {
					t.Errorf("F7 it was written %d times in all, and %q have the email; want 2, and nobody more", n, box.got())
				}
			})
		})
	}
}

// When that fails too, the log has one email more that was not finished, and the stop
// goes on.
func TestAnAnswerThatCanNotBeWrittenAtAStopIsCountedAsOneEmail(t *testing.T) { // F7, last look
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, _ := unwritten(t, nil)
		w.Work.Stop()
		if left := w.Work.Wait(t.Context()); len(left) != 0 {
			t.Errorf("F7 %v is left, want nothing: it was tried", left)
		}
		if got := w.Work.GivenUp(); !maps.Equal(got, map[string]int{"email": 1}) {
			t.Errorf("F7 it says that %v was given up, want 1 email", got)
		}
		if n := s.times("answer"); n != 2 {
			t.Errorf("F7 it was written %d times in all, want 2: once more, and no more", n)
		}
	})
}

// The data keeps the last try waiting. The stop knows that an email is under way, and
// leaves it when its time is up.
func TestAStopDoesNotWaitForEverForAnAnswerToBeWritten(t *testing.T) { // F7, last look
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, _ := unwritten(t, nil)
		letGo := make(chan struct{})
		s.breaksWhen(func(what string, _ int) error {
			if what == "answer" {
				<-letGo
			}
			return nil
		})
		w.Work.Stop()
		ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
		defer cancel()
		left := w.Work.Wait(ctx)
		if left["email"] != 1 || len(left) > 2 || len(w.Work.GivenUp()) != 0 {
			t.Errorf("F7 while it is written %v is under way and %v was given up, want 1 email and none", left, w.Work.GivenUp())
		}
		close(letGo)
		if left := w.Work.Wait(t.Context()); len(left) != 0 {
			t.Errorf("F7 it is written, and %v is left", left)
		}
		if n, err := s.HasPendingDeliveries("b1"); err != nil || !n {
			t.Errorf("F7 the other email is no longer to come (%v)", err)
		}
	})
}

// A stop with every answer written has nothing to write and nothing to count.
func TestAStopWithEveryAnswerWrittenWritesNothing(t *testing.T) { // F7, last look
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 2)
		writes(t, s, "b1")
		w.Start()
		synctest.Wait()
		w.Work.Stop()
		if left := w.Work.Wait(t.Context()); len(left) != 0 || len(w.Work.GivenUp()) != 0 {
			t.Errorf("F7 %v is left and %v was given up, want nothing", left, w.Work.GivenUp())
		}
		if n := s.times("answer"); n != 2 || strings.Join(box.got(), " ") == "" {
			t.Errorf("F7 the answers to two emails were written %d times", n)
		}
	})
}
