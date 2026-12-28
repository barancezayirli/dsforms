package hosted

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// The pages of another plan for whoever pays already: what is chosen, and keeping the plan after
// all. What a form sends chooses a plan and nothing else; the sum is in the offer that the page
// signed.

// confirmBy says until when the payment of a change can be confirmed.
func confirmBy(c service.PaidChange) string {
	return "You can do that until " + handler.Day(c.Until) + ", " + c.Until.UTC().Format("15:04") + " UTC."
}

// bankWaits is where the payment that the bank wants confirmed is confirmed, and until when.
func (o *Organization) bankWaits(t terms) (to, until string) {
	to = o.Root + "/admin/plan/choose/" + t.change.Plan
	if !slices.ContainsFunc(t.plans, func(p service.Plan) bool { return p.ID == t.change.Plan }) {
		to = o.extraPath(t.change.Plan)
	}
	return to, confirmBy(t.change)
}

// paymentMissing is said of a choice in a month that is unpaid.
const paymentMissing = "A payment is missing. Until it is paid, nothing else can be chosen."

// showBeginning is the page of a plan in the first hours of a month.
func (o *Organization) showBeginning(w http.ResponseWriter, r *http.Request) {
	plans, _, err := o.Main.OnSale()
	if err != nil {
		o.Broke(w, err)
		return
	}
	i := slices.IndexFunc(plans, func(p service.Plan) bool { return p.ID == chi.URLParam(r, "plan") })
	if i < 0 {
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
		return
	}
	o.showSaid(w, r, plans[i], beginning)
}

// showSaid is the page of a plan of which nothing can be chosen now.
func (o *Organization) showSaid(w http.ResponseWriter, r *http.Request, chosen service.Plan, says string) {
	name := handler.Unmarked(chosen.Name)
	o.Render(w, "plan_change.html", handler.ChangeData{PageData: o.Shell(w, r, name+" plan", "plan"), Plan: name,
		Every: chosen.Sum.Shown(), Cancel: o.Root + "/admin/plan", Said: says})
}

// putting answers a page of a plan or of an extra while a change that was paid back is being put
// back at Stripe, which would name a wrong sum until it is, and while one is held. A page that is
// opened says it where it is; a press for what is being put back is told that it was not done.
func (o *Organization) putting(w http.ResponseWriter, r *http.Request, t terms) bool {
	says := "Your plan is being put back. Try again in a few minutes."
	switch {
	case t.change.Kind == service.ChangeBack:
		if r.Method == http.MethodPost {
			o.notDone(w, r)
			return true
		}
	case t.change.Kind == service.ChangeHeld && o.Behind.now().Before(t.change.Turn):
		says = "You can change the plan again from " + handler.Day(t.change.Turn) + "."
	default:
		return false
	}
	if i := slices.IndexFunc(t.plans, func(p service.Plan) bool { return p.ID == chi.URLParam(r, "plan") }); i >= 0 {
		o.showSaid(w, r, t.plans[i], says)
		return true
	}
	x, is, err := o.extraOfAddress(r)
	switch {
	case err != nil:
		o.Broke(w, err)
	case is:
		d := o.extraData(w, r, x)
		named(&d, x)
		d.Said = says
		o.Render(w, "plan_extra.html", d)
	}
	return is || err != nil
}

// beginning is said in the first hours of a month.
const beginning = "Your new month is just beginning. You can change the plan again from 11:00 UTC today."

// readsAgain says that a sum Stripe would not name is worth asking for again: a price that is
// off sale is refused. What is sold is read again, once, and the page names what it costs now.
func (o *Organization) readsAgain(ctx context.Context, unsaid error, says *changeShows) bool {
	if !refused(unsaid) || says.reread || o.Behind.readAgain(ctx) != nil {
		return false
	}
	says.reread = true
	return true
}

// couldNotBe is said where Stripe did not take what was chosen.
const couldNotBe = "That could not be done. Your plan is as it was before. Try again in a few minutes."

