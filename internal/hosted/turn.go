package hosted

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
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
	if standing.Subscription == "" || !pay.Turning(standing.Turn(now), now) {
		return false
	}
	sub, err := o.till().Subscription(ctx, standing.Subscription)
	if err != nil {
		// What was noted when Stripe was last asked holds.
		log.Printf("organization %s: whether its month is just beginning: %v", o.ID, err)
		return !standing.NextAt.IsZero()
	}
	return notedAt(sub) != nil
}

// pending says that something that was chosen is still to be asked of Stripe.
func pending(c service.PaidChange) bool {
	switch c.Kind {
	case service.ChangeLate, service.ChangeOwed, service.ChangeRefused, service.ChangeUnread, service.ChangeDenied, service.ChangeBack, service.ChangeHeld:
		return false
	}
	return c.Key != ""
}

// toConfirm says that the owner is told of a choice that it is being confirmed. Of one that only
// writes again what Stripe has noted already, so that it counts from now, there is nothing to tell.
func (t terms) toConfirm() bool {
	renews := t.change.Kind == service.ChangeLess && t.change.After != nil && sameNote(t.stripes, t.change.After)
	return pending(t.change) && !renews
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

func stillNotedEmail(organization string) email {
	const title = "What was noted could not be replaced"
	e := written(title, title, "An organization paid for something bigger, and Stripe does not take away what was noted for the next 1st before that.",
		"", "", "It is tried again up to the 1st. The organization:")
	e.Body = []letter.Span{{Text: organization}}
	return e
}

func newerStaysEmail(organization string) email {
	const title = "A newer plan was not given back"
	e := written(title, title, "A bigger plan that was asked for before another one reached Stripe after it, and took its place. Putting the newer one back would cost something today, or Stripe does not do it, so it is left.",
		"", "", "Look at the subscription and the customer's balance at Stripe. The organization:")
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// denied keeps what Stripe refused until an owner has read that.
func (b *Background) denied(organization string, change service.PaidChange) error {
	change.Kind, change.Page, change.CopiedAt = service.ChangeDenied, "", time.Time{}
	return b.o.Main.KeepPaidChange(organization, change)
}

// deny is denied, and tells whoever runs the service once.
func (b *Background) deny(organization string, change service.PaidChange) error {
	if err := b.denied(organization, change); err != nil {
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
		if _, is := t.planFor(one); is || len(before) == 0 && !slices.Contains(t.stopped, one.Product) || hasProduct(before, one.Product) {
			want = append(want, one)
		}
	}
	if samePrices(want, has) {
		return nil
	}
	return want
}

// newer is the one way in which it is told which of two is newer: by when each was chosen,
// however late it reached Stripe.
func newer(asked, than time.Time) bool { return asked.After(than) }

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

func lostRunnerEmail(organization, name string, missed time.Time, gone string) email {
	e := written("A plan was not kept in time", "A plan was not kept in time",
		"Stripe could not be reached before the month turned there. What had been noted before has begun, though an owner had chosen to go on. Nothing is paid back by itself."+gone,
		"", "", "The organization, and the day:")
	e.Body = []letter.Span{{Text: organization + "\n" + sender.OneLine(name, sender.BreaksOrTurns) + "\n" + handler.Day(missed)}}
	return e
}
