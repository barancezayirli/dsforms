package webhook

import (
	"context"
	"errors"
	"net/http"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// Do sends what a step of the kind slack, discord or webhook tells of a message, to the target
// of the run. Every try of one run has the same Formward-Run in its head, so that a webhook that
// gets it twice can tell.
func (s *Sender) Do(ctx context.Context, run store.Run, m steps.Message) steps.Outcome {
	form := m.Form
	form.WebhookURL, form.WebhookFormat = run.Target, string(run.Kind)
	if run.Kind == store.StepWebhook {
		form.WebhookFormat = "generic"
	}
	if form.WebhookURL == "" {
		return steps.Outcome{Is: steps.Refused, Said: "No address is set"}
	}
	sentOn, err := s.tryOnce(ctx, form, m.Submission, run.ID)
	var answered *statusError
	out := steps.Outcome{Is: steps.Failed, Err: err}
	switch {
	case err == nil:
		out.Is, out.Said = steps.Done, "Sent"
		if sentOn {
			out.Said = "Sent. The address passed it on, so it may not have been taken"
		}
		return out
	case errors.Is(err, reach.ErrRefused):
		// No try will change it (E4, E14). The reason says nothing about what stands there,
		// so it is told on hosted too.
		out.Is, out.Said = steps.Refused, reach.ErrRefused.Error()
		if s.guarded {
			out.Err = s.log(form, m.Submission, err)
		}
		return out
	case errors.As(err, &answered):
		switch answered.code {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
			http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
			out.Is = steps.Refused
		}
		out.Said = answered.Error()
	default:
		out.Said = err.Error()
	}
	// One that a stop cut off keeps saying so, for whoever has to tell it from a failure.
	if s.guarded && !errors.Is(err, context.Canceled) {
		out.Said = errUntold.Error()
		out.Err = s.log(form, m.Submission, err)
	}
	return out
}
