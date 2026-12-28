package hosted

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// latePurchase is the newest purchase of a plan of sub that is not undone yet and came
// late: one that was asked for after it had reached Stripe before it. Whatever has become of
// that newer one since, the late one is undone, for it replaced a plan that it never was meant
// for. Stripe says it all by itself, so it is found also out of a copy that knows of neither.
func latePurchase(plans []service.Plan, sub pay.Subscription) (pay.Payment, bool) {
	ofPlan := func(p pay.Payment) bool {
		return p.Change && p.Wish != "" && slices.ContainsFunc(p.Prices, func(one pay.Price) bool {
			_, is := (terms{plans: plans}).planFor(one)
			return is
		})
	}
	for i, late := range sub.Payments { // the newest paid first
		// Done with: undone, back on the balance, or paid back with nothing of the balance in it.
		done := late.Undone || late.ToBalance > 0 || pay.Gone(late) && late.ByCredit == 0
		if !ofPlan(late) || done || late.Disputed || late.Lapsed {
			continue
		}
		if slices.ContainsFunc(sub.Payments[i+1:], func(p pay.Payment) bool {
			return ofPlan(p) && p.Wish != late.Wish && newer(p.Asked, late.Asked)
		}) {
			return late, true
		}
	}
	return pay.Payment{}, false
}

func newerStaysEmail(organization string) email {
	const title = "A newer plan was not given back"
	e := written(title, title, "A plan that was asked for before another one reached Stripe after it, and took its place. Stripe does not let it be undone, so it is left.",
		"", "", "Look at the subscription and the customer's balance at Stripe. The organization:")
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// lateKey is that of the row by which the prices go back to what they were before a late
// purchase.
const lateKey = undone + "late/"

// backToNewer undoes a purchase that came late, and gives how the subscription stands then. An
// extra beside a plan isn't concerned: both hold.
//
// What the late one took from the card goes back to the card, and it is then a purchase that was
// paid back like any other, which undoPaidBack puts back. Where it took none, the prices go back
// to what they were (putBack), and after that what it did to the balance is taken back there. So
// it is as if it had never landed, and what becomes of the money of the newer one says what
// becomes of the plan.
//
// Where Stripe refuses to change the prices, they are noted for the 1st as after any change that
// can't be put back (putBack), and what the late one left as a credit is taken all the same.
// Where it refuses the money, whoever runs the service is told once.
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
	// Under this name whoever runs the service is told, and nothing more is asked then.
	newerLeft := "formward.newer/" + organization + "/" + late.Invoice
	if told, err := b.o.Main.Warned(newerLeft); err != nil || told {
		return sub, err
	}
	// What is kept of the late one is over: it is not to bring back what the newer one took away.
	if err := errors.Join(b.o.Main.PaidChangeOver(organization, late.Wish), b.o.Main.WatchOver(organization, late.Wish)); err != nil {
		return sub, err
	}
	planIn := func(all []pay.Price) int {
		return slices.IndexFunc(all, func(p pay.Price) bool { _, is := (terms{plans: plans}).planFor(p); return is })
	}
	has, before := planIn(sub.Prices), planIn(late.Left)
	there := has >= 0 && before >= 0 && slices.Contains(pay.IDs(late.Prices), sub.Prices[has].ID)
	switch {
	case late.Sum.Amount > 0:
		// What the balance paid of it goes back there, which also marks it as undone: once all
		// that the card paid is back, and not while the bank has some of it (PayBack). Until then
		// a later look goes on.
		var back pay.Money
		if back, err = b.o.Till.PayBack(ctx, "newer/"+late.Invoice, late.Invoice); err == nil && back.Amount >= late.Sum.Amount && late.ByCredit > 0 {
			err = b.o.Till.TakeBack(ctx, "undone/"+late.Invoice, late.Invoice)
		}
	case there || sub.Loose:
		var kept service.PaidChange
		if kept, err = b.o.Main.PaidChange(organization); err != nil {
			return sub, err
		}
		change := current(kept, sub.ID)
		if change.Key == lateKey+late.Invoice && change.Kind == service.ChangeHeld {
			err = b.o.Till.TakeBack(ctx, "undone/"+late.Invoice, late.Invoice)
			break
		}
		if mending(change) { // under way
			return sub, nil
		}
		want := slices.Clone(sub.Prices)
		if there {
			want[has] = late.Left[before]
		}
		return sub, b.o.Main.KeepPaidChange(organization, service.PaidChange{Key: lateKey + late.Invoice, Kind: service.ChangeBack,
			Prices: want, Later: wished(change, notedAt(sub)), NextFrom: sub.PaidUntil.Truncate(time.Second), Held: sub.Prices,
			Turn: sub.PaidUntil.Truncate(time.Second), Subscription: sub.ID})
	default:
		err = b.o.Till.TakeBack(ctx, "undone/"+late.Invoice, late.Invoice)
	}
	if refused(err) {
		if !b.once(newerLeft, func() bool {
			return b.toRunner("the email about a newer plan that is left", newerStaysEmail(organization))
		}) {
			return sub, errors.New("whoever runs the service is still to be told of a newer plan that is left")
		}
		return sub, nil
	}
	if err != nil {
		return sub, err
	}
	return b.o.Till.Subscription(ctx, sub.ID)
}
