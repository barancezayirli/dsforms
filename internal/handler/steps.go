package handler

import (
	"context"
	"errors"
	"sync"
	"time"

	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// What happens after a submit is done by internal/steps. This is what it is given to do it with:
// whoever sends emails and notices here.

// NewRunner is what does the runs of a data file with n and wh. A nil one of them is a kind that
// is not done here. limits gives the clock, and is told of a try that is due where it keeps note
// of those (NotesTries).
func NewRunner(n Notifier, wh WebhookSender, data runs.Data, limits Limits, work *underway.Work, hosted bool) *runs.Runner {
	r := &runs.Runner{Do: doers(n, wh), Data: data, Work: work, Now: limits.Now, Hosted: hosted}
	if notes, is := limits.(NotesTries); is {
		r.Later = notes.StepsDue
	}
	return r
}

// NotesTries is a Limits that keeps note that a try of a step is due, for a data file that
// nobody may open by then.
type NotesTries interface{ StepsDue(at time.Time) }

// firstTry is how long after a message is let in the note says that something of it is to be
// done, in case nobody lived to do it.
const firstTry = time.Minute

// noteTries has that noted before a message is let in.
func noteTries(limits Limits) {
	if notes, is := limits.(NotesTries); is {
		notes.StepsDue(limits.Now().Add(firstTry))
	}
}

// runners holds the runner of a handler that was given none, made at its first use.
type runners struct {
	once sync.Once
	made *runs.Runner
}

func (r *runners) of(given *runs.Runner, make func() *runs.Runner) *runs.Runner {
	if given != nil {
		return given
	}
	r.once.Do(func() { r.made = make() })
	return r.made
}

// doers is who does each kind of step. One that does its own steps is asked, and any other is
// given the form as it was before there were steps, with the target of the run.
func doers(n Notifier, wh WebhookSender) map[string]runs.Doer {
	all := map[string]runs.Doer{}
	if n != nil {
		if own, does := n.(runs.Doer); does {
			all[string(store.StepEmail)] = own
		} else {
			all[string(store.StepEmail)] = mailDoer{n}
		}
	}
	if wh != nil {
		chat, does := wh.(runs.Doer)
		if !does {
			chat = chatDoer{wh}
		}
		for _, kind := range []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook} {
			all[string(kind)] = chat
		}
	}
	return all
}

// LeftOut is ErrLeftOut of a sender that says why it sends none.
type LeftOut struct {
	Why  store.Why
	Said string
}

func (l LeftOut) Error() string { return ErrLeftOut.Error() + ": " + l.Said }

func (l LeftOut) Unwrap() error { return ErrLeftOut }

type mailDoer struct{ n Notifier }

func (d mailDoer) Do(_ context.Context, run store.Run, m runs.Message) runs.Outcome {
	form := m.Form
	form.EmailTo = run.Target
	err := d.n.SendNotification(form, m.Submission)
	var left LeftOut
	var until *HeldBackFor
	switch {
	case errors.As(err, &left):
		return runs.Outcome{Is: runs.LeftOut, Why: left.Why, Said: left.Said}
	case errors.Is(err, ErrLeftOut):
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyPlan, Said: "Not sent"}
	case errors.Is(err, ErrHeldBack):
		out := runs.Outcome{Is: runs.NotYet, Said: "Whether it may be sent can't be said"}
		if errors.As(err, &until) {
			out.After = func() { until.Owed(Waiting{ID: m.ID, Came: m.CreatedAt}) }
		}
		return out
	}
	return runs.Result(err)
}

type chatDoer struct{ wh WebhookSender }

func (d chatDoer) Do(_ context.Context, run store.Run, m runs.Message) runs.Outcome {
	form := m.Form
	form.WebhookURL, form.WebhookFormat = run.Target, string(run.Kind)
	if run.Kind == store.StepWebhook {
		form.WebhookFormat = "generic"
	}
	return runs.Result(d.wh.Send(form, m.Submission))
}
