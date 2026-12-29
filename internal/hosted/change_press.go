package hosted

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// target is the plan of the address for somebody who pays: else it says where to go instead.
func (o *Organization) target(r *http.Request, t terms) (service.Plan, string, error) {
	plans, _, err := o.Main.OnSale()
	if err != nil {
		return service.Plan{}, "", err
	}
	id := chi.URLParam(r, "plan")
	switch {
	// The plan that is had is no choice, and a month that is unpaid allows nothing but to pay it
	// and to cancel.
	case t.over || id == t.plan.ID || r.Method == http.MethodPost && t.standing.State != pay.Active:
		return service.Plan{}, o.Root + "/admin/plan", nil
	}
	i := slices.IndexFunc(plans, func(p service.Plan) bool { return p.ID == id })
	if i < 0 {
		return service.Plan{}, o.Root + "/admin/plan/choose", nil
	}
	return plans[i], "", nil
}

// isMore says that a plan costs more than what is paid for the plan.
func isMore(t terms, p service.Plan) bool {
	var has int64
	if t.price != nil {
		has = t.price.Sum.Amount
	}
	return p.Sum.Amount > has
}

// change answers a page of a plan, and what its button sends, for whoever pays.
func (o *Organization) change(w http.ResponseWriter, r *http.Request) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	release, away, err := o.looked(ctx, r)
	defer release()
	noTurn := errors.Is(err, errNoTurn)
	switch {
	case err != nil && !noTurn:
		o.failed(w, r, err)
		return
	case r.Method != http.MethodPost:
		o.showChange(ctx, w, r, changeShows{away: away || noTurn})
		return
	case noTurn:
		o.notDone(w, r)
		return
	}
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	if o.putting(w, r, t) {
		return
	}
	// A press that names no offer, and confirms nothing, is of a page of the first payment that was
	// kept open since before the plan was bought. Where something is noted, the page of the change
	// says more than that sentence.
	sent := r.PostFormValue("offer")
	confirms := forBank(t.change) && t.change.Plan == chi.URLParam(r, "plan")
	if !r.PostForm.Has("offer") && !confirms && !t.nothingPaid(o.Behind.now()) && t.note == nil {
		organization, err := o.Main.Organization(o.ID)
		if err != nil {
			o.Broke(w, err)
			return
		}
		o.back(w, r, o.Root+"/admin/plan", "error", alreadyPaid(organization))
		return
	}
	// A press from a page of before a payment went missing: it says why nothing is done.
	if !t.over && t.standing.State == pay.Late {
		o.back(w, r, o.Root+"/admin/plan", "error", paymentMissing)
		return
	}
	chosen, elsewhere, err := o.target(r, t)
	if err != nil {
		o.Broke(w, err)
		return
	}
	if elsewhere != "" {
		http.Redirect(w, r, elsewhere, http.StatusSeeOther)
		return
	}
	price, more := priceOf(chosen), isMore(t, chosen)
	// A bigger plan needs a sum of Stripe. A smaller one is written down all the same, and a
	// later look does it.
	if more && away {
		o.showChange(ctx, w, r, changeShows{away: true})
		return
	}
	then := t.then(price)
	// Noted already: it is chosen all the same, against a bigger plan that waits for the bank or
	// is still on its way.
	if !more && t.note != nil && pay.SamePrices(t.note, then) {
		now := o.Behind.now()
		turn := t.standing.Turn(now)
		o.later(ctx, w, r, t, service.PaidChange{Key: uuid.NewString(), Kind: service.ChangeLess, Plan: chosen.ID, Turn: turn,
			Until: confirmableUntil(now, turn), Before: t.note, After: then, Held: t.current()}, o.Root+"/admin/plan")
		return
	}
	unfit, err := o.unfit(t, chosen, more)
	if err != nil {
		o.Broke(w, err)
		return
	}
	switch {
	case len(unfit) > 0:
		o.showChange(ctx, w, r, changeShows{})
		return
	case more && forBank(t.change) && t.change.Plan == chosen.ID:
		o.toStripe(w, r, t.change.Page)
		return
	}
	made, holds := o.offerHolds(sent, t, chosen.ID, priceOf(chosen))
	if !holds {
		o.showChange(ctx, w, r, changeShows{})
		return
	}
	now := o.Behind.now()
	turn := t.standing.Turn(now) // the one that the page named
	change := service.PaidChange{Key: made.Key, Kind: service.ChangeLess, Plan: chosen.ID, Turn: turn, Until: confirmableUntil(now, turn), Before: t.note, After: then, Held: t.current()}
	if more {
		change.Kind, change.Prices = service.ChangeMore, []pay.Price{*price}
		for _, one := range t.extras {
			change.Prices = append(change.Prices, one.price)
		}
		if pay.SamePrices(then, change.Prices) {
			change.After = nil
		}
	} else if pay.SamePrices(then, t.current()) {
		change.After = nil
	}
	if more {
		o.buy(ctx, w, r, t, change, time.Unix(made.At, 0).UTC(), nil, func(says changeShows) bool { return o.showChange(ctx, w, r, says) })
		return
	}
	o.later(ctx, w, r, t, change, o.Root+"/admin/plan")
}

// errOnItsWay is a press while a bigger plan may still be on its way to Stripe.
var errOnItsWay = errors.New("the last press is not answered yet")

// notWritten answers a press of which nothing was written down.
func (o *Organization) notWritten(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errOnItsWay) {
		o.back(w, r, o.Root+"/admin/plan", "error", beingConfirmed)
		return
	}
	o.failed(w, r, err)
}

