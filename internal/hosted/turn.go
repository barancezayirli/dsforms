package hosted

import (
	"context"
	"log"
	"slices"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// The turn of a month, which is here at 00:00 UTC of the 1st and at Stripe ten hours later. A
// change that waits for the bank ends with the month here, so that there is time to note again
// what it took away. What couldn't be noted before Stripe's turn is noted for the next one, and
// those who have to know are told once. Nothing is paid back by itself.

// endsBy is how long a change can be confirmed: as long as Stripe says, and never beyond the
// limit of the choice.
func endsBy(until, limit time.Time) time.Time {
	if limit.Before(until) {
		return limit
	}
	return until
}

// confirmableUntil is the limit of a choice that is made at now for the turn: the month it was
// made in ends here at midnight, and one that is made between then and Stripe's turn has until
// that.
func confirmableUntil(now, turn time.Time) time.Time {
	if begins := pay.MonthBegins(turn); now.Before(begins) {
		return begins
	}
	return turn
}

// justBeginning says that the new month has begun here and not at Stripe, for an organization
// for which something was noted: Stripe still has the month before, so a sum would be of what
// isn't there any more.
func (o *Organization) justBeginning(ctx context.Context, standing pay.Standing) bool {
	now := o.Behind.now()
	if standing.Subscription == "" || !now.Before(standing.PaidUntil) || now.Before(pay.MonthBegins(standing.PaidUntil)) {
		return false
	}
	sub, err := o.till().Subscription(ctx, standing.Subscription)
	if err != nil {
		// What was noted when Stripe was last asked holds.
		log.Printf("organization %s: whether its month is just beginning: %v", o.ID, err)
		return !standing.NextAt.IsZero()
	}
	return !sub.EndsAt.IsZero() || !sub.NextAt.IsZero()
}

// dearer says whether the first prices cost more a month than the second.
func dearer(these, those []pay.Price) bool {
	sum := func(all []pay.Price) (n int64) {
		for _, one := range all {
			n += one.Sum.Amount
		}
		return n
	}
	return sum(these) > sum(those)
}

// pending says that something that was chosen is still to be asked of Stripe.
func pending(c service.PaidChange) bool {
	switch c.Kind {
	case service.ChangeLate, service.ChangeOwed, service.ChangeRefused, service.ChangeLost, service.ChangeUnread, service.ChangeDenied, service.ChangeBack, service.ChangeHeld:
		return false
	}
	return c.Key != ""
}

// tellLate tells of a change that was noted a month late: whoever runs the service, and each
// owner, each once. change.Turn is the turn that was missed. done is false while an email is
// still to go out.
func (b *Background) tellLate(change service.PaidChange, organization string, sub pay.Subscription) (done bool, err error) {
	if b.o.Accounts == nil {
		return true, nil
	}
	of, err := b.o.Main.Organization(organization)
	if err != nil {
		return false, err
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return false, err
	}
	extras, err := b.o.Main.Extras()
	if err != nil {
		return false, err
	}
	members, err := b.o.Main.Members(organization)
	if err != nil {
		return false, err
	}
	t := terms{plans: plans}
	then := t.planOf(change.After)
	var stopping []string
	for _, one := range extras {
		has := func(all []pay.Price) bool {
			return slices.ContainsFunc(all, func(p pay.Price) bool { return p.Product == one.Product })
		}
		if has(sub.Prices) && !has(change.After) {
			stopping = append(stopping, handler.Unmarked(one.Name))
		}
	}
	name := handler.Isolate(letter.NameInASentence(of.Name))
	missed, next := change.Turn.UTC(), sub.PaidUntil.UTC()
	wanted, was, now := handler.Unmarked(then.Name), name+" was to go down to "+handler.Unmarked(then.Name), "It goes down on "
	if then.ID == t.planOf(sub.Prices).ID {
		wanted = sqlfile.List(stopping)
		was, now = wanted+" was to stop for "+name, "It stops on "
	}
	var charged pay.Money
	for _, one := range sub.Prices {
		charged.Amount, charged.Currency = charged.Amount+one.Sum.Amount, one.Sum.Currency
	}
	says := was + " on " + handler.Day(missed) + ". We could not reach our payment provider in time, so " + missed.Format("January") +
		" was charged as before. " + now + handler.Day(next) + " now. Write to " + b.o.Accounts.Contact + " and we will put this right."
	return b.tellOfATurn("formward.late/"+organization+"/"+strconv.FormatInt(change.Turn.Unix(), 10), "a change that came too late",
		lateRunnerEmail(organization, of.Name, wanted, missed, charged), lateOwnerEmail(says), members), nil
}

// tellOfATurn sends what there is to know of a turn that was missed: to whoever runs the service
// and to each owner, each once under the key. done is false while an email is still to go out.
func (b *Background) tellOfATurn(key, about string, runner, owner email, members []service.Membership) (done bool) {
	done = b.once(key, func() bool { return b.toRunner("the email about "+about, runner) })
	for _, one := range owners(members) {
		done = b.once(key+"/"+one.UserID, func() bool {
			return b.send("the email to an owner about "+about, one.Email, owner, "user "+one.UserID)
		}) && done
	}
	return done
}

func lateOwnerEmail(says string) email {
	const title = "Your plan changes a month later"
	return written(title, title, says, "", "", "")
}

func lateRunnerEmail(organization, name, wanted string, missed time.Time, charged pay.Money) email {
	e := written("A change was noted a month late", "A change was noted a month late",
		"Stripe could not be reached before the month turned there. What an organization had chosen is noted for the next 1st, and nothing is paid back by itself.",
		"", "", "The organization, what was wanted, and what was charged:")
	e.Body = []letter.Span{{Text: organization + "\n" + sender.OneLine(name, sender.BreaksOrTurns) + "\n" + wanted + " from " + handler.Day(missed) + "\n" + charged.Shown()}}
	return e
}

// owe keeps what couldn't be noted, to be tried again, and tells whoever runs the service once.
func (b *Background) owe(organization string, change service.PaidChange, want []pay.Price) error {
	change.Kind, change.Page, change.After, change.CopiedAt = service.ChangeOwed, "", want, time.Time{}
	if err := b.o.Main.KeepPaidChange(organization, change); err != nil {
		return err
	}
	b.once("formward.owed/"+organization+"/"+change.Key, func() bool {
		return b.toRunner("the email about what could not be noted again", owedEmail(organization))
	})
	return nil
}

func owedEmail(organization string) email {
	e := written("What was noted could not be put back", "What was noted could not be put back",
		"An organization had a smaller plan, an end or a stop of an extra noted. A bigger plan that it chose came to nothing, and Stripe does not take the note again.",
		"", "", "It is tried again until it is noted or the owner chooses something else. The organization:")
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// deny keeps what Stripe refused until an owner has read that, and tells whoever runs the
// service once.
func (b *Background) deny(organization string, change service.PaidChange) error {
	change.Kind, change.Page, change.CopiedAt = service.ChangeDenied, "", time.Time{}
	if err := b.o.Main.KeepPaidChange(organization, change); err != nil {
		return err
	}
	b.once("formward.denied/"+organization+"/"+change.Key, func() bool {
		return b.toRunner("the email about a change that Stripe refused", deniedEmail(organization))
	})
	return nil
}

func deniedEmail(organization string) email {
	const title = "A change could not be made"
	e := written(title, title, "Stripe refused what an organization had chosen. The page of its plan says so to the owner.",
		"", "", "The organization:")
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// keeping is what is noted for whoever keeps the plan: that plan, and the extras but those whose
// stop was chosen before. It is nil where that is all as it is.
func keeping(t terms, has, before []pay.Price) []pay.Price {
	want := []pay.Price{}
	for _, one := range has {
		if _, is := t.planFor(one); is || len(before) == 0 || slices.ContainsFunc(before, func(p pay.Price) bool { return p.Product == one.Product }) {
			want = append(want, one)
		}
	}
	if samePrices(want, has) {
		return nil
	}
	return want
}

// sameNote says whether two notes for the 1st say the same: nil is none, and empty is an end.
func sameNote(a, b []pay.Price) bool { return (a == nil) == (b == nil) && samePrices(a, b) }

// copyCounts is how long after a copy was made a change that comes out of it is still done.
const copyCounts = 24 * time.Hour

// outdated says that a change out of a copy may be older than something that was chosen since:
// it is too long ago, or Stripe no longer has what it was chosen from, with nothing noted.
func (b *Background) outdated(change service.PaidChange, sub pay.Subscription) bool {
	return !change.CopiedAt.IsZero() &&
		(b.now().Sub(change.CopiedAt) > copyCounts || !samePrices(sub.Prices, change.Held) || notedAt(sub) != nil)
}

// lost says that a plan was kept, or chosen in the place of what was noted, too late: what was
// noted before has begun at Stripe, and what was wanted can not be noted any more. kept is how the organization stands.
func (b *Background) lost(change service.PaidChange, kept pay.Standing, sub pay.Subscription) bool {
	// A smaller plan that is cheaper still than what has begun is noted late, for the next 1st.
	undoes := change.Kind == service.ChangeKeep || change.Kind == service.ChangeLess && (len(change.Before) == 0 || dearer(change.After, sub.Prices))
	if !undoes || change.Before == nil || b.now().Before(change.Turn) {
		return false
	}
	if len(change.Before) == 0 {
		return kept.State == pay.Ended
	}
	return samePrices(sub.Prices, change.Before)
}

// tellLost tells each owner once which plan holds now, why, and where to choose again. done is
// false while an email is still to go out.
func (b *Background) tellLost(change service.PaidChange, organization string, kept pay.Standing) (done bool, err error) {
	if b.o.Accounts == nil {
		return true, nil
	}
	of, err := b.o.Main.Organization(organization)
	if err != nil {
		return false, err
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return false, err
	}
	members, err := b.o.Main.Members(organization)
	if err != nil {
		return false, err
	}
	root, ok := urlsafe.Root(organization)
	if !ok {
		return false, service.ErrNotFound
	}
	const title = "Your plan could not be kept"
	name := handler.Isolate(letter.NameInASentence(of.Name))
	ended, gone := "", ""
	if kept.State == pay.Ended {
		ended, gone = "your plan has ended and ", " The plan has ended."
	}
	says := name + " chose before " + handler.Day(change.Turn) + " to go on with a plan. We could not reach our payment provider in time, so " + ended + "it is on the " +
		handler.Unmarked(terms{plans: plans}.planOf(kept.At(b.now()).Prices).Name) + " plan now. You can choose a plan again on the page of your plan."
	e := written(title, title, says, "See your plan", b.o.Accounts.at(root+"/admin/plan"), "")
	return b.tellOfATurn("formward.lost/"+organization+"/"+strconv.FormatInt(change.Turn.Unix(), 10), "a plan that was not kept",
		lostRunnerEmail(organization, of.Name, change.Turn, gone), e, members), nil
}

func lostRunnerEmail(organization, name string, missed time.Time, gone string) email {
	e := written("A plan was not kept in time", "A plan was not kept in time",
		"Stripe could not be reached before the month turned there. What had been noted before has begun, though an owner had chosen to go on. Nothing is paid back by itself."+gone,
		"", "", "The organization, and the day:")
	e.Body = []letter.Span{{Text: organization + "\n" + sender.OneLine(name, sender.BreaksOrTurns) + "\n" + handler.Day(missed)}}
	return e
}
