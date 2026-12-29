package mail

import (
	"cmp"
	"context"

	"github.com/barancezayirli/formward/internal/letter"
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
	return steps.Result(m.under(ctx, func(one *Mailer) error { return one.SendNotification(form, of.Submission) }))
}

// Sending is SendNotification, which the end of ctx ends.
func (m *Mailer) Sending(ctx context.Context) func(store.Form, store.Submission) error {
	return func(form store.Form, sub store.Submission) error {
		return m.under(ctx, func(one *Mailer) error { return one.SendNotification(form, sub) })
	}
}

// SendingOutside is SendNotificationOutside, which the end of ctx ends.
func (m *Mailer) SendingOutside(ctx context.Context) func(store.Form, store.Submission, string, string) error {
	return func(form store.Form, sub store.Submission, organization, ends string) error {
		return m.under(ctx, func(one *Mailer) error { return one.SendNotificationOutside(form, sub, organization, ends) })
	}
}

// SendingLetter is SendLetter, which the end of ctx ends.
func (m *Mailer) SendingLetter(ctx context.Context) func(to, subject string, l letter.Letter) error {
	return func(to, subject string, l letter.Letter) error {
		return m.under(ctx, func(one *Mailer) error { return one.SendLetter(to, subject, l) })
	}
}

// under sends with a mailer that ctx ends too, beside whatever ends all of its sends.
func (m *Mailer) under(ctx context.Context, send func(*Mailer) error) error {
	until, cancel := context.WithCancel(cmp.Or(m.Until, context.Background()))
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()
	one := *m
	one.Until = until
	return send(&one)
}
