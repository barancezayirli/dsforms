package mail

import (
	"cmp"
	"context"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// Do sends the email of a step about a message, to the target of the run.
func (m *Mailer) Do(ctx context.Context, run store.Run, of steps.Message) steps.Outcome {
	if _, _, err := sender.ReadAddress(run.Target); err != nil {
		return steps.Outcome{Is: steps.Refused, Said: "The address can't be read", Err: err}
	}
	form := of.Form
	form.EmailTo = run.Target
	// What ends the sender's sends ends this one, and so does the end of the try.
	until, cancel := context.WithCancel(cmp.Or(m.Until, context.Background()))
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()
	one := *m
	one.Until = until
	return steps.Result(one.SendNotification(form, of.Submission))
}
