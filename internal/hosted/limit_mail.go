package hosted

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// The emails to the owners of an organization about a limit of its month (ORG-R13). One look
// notes what is due, after the count was copied and once a night; each email is then sent by
// itself, and says what is so at the moment it goes out. They go out whatever the plan has:
// they are about the account.

// Limits is the Limits of an organization that is open. Each copy of its tally is followed by
// one look at whether its owners are to be told of a limit, as each night is.
func (b *Background) Limits(o *orgs.Org) *Limits {
	l := NewLimits(b.o.Main, o.ID, o.Store, o.Work, b.o.Now)
	b.notesSteps(l)
	if b.o.Accounts != nil {
		l.counted = func() { b.lookAtLimits(o) }
	}
	return l
}

// lookAtLimits notes what is due, and has it sent beside all else.
func (b *Background) lookAtLimits(o *orgs.Org) { b.sendNoted(o.ID, b.noteLimits(o)) }

// lookAtEmails is lookAtLimits for the emails of the month alone, after one was counted: it
// asks the main database only.
func (b *Background) lookAtEmails(id string) {
	if b.o.Accounts != nil {
		b.sendNoted(id, b.noteEmails(id))
	}
}

// sendNoted has what is due sent beside all else, of limits and of a payment that failed.
// err is what noting it said.
func (b *Background) sendNoted(id string, err error) {
	if b.o.Accounts == nil {
		return
	}
	var due []service.LimitEmail
	var payments []service.PaymentEmail
	if err == nil {
		due, err = b.o.Main.LimitsDue(id, 0)
	}
	if err == nil {
		payments, err = b.o.Main.PaymentsDue(id, 0)
	}
	b.say("emails of limits", id, err)
	if len(due) == 0 && len(payments) == 0 {
		return
	}
	b.limitMail.Later(b.o.Work, "", id, struct{}{}, func(take func() struct{}) {
		ctx := untilStop{context.Background(), b.o.Work}
		// The turn is waited for before take, so that at most one sending of an organization
		// waits: the looks that find something due meanwhile are one with it, however slow
		// the mail server is. What is due by now is read in that turn.
		type both struct {
			limits   []service.LimitEmail
			payments []service.PaymentEmail
		}
		now, err := readInTurn(b, func() (now both, err error) {
			take()
			limits, limitsErr := b.o.Main.LimitsDue(id, 0)
			payments, paymentsErr := b.o.Main.PaymentsDue(id, 0)
			return both{limits, payments}, errors.Join(limitsErr, paymentsErr)
		})
		b.say("emails of limits", id, errors.Join(err, b.sendLimits(ctx, id, 0, now.limits), b.sendPayments(ctx, id, 0, now.payments)))
	})
}

// waits is what waits in an organization, and roomIn the room of one of its months by what
// is in force now, as its own database counts it.
func waits(s *store.Store) (handler.Waited, error) {
	days, err := s.Waiting(access.AllForms())
	return handler.SumWaiting(days), err
}

func roomIn(s *store.Store, may plan.InForce, month string) (plan.Room, error) {
	tally, err := s.Tally(month)
	return may.Room(plan.Messages, plan.Usage{Messages: tally.Accepted}), err
}

// noteLimits notes of which limits the owners are to be told by now, of the messages and of
// the emails of the month.
func (b *Background) noteLimits(o *orgs.Org) error {
	return errors.Join(b.noteEmails(o.ID), b.noteMessages(o))
}

// ownersOf is who is told of a limit of an organization.
func (b *Background) ownersOf(id string) (to []string, err error) {
	members, err := b.o.Main.Members(id)
	if err != nil {
		return nil, err
	}
	for _, one := range owners(members) {
		to = append(to, one.UserID)
	}
	return to, nil
}

// noteEmails notes that few of the emails of this month are left, or that all are used.
func (b *Background) noteEmails(id string) error {
	room, err := roomOf(b.o.Main, id, plan.Emails)
	if err != nil || !room.Near() {
		return err
	}
	kind := service.NearEmails
	if room.Full() {
		kind = service.EmailsAllUsed
	}
	to, err := b.ownersOf(id)
	if err != nil {
		return err
	}
	return b.o.Main.NoteLimit(service.LimitEmail{Organization: id, Month: plan.Month(b.now()), Kind: kind, Limit: room.Of}, to, false)
}

// noteMessages notes that messages wait, of this month and of an earlier one that nobody was
// told of, or that few of this month are left.
func (b *Background) noteMessages(o *orgs.Org) error {
	may, err := b.o.Main.InForce(o.ID)
	if err != nil {
		return err
	}
	waiting, err := waits(o.Store)
	if err != nil {
		return err
	}
	to, err := b.ownersOf(o.ID)
	if err != nil {
		return err
	}
	now := plan.Month(b.now())
	note := func(month, kind string, anyNumber bool) error {
		room, err := roomIn(o.Store, may, month)
		if err != nil {
			return err
		}
		due := room.Full()
		if kind == service.NearLimit {
			due = room.Near() && !room.Full()
		}
		if !due {
			return nil
		}
		return b.o.Main.NoteLimit(service.LimitEmail{Organization: o.ID, Month: month, Kind: kind, Limit: room.Of}, to, anyNumber)
	}
	for month := range waiting.Months {
		// Of a month that has ended only one that nobody was told of at all.
		if err := note(month, service.OverLimit, month != now); err != nil {
			return err
		}
	}
	if waiting.Months[now] > 0 {
		return nil
	}
	return note(now, service.NearLimit, false)
}

