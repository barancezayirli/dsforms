package hosted

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// What is done about a payment that is missing (design E11, E28, E32): all goes on for two
// weeks, the bank is asked once more on the seventh day and once for each other card, and then
// the plan ends. And about money that went back. All of it is done by the look, in the
// organization's turn, from what Settle kept, so that a stop at any step loses nothing.

// whatIsMissing does what is due, after how the organization stands was read. chosen is the
// subscription that says it, the zero one where Stripe has none. It says whether something
// was done at Stripe, so that it is read anew.
func (b *Background) whatIsMissing(ctx context.Context, organization string, chosen pay.Subscription) (acted bool, err error) {
	kept, err := b.o.Main.Missing(organization)
	if err != nil {
		return false, err
	}
	// A subscription with nothing missing of its own: what was paid back of it is undone, also
	// while something is left to do about an earlier one.
	if kept.Subscription != chosen.ID {
		undone := b.undoPaidBack(organization, chosen)
		if kept.Subscription == "" && !(chosen.State == pay.Active && pay.MonthPaidBack(chosen, b.now())) {
			return false, undone
		}
		defer func() { err = errors.Join(err, undone) }()
	}
	going := chosen.State == pay.Active || chosen.State == pay.Late
	// All of the month went back: it is over at once.
	if going && pay.MonthPaidBack(chosen, b.now()) {
		err := b.endUnpaid(ctx, chosen.ID)
		if refused(err) {
			err = b.byHand(organization, chosen.ID, "A plan whose month was paid back was to end, and an open invoice could not be closed.")
		}
		return true, err
	}
	if kept.Subscription == "" {
		return false, b.undoPaidBack(organization, chosen)
	}
	sub := chosen
	if sub.ID != kept.Subscription {
		if sub, err = b.o.Till.Subscription(ctx, kept.Subscription); errors.Is(err, pay.ErrMissing) {
			return false, b.o.Main.MissingOver(organization)
		} else if err != nil {
			return false, err
		}
	}
	if kept.Ending && sub.State == pay.Ended {
		return true, b.giveBackLate(ctx, organization, kept)
	}
	if sub.State != pay.Active && sub.State != pay.Late {
		return false, nil
	}
	now, ends := b.now(), pay.EndsUnpaid(kept.Since)
	if now.Before(ends) {
		to, err := b.ownersOf(organization)
		if err != nil {
			return false, err
		}
		if err := b.o.Main.NotePayment(organization, kept.Since, to); err != nil {
			return false, err
		}
		b.sendNoted(organization, nil)
	}
	if done, err := b.tryAgain(ctx, organization, kept, sub); err != nil || done {
		return done, err
	}
	if !now.Before(ends) {
		if err := b.o.Main.MissingEnding(organization); err != nil {
			return false, err
		}
		if err := b.endUnpaid(ctx, sub.ID); err != nil && !refused(err) {
			return false, err
		}
		return true, b.giveBackLate(ctx, organization, kept)
	}
	next := pay.TriesAgain(kept.Since)
	if !now.Before(next) {
		next = ends
	}
	return false, b.o.Main.MissingNext(organization, next)
}

// tryAgain switches Stripe's own tries off, and has the open payment tried: once with each card
// that wasn't tried, and once on the seventh day, or later where that was missed. It says
// whether nothing is missing any more. Only a Stripe that is away is an error: it puts off the
// end too, which is Stripe's as well.
func (b *Background) tryAgain(ctx context.Context, organization string, kept service.Missing, sub pay.Subscription) (done bool, err error) {
	if sub.Open == nil {
		return false, nil
	}
	if err := b.o.Till.StopTries(ctx, "stop/"+sub.Open.ID, sub.Open.ID); err != nil {
		if putsOff(ctx, err) {
			return false, err
		}
		log.Printf("organization %s: Stripe's own tries of an open payment go on: %v", organization, err)
	}
	// A dispute leaves an open one of a later month, which waits for its turn. With no card
	// there is nothing to try.
	if kept.Disputed || sub.Card.Kind == "" {
		return false, nil
	}
	now := b.now()
	other := service.CardKey(sub.Card) != kept.Tried
	seventh := !now.Before(pay.TriesAgain(kept.Since))
	if !other && (kept.Seventh || !seventh) {
		return false, nil
	}
	// A key of its own for each card: asked twice with one, the bank is asked once.
	key := "seventh/" + sub.Open.ID
	if other {
		key = fixKey(sub.Open.ID, sub.Card)
	}
	got, err := b.o.Till.PayAgain(ctx, key, sub.Open.ID)
	switch {
	case errors.Is(err, pay.ErrNothingToPay):
		return true, nil
	case err != nil && putsOff(ctx, err):
		return false, err
	case err != nil:
		// It counts as a try that was refused. The error has no id of Stripe.
		log.Printf("organization %s: an open payment couldn't be tried: %v", organization, err)
	}
	if err := b.o.Main.MissingTried(organization, sub.Card, kept.Seventh || seventh, got.Outcome == pay.Refused); err != nil {
		return false, err
	}
	return got.Outcome == pay.Done, nil
}

