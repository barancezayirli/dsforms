package hosted

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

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
