package hosted

import (
	"context"
	"errors"
	"slices"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// latePurchase is the purchase that brought the plan that holds, where it took the place of one
// that was asked for after it: it came late. A downgrade writes no invoice, so only a purchase
// that reached Stripe after a newer one looks like that. Stripe says it all by itself, so it is
// found also out of a copy that knows of neither.
func latePurchase(plans []service.Plan, sub pay.Subscription) (pay.Payment, bool) {
	planIn := func(all []pay.Price) int {
		return slices.IndexFunc(all, func(p pay.Price) bool { _, is := (terms{plans: plans}).planFor(p); return is })
	}
	has := planIn(sub.Prices)
	if has < 0 {
		return pay.Payment{}, false
	}
	for _, late := range sub.Payments { // the newest paid first
		if !late.Change || late.PaidBack.Amount != 0 || late.Disputed || !slices.Contains(pay.IDs(late.Prices), sub.Prices[has].ID) {
			continue
		}
		_, is := newerThan(plans, sub, late)
		return late, is
	}
	return pay.Payment{}, false
}

// newerThan is the newest of the purchases that were asked for after late, and whose plan it
// replaced.
func newerThan(plans []service.Plan, sub pay.Subscription, late pay.Payment) (newest pay.Price, is bool) {
	replaced := pay.IDs(late.Left)
	var asked pay.Payment
	for _, p := range sub.Payments {
		if !p.Change || p.Wish == "" || p.Wish == late.Wish || p.PaidBack.Amount != 0 || !newer(p.Asked, late.Asked) || is && !newer(p.Asked, asked.Asked) {
			continue
		}
		for _, one := range p.Prices {
			if _, plan := (terms{plans: plans}).planFor(one); plan && slices.Contains(replaced, one.ID) {
				newest, asked, is = one, p, true
			}
		}
	}
	return newest, is
}

func newerStaysEmail(organization string) email {
	const title = "A newer plan was not given back"
	e := written(title, title, "A plan that was asked for before another one reached Stripe after it, and took its place. Stripe does not put the newer one back, or that would cost something today, so it is left.",
		"", "", "Look at the subscription and the customer's balance at Stripe. The organization:")
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// backToNewer has the newer plan back where a late purchase took its place, and gives how the
// subscription stands then. An extra beside a plan isn't concerned: both hold.
//
// Where the late one took money from the card, it is paid back, and is then a purchase that was
// paid back like any other, which is put back (undoPaidBack); what a balance paid of it goes back
// there. Where it took none, it left its difference on the balance, and the newer plan is bought
// again from that, by a wish made of the two, which is the same after a stop. No card is charged
// for this. Where Stripe won't, or something would be due today, whoever runs the service is told
// once.
func (b *Background) backToNewer(ctx context.Context, organization string, sub pay.Subscription) (pay.Subscription, error) {
	if sub.State != pay.Active || sub.Waiting != nil { // while the bank waits, a later look does it
		return sub, nil
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return sub, err
	}
	late, is := latePurchase(plans, sub)
	if !is || !b.now().Before(late.Until) {
		return sub, nil
	}
	was, _ := newerThan(plans, sub, late)
	left := func() (pay.Subscription, error) {
		if !b.once("formward.newer/"+organization+"/"+late.Invoice, func() bool {
			return b.toRunner("the email about a newer plan that is left", newerStaysEmail(organization))
		}) {
			return sub, errors.New("whoever runs the service is still to be told of a newer plan that is left")
		}
		return sub, nil
	}
	// What is kept of the late one is over: it is not to bring back what the newer one took away.
	if err := errors.Join(b.o.Main.PaidChangeOver(organization, late.Wish), b.o.Main.WatchOver(organization, late.Wish)); err != nil {
		return sub, err
	}
	if late.Sum.Amount > 0 {
		_, err := b.o.Till.PayBack(ctx, "newer/"+late.Invoice, late.Invoice)
		if refused(err) {
			return left()
		}
		if err != nil {
			return sub, err
		}
		return b.o.Till.Subscription(ctx, sub.ID)
	}
	want := slices.Clone(sub.Prices)
	for n, one := range want {
		if _, plan := (terms{plans: plans}).planFor(one); plan {
			want[n] = was
		}
	}
	preview, err := b.o.Till.Preview(ctx, sub.ID, pay.IDs(want))
	switch {
	case refused(err):
		return left()
	case err != nil:
		return sub, err
	case preview.Today.Amount > 0:
		return left()
	}
	// It counts as chosen when the newer one was, so that what is chosen since stays newer.
	asked, newest := late.Asked, ""
	for _, p := range sub.Payments {
		if p.Change && newer(p.Asked, asked) && slices.Contains(pay.IDs(p.Prices), was.ID) {
			asked, newest = p.Asked, p.Wish
		}
	}
	again := "again/" + newest + "/" + late.Wish
	result, err := b.o.Till.Change(pay.AskedAt(ctx, asked), again, sub.ID, pay.IDs(want), preview.At)
	switch {
	case refused(err) || errors.Is(err, pay.ErrNotSold):
		return left()
	case err != nil:
		return sub, err
	case result.Outcome != pay.Done:
		// The bank is not asked for this: what waits is closed.
		if err := b.o.Till.DropWaiting(ctx, sub.ID, again); err != nil {
			return sub, err
		}
		return left()
	}
	return b.o.Till.Subscription(ctx, sub.ID)
}
