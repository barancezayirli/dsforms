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

// chosenAt is when a purchase was chosen, as far as it can be true: its invoice came of the
// choice, so a moment later than that, as of a clock of ours that was ahead then, says none, also
// once that moment has come. Stripe's moment is of whole seconds.
func chosenAt(p pay.Payment) time.Time {
	if p.Asked.Before(p.Made.Add(time.Second)) {
		return p.Asked
	}
	return p.Made
}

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
		// Done with: marked as undone or given back to the balance, or all that the card paid is
		// back and the balance paid nothing of it. A part paid back, as of a dispute, is not all.
		done := late.Undone || late.ToBalance > 0 || late.ByCredit == 0 && late.Sum.Amount > 0 && late.PaidBack.Amount >= late.Sum.Amount
		// Only one that was on its way for so long that something else could be bought meanwhile
		// (stillOnItsWay) can have come late. In doubt it has not: to leave a late one is wrong for
		// some days, to undo a right one takes away what was paid.
		if !ofPlan(late) || done || late.Disputed || late.Lapsed || late.Made.Sub(chosenAt(late)) < stillOnItsWay {
			continue
		}
		if slices.ContainsFunc(sub.Payments[i+1:], func(p pay.Payment) bool {
			return ofPlan(p) && p.Wish != late.Wish && newer(chosenAt(p), chosenAt(late))
		}) {
			return late, true
		}
	}
	return pay.Payment{}, false
}

func newerStaysEmail(organization string) email {
	const title = "A newer plan was not given back"
	return listed(title, "A plan that was asked for before another one reached Stripe after it, and took its place. Stripe does not let it be undone, so it is left.",
		"The organization:", []string{organization}, "Look at the subscription and the customer's balance at Stripe.")
}

// linesLeft is the name under which whoever runs the service is told of lines that stay at this
// subscription, once for the days that are paid.
func linesLeft(organization string, sub pay.Subscription) string {
	return fmt.Sprintf("formward.lines/%s/%s/%d", organization, sub.ID, sub.PaidUntil.Unix())
}

func linesStayEmail(organization string, would pay.Money) email {
	const title = "Lines wait for the next invoice"
	// Lines can come to less than nothing: they lower the invoice then.
	stay := "the next invoice charges " + would.String() + " for them."
	if would.Amount < 0 {
		would.Amount = -would.Amount
		stay = "the next invoice is lower by " + would.String() + "."
	}
	return listed(title, "A plan was put back, and Stripe refuses that its lines for the next invoice are deleted. It is asked again. Where they stay, "+stay,
		"The organization:", []string{organization}, "Delete them at Stripe by hand.")
}

// linesStay is err of putting these prices back, told apart where the prices are there all the
// same and only lines of it stay: that is not done, and is asked again by the gaps like what got
// no answer, never left to the 1st as a refused price is. Whoever runs the service is told at
// the first refusal.
func (b *Background) linesStay(ctx context.Context, organization string, sub pay.Subscription, prices []pay.Price, err error) error {
	if !refused(err) {
		return err
	}
	now, read := b.o.Till.Subscription(ctx, sub.ID)
	if read != nil {
		return read
	}
	if !now.Loose || !pay.SamePrices(now.Prices, prices) {
		return err
	}
	b.once(linesLeft(organization, now), func() bool {
		return b.toRunner("the email about lines that stay", linesStayEmail(organization, now.LooseSum))
	})
	// As one that waits for Stripe: the gaps go on, and no refusal is kept of it.
	return fmt.Errorf("%w: lines of putting back are still there: %v", errWaits, err)
}

// beside is what a subscription is put back to that has has: only what the change took or
// brought goes back, as what it holds (Held) and what it is to hold (want) say, and whatever
// else stands on it by then stays. Where that is another plan, no plan comes back beside it.
func (b *Background) beside(has []pay.Price, change service.PaidChange, want []pay.Price) ([]pay.Price, error) {
	if change.Held == nil {
		return want, nil
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return nil, err
	}
	in := func(all []pay.Price, one pay.Price) bool { return slices.Contains(pay.IDs(all), one.ID) }
	isPlan := func(one pay.Price) bool { _, is := (terms{plans: plans}).planFor(one); return is }
	out := slices.DeleteFunc(slices.Clone(has), func(one pay.Price) bool { return in(change.Held, one) && !in(want, one) })
	other := slices.ContainsFunc(out, func(one pay.Price) bool { return isPlan(one) && !in(change.Held, one) && !in(want, one) })
	for _, one := range want {
		if !in(change.Held, one) && !in(out, one) && !(other && isPlan(one)) {
			out = append(out, one)
		}
	}
	return out, nil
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
	// While the bank waits, a later look does it, and of a suspended one nothing is changed.
	if sub.State != pay.Active || sub.Waiting != nil || b.suspendedNow(organization) {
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
		// Once the price is there, or noted, the credit waits for nothing: not for a line of it
		// that Stripe still keeps.
		if change.Key == lateKey+late.Invoice && (!there || change.Kind == service.ChangeHeld) {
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
