package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// TestWhatAnAnswerMakesOfAnEmail: it is owed still, or not, or tried once more in vain. One that
// the plan held back or left out is no try, and is counted nowhere.
func TestWhatAnAnswerMakesOfAnEmail(t *testing.T) { // ORG-AC25, ORG-R16, ORG-AC20
	t.Parallel()
	wrapped := func(err error) error { return fmt.Errorf("send: %w", err) }
	for what, tc := range map[string]struct {
		says                error
		then                string
		sent, unsure, tries int64 // what is counted
		cut                 int   // what a stop says it left
	}{
		"it went out":                      {nil, "sent", 1, 0, 0, 0},
		"it may have arrived":              {wrapped(mayHaveCome{}), "sent", 0, 1, 0, 0},
		"it is not in the plan":            {wrapped(ErrLeftOut), "sent", 0, 0, 0, 0},
		"nobody can say if it may go":      {wrapped(ErrHeldBack), "unclaimed", 0, 0, 0, 0},
		"a stop cut it off":                {wrapped(context.Canceled), "unclaimed", 0, 0, 0, 1},
		"a stop cut it off, and it may be": {errors.Join(mayHaveCome{}, context.Canceled), "sent", 0, 1, 0, 0},
		"it was refused":                   {errors.New("550 no"), "failed", 0, 0, 1, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var then []string
			does := func(what string) func() error { return func() error { then = append(then, what); return nil } }
			work, count := new(underway.Work), new(Count)
			err := Answered(work, "email", count, tc.says, does("unclaimed"), does("sent"), func() (int, error) { return 1, does("failed")() })
			if got := strings.Join(then, ", "); err != nil || got != tc.then {
				t.Errorf("ORG-AC25 %s: it is %s (%v), want %s", what, got, err, tc.then)
			}
			if count.Sent.Load() != tc.sent || count.Unsure.Load() != tc.unsure || count.Failed.Load() != tc.tries || count.GivenUp.Load() != tc.tries || work.GivenUp()["email"] != tc.cut {
				t.Errorf("ORG-AC25 %s: counted are %d sent, %d unsure, %d failed, %d given up, %d cut off", what,
					count.Sent.Load(), count.Unsure.Load(), count.Failed.Load(), count.GivenUp.Load(), work.GivenUp()["email"])
			}
		})
	}
	broken := errors.New("the disk is full")
	for _, says := range []error{nil, ErrLeftOut, ErrHeldBack, context.Canceled, errors.New("550 no")} {
		fails := func() error { return broken }
		if err := Answered(new(underway.Work), "email", nil, says, fails, fails, func() (int, error) { return 0, broken }); !errors.Is(err, broken) {
			t.Errorf("E15 after %v what can't be noted is said as %v", says, err)
		}
	}
}

// TestAnEmailThatThePlanStopsIsNoFailureInTheLog, of a new message, a sign-up and a message that is
// given back. One that is refused is.
func TestAnEmailThatThePlanStopsIsNoFailureInTheLog(t *testing.T) { // ORG-AC25, ORG-R16
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, tc := range []struct {
		says error
		want int
	}{{ErrLeftOut, 0}, {ErrHeldBack, 0}, {errors.New("550 no"), 3}} {
		in, _ := newFilled(t)
		in.sends(answering{tc.says})
		said := ownprocess.Logged(func() {
			in.writesOnce()
			sub := store.Submission{ID: "h1"}
			telling := NewTelling(time.Now, Telling{Work: in.submit.Work, Log: "quarantine", Notifier: answering{tc.says}, Notes: in.s, Hosted: true})
			if _, err := in.s.DB().Exec("UPDATE submissions SET is_held = 0, notified = 0 WHERE id = 'h1'"); err != nil {
				t.Fatal(err)
			}
			for _, out := range telling.Owed(store.Form{ID: "f2", EmailTo: "sales@example.com"}, sub) {
				out.Send()
			}
		})
		if n := strings.Count(said, "failed"); n != tc.want {
			t.Errorf("ORG-AC25 of three emails answered %v the log says %d times that one failed, want %d:\n%s", tc.says, n, tc.want, said)
		}
	}
}
