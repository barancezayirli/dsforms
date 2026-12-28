package mail_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// The email of a step (T32 of phase 4; ACT-AC8, ACT-AC12, E4).

func TestAStepSendsTheEmailOfBefore(t *testing.T) { // ACT-AC8, ACT-R4
	t.Parallel()
	m, box := mailer(t)
	form := store.Form{ID: "f1", Name: "Quote request", EmailTo: "me@example.com"}
	if err := m.SendNotification(form, ada); err != nil {
		t.Fatal(err)
	}
	form.EmailTo = "other@example.com" // the run alone says to whom it goes
	out := m.Do(t.Context(), store.Run{ID: "r1", Kind: store.StepEmail, Target: "me@example.com"}, steps.Message{Form: form, Submission: ada})
	if out.Is != steps.Done || out.Said == "" {
		t.Errorf("ACT-AC8 it ends as %+v, want done, with a sentence", out)
	}
	both := box.Wait(t, 2)
	was, is := both[0].Open(t), both[1].Open(t)
	if is.To != was.To || is.From != was.From || is.Subject != was.Subject || is.Text != was.Text || is.HTML != was.HTML || is.Header.Get("Date") != was.Header.Get("Date") {
		t.Errorf("ACT-AC8 it is\n%s\nand was\n%s", is.Raw, was.Raw)
	}
}

// TestWhichAnswersOfAMailServerAreTriedAgain: one that says no for good is not asked again, and an
// email that may have arrived is not sent twice.
func TestWhichAnswersOfAMailServerAreTriedAgain(t *testing.T) { // ACT-AC12, ACT-R7, E4
	t.Parallel()
	for name, tc := range map[string]struct {
		step   func(string) string
		answer string
		want   steps.Is
	}{
		"no such person":     {at("RCPT", "550 no zz-person"), "", steps.Refused},
		"not now":            {at("RCPT", "451 later, zz-person"), "", steps.Failed},
		"the box is full":    {at("RCPT", "452 full"), "", steps.Failed},
		"busy at the door":   {at("", "421 busy"), "", steps.Failed},
		"it hangs up":        {at("MAIL", "end"), "", steps.Failed},
		"it may have it":     {nil, "end", steps.Done},
		"it says no at last": {nil, "554 not wanted", steps.Refused},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			box := &postbox.Box{Step: tc.step, Answer: func(postbox.Mail) string { return tc.answer }}
			m, _ := mailer(t, box)
			out := m.Do(t.Context(), store.Run{ID: "r1", Kind: store.StepEmail, Target: "me@example.com"},
				steps.Message{Form: store.Form{ID: "f1", Name: "Quote request"}, Submission: ada})
			if out.Is != tc.want || out.Said == "" {
				t.Errorf("ACT-AC12 it ends as %+v, want %v, with a sentence", out, tc.want)
			}
			if strings.Contains(out.Said, "me@example.com") {
				t.Errorf("ACT-R5 it says %q, which has the address in it", out.Said)
			}
		})
	}
}
