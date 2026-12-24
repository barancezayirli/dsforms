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
	if b.o.Accounts != nil {
		l.counted = func() { b.lookAtLimits(o) }
	}
	return l
}

// lookAtLimits notes what is due, and has it sent beside all else.
func (b *Background) lookAtLimits(o *orgs.Org) {
	id := o.ID
	err := b.noteLimits(o)
	var due []service.LimitEmail
	if err == nil {
		due, err = b.o.Main.LimitsDue(id, 0)
	}
	b.say("emails of limits", id, err)
	if len(due) == 0 {
		return
	}
	b.limitMail.Later(b.o.Work, "", id, struct{}{}, func(take func() struct{}) {
		ctx := untilStop{context.Background(), b.o.Work}
		// The turn is waited for before take, so that at most one sending of an organization
		// waits: the looks that find something due meanwhile are one with it, however slow
		// the mail server is.
		if !b.notices.Take(b.o.Work.Stopping()) {
			return
		}
		take()
		b.notices.Give()
		b.say("emails of limits", id, b.tellLimits(ctx, id, 0))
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

// noteLimits notes of which limits the owners are to be told by now: that messages wait, of
// this month and of an earlier one that nobody was told of, or that few of this month are
// left.
func (b *Background) noteLimits(o *orgs.Org) error {
	may, err := b.o.Main.InForce(o.ID)
	if err != nil {
		return err
	}
	waiting, err := waits(o.Store)
	if err != nil {
		return err
	}
	members, err := b.o.Main.Members(o.ID)
	if err != nil {
		return err
	}
	var to []string
	for _, one := range owners(members) {
		to = append(to, one.UserID)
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
	due, err := b.o.Main.LimitsDue(id, tried)
	if err != nil {
		return err
	}
	var broken error
	for _, one := range due {
		// Who was told to end waits for no further turn, and opens nothing more.
		if ctx.Err() != nil {
			break
		}
		if err := b.inTurn(ctx, id, func(o *orgs.Org) error {
			if err := b.tellLimit(o, one, tried); err != nil {
				broken = err
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return broken
}

// tellLimit claims one email of a limit, sends it when it is still so, and notes what
// became of it.
func (b *Background) tellLimit(o *orgs.Org, one service.LimitEmail, tried int) error {
	mine, err := b.o.Main.ClaimLimit(one, b.now().Add(store.SendingFor), tried)
	if err != nil || !mine {
		return err
	}
	to, e, so, err := b.limitEmail(o.Store, one)
	switch {
	case err != nil:
		return errors.Join(err, b.o.Main.UnclaimLimit(one))
	case !so:
		return b.o.Main.SettleLimit(one)
	}
	done := o.Work.Begin("email")
	defer done()
	err = b.o.Accounts.mail(to, e, "organization "+one.Organization, "person "+one.User)
	if err != nil {
		log.Printf("the email of a limit: %v", err)
	}
	return handler.Answered(o.Work, "email", nil, err,
		func() error { return b.o.Main.UnclaimLimit(one) },
		func() error { return b.o.Main.LimitSent(one) },
		func() (int, error) { return b.o.Main.LimitFailed(one) })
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
	organization, err := b.o.Main.Organization(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	root, ok := urlsafe.Root(organization.ID)
	if !ok {
		return "", email{}, false, service.ErrNotFound
	}
	button, url := b.o.Accounts.askForMore(organization.Name, root)
	if one.Kind == service.NearLimit {
		return to, nearEmail(organization.Name, room, button, url), true, nil
	}
	ended := ""
	if one.Month != now {
		ended = one.Month
	}
	return to, overEmail(organization.Name, room.Of, ended, waiting, button, url), true, nil
}

// askForMore is the button of an email about a limit: an email to the service about the
// organization, or the page of its plan where there is no address to write to.
func (a *Accounts) askForMore(organization, root string) (button, url string) {
	asking := handler.Asking{More: handler.More{Organization: organization, Contact: a.Contact}, Changes: true}
	if url := asking.Mail(); url != "" {
		return "Ask us for more", url
	}
	return "See your plan", a.at(root + "/admin/plan")
}

// nearEmail is email.account.near: four fifths of a month are used.
func nearEmail(organization string, room plan.Room, button, url string) email {
	title := handler.Counted(room.Of-room.Used, "submission", "submissions") + " left this month"
	says := quoted(organization) + " used " + sender.Count(room.Used) + " of its " + handler.Counted(room.Of, "submission", "submissions") +
		". New ones over " + sender.Count(room.Of) + " are kept for a month, and you can read them once you have more room."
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
	says += " We keep each new one for a month, and the first goes on " + handler.KeptTo(waiting.First) + "."
	return written(title, title, says, button, url, "")
}
