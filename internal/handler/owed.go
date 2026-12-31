package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/sender"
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

// footed is mail that gives each email the foot of an email to a waitlist before it goes (letter.Foot).
// One whose foot can't be read stays owed. It stands around all else, so that nothing is counted
// for an email that never went to the mail server. Without a foot it is mail itself.
func footed(mail ConfirmationMailer, foot func(*letter.Letter) error) ConfirmationMailer {
	if foot == nil {
		return mail
	}
	return endingLetter(func(to, subject string, l letter.Letter) error {
		if err := foot(&l); err != nil {
			log.Printf("the foot of a confirmation: %v", err)
			return fmt.Errorf("%w: %w", ErrHeldBack, err)
		}
		return mail.SendLetter(to, subject, l)
	})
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

// Doing is who does the kinds of steps that do more than tell of a message. One without its data
// is a kind that is not done here.
type Doing struct {
	Waitlists WaitlistDoer
	Twenty    TwentyDoer
}

// TwentyDoer is what the step "Save the person in Twenty" is done with: the data file as it reads
// and writes it, and how it calls Twenty. Without the one nothing is connected, and without the
// other nothing is reached.
type TwentyDoer struct {
	Of    twenty.Connections
	Turns *twenty.Turns
}

// Featured is a Limits that says whether a plan has a feature, and known is false where that
// can't be read. A Limits that is none has every one, as an install does.
type Featured interface {
	Feature(f plan.Feature) (has, known bool)
}

// twentyDoer does the steps to Twenty, as the plan of limits lets it.
func twentyDoer(with TwentyDoer, limits Limits, work *underway.Work) *twenty.Doer {
	does := &twenty.Doer{Of: with.Of, Turns: with.Turns, Now: limits.Now, Stopping: work.Stopping()}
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
	r.Do[string(store.StepTwenty)] = twentyDoer(with.Twenty, limits, work)
	if notes, is := limits.(NotesTries); is {
		r.Later, r.Ran = notes.StepsDue, notes.Ran
	}
	if ends, is := limits.(Halts); is {
		r.Halted = ends.Halted
	}
	if counts, is := limits.(CountsFailures); is {
		r.Failed = counts.StepFailed
	}
	return r
}

// Halts is a Limits of a data file that can be on its way out: once Halted says so, no further
// step is begun.
type Halts interface{ Halted() bool }

// CountsFailures is a Limits that counts the steps that are given up (runs.Runner.Failed).
type CountsFailures interface{ StepFailed(refused string) }

// CountsSends is a Limits that is told of each email to a sign-up that could not be handed over, where the
// email is no step of a message.
type CountsSends interface{ SendFailed(to string, err error) }

// NotesTries is a Limits that keeps note that a step of a message is due (runs.NotesTries).
type NotesTries = runs.NotesTries

// noteTries has that noted before a message is let in. The caller defers over.
func noteTries(limits Limits) (over func()) {
	return runs.Coming(limits, func() time.Time { return limits.Now() }) // asked only of one that notes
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
	if with.Waitlists.Store != nil {
		all[string(store.StepWaitlist)] = with.Waitlists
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

// LetterEnder is how the mail server's sender ends a letter: an install's mailer.
type LetterEnder interface {
	SendingLetter(ctx context.Context) func(to, subject string, l letter.Letter) error
}

// endingLetter is one send of a LetterEnder.
type endingLetter func(to, subject string, l letter.Letter) error

func (e endingLetter) SendLetter(to, subject string, l letter.Letter) error { return e(to, subject, l) }

// lettersWithin gives m for one send that the end of ctx ends, as within does for a notice.
// What stands around a sender of the program stays around it.
func lettersWithin(ctx context.Context, m ConfirmationMailer) ConfirmationMailer {
	switch of := m.(type) {
	case signed:
		of.to = lettersWithin(ctx, of.to)
		return of
	case signedPlan:
		of.to = lettersWithin(ctx, of.to)
		return of
	case fewADay:
		of.mail = lettersWithin(ctx, of.mail)
		return of
	case ContextNotifier:
		if one, is := of.Within(ctx).(ConfirmationMailer); is {
			return one
		}
	case LetterEnder:
		return endingLetter(of.SendingLetter(ctx))
	}
	return m
}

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
	if errors.Is(err, ErrHeldBack) {
		return heldBack(err, m)
	}
	return sent(err)
}

// heldBack is what came of an email of a step that can't go now: it is noted as owed where its
// send says how.
func heldBack(err error, m runs.Message) runs.Outcome {
	out := runs.Outcome{Is: runs.NotYet, Said: "Whether it may be sent can't be said"}
	var until *HeldBackFor
	if errors.As(err, &until) {
		out.After = func() { until.Owed(Waiting{ID: m.ID, Came: m.CreatedAt}) }
	}
	return out
}

// sent is what came of an email of a step that was not held back, by what its send said.
func sent(err error) runs.Outcome {
	var left LeftOut
	switch {
	case errors.As(err, &left):
		return runs.Outcome{Is: runs.LeftOut, Why: left.Reason, Said: left.Said}
	case errors.Is(err, ErrLeftOut):
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyPlan, Said: "Not sent"}
	}
	return runs.Result(err)
}

type chatDoer struct{ wh WebhookSender }

func (d chatDoer) Do(_ context.Context, run store.Run, m runs.Message) runs.Outcome {
	return runs.Result(d.wh.Send(m.Form.SendingTo(run.Kind, run.Target), m.Submission))
}

// The email that gives what a form gives (design/phase-4-after-a-submit.md E29 to E33). Its run is
// claimed as that of every step; what it says is put together here, as it is when it goes.

// FreebieData is what the email of a freebie is made of.
type FreebieData interface {
	GiftMail(submissionID string) (store.Gift, store.Freebie, error)
	EmailKey(submissionID string) (string, error)
}

// FreebieGate is a mailer of a plan. MayGive is nil where the plan has the freebie, and then brand
// is whose name stands at the top of the email; else it is as a send that is not to be.
type FreebieGate interface {
	MayGive() (brand string, err error)
}

// BrandNamer says whose name stands at the top of an email, whether or not one may go out.
type BrandNamer interface {
	Brand() (string, error)
}

// SendsFreebies has a runner send the email of a freebie by mail, whose links are of the site at
// site. Without a mailer the runner has nobody for it, as where there is no mail server.
func SendsFreebies(r *runs.Runner, mail ConfirmationMailer, data FreebieData, site string, hosted bool) {
	if !isNil(mail) {
		r.Do[string(store.StepFreebie)] = freebieDoer{mail, data, site, hosted}
	}
}

// FewADay is mail that an address somebody typed gets no more of in a day than count has room for:
// the confirmations of sign-ups and the emails of a freebie together. One that was surely not handed
// over is given back. It is the limit of an install; a plan's mailer has its own.
func FewADay(mail ConfirmationMailer, count *ratelimit.Daily) ConfirmationMailer {
	if isNil(mail) {
		return mail
	}
	return fewADay{mail, count}
}

type fewADay struct {
	mail  ConfirmationMailer
	count *ratelimit.Daily
}

func (f fewADay) SendLetter(to, subject string, l letter.Letter) error {
	back, ok := f.count.Try(sender.CountedBox(to))
	if !ok {
		return OutOfDay
	}
	err := f.mail.SendLetter(to, subject, l)
	if err != nil && !Unsure(err) {
		back()
	}
	return err
}

// OutOfDay is why an email is left out once its address has had those of the day.
var OutOfDay = LeftOut{Reason: store.WhyDay, Said: "No more emails to this address today"}

type freebieDoer struct {
	mail   ConfirmationMailer
	data   FreebieData
	site   string
	hosted bool
}

func (d freebieDoer) Do(ctx context.Context, _ store.Run, m runs.Message) runs.Outcome {
	brand := m.Form.Name
	if gate, is := d.mail.(FreebieGate); is {
		name, err := gate.MayGive()
		if errors.Is(err, ErrHeldBack) {
			return heldBack(err, m)
		}
		if err != nil {
			return sent(err)
		}
		brand = name
	}
	gift, freebie, err := d.data.GiftMail(m.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyGone, Said: "It is no longer given"}
	case err != nil:
		return runs.Outcome{Is: runs.NotYet, Said: "It could not be read", Err: err}
	}
	// What a stranger typed stands in the head of the email only where it is one address.
	to, err := sender.OneAddress(gift.Email, !d.hosted)
	if err != nil {
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyNoAddress, Said: "No address"}
	}
	key, err := d.data.EmailKey(m.ID)
	if err != nil {
		return runs.Outcome{Is: runs.NotYet, Said: "It could not be read", Err: err}
	}
	subject, l := letter.ForFreebie(brand, m.Form.Name, freebie.Subject, freebie.Text,
		letter.Link{Text: giftButton(freebie), URL: letter.GiftAt(d.site, m.Form.ID, key)},
		letter.Person{Name: gift.Name, Email: to})
	err = lettersWithin(ctx, d.mail).SendLetter(to, subject, l)
	if errors.Is(err, ErrHeldBack) {
		return heldBack(err, m)
	}
	out := sent(err)
	out.To = to
	return out
}
