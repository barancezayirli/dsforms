package handler

import (
	"errors"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/ratelimit"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

type saidBy struct{ err error }

func (s *saidBy) SendLetter(string, string, letter.Letter) error { return s.err }

type mayHaveGone struct{ error }

func (mayHaveGone) Unconfirmed() string { return "handed over" }

func TestAnAddressGetsAFewOfTheseEmailsADayOnAnInstall(t *testing.T) { // ACT-R17
	t.Parallel()
	mail := &saidBy{err: errors.New("451 later")}
	few := FewADay(mail, ratelimit.NewDaily(2, time.Now, nil))
	send := func(to string) error { return few.SendLetter(to, "s", letter.Letter{}) }
	for range 3 { // surely not handed over: not counted
		if err := send("elif@example.com"); err != mail.err {
			t.Fatalf("ACT-R17 an email that was not taken answers %v", err)
		}
	}
	mail.err = mayHaveGone{errors.New("no answer")}
	_ = send("elif@example.com") // may have arrived: counted
	mail.err = nil
	if err := send("Elif+2@Example.com"); err != nil {
		t.Fatalf("ACT-R17 the second of the day answers %v", err)
	}
	if err := send("elif@example.com"); !errors.Is(err, ErrLeftOut) {
		t.Errorf("ACT-R17 the third of the day answers %v, want it left out", err)
	}
	var out LeftOut
	if err := send("elif@example.com"); !errors.As(err, &out) || out.Said != "No more emails to this address today" {
		t.Errorf("ACT-R17 it says %q, want that no more go to this address today", out.Said)
	}
	if err := send("ada@example.com"); err != nil {
		t.Errorf("ACT-R17 another address answers %v", err)
	}
}

func TestTheSentenceOfTheDaysLimit(t *testing.T) { // ACT-R17, ACT-AC38
	t.Parallel()
	const says = "No more emails to this address today"
	if OutOfDay.Said != says {
		t.Errorf("the run says %q, want %q", OutOfDay.Said, says)
	}
	if got := runs.Reason(store.Run{State: store.RunIsOut, Why: store.WhyDay}, true); got != says {
		t.Errorf("the line says %q, want %q", got, says)
	}
}