// putsOff says that a call is to be made again: Stripe is away, so that nothing is known of
// what was asked, or the program stops.
func putsOff(ctx context.Context, err error) bool {
	return errors.Is(err, pay.ErrAway) || ctx.Err() != nil
}

// fixKey is the key with which an open payment is tried with another card, by the look and by
// whoever comes back from Stripe's page of the card.
func fixKey(invoice string, card pay.Card) string {
	return "fix/" + invoice + "/" + service.CardKey(card)
}

// endUnpaid ends a subscription at once and closes what is open of it.
func (b *Background) endUnpaid(ctx context.Context, subscription string) error {
	err := b.o.Till.EndNow(ctx, "unpaid/"+subscription, subscription)
	if errors.Is(err, pay.ErrMissing) {
		return nil
	}
	return err
}

// giveBackLate gives back what was paid since the payment was missing, once the plan has ended
// for want of it: nobody has both lost the plan and paid. What is disputed is the bank's. What
// Stripe refuses for good is left to whoever runs the service, and the rest is done all the
// same.
func (b *Background) giveBackLate(ctx context.Context, organization string, kept service.Missing) error {
	// What a stop left between ending it and closing what is open is closed here.
	closing := b.endUnpaid(ctx, kept.Subscription)
	if closing != nil && !refused(closing) {
		return closing
	}
	ended, err := b.o.Till.Subscription(ctx, kept.Subscription)
	if errors.Is(err, pay.ErrMissing) {
		return b.o.Main.MissingOver(organization)
	}
	if err != nil {
		return err
	}
	if closing != nil && ended.State != pay.Ended { // the end itself wasn't taken
		return closing
	}
	left := closing != nil
	for _, p := range ended.Payments {
		if !p.At.After(kept.Since) || p.Disputed || p.PaidBack.Amount >= p.Sum.Amount {
			continue
		}
		_, err := b.o.Till.PayBack(ctx, "late/"+p.Invoice, p.Invoice)
		switch {
		case refused(err):
			left = true
		case err != nil:
			return err
		}
	}
	if left {
		if err := b.byHand(organization, kept.Subscription, "A plan ended for a payment that was missing. What was paid since was not all given back, or an open invoice not closed."); err != nil {
			return err
		}
	}
	return b.o.Main.MissingOver(organization)
}

// refused says that Stripe refuses a request for good: asking again doesn't help.
func refused(err error) bool { return errors.Is(err, pay.ErrRequest) }

// byHand tells whoever runs the service, once for a subscription, of what Stripe refuses to do
// for an organization. Where the email doesn't go out, it is an error, and all is tried again.
func (b *Background) byHand(organization, subscription, what string) error {
	o, err := b.o.Main.Organization(organization)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		return err
	}
	if !b.once("refused/"+subscription, func() bool {
		return b.toRunner("the email about what Stripe refuses", refusedEmail(o.Name, organization, what))
	}) {
		return errors.New("whoever runs the service isn't told yet of what Stripe refused")
	}
	return nil
}

func refusedEmail(name, organization, what string) email {
	e := written("Something is to be done by hand at Stripe", "Something is to be done by hand at Stripe",
		"Stripe refuses what the service asked of it, so it is not asked again. "+what,
		"", "", "Do it by hand at Stripe. The organization:")
	e.Body = []letter.Span{{Text: sender.OneLine(name, sender.BreaksOrTurns) + "\n" + organization}}
	return e
}

// undoPaidBack notes the former plan for the 1st where a change was paid back, the one way in
// which anything is noted (change.go). By our own standing they have it at once.
func (b *Background) undoPaidBack(organization string, sub pay.Subscription) error {
	if sub.State != pay.Active || !sub.EndsAt.IsZero() || !sub.NextAt.IsZero() {
		return nil
	}
	want := pay.Undone(sub, b.now())
	if len(want) == 0 || samePrices(want, sub.Prices) {
		return nil
	}
	change, err := b.o.Main.PaidChange(organization)
	if err != nil || change.Key != "" {
		return err
	}
	return b.o.Main.KeepPaidChange(organization, service.PaidChange{
		Key:  "undone/" + sub.ID + "/" + strconv.FormatInt(sub.PaidUntil.Unix(), 10) + "/" + strings.Join(sorted(priceIDs(want)), "+"),
		Kind: service.ChangeLess, Prices: []pay.Price{}, After: want, Held: sub.Prices, Turn: sub.PaidUntil.Truncate(time.Second),
	})
}