// bankSaidNo is said once after the bank refused the payment of a bigger plan.
func bankSaidNo(t terms) string {
	if t.standing.Card.Kind == "" {
		return noCardAny
	}
	card := handler.CardName(t.standing.Card.Kind, t.standing.Card.Brand, t.standing.Card.Last4)
	return "The bank said no to " + card + ". You keep the " + handler.Unmarked(t.plan.Name) + " plan."
}

// read notes that an owner was told of the refusal with this key. What was noted before the
// bigger plan and isn't noted again yet stays to be done.
func (o *Organization) read(key string) {
	change, err := o.Main.PaidChange(o.ID)
	switch {
	case err != nil || change.Key != key:
	case change.Kind == service.ChangeUnread || change.Kind == service.ChangeDenied:
		err = o.Main.PaidChangeOver(o.ID, key)
	case change.Kind == service.ChangeRefused:
		t, failed := o.terms()
		if err = failed; err == nil {
			// Only the row that was read: whoever chose something meanwhile keeps it whole.
			err = o.Main.RefusalRead(o.ID, key, change.Before, sameNote(t.stripes, change.Before))
		}
	}
	if err != nil {
		log.Printf("organization %s: what the bank said: %v", o.ID, err)
	}
}

// notDone answers a press that nothing was written for.
func (o *Organization) notDone(w http.ResponseWriter, r *http.Request) {
	flash.Set(w, o.SecretKey, o.Root, "error", couldNotBe)
	http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
}

// paysAlready answers the pages of a plan for whoever has a subscription.
func (o *Organization) paysAlready(w http.ResponseWriter, r *http.Request) bool {
	standing, err := o.Main.Standing(o.ID)
	// Whoever has nothing any more is not asked to wait: they buy anew.
	if err == nil && o.till() != nil && subscribed(standing, o.Behind.now()) {
		ctx, done := o.forStripe(r, payTime)
		defer done()
		beginning := o.justBeginning(ctx, standing)
		r, ok := o.anew(w, r, roles.ChangePlan) // whether it has to ask Stripe or not
		if !ok {
			return true
		}
		if beginning {
			o.showBeginning(w, r)
			return true
		}
	}
	switch {
	case err != nil:
		o.Broke(w, err)
	case !subscribed(standing, o.Behind.now()):
		return false
	case !paid(standing, o.Behind.now()):
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
	default:
		o.change(w, r)
	}
	return true
}

// errNoTurn is that the turn of an organization wasn't got: nothing is to be written then.
var errNoTurn = errors.New("the turn of the organization wasn't got")

// payTurn is how every press of an owner that has to do with paying takes its turn, among those in
// turns. first is what is asked of Stripe before anything is done, which may take long, or nil.
// Then what the front door asked is asked again, for it was long ago: is the organization still
// there, and is this somebody who may change its plan. An error says that nothing more is to be
// done, and failed answers it. release gives the turn back.
func (o *Organization) payTurn(ctx context.Context, r *http.Request, turns map[string]*orgTurn, first func()) (release func(), err error) {
	release, ok := o.Behind.turnIn(ctx, turns, o.ID)
	if !ok {
		return func() {}, errNoTurn
	}
	if first != nil {
		first()
	}
	if _, err := o.stillMay(r, roles.ChangePlan); err != nil {
		release()
		return func() {}, err
	}
	return release, nil
}

// stillMay is the front door's question, asked once more: may whoever sent r still do a. who is
// what they are now.
func (o *Organization) stillMay(r *http.Request, a roles.Action) (who roles.Who, err error) {
	if _, err := o.Main.Organization(o.ID); err != nil {
		return who, err // deleted, or being deleted
	}
	user, _ := auth.UserFromContext(r.Context())
	if who, err = Who(o.Main, o.ID, user.ID); err != nil {
		return who, err
	}
	if !who.Can(a) {
		return who, mayNot{who, a}
	}
	return who, nil
}