// tellLimits sends the emails of the limits of an organization, of those that failed no
// more than tried times, one after another and in turn with the notices.
func (b *Background) tellLimits(ctx context.Context, id string, tried int) error {
	due, err := readInTurn(b, func() ([]service.LimitEmail, error) { return b.o.Main.LimitsDue(id, tried) })
	if err != nil {
		return err
	}
	return b.sendLimits(ctx, id, tried, due)
}

// sendLimits sends those of due, as tellLimits does.
func (b *Background) sendLimits(ctx context.Context, id string, tried int, due []service.LimitEmail) error {
	return tellEach(ctx, b, id, due, func(o *orgs.Org, one service.LimitEmail) error { return b.tellLimit(o, one, tried) })
}

// tellEach sends one email after another, each in the organization's turn.
func tellEach[E any](ctx context.Context, b *Background, id string, due []E, tell func(*orgs.Org, E) error) error {
	var broken error
	for _, one := range due {
		// Who was told to end waits for no further turn, and opens nothing more.
		if ctx.Err() != nil {
			break
		}
		if err := b.inTurn(ctx, id, func(o *orgs.Org) error {
			if err := tell(o, one); err != nil {
				broken = err
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return broken
}

// onceEmail is what is done to one email that goes out once, around the sending of it.
type onceEmail struct {
	claim   func() (bool, error)
	write   func() (to string, e email, so bool, err error)
	settle  func() error
	unclaim func() error
	sent    func() error
	failed  func() (givenUp int, err error)
}

// tellOnce claims an email, sends it when it is still so, and notes what became of it.
func (b *Background) tellOnce(work *underway.Work, what string, one onceEmail, whose ...string) error {
	mine, err := one.claim()
	if err != nil || !mine {
		return err
	}
	to, e, so, err := one.write()
	switch {
	case errors.Is(err, errSuspended): // not yet: it stays due
		return one.unclaim()
	case err != nil:
		return errors.Join(err, one.unclaim())
	case !so:
		return one.settle()
	}
	done := work.Begin("email")
	defer done()
	err = b.o.Accounts.mail(to, e, whose...)
	if err != nil {
		log.Printf("the email of %s: %v", what, err)
	}
	return handler.Answered(work, "email", nil, err, one.unclaim, one.sent, one.failed)
}

// tellLimit sends one email of a limit.
func (b *Background) tellLimit(o *orgs.Org, one service.LimitEmail, tried int) error {
	return b.tellOnce(o.Work, "a limit", onceEmail{
		claim:   func() (bool, error) { return b.o.Main.ClaimLimit(one, b.now().Add(store.SendingFor), tried) },
		write:   func() (string, email, bool, error) { return b.limitEmail(o.Store, one) },
		settle:  func() error { return b.o.Main.SettleLimit(one) },
		unclaim: func() error { return b.o.Main.UnclaimLimit(one) },
		sent:    func() error { return b.o.Main.LimitSent(one) },
		failed:  func() (int, error) { return b.o.Main.LimitFailed(one) },
	}, "organization "+one.Organization, "person "+one.User)
}

// limitEmail is the email of one, to whom it goes, and whether it says what is so now: the
// person is an owner still, and something waits and the month has no room, or the month that
// few were left of has some still.
func (b *Background) limitEmail(s *store.Store, one service.LimitEmail) (to string, e email, so bool, err error) {
	members, err := b.o.Main.Members(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	for _, owner := range owners(members) {
		if owner.UserID == one.User {
			to = owner.Email
		}
	}
	if one.Kind == service.NearEmails || one.Kind == service.EmailsAllUsed {
		e, so, err = b.emailsEmail(one)
		return to, e, so && to != "", err
	}
	may, err := b.o.Main.InForce(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	room, err := roomIn(s, may, one.Month)
	if err != nil {
		return "", email{}, false, err
	}
	waiting, err := waits(s)
	if err != nil {
		return "", email{}, false, err
	}
	now := plan.Month(b.now())
	// Of this month the number it was noted for: another one is noted by itself.
	same := one.Month != now || one.Limit == room.Of
	switch one.Kind {
	case service.OverLimit:
		so = waiting.Months[one.Month] > 0 && room.Full() && same
	default:
		so = one.Month == now && same && !room.Full()
	}
	if to == "" || !so {
		return "", email{}, false, nil
	}
	name, button, url, err := b.whomAbout(one.Organization, plan.Messages)
	if err != nil {
		return "", email{}, false, err
	}
	if one.Kind == service.NearLimit {
		return to, nearEmail(name, room, button, url), true, nil
	}
	ended := ""
	if one.Month != now {
		ended = one.Month
	}
	return to, overEmail(name, room.Of, ended, waiting, button, url), true, nil
}

// whomAbout is what an email about a limit says of its organization: its name, and the
// button to ask for more.
func (b *Background) whomAbout(id string, about plan.Limit) (name, button, url string, err error) {
	organization, err := b.o.Main.Organization(id)
	if err != nil {
		return "", "", "", err
	}
	root, ok := urlsafe.Root(organization.ID)
	if !ok {
		return "", "", "", service.ErrNotFound
	}
	more := handler.More{Organization: organization.Name, Contact: b.o.Accounts.Contact}
	if b.o.Till != nil {
		if more.Plans, err = plansFor(b.o.Main, id, b.now()); err != nil {
			return "", "", "", err
		}
	}
	button, url = b.o.Accounts.askForMore(more, about, root)
	return organization.Name, button, url, nil
}

// emailsEmail is the email of one about the emails of a month, and whether it says what is so
// now: the month runs still, has the number it was noted for, and is as full as it says.
func (b *Background) emailsEmail(one service.LimitEmail) (e email, so bool, err error) {
	room, err := roomOf(b.o.Main, one.Organization, plan.Emails)
	if err != nil {
		return email{}, false, err
	}
	now := b.now()
	full := one.Kind == service.EmailsAllUsed
	if one.Month != plan.Month(now) || one.Limit != room.Of || room.Full() != full || !room.Near() {
		return email{}, false, nil
	}
	name, button, url, err := b.whomAbout(one.Organization, plan.Emails)
	if err != nil {
		return email{}, false, err
	}
	if full {
		return allEmailsUsedEmail(name, room.Of, now, button, url), true, nil
	}
	return nearEmailsEmail(name, room, button, url), true, nil
}

// askForMore is the button of an email about a limit: where emails are added, for one of emails,
// else the plans, where one of them has more, or an email to the service about the organization,
// or the page of its plan where there is no address to write to.
func (a *Accounts) askForMore(more handler.More, about plan.Limit, root string) (button, url string) {
	asking, helps := handler.Asking{More: more, Changes: true}, more.Plans.Messages
	if about == plan.Emails {
		asking, helps = asking.ForEmail(true)
	}
	button, url = asking.Way(helps)
	switch url {
	case "":
		return "See your plan", a.at(root + "/admin/plan")
	case asking.Plans.At:
		return button, a.at(url)
	}
	return button, url
}

// nearEmail is email.account.near: four fifths of a month are used.
func nearEmail(organization string, room plan.Room, button, url string) email {
	title := handler.Counted(room.Of-room.Used, "submission", "submissions") + " left this month"
	says := quoted(organization) + " used " + sender.Count(room.Used) + " of its " + handler.Counted(room.Of, "submission", "submissions") +
		". New ones over " + sender.Count(room.Of) + " are kept for a month, and you can read them once you have more room."
	return written(title, title, says, button, url, "")
}

// nearEmailsEmail says that four fifths of the emails of a month are used.
func nearEmailsEmail(organization string, room plan.Room, button, url string) email {
	title := handler.Counted(room.Of-room.Used, "email", "emails") + " left this month"
	says := quoted(organization) + " used " + sender.Count(room.Used) + " of its " + handler.Counted(room.Of, "email", "emails") +
		". After the last one new messages still arrive in the inbox, and nobody is emailed about them."
	return written(title, title, says, button, url, "")
}

// allEmailsUsedEmail says that no email of the month is left. now is a moment of it.
func allEmailsUsedEmail(organization string, of int, now time.Time, button, url string) email {
	title := handler.EmailsAllUsed(of, now)
	says := quoted(organization) + " has no email left this month. New messages still arrive in the inbox, and nobody is emailed about them. " +
		"An email to a waitlist waits. They start again on " + handler.Day(plan.NextMonth(now)) + "."
	return written(title, title, says, button, url, "")
}

// overEmail is email.account.over: messages wait. ended is the month that had no more room,
// "" for this one.
func overEmail(organization string, of int, ended string, waiting handler.Waited, button, url string) email {
	all := " are waiting for you"
	if waiting.Messages+waiting.SignUps == 1 {
		all = " is waiting for you"
	}
	title := handler.HowMany(waiting.Messages, waiting.SignUps) + all
	when := "this month"
	if month, err := time.Parse("2006-01", ended); err == nil {
		when = "in " + month.Format("January")
	}
	says := quoted(organization) + " reached " + handler.Counted(of, "submission", "submissions") + " " + when + "."
	if of == 0 {
		says = quoted(organization) + " has no submissions in its plan."
	}
	says += " We keep each new one for a month, and the first goes on " + handler.Day(waiting.First) + "."
	return written(title, title, says, button, url, "")
}
