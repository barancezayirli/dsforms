package handler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
)

// What goes out by itself and is counted: the notices of messages, which internal/steps
// sends, and the confirmations of sign-ups.

// Count is what became of notices, for whoever wants to say it. A nil one counts nothing.
// Sends that run beside each other may share one.
type Count struct{ Sent, Unsure, Failed, GivenUp atomic.Int64 }

// Note counts one that was handed over: err is what the send said. It says whether the
// notice is done with, and so is not to be sent again: it arrived, or it may have, which
// nobody can find out.
func (c *Count) Note(err error) (done bool) {
	done = err == nil || Unsure(err)
	if c != nil {
		switch {
		case err == nil:
			c.Sent.Add(1)
		case done:
			c.Unsure.Add(1)
		default:
			c.Failed.Add(1)
		}
	}
	return done
}

// Unsure says that what a send answered leaves open whether it arrived.
func Unsure(err error) bool {
	var unsure interface{ Unconfirmed() string }
	return errors.As(err, &unsure)
}

// What a sender answers that was given nothing to hand over: it is decided in one place
// whether an email may go out (hosted.Background.Mail).
var (
	// ErrLeftOut: there is no such email here, and none is sent later.
	ErrLeftOut = errors.New("no such email is sent")
	// ErrHeldBack: whether it may go out can't be said, so it stays owed.
	ErrHeldBack = errors.New("whether it may be sent can't be said")
)

// Waiting is one email that was held back: that of a message, or the confirmation of a
// sign-up. Tried is how often it may have failed for whoever asked for it to still send it.
type Waiting struct {
	Entry bool // a sign-up, else a message
	ID    string
	Tried int
	Came  time.Time // when the message or the sign-up came in
}

// HeldBackFor is ErrHeldBack of a sender that says when it can be asked again: Owed is called
// once it is noted that the email is owed, and not before, or whoever looks then finds nothing.
type HeldBackFor struct {
	Err  error
	Owed func(Waiting)
}

func (h *HeldBackFor) Error() string { return h.Err.Error() }

func (h *HeldBackFor) Unwrap() []error { return []error{h.Err, ErrHeldBack} }

// HeldBack notes with owe that the email stays owed, and then tells whoever held it back
// which it is. err is what the send said: after any other, owe is all that is done.
func HeldBack(err error, one Waiting, owe func() error) error {
	noted := owe()
	var until *HeldBackFor
	if errors.As(err, &until) {
		until.Owed(one)
	}
	return noted
}

// Answered notes what became of a notice that was claimed and handed over: err is what the
// send said. unclaim gives the claim back with no try counted, sent notes that the notice
// is owed no more, and failed counts a try and says how many ways it gave up.
func Answered(work *underway.Work, kind string, count *Count, err error, unclaim, sent func() error, failed func() (int, error)) error {
	switch {
	case errors.Is(err, ErrLeftOut):
		return sent()
	case errors.Is(err, ErrHeldBack):
		return unclaim()
	// One that a stop cut off is neither sent nor failed; but one that may have
	// arrived is not sent again, whatever ended it.
	case cutOff(err) && !Unsure(err):
		defer work.GiveUp(kind)
		return unclaim()
	case count.Note(err):
		return sent()
	}
	givenUp, err := failed()
	count.GaveUp(givenUp)
	return err
}

// GaveUp counts ways of sending that are tried no more.
func (c *Count) GaveUp(n int) {
	if c != nil {
		c.GivenUp.Add(int64(n))
	}
}

// owes says which of the two a form has still to be told of a message that is held: what
// giving it back would send. It is for the page to say so, and decides nothing that is sent.
func owes(n Notifier, wh WebhookSender, form store.Form, sub store.Submission) (email, chat bool) {
	return !sub.Notified && emails(n, form),
		(sub.ChatOwed || !sub.Notified && !sub.ChatTold) && chats(wh, form)
}

// Confirm sends the confirmation of a sign-up, in the words of its waitlist.
// leave is the whole address at which they leave the list again, where there is one.
func Confirm(m ConfirmationMailer, wl store.Waitlist, email, name string, position int, leave ...string) error {
	subject, l := letter.ForWaitlist(wl.Name, wl.ConfirmSubject, wl.ConfirmBody,
		letter.Person{Name: name, Email: email, Position: position})
	if len(leave) > 0 {
		l.Leave = leave[0]
	}
	return m.SendLetter(email, subject, l)
}

// What happens after a submit is done by internal/steps. This is what it is given to do it with:
// whoever sends emails and notices here.

// Doing is what the kinds of steps need that do more than tell of a message. A nil one of them
// is a kind that is not done here, or a part of one: without Confirms a waitlist takes people and
// writes to nobody.
type Doing struct {
	// Waitlists is the data file as the step "Add to a waitlist" reads and writes it.
	Waitlists WaitlistStepStore
	Confirms  ConfirmationMailer
	Site      string // where the link to leave a waitlist leads
	// Twenty is the data file as the step "Save the person in Twenty" reads and writes it,
	// and Turns how that step calls Twenty. Without the one nothing is connected, and without
	// the other nothing is reached.
	Twenty twenty.Connections
	Turns  *twenty.Turns
}

