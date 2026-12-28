package hosted

import (
	"context"
	"errors"
	"fmt"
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
	if done, err := b.backToNewer(ctx, organization, wish, sub); done || err != nil {
		if err != nil {
			return err
		}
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

// backToNewer has the newer plan back where a late purchase took its place: one that was paid,
// and was asked for after the late one. It is bought again at once by a wish made of the two,
// which is the same after a stop, and costs nothing today: the late one left its difference on
// the customer's balance. No card is charged for this. Where something would be, or Stripe won't,
// whoever runs the service is told once. An extra beside a plan isn't concerned: both hold. done
// is false where there is no such plan.
func (b *Background) backToNewer(ctx context.Context, organization, wish string, sub pay.Subscription) (done bool, err error) {
	at := slices.IndexFunc(sub.Payments, func(p pay.Payment) bool { return p.Change && p.Wish == wish && p.PaidBack.Amount == 0 })
	if at < 0 {
		return false, nil
	}
	late := sub.Payments[at]
	plans, err := b.o.Main.Plans()
	if err != nil {
		return false, err
	}
	planIn := func(all []pay.Price) int {
		return slices.IndexFunc(all, func(p pay.Price) bool { _, is := (terms{plans: plans}).planFor(p); return is })
	}
	var newest pay.Payment
	for _, p := range sub.Payments {
		if p.Change && p.Wish != "" && p.Wish != wish && p.PaidBack.Amount == 0 && newer(p.Asked, late.Asked) && planIn(p.Prices) >= 0 && newer(p.Asked, newest.Asked) {
			newest = p
		}
	}
	if newest.Wish == "" {
		return false, nil
	}
	was := newest.Prices[planIn(newest.Prices)]
	has := planIn(sub.Prices)
	// The late one replaced that plan, and what it brought is there still.
	if has < 0 || !slices.Contains(pay.IDs(late.Left), was.ID) || !slices.Contains(pay.IDs(late.Prices), sub.Prices[has].ID) {
		return false, nil
	}
	want := slices.Clone(sub.Prices)
	want[has] = was
	if sub.Waiting != nil {
		return false, fmt.Errorf("a change waits for the bank, so the newer plan is put back later")
	}
	left := func() (bool, error) {
		if !b.once("formward.newer/"+organization+"/"+wish, func() bool {
			return b.toRunner("the email about a newer plan that is left", newerStaysEmail(organization))
		}) {
			return false, errors.New("whoever runs the service is still to be told of a newer plan that is left")
		}
		return true, nil
	}
	preview, err := b.o.Till.Preview(ctx, sub.ID, pay.IDs(want))
	switch {
	case refused(err):
		return left()
	case err != nil:
		return false, err
	case preview.Today.Amount > 0:
		return left()
	}
	// It counts as chosen when the newer one was, so that what is chosen since stays newer.
	again := "again/" + newest.Wish + "/" + wish
	result, err := b.o.Till.Change(pay.AskedAt(ctx, newest.Asked), again, sub.ID, pay.IDs(want), preview.At)
	switch {
	case refused(err) || errors.Is(err, pay.ErrNotSold):
		return left()
	case err != nil:
		return false, err
	case result.Outcome == pay.Done:
		return true, nil
	}
	// The bank is not asked for this: what waits is closed.
	if err := b.o.Till.DropWaiting(ctx, sub.ID, again); err != nil {
		return false, err
	}
	return left()
}