// anew is for a page that waited for Stripe, which may take long: it is called after the last
// answer, or none, and before anything is shown or said. Where whoever sent r may not do a any
// more it answers as their next request is answered, and ok is false. Else the page goes on with
// now, which is r with what they are now.
func (o *Organization) anew(w http.ResponseWriter, r *http.Request, a roles.Action) (now *http.Request, ok bool) {
	who, err := o.stillMay(r, a)
	if err != nil {
		o.failed(w, r, err)
		return r, false
	}
	return r.WithContext(roles.With(r.Context(), who)), true
}

// toStripe sends whoever pressed on to a page of Stripe, to pay, to give a card or to confirm
// there: unless they are out, or may no longer do that, by the time Stripe has answered.
func (o *Organization) toStripe(w http.ResponseWriter, r *http.Request, url string) {
	if _, ok := o.anew(w, r, roles.ChangePlan); ok {
		http.Redirect(w, r, url, http.StatusSeeOther)
	}
}

// mayNot is that whoever sent a request is in the organization and may do that no more.
type mayNot struct {
	who  roles.Who
	does roles.Action
}

func (mayNot) Error() string { return "may not do that any more" }

// looked takes the turn and has the organization looked at. away says that Stripe didn't answer.
func (o *Organization) looked(ctx context.Context, r *http.Request) (release func(), away bool, err error) {
	release, err = o.payTurn(ctx, r, o.Behind.till.looks, func() {
		if err := o.Behind.askAll(ctx, o.ID, why{}); err != nil {
			log.Printf("organization %s: a plan is to be changed: %v", o.ID, err)
			away = true
		}
	})
	return release, away, err
}

// failed answers a press that couldn't be done: one that the front door wouldn't let in any
// more as it would answer it now.
func (o *Organization) failed(w http.ResponseWriter, r *http.Request, err error) {
	var refused mayNot
	switch {
	case errors.Is(err, service.ErrNotFound):
		o.NotFound(w, r)
	case errors.As(err, &refused):
		o.Allows(w, r.WithContext(roles.With(r.Context(), refused.who)), refused.does)
	default:
		o.Broke(w, err)
	}
}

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
	if !more && t.note != nil && samePrices(t.note, then) { // noted already
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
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
		if samePrices(then, change.Prices) {
			change.After = nil
		}
	} else if samePrices(then, t.current()) {
		change.After = nil
	}
	if more {
		o.buy(ctx, w, r, t, change, time.Unix(made.At, 0).UTC(), nil, func(says changeShows) bool { return o.showChange(ctx, w, r, says) })
		return
	}
	o.later(ctx, w, r, t, change, o.Root+"/admin/plan")
}

