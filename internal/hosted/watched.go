package hosted

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// lookAgain is how long until a purchase that isn't there yet is looked for again.
const lookAgain = 5 * time.Minute

// findWatched looks for the purchases of which nobody said whether they were made. The owner was
// told after a minute that nothing was done; one that turns out to be made within the hour is
// finished like any other, unless something was chosen since, which is newer and stays.
func (b *Background) findWatched(ctx context.Context, organization string) error {
	all, err := b.o.Main.Watched(organization)
	if err != nil || len(all) == 0 {
		return err
	}
	var failed []error
	for _, one := range all {
		failed = append(failed, b.findOne(ctx, organization, one))
	}
	return errors.Join(failed...)
}

func (b *Background) findOne(ctx context.Context, organization string, w service.Watched) error {
	wish := w.Change.Key
	over := func() error { return b.o.Main.WatchOver(organization, wish) }
	read, err := b.o.Main.PaidChange(organization)
	if err != nil {
		return err
	}
	row := current(read, w.Change.Subscription)
	// While its row is there, finishing it is what looks: it is forgotten here once that is over.
	waits := row.Key == wish && row.Kind == service.ChangeMore
	sub, err := b.o.Till.Subscription(ctx, w.Change.Subscription)
	if errors.Is(err, pay.ErrMissing) {
		return over()
	}
	if err != nil {
		return err
	}
	// Bought is what has its mark on an invoice, or what holds: Stripe writes no invoice for one that
	// was bought before under another wish.
	made := samePrices(sub.Prices, w.Change.Prices) ||
		slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool { return p.Change && p.Wish == wish && p.PaidBack.Amount == 0 })
	switch {
	case waits && made:
		return over()
	case waits:
		return b.o.Main.LookedFor(organization, wish, b.now().Add(lookAgain))
	case !made && sub.Waiting != nil && sub.Waiting.Wish == wish:
		// The bank asks about what the owner was told was not done: nothing is to be payable.
		if err := b.o.Till.DropWaiting(ctx, sub.ID, wish); err != nil {
			return err
		}
		return over()
	case !made && b.now().Sub(w.ChosenAt) >= pay.StillWanted:
		return over()
	case !made:
		return b.o.Main.LookedFor(organization, wish, b.now().Add(lookAgain))
	}
	// One that took the place of a newer plan is not finished: the look has that one back (backToNewer).
	plans, err := b.o.Main.Plans()
	if err != nil {
		return err
	}
	if late, is := latePurchase(plans, sub); is && late.Wish == wish {
		return over()
	}
	// A choice that waits and is newer than this purchase keeps its place. One that is done with
	// by now is what Stripe has noted, which stays where it is newer (finishOne).
	if row.Key != "" {
		asked, err := b.o.Main.ChangeAsked(organization, row.Key)
		if err != nil {
			return err
		}
		if newer(asked, w.Change.Asked) {
			return over()
		}
	}
	if err := b.o.Main.KeepPaidChange(organization, w.Change); err != nil {
		return err
	}
	return over()
}
