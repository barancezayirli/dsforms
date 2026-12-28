package hosted

import (
	"context"
	"errors"
	"slices"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// A subscription of an organization that an owner deleted here: somebody paid on a page that was
// still open, say (design, E23). It is ended, and whoever runs the service is told of it once, by
// its id at Stripe, to pay back what they see fit. It is noted first, with the second
// subscriptions, so that a stop anywhere loses neither. Of any other organization that isn't
// here nothing is ended (leftOver).

// EndForNobody is for a look at Stripe that found s: nothing happens unless an owner deleted its
// organization and that is done, and nothing where s has ended. It returns once it is noted and
// was tried; what failed is tried again by LookAtStripe.
func (b *Background) EndForNobody(ctx context.Context, s pay.Subscription) error {
	if s.State == pay.Ended || s.Organization == "" {
		return nil
	}
	if at, err := b.o.Main.DeletedAt(s.Organization); err != nil || at.IsZero() {
		return err
	}
	switch there, err := b.isThere(s.Organization); {
	case err != nil:
		return err
	case there: // the deletion ends it
		return nil
	}
	// s may be from before the deletion, which has ended it since: Stripe is asked how it is now.
	// In this order, so that one that is gone here has had its end by then.
	if b.o.Till == nil {
		return nil
	}
	switch now, err := b.o.Till.Subscription(ctx, s.ID); {
	case errors.Is(err, pay.ErrMissing):
		return nil
	case err != nil:
		return err
	case now.State == pay.Ended:
		return nil
	}
	if err := b.o.Main.NoteSecond(service.Second{Subscription: s.ID, Customer: s.Customer}); err != nil {
		return err
	}
	b.endForNobody(ctx)
	return nil
}

// isThere says whether an organization is there, also one that is being deleted.
func (b *Background) isThere(organization string) (bool, error) {
	if _, err := b.o.Main.Organization(organization); !errors.Is(err, service.ErrNotFound) {
		return err == nil, err
	}
	all, err := b.o.Main.BeingDeleted()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(all, func(one service.Deleted) bool { return one.ID == organization }), nil
}

// endForNobody ends those that are noted and tells of them.
func (b *Background) endForNobody(ctx context.Context) {
	if b.o.Till == nil {
		return
	}
	select {
	case b.till.nobody <- struct{}{}:
	case <-b.o.Work.Stopping():
		return
	}
	defer func() { <-b.till.nobody }()
	all, err := b.o.Main.Seconds()
	b.say("the notes of subscriptions for nobody", "", err)
	for _, note := range all {
		if ctx.Err() != nil {
			return
		}
		if note.Organization != "" {
			// A second one of an organization that is gone has no look of its own any more to
			// tell of it.
			if note.PaidBack && !note.Told {
				at, err := b.o.Main.DeletedAt(note.Organization)
				b.say("the note of a second subscription", note.Organization, err)
				if err == nil && !at.IsZero() {
					b.tellSecond(note)
				}
			}
			continue
		}
		back, told := note.Back, note.Told
		if !note.PaidBack && note.Due.After(b.now()) {
			continue
		}
		if !note.PaidBack {
			moved, err := b.anothers(ctx, "", note.Subscription)
			b.say(forNobodySaid, "", err)
			if err != nil || moved {
				continue
			}
			err = b.endSubscription(ctx, "left/"+note.Subscription, "", note.Subscription)
			if err == nil {
				var given gaveBack
				if given, err = b.afterDeletion(ctx, "", note.Subscription); err == nil {
					back = given.back
					// What is refused was told of already, by the one email about it. Noted before the
					// rest, so that a stop between them sends no second one.
					if len(given.left) > 0 {
						told, err = true, b.o.Main.SecondTold(note.Subscription)
					}
				}
				if err == nil {
					err = b.o.Main.SecondPaidBack(note.Subscription, back)
				}
			}
			b.say(forNobodySaid, "", err)
			if err != nil {
				b.say(forNobodySaid, "", b.o.Main.PutOffSecond(note.Subscription, b.dueAgain(note.Tried, refused(err))))
				continue
			}
		}
		if !told && b.toRunner("the email about a payment for nobody", nobodyEmail(note.Subscription, back)) {
			b.say("the note of a subscription for nobody", "", b.o.Main.SecondTold(note.Subscription))
		}
	}
}

// forNobodySaid is what a failure with one for nobody is logged as. It names none: an id of Stripe
// is for the email about it alone.
const forNobodySaid = "Stripe: a subscription that pays for no organization"

// nobodyEmail: back has a currency where something was taken after the deletion and has gone back,
// to the card or to the balance of the customer.
func nobodyEmail(subscription string, back pay.Money) email {
	money := "Nothing was paid back: see in Stripe whether to do that."
	if back.Currency != "" {
		money = "What was taken since the deletion has been paid back: to the card, and what a credit had paid to the balance of the customer at Stripe."
	}
	return written("A payment for nobody", "A payment for nobody",
		"A subscription at Stripe paid for an organization that its owner deleted. It is ended now. "+money,
		"", "", "Its id at Stripe: "+subscription)
}