// Featured is a Limits that says whether a plan has a feature, and known is false where that
// can't be read. A Limits that is none has every one, as an install does.
type Featured interface {
	Feature(f plan.Feature) (has, known bool)
}

// twentyDoer does the steps to Twenty, as the plan of limits lets it.
func twentyDoer(with Doing, limits Limits, work *underway.Work) *twenty.Doer {
	does := &twenty.Doer{Of: with.Twenty, Turns: with.Turns, Now: limits.Now, Stopping: work.Stopping()}
	if does.Turns == nil {
		does.Turns = new(twenty.Turns)
	}
	if of, is := limits.(Featured); is {
		does.Plan = func() (bool, bool) { return of.Feature(plan.Twenty) }
	}
	return does
}

// NewRunner is NewStepRunner for whoever only tells of a message.
func NewRunner(n Notifier, wh WebhookSender, data runs.Data, limits Limits, work *underway.Work, hosted bool) *runs.Runner {
	return NewStepRunner(n, wh, Doing{}, data, limits, work, hosted)
}

// NewStepRunner is what does the runs of a data file. limits gives the clock, and is told of a
// try that is due where it keeps note of those (NotesTries). The program makes its runners with
// this, so that no kind is done on an install and not on the service.
func NewStepRunner(n Notifier, wh WebhookSender, with Doing, data runs.Data, limits Limits, work *underway.Work, hosted bool) *runs.Runner {
	r := &runs.Runner{Do: doers(n, wh, with), Data: data, Work: work, Now: limits.Now, Hosted: hosted}
	r.Do[string(store.StepTwenty)] = twentyDoer(with, limits, work)
	if notes, is := limits.(NotesTries); is {
		r.Later, r.Ran = notes.StepsDue, notes.Ran
	}
	if ends, is := limits.(Halts); is {
		r.Halted = ends.Halted
	}
	return r
}

// Halts is a Limits of a data file that can be on its way out: once Halted says so, no further
// step is begun.
type Halts interface{ Halted() bool }

// NotesTries is a Limits that keeps note that a step of a message is due, for a data file
// that nobody may open by then.
type NotesTries interface {
	// StepsDue notes that a run is to be tried again then.
	StepsDue(at time.Time)
	// Coming notes it before a message is let in, and keeps the note until over is called:
	// once the message is stored, or is not.
	Coming(at time.Time) (over func())
	// Ran takes the note away where nothing waits any more.
	Ran()
}

// firstTry is how long after a message is let in the note says that something of it is to be
// done, in case nobody lived to do it.
const firstTry = time.Minute

// noteTries has that noted before a message is let in. The caller defers over.
func noteTries(limits Limits) (over func()) {
	if notes, is := limits.(NotesTries); is {
		return notes.Coming(limits.Now().Add(firstTry))
	}
	return func() {}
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

// doers is who does each kind of step, and the one place where that is said. A sender that does
// its own steps is asked, and any other is given the form as it was before there were steps,
// with the target of the run.
func doers(n Notifier, wh WebhookSender, with Doing) map[string]runs.Doer {
	all := map[string]runs.Doer{}
	if with.Waitlists != nil {
		all[string(store.StepWaitlist)] = WaitlistDoer{Store: with.Waitlists, Mail: with.Confirms, Site: with.Site}
	}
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
	Reason store.Why
	Said   string
}

func (l LeftOut) Error() string { return ErrLeftOut.Error() + ": " + l.Said }

func (l LeftOut) Unwrap() error { return ErrLeftOut }

// ContextNotifier is a Notifier whose sends can be ended: Within gives it for one send, which
// the end of ctx ends.
type ContextNotifier interface {
	Within(ctx context.Context) Notifier
}

// SendEnder is how the mail server's sender ends a send: an install's Notifier.
type SendEnder interface {
	Sending(ctx context.Context) func(store.Form, store.Submission) error
}

// ending is one send of a SendEnder.
type ending func(store.Form, store.Submission) error

func (e ending) SendNotification(form store.Form, sub store.Submission) error { return e(form, sub) }

// within gives n for one send that the end of ctx ends. Every sender of the program can be
// ended in one of these two ways: the service's as a ContextNotifier, an install's as a SendEnder.
func within(ctx context.Context, n Notifier) Notifier {
	switch ends := n.(type) {
	case ContextNotifier:
		return ends.Within(ctx)
	case SendEnder:
		return ending(ends.Sending(ctx))
	}
	return n
}

type mailDoer struct{ n Notifier }

func (d mailDoer) Do(ctx context.Context, run store.Run, m runs.Message) runs.Outcome {
	form := m.Form
	form.EmailTo = run.Target
	err := within(ctx, d.n).SendNotification(form, m.Submission)
	var left LeftOut
	var until *HeldBackFor
	switch {
	case errors.As(err, &left):
		return runs.Outcome{Is: runs.LeftOut, Why: left.Reason, Said: left.Said}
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