// later is the one way in which a press ends that changes nothing before the next 1st: what was
// chosen is written down, Stripe is asked, and page says what came of it.
func (o *Organization) later(ctx context.Context, w http.ResponseWriter, r *http.Request, t terms, change service.PaidChange, page string) {
	if err := o.writeDown(t, change); err != nil {
		o.notWritten(w, r, err)
		return
	}
	looked := o.Behind.askAll(ctx, o.ID, why{})
	if looked != nil {
		log.Printf("organization %s: after something was chosen: %v", o.ID, looked)
	}
	read, err := o.Main.PaidChange(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	left := current(read, t.standing.Subscription)
	if pending(left) {
		o.Behind.AwaitPayment(o.ID)
	} else {
		now, err := o.terms()
		if err != nil {
			o.Broke(w, err)
			return
		}
		// Where something was bought as this was pressed, nothing is "as it was before".
		if looked == nil && !now.done(change.After) && pay.SamePrices(now.standing.Prices, t.standing.Prices) {
			flash.Set(w, o.SecretKey, o.Root, "error", couldNotBe)
			o.read(change.Key)
		}
	}
	http.Redirect(w, r, page, http.StatusSeeOther)
}

// buy takes what was named for something that begins at once. added are the extras that were
// chosen, none for a plan, and again shows the page that they were chosen on, unless whoever sent r
// may not see it any more.
func (o *Organization) buy(ctx context.Context, w http.ResponseWriter, r *http.Request, t terms, change service.PaidChange, at time.Time, added []service.Extra, again func(changeShows) (shown bool)) {
	if err := o.writeDown(t, change); err != nil {
		o.notWritten(w, r, err)
		return
	}
	// Noted before it is asked: where nothing says what became of it, it is looked for by its wish.
	change.Subscription = t.standing.Subscription
	asked, err := o.Main.ChangeAsked(o.ID, change.Key)
	if err != nil {
		o.notWritten(w, r, err)
		return
	}
	change.Asked = asked
	if err := o.Main.Watch(o.ID, change); err != nil {
		o.notWritten(w, r, err)
		return
	}
	result, unsure := o.till().Change(pay.AskedAt(ctx, change.Asked), change.Key, t.standing.Subscription, pay.IDs(change.Prices), at)
	if unsure != nil {
		log.Printf("organization %s: something bigger: %v", o.ID, unsure)
	}
	if unsure == nil || refused(unsure) || errors.Is(unsure, pay.ErrChanged) || errors.Is(unsure, pay.ErrNotActive) {
		if err := o.Main.WatchOver(o.ID, change.Key); err != nil {
			o.failed(w, r, err)
			return
		}
	}
	// Only a request that we gave up on, or one that was sent and not answered, may still be under
	// way at Stripe: nothing else is taken for on its way. The owner waits a minute for it.
	if !errors.Is(unsure, pay.ErrUnconfirmed) && !errors.Is(unsure, context.DeadlineExceeded) && !errors.Is(unsure, context.Canceled) {
		if err := o.Main.ChangeAnswered(o.ID, change.Key); err != nil {
			o.failed(w, r, err)
			return
		}
	}
	notSold := errors.Is(unsure, pay.ErrNotSold)
	if result.Outcome == pay.ToConfirm {
		change.Page, change.Until = result.Page, endsBy(result.Until, change.Until)
		if err := o.Main.KeepPaidChange(o.ID, change); err != nil {
			o.failed(w, r, err)
			return
		}
	}
	if result.Outcome == pay.Refused { // kept until it is read: the answer may not get to say it
		change.Kind = service.ChangeRefused
		if err := o.Main.KeepPaidChange(o.ID, change); err != nil {
			o.failed(w, r, err)
			return
		}
	}
	// What waits is counted from before the look, which may let it in.
	began := o.Behind.now()
	looked := o.Behind.askAll(ctx, o.ID, why{})
	if looked != nil {
		log.Printf("organization %s: after something was bought: %v", o.ID, looked)
	}
	// Where Stripe answered and the look above has found that nothing was done, this press says
	// so, and nobody is told later. Without an answer the next one who comes reads it.
	if unsure == nil || refused(unsure) || errors.Is(unsure, pay.ErrChanged) || errors.Is(unsure, pay.ErrNotActive) {
		if left, err := o.Main.PaidChange(o.ID); err == nil && left.Kind == service.ChangeDenied {
			o.read(change.Key)
		}
	}
	if notSold {
		o.Behind.notSold(ctx, t.current(), change.Prices)
		flash.Set(w, o.SecretKey, o.Root, "error", couldNotBe)
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
		return
	}
	switch result.Outcome {
	case pay.ToConfirm:
		o.toStripe(w, r, result.Page)
		return
	case pay.Refused:
		if looked == nil {
			if again(changeShows{refused: true}) {
				o.read(change.Key)
			}
		} else {
			http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
		}
		return
	}
	read, err := o.Main.PaidChange(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	left := current(read, t.standing.Subscription)
	if pending(left) {
		o.Behind.AwaitPayment(o.ID)
	} else {
		standing, err := o.Main.Standing(o.ID)
		if err != nil {
			o.Broke(w, err)
			return
		}
		if !pay.SamePrices(standing.Prices, change.Prices) { // nothing was done
			again(changeShows{away: unsure != nil && !refused(unsure) && !errors.Is(unsure, pay.ErrChanged) && !errors.Is(unsure, pay.ErrNotActive)})
			return
		}
		said, err := o.confirmed(r, notedWay{since: began}, added...)
		if err != nil {
			o.Broke(w, err)
			return
		}
		flash.Set(w, o.SecretKey, o.Root, "success", said)
	}
	http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
}
