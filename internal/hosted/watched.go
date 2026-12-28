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
// finished like any other, unless something was chosen since, which is newer and stays. One of
// the same that was bought twice goes back.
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
	paid := slices.IndexFunc(sub.Payments, func(p pay.Payment) bool { return p.Change && p.Wish == wish && p.PaidBack.Amount == 0 })
	switch {
	case waits && paid >= 0:
		return over()
	case waits:
		return b.o.Main.LookedFor(organization, wish, b.now().Add(lookAgain))
	case paid < 0 && sub.Waiting != nil && sub.Waiting.Wish == wish:
		// The bank asks about what the owner was told was not done: nothing is to be payable.
		if err := b.o.Till.DropWaiting(ctx, sub.ID, wish); err != nil {
			return err
		}
		return over()
	case paid < 0 && b.now().Sub(w.ChosenAt) >= pay.StillWanted:
		return over()
	case paid < 0:
		return b.o.Main.LookedFor(organization, wish, b.now().Add(lookAgain))
	}
	mine := sub.Payments[paid]
	var brought []string
	for _, id := range pay.IDs(w.Change.Prices) {
		if !slices.Contains(pay.IDs(w.Change.Held), id) {
			brought = append(brought, id)
		}
	}
	twice := len(brought) > 0 && slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool {
		return p.Change && p.Wish != "" && p.Wish != wish && p.PaidBack.Amount == 0 && p.Until.Truncate(time.Second).Equal(mine.Until.Truncate(time.Second)) &&
			!slices.ContainsFunc(brought, func(id string) bool { return !slices.Contains(pay.IDs(p.Prices), id) })
	})
	switch {
	case twice:
		defer b.tellNoted()
		if _, err := b.giveBackBeyond(ctx, organization, sub.ID, mine, nil, false); err != nil {
			return err
		}
	case !w.Superseded:
		if err := b.o.Main.KeepPaidChange(organization, w.Change); err != nil {
			return err
		}
	}
	return over()
}