// errOnItsWay is a press while a bigger plan may still be on its way to Stripe.
var errOnItsWay = errors.New("a bigger plan may still be on its way to Stripe")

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
		if looked == nil && !now.done(change.After) {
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
	result, unsure := o.till().Change(ctx, change.Key, t.standing.Subscription, priceIDs(change.Prices), at)
	if unsure != nil {
		log.Printf("organization %s: something bigger: %v", o.ID, unsure)
	}
	// Only a request that we gave up on may still be under way at Stripe: nothing else is taken
	// for on its way.
	if !errors.Is(unsure, context.DeadlineExceeded) && !errors.Is(unsure, context.Canceled) {
		if err := o.Main.ChangeAnswered(o.ID, change.Key); err != nil {
			o.failed(w, r, err)
			return
		}
	}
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
		if !samePrices(standing.Prices, change.Prices) { // nothing was done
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

// changeShows is what the page of another plan says beside what it names.
type changeShows struct{ away, refused, reread bool }

// showChange is the page of a bigger or a smaller plan, in the organization's turn. shown is
// false where whoever sent r didn't get it.
func (o *Organization) showChange(ctx context.Context, w http.ResponseWriter, r *http.Request, says changeShows) (shown bool) {
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return false
	}
	if t.nothingPaid(o.Behind.now()) {
		o.PayPage(w, r)
		return false
	}
	if o.putting(w, r, t) {
		return
	}
	chosen, elsewhere, err := o.target(r, t)
	if err != nil {
		o.Broke(w, err)
		return false
	}
	if elsewhere != "" {
		http.Redirect(w, r, elsewhere, http.StatusSeeOther)
		return false
	}
	more := isMore(t, chosen)
	name := handler.Unmarked(chosen.Name)
	verb := "Go down to the "
	if more {
		verb = "Upgrade to the "
	}
	title := verb + name + " plan"
	turn := t.standing.Turn(o.Behind.now())
	action := o.Root + "/admin/plan/choose/" + chosen.ID
	unfit, err := o.unfit(t, chosen, more)
	if err != nil {
		o.Broke(w, err)
		return false
	}
	stay := o.Root + "/admin/plan"
	if t.standing.State != pay.Active {
		o.Render(w, "plan_change.html", handler.ChangeData{PageData: o.Shell(w, r, title, "plan"), Plan: name, Cancel: stay,
			Every: chosen.Sum.Shown(), CardAction: action + "/card", Said: paymentMissing})
		return true
	}
	cancel := o.Root + "/admin/plan/choose"
	if !more {
		cancel = stay
	}
	if says.away && more {
		o.showAway(w, r, title, chosen, cancel)
		return true
	}
	d := handler.DownData{PageData: o.Shell(w, r, title, "plan"), Plan: name, Action: action, Cancel: stay, Unfit: unfit}
	if len(unfit) > 0 {
		d.Fits = "This does not fit in the " + name + " plan yet."
	}
	if !more {
		// Here the month has turned and Stripe has yet to turn it: what is chosen now is done
		// at once, and no day that is over is named.
		atOnce := pay.Turning(turn, o.Behind.now())
		d.On = "Go down on " + handler.Day(turn)
		if atOnce {
			d.On = "Go down now"
		}
		if len(unfit) == 0 {
			d.Now = names(t.plan, t.staying()) + ", until " + handler.Day(turn.Add(-24*time.Hour))
			// What was stopped by itself says so, after what a choice has go on.
			for _, one := range t.extras {
				if t.stops(one) {
					d.Now += ". " + handler.Unmarked(one.extra.Name) + " until " + handler.Day(turn.Add(-24*time.Hour))
				}
			}
			d.From, d.Then = "From "+handler.Day(turn), o.thenSays(t, chosen)
			if atOnce {
				d.Now, d.From = names(t.plan, t.extras), "From now"
			}
			d.Notes = o.notes(t, chosen, turn)
			d.Offer = o.sealOffer(t, chosen.ID, priceOf(chosen), uuid.NewString(), o.Behind.now())
			if d.Stops, err = o.stops(t, chosen, turn); err != nil {
				o.Broke(w, err)
				return false
			}
		}
	}
	if !more || len(unfit) > 0 {
		o.Render(w, "plan_down.html", d)
		return true
	}
	every := pay.Money{Currency: chosen.Sum.Currency}
	for _, one := range t.then(priceOf(chosen)) { // an extra that stops is not of every month
		every.Amount += one.Sum.Amount
	}
	c := handler.ChangeData{PageData: d.PageData, Plan: name, Action: action, Cancel: cancel,
		Every: every.Shown(), Next: handler.FullDay(turn),
		Card:  handler.CardName(t.standing.Card.Kind, t.standing.Card.Brand, t.standing.Card.Last4),
		Notes: o.notes(t, chosen, turn), CardAction: action + "/card", Confirm: forBank(t.change) && t.change.Plan == chosen.ID}
	if c.Confirm {
		c.ConfirmBy = confirmBy(t.change)
	}
	var extras []string
	for _, one := range t.extras {
		says := handler.Unmarked(one.extra.Name)
		if t.stops(one) {
			says += " until " + handler.Day(turn.Add(-24*time.Hour))
		}
		extras = append(extras, says)
	}
	c.Extras = sqlfile.List(extras)
	if says.refused {
		c.Said = bankSaidNo(t)
	}
	if !c.Confirm {
		prices := []string{chosen.Price}
		for _, one := range t.extras {
			prices = append(prices, one.price.ID)
		}
		preview, err := o.till().Preview(ctx, t.standing.Subscription, prices)
		if o.readsAgain(ctx, err, &says) {
			o.showChange(ctx, w, r, says)
			return
		}
		if err != nil {
			log.Printf("organization %s: what a bigger plan costs: %v", o.ID, err)
		}
		r, ok := o.anew(w, r, roles.ChangePlan)
		if !ok {
			return false
		}
		if err != nil {
			o.showAway(w, r, title, chosen, cancel)
			return !says.refused // which this page doesn't say
		}
		c.Today = handler.TodaySays(preview.Today.Shown(), preview.MaybeLater)
		c.Pay = "Upgrade and pay " + preview.Today.Shown()
		c.Offer = o.sealOffer(t, chosen.ID, priceOf(chosen), uuid.NewString(), preview.At)
	}
	o.Render(w, "plan_change.html", c)
	return true
}

// showAway is the page where Stripe can't say what something costs.
func (o *Organization) showAway(w http.ResponseWriter, r *http.Request, title string, chosen service.Plan, cancel string) {
	o.Render(w, "plan_change.html", handler.ChangeData{PageData: o.Shell(w, r, title, "plan"), Plan: handler.Unmarked(chosen.Name),
		Every: chosen.Sum.Shown(), Action: o.Root + "/admin/plan/choose/" + chosen.ID, Cancel: cancel, Closed: true})
}

// names is a plan with the extras that go with it: "Big and Email".
func names(p service.Plan, extras []bought) string {
	all := []string{handler.Unmarked(p.Name)}
	for _, one := range extras {
		all = append(all, handler.Unmarked(one.extra.Name))
	}
	return sqlfile.List(all)
}

// thenSays is what there is from the 1st on with a smaller plan: "Small, $11.00 every month, tax
// included".
func (o *Organization) thenSays(t terms, chosen service.Plan) string {
	then := t.then(priceOf(chosen))
	sum := pay.Money{Currency: chosen.Sum.Currency}
	for _, one := range then {
		sum.Amount, sum.Currency = sum.Amount+one.Sum.Amount, one.Sum.Currency
	}
	says := names(chosen, t.staying()) + ", " + sum.Shown() + " every month"
	if sum.Amount > 0 {
		says += ", tax included"
	}
	return says
}

// notes says what else is noted for the 1st, and what becomes of it.
func (o *Organization) notes(t terms, chosen service.Plan, turn time.Time) (all []string) {
	if noted, is := t.noted(); is && noted.ID != chosen.ID {
		all = append(all, "Your change to the "+handler.Unmarked(noted.Name)+" plan on "+handler.Day(turn)+" is taken back.")
	}
	staying := t.staying()
	for _, one := range t.extras {
		name := handler.Unmarked(one.extra.Name)
		if !slices.ContainsFunc(staying, func(b bought) bool { return b.extra.ID == one.extra.ID }) {
			all = append(all, name+" stops after "+handler.Day(turn.Add(-24*time.Hour))+", as you chose before.")
		} else if t.note != nil && len(t.note) == 0 {
			all = append(all, "With this choice "+name+" goes on.")
		}
	}
	return all
}

// unfit is what the organization has more of than the plan allows from the day it begins.
func (o *Organization) unfit(t terms, chosen service.Plan, more bool) ([]handler.Unfit, error) {
	at, extras := o.Behind.now(), t.extras
	if !more {
		at, extras = pay.MonthBegins(t.standing.Turn(at)), t.staying()
	}
	may, err := o.then(chosen, extras, at)
	if err != nil {
		return nil, err
	}
	forms, err := o.Main.Forms(o.ID)
	if err != nil {
		return nil, err
	}
	people, err := o.Main.People(o.ID)
	if err != nil {
		return nil, err
	}
	invites, err := o.Main.Invites(o.ID)
	if err != nil {
		return nil, err
	}
	name := handler.Unmarked(chosen.Name)
	var out []handler.Unfit
	if room := may.Room(plan.Forms, plan.Usage{Forms: forms}); room.Used > room.Of {
		out = append(out, handler.Unfit{Icon: "tray", Says: handler.Counted(forms, "form", "forms") + ", " + name + " has " + sender.Count(room.Of),
			Do:   "Delete " + handler.Counted(forms-room.Of, "form", "forms") + ". Export their messages first if you need them.",
			Open: "Open forms", To: o.Root + "/admin/forms"})
	}
	if room := may.Room(plan.Users, plan.Usage{Users: people}); room.Used > room.Of {
		do := "Remove " + handler.Counted(people-room.Of, "person", "people")
		if len(invites) > 0 {
			do += ", or take back an invite"
		}
		out = append(out, handler.Unfit{Icon: "users", Says: handler.Counted(people, "user", "users") + ", " + name + " has " + sender.Count(room.Of),
			Do: do + ".", Open: "Open members", To: o.Root + "/admin/members"})
	}
	return out, nil
}

func (o *Organization) then(chosen service.Plan, extras []bought, at time.Time) (plan.InForce, error) {
	var ids []string
	for _, one := range extras {
		ids = append(ids, one.extra.ID)
	}
	return o.Main.ThenInForce(o.ID, chosen.ID, ids, at)
}

// stops is what is less with a smaller plan from the 1st than it is now.
func (o *Organization) stops(t terms, chosen service.Plan, turn time.Time) ([]handler.Stops, error) {
	now, err := o.Main.InForce(o.ID)
	if err != nil {
		return nil, err
	}
	then, err := o.then(chosen, t.staying(), pay.MonthBegins(turn))
	if err != nil {
		return nil, err
	}
	var out []handler.Stops
	if then.Messages < now.Messages {
		out = append(out, handler.Stops{Icon: "tray-arrow-down", Head: "Fewer submissions",
			Says: handler.Counted(then.Messages, "submission", "submissions") + " a month instead of " + sender.Count(now.Messages) + "."})
	}
	if then.HeldDays < now.HeldDays {
		out = append(out, handler.Stops{Icon: "clock", Head: "Spam is held for less long",
			Says: "Held for " + handler.Counted(then.HeldDays, "day", "days") + " instead of " + sender.Count(now.HeldDays) + "."})
	}
	if then.Emails < now.Emails {
		s := handler.Stops{Icon: "envelope-simple", Head: "Fewer emails",
			Says: handler.Counted(then.Emails, "email", "emails") + " a month instead of " + sender.Count(now.Emails) + "."}
		if then.Emails == 0 {
			s.Head, s.Says = "Emails stop", "No emails are sent any more, about new messages or to your waitlists."
		}
		out = append(out, s)
	}
	if now.Agents && !then.Agents {
		out = append(out, handler.Stops{Icon: "robot", Head: "Agents stop", Says: "Agents can no longer connect."})
	}
	return out, nil
}

// Card leads to Stripe's page of the card, which leads back to this plan.
func (o *Organization) Card(w http.ResponseWriter, r *http.Request) {
	o.toCard(w, r, o.Root+"/admin/plan/choose/"+chi.URLParam(r, "plan"))
}

// toCard leads to Stripe's page of the card, and from there back to the page at.
func (o *Organization) toCard(w http.ResponseWriter, r *http.Request, at string) {
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	if !paid(standing, o.Behind.now()) {
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
		return
	}
	ctx, done := o.forStripe(r, payTime)
	defer done()
	release, err := o.payTurn(ctx, r, o.Behind.till.looks, nil)
	defer release()
	if errors.Is(err, errNoTurn) {
		http.Redirect(w, r, at, http.StatusSeeOther)
		return
	}
	if err != nil {
		o.failed(w, r, err)
		return
	}
	url, err := o.cardPage(ctx, r, standing.Customer, strings.TrimRight(o.BaseURL, "/")+at)
	// Stripe was asked: whatever it answered, it is to whoever may still have it.
	r, ok := o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("organization %s: the page of the card: %v", o.ID, err)
		}
		http.Redirect(w, r, at, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// Keep takes back the smaller plan that was noted, while it has not begun.
func (o *Organization) Keep(w http.ResponseWriter, r *http.Request) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	// Where Stripe doesn't answer, what was chosen is written down all the same, and a later
	// look does it.
	release, _, err := o.looked(ctx, r)
	defer release()
	// Pressed on the page of payment, it leads back there.
	billing := r.PostFormValue("from") == "payment"
	to := func() {
		page := o.Root + "/admin/plan"
		if billing {
			page = o.billingPage()
		}
		http.Redirect(w, r, page, http.StatusSeeOther)
	}
	if errors.Is(err, errNoTurn) {
		flash.Set(w, o.SecretKey, o.Root, "error", couldNotBe)
		to()
		return
	}
	if err != nil {
		o.failed(w, r, err)
		return
	}
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	now := o.Behind.now()
	if billing && t.standing.Subscription != "" && !t.live(now) {
		o.back(w, r, o.billingPage(), "error", planHasEnded)
		return
	}
	// The page of payment takes back the end of an extra alone too, where no plan is noted.
	_, noted := t.noted()
	noted = noted || billing && t.note != nil && len(t.note) == 0
	// What was noted has come here: it is too late to take it back.
	if t.begun || !noted && pay.Turning(t.standing.Turn(now), now) {
		flash.Set(w, o.SecretKey, o.Root, "error", "Your new month has begun.")
		to()
		return
	}
	// While a bigger plan isn't finished there is nothing to keep: the page of the plan says so.
	// An end and a smaller plan are taken back in a month that is unpaid too.
	if !noted || t.standing.State != pay.Active && t.standing.State != pay.Late || pending(t.change) && t.change.Kind == service.ChangeMore {
		to()
		return
	}
	// Where all there is was stopped, to keep the plan is to keep that.
	if t.price == nil && len(t.staying()) == 0 {
		t.stopped = nil
	}
	change := service.PaidChange{Key: uuid.NewString(), Kind: service.ChangeKeep, Turn: t.standing.Turn(now), Before: t.note, After: t.then(t.price), Held: t.current()}
	if samePrices(change.After, t.current()) {
		change.After = nil
	}
	page := o.Root + "/admin/plan"
	if billing {
		page = o.billingPage()
	}
	o.later(ctx, w, r, t, change, page)
}

// changing puts on the page of the plan what an owner has chosen and what is noted.
func (o *Organization) changing(r *http.Request, d *handler.PlanData) {
	if o.till() == nil || !o.Can(r, roles.ChangePlan) {
		return
	}
	// Nothing is asked of Stripe here: what became of a change is seen by the looks.
	t, err := o.terms()
	if err != nil {
		log.Printf("organization %s: the plan's page: what is noted: %v", o.ID, err)
		d.Degraded = true
		return
	}
	switch t.change.Kind {
	case service.ChangeRefused, service.ChangeUnread:
		d.Refused = bankSaidNo(t)
	case service.ChangeDenied:
		d.Refused = couldNotBe
	}
	if d.Refused != "" && !handler.OnlyLooks(r) {
		o.read(t.change.Key)
	}
	switch {
	case forBank(t.change):
		d.Confirm, d.ConfirmBy = o.bankWaits(t)
	case pending(t.change):
		if t.change.Kind == service.ChangeMore {
			d.Waits = true
		} else {
			d.Changing = beingConfirmed
		}
	}
	noted, is := t.noted()
	if !is || (t.standing.State != pay.Active && t.standing.State != pay.Late) {
		return
	}
	turn := t.standing.Turn(o.Behind.now())
	d.Noted = "Until " + handler.Day(turn.Add(-24*time.Hour)) + " you keep the " + handler.Unmarked(t.plan.Name) + " plan. From " +
		handler.Day(turn) + " it is the " + handler.Unmarked(noted.Name) + " plan."
	if !pending(t.change) || t.change.Kind != service.ChangeMore {
		d.Keep = o.Root + "/admin/plan/keep"
	}
}
