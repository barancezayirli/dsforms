package hosted

import (
	"context"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/date"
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
	return "You can do that until " + date.WithZone(c.Until) + "."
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
	o.Render(w, "plan_change.html", handler.ChangeData{PageData: o.underPlan(w, r, name+" plan"), Plan: name,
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
		o.Render(w, "plan_change.html", handler.ChangeData{PageData: o.underPlan(w, r, title), Plan: name, Cancel: stay,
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
	d := handler.DownData{PageData: o.underPlan(w, r, title), Plan: name, Action: action, Cancel: stay, Unfit: unfit}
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
		}
	}
	// Said also while something is to go first, and for a bigger plan, which can lack something.
	at, staying := o.holdsFrom(t, more)
	stops, err := o.stops(chosen, idsOf(staying), at)
	if err != nil {
		o.Broke(w, err)
		return false
	}
	d.Stops = stops
	if !more || len(unfit) > 0 {
		o.Render(w, "plan_down.html", d)
		return true
	}
	then := t.then(priceOf(chosen)) // an extra that stops is not of every month
	every := pay.Money{Amount: pay.Sum("", then).Amount, Currency: chosen.Sum.Currency}
	c := handler.ChangeData{PageData: d.PageData, Plan: name, Action: action, Cancel: cancel,
		Every: every.Shown(), Next: handler.FullDay(turn),
		Card:  handler.CardName(t.standing.Card.Kind, t.standing.Card.Brand, t.standing.Card.Last4),
		Notes: o.notes(t, chosen, turn), Stops: stops, CardAction: action + "/card", Confirm: forBank(t.change) && t.change.Plan == chosen.ID}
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
	// Without a card nothing can be paid: that is said before the bank is asked.
	if c.NoCard = !c.Confirm && t.standing.Card.Kind == ""; c.NoCard {
		c.Said = noCardAny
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
		if !c.NoCard {
			c.Pay = "Upgrade and pay " + preview.Today.Shown()
			c.Offer = o.sealOffer(t, chosen.ID, priceOf(chosen), uuid.NewString(), preview.At)
		}
	}
	o.Render(w, "plan_change.html", c)
	return true
}

// showAway is the page where Stripe can't say what something costs.
func (o *Organization) showAway(w http.ResponseWriter, r *http.Request, title string, chosen service.Plan, cancel string) {
	o.Render(w, "plan_change.html", handler.ChangeData{PageData: o.underPlan(w, r, title), Plan: handler.Unmarked(chosen.Name),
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
	sum := pay.Sum(chosen.Sum.Currency, t.then(priceOf(chosen)))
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

// holdsFrom is when a choice of another plan holds, and with which extras: a bigger one at once,
// with all that run now, a smaller one from the 1st with those that stay.
func (o *Organization) holdsFrom(t terms, more bool) (time.Time, []bought) {
	if now := o.Behind.now(); !more {
		return pay.MonthBegins(t.standing.Turn(now)), t.staying()
	} else {
		return now, t.extras
	}
}

// unfit is what the organization has more of than the plan allows from the day it begins.
func (o *Organization) unfit(t terms, chosen service.Plan, more bool) ([]handler.Unfit, error) {
	at, extras := o.holdsFrom(t, more)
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
	return o.Main.ThenInForce(o.ID, chosen.ID, idsOf(extras), at)
}

func idsOf(extras []bought) (ids []string) {
	for _, one := range extras {
		ids = append(ids, one.extra.ID)
	}
	return ids
}

// emailsStop is the head of the row that says that no email is sent any more.
const emailsStop = "Emails stop"

// stops is what is less with this plan and these extras, at the time at, than holds now: the one
// list of what stops, for every page on which a plan is chosen or cancelled.
func (o *Organization) stops(chosen service.Plan, extras []string, at time.Time) ([]handler.Stops, error) {
	now, err := o.Main.InForce(o.ID)
	if err != nil {
		return nil, err
	}
	then, err := o.Main.ThenInForce(o.ID, chosen.ID, extras, at)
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
			s.Head, s.Says = emailsStop, "No emails are sent any more, about new messages or to your waitlists."
		}
		out = append(out, s)
	}
	for _, f := range plan.AllFeatures {
		if now.Has(f) && !then.Has(f) {
			words := features[f]
			out = append(out, handler.Stops{Icon: words.icon, Head: words.stops, Says: words.says})
		}
	}
	return out, nil
}
