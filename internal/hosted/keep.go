package hosted

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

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
