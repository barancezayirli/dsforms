package hosted

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

// A payment that is missing, as its owners see it (design E11, E32, E33): the notice on every
// page, and the page on which it is put right. The page asks Stripe nothing; coming back from
// Stripe's page of the card asks once, by the same look as everything else.

const (
	// cameFrom marks the way back from Stripe's page of the card, with the moment since which
	// the payment was missing.
	cameFrom = "back"

	received   = "Payment received. Thank you, nothing else to do."
	outOfReach = "We could not reach our payment provider right now. Try again in a few minutes."
	planEnded  = "Your plan has ended."
	noCardAny  = "There is no card for this plan any more."
	isDisputed = "Your payment is disputed"
)

// holds says that there is a paid plan at now. s is as it was kept: At drops what says that a
// noted end has come.
func holds(s pay.Standing, now time.Time) bool {
	return !s.Over(now) && paid(s.At(now), now)
}

// fixPage is the address of the page on which a payment is put right.
func fixPage(root string) string { return root + "/admin/plan/fix" }

// missing says that a payment is missing of a plan that holds at now. s is as for holds.
func missing(s pay.Standing, now time.Time) bool {
	at := s.At(now)
	return holds(s, now) && at.State == pay.Late && !at.Failed.IsZero()
}

// Owed is the notice of a payment that is missing, for handler.Base.
func (b *Background) Owed(organization string) func(root string) (map[string]any, error) {
	return func(root string) (map[string]any, error) {
		s, err := b.o.Main.Standing(organization)
		if err != nil {
			return nil, err
		}
		return b.owedNotice(organization, s, root)
	}
}

// owedNotice is that notice for how an organization stands, or nil.
func (b *Background) owedNotice(organization string, s pay.Standing, root string) (map[string]any, error) {
	now := b.now()
	if !missing(s, now) {
		return nil, nil
	}
	s = s.At(now)
	until, err := b.endsUnpaid(organization, s.Failed, s.Disputed)
	if err != nil {
		return nil, err
	}
	since, ends := handler.Day(s.Failed), handler.Day(until)
	says, link := "The payment of "+since+" did not go through. Fix it before "+ends+".", "Fix payment"
	switch {
	case s.Disputed:
		gone, err := b.lapsesOf(s.Prices)
		if err != nil {
			return nil, err
		}
		says, link = "The payment of "+handler.Day(disputedPayment(s))+" is disputed. All works until "+ends+gone.then()+".", "See what happens"
	case s.Confirm:
		says = "Confirm the payment of " + since + " before " + ends + "."
	}
	return handler.OwedNotice(says, link, fixPage(root)), nil
}

// knowing is the organization for a page that has read how it stands: the notice is made of that,
// so that nothing is read twice and the page is whole or says that something is wrong.
func (o *Organization) knowing(s pay.Standing) *Organization {
	with := *o
	if o.Owed != nil {
		with.Owed = func(root string) (map[string]any, error) { return o.Behind.owedNotice(o.ID, s, root) }
	}
	return &with
}

// owing is how the organization stands where a payment is missing. For any other the answer is
// the page of the plan, and ok is false.
func (o *Organization) owing(w http.ResponseWriter, r *http.Request) (standing pay.Standing, ok bool) {
	standing, err := o.Main.Standing(o.ID)
	now := o.Behind.now()
	switch {
	case err != nil:
		o.Broke(w, err)
	case !missing(standing, now): // the invoices say how it was put right
		http.Redirect(w, r, o.billingPage(), http.StatusSeeOther)
	default:
		return standing.At(now), true
	}
	return standing, false
}

func (o *Organization) toFix(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, fixPage(o.Root), http.StatusSeeOther)
}

// over leads to the page of the plan, which says that it has ended.
func (o *Organization) over(w http.ResponseWriter, r *http.Request) {
	o.back(w, r, o.Root+"/admin/plan", "error", planEnded)
}

// paidAgain leads to the page of the payments, which says that it is received.
func (o *Organization) paidAgain(w http.ResponseWriter, r *http.Request) {
	o.back(w, r, o.billingPage(), "success", received)
}

// Fix is the page on which a payment is put right.
func (o *Organization) Fix(w http.ResponseWriter, r *http.Request) {
	if since := r.URL.Query().Get(cameFrom); since != "" {
		o.cameBack(w, r, since)
		return
	}
	standing, ok := o.owing(w, r)
	if !ok {
		return
	}
	d, err := o.fixData(w, r, standing)
	if err != nil {
		o.Broke(w, err)
		return
	}
	o.Render(w, "plan_fix.html", d)
}

// goer is whoever leaves for Stripe's page of the card, or comes back from it.
func (o *Organization) goer(r *http.Request) string {
	user, _ := auth.UserFromContext(r.Context())
	return o.ID + "/" + user.ID
}

// cameBack answers whoever comes back from Stripe's page of the card. The look tries another
// card than the refused one, once.
func (o *Organization) cameBack(w http.ResponseWriter, r *http.Request, mark string) {
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	now := o.Behind.now()
	if missing(standing, now) {
		ctx, done := o.forStripe(r, payTime)
		defer done()
		release, away, err := o.looked(ctx, r)
		release()
		if err != nil && !errors.Is(err, errNoTurn) {
			o.failed(w, r, err)
			return
		}
		if away || err != nil {
			flash.Set(w, o.SecretKey, o.Root, "error", outOfReach)
		}
		if standing, err = o.Main.Standing(o.ID); err != nil {
			o.Broke(w, err)
			return
		}
		now = o.Behind.now()
	}
	r, ok := o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	since, _ := strconv.ParseInt(mark, 10, 64)
	switch {
	case missing(standing, now):
		kept, err := o.Main.Missing(o.ID)
		if err != nil {
			o.Broke(w, err)
			return
		}
		// Another card than the one they left with was asked with, and the one there was refused.
		if at, left := o.Behind.till.leftWith.LoadAndDelete(o.goer(r)); left && at.(service.Missing).Tried != kept.Tried && kept.Refused == standing.Card {
			o.back(w, r, fixPage(o.Root), "error", saidNoTo(at.(service.Missing)))
			return
		}
		o.toFix(w, r)
	case !holds(standing, now):
		o.over(w, r)
	// Also where the news of the card was first. A mark that is old says nothing.
	case standing.At(now).State == pay.Active:
		ends, err := o.Behind.endsUnpaid(o.ID, time.Unix(since, 0), standing.Disputed)
		switch {
		case err != nil:
			o.Broke(w, err)
		case now.Before(ends):
			o.paidAgain(w, r)
		default:
			http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
		}
	default:
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
	}
}

func (o *Organization) fixData(w http.ResponseWriter, r *http.Request, standing pay.Standing) (d handler.FixData, err error) {
	kept, err := o.Main.Missing(o.ID)
	if err != nil {
		return d, err
	}
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		return d, err
	}
	t, err := o.terms()
	if err != nil {
		return d, err
	}
	has, err := o.Main.InForce(o.ID)
	if err != nil {
		return d, err
	}
	now, since := o.Behind.now(), standing.Failed
	ends, err := o.Behind.endsUnpaid(o.ID, standing.Failed, standing.Disputed)
	if err != nil {
		return d, err
	}
	first := t.planOf(nil)
	then, err := o.then(first, nil, ends)
	if err != nil {
		return d, err
	}
	heading := "Fix your payment"
	if standing.Disputed { // there is nothing to fix: it was paid, and the bank decides
		heading = isDisputed
	}
	d = handler.FixData{PageData: o.underPlan(w, r, heading), Heading: heading, Press: uuid.NewString()}
	noCard := !standing.Disputed && !standing.Confirm && standing.Card.Kind == ""
	begins := "The payment failed. Everything still works."
	switch {
	case standing.Disputed:
		d.Says = "The payment of " + handler.Day(disputedPayment(standing)) + " is disputed, and the bank has taken the money back until that is decided."
		begins = "The payment was disputed. Everything still works."
	case standing.Confirm:
		d.Says = "Your bank wants you to confirm the payment of " + handler.Day(since) + "."
		begins = "The bank asks you to confirm the payment. Everything still works."
		d.Pay, d.Confirm = true, true
	case noCard:
		d.Says, d.Pay = noCardAny, true
	default:
		to := ""
		if c := kept.Refused; c.Kind != "" {
			to = " to " + handler.CardName(c.Kind, c.Brand, c.Last4)
		}
		// A card is named with the day on which it was refused, and with none where that isn't
		// kept: an older build wrote the row, and Stripe wasn't asked since.
		day := " on " + handler.Day(since)
		if kept.Refused.Kind != "" {
			day = ""
			if !kept.RefusedAt.IsZero() {
				day = " on " + handler.Day(kept.RefusedAt)
			}
		}
		d.Says = "The bank said no" + to + day + "."
		d.Pay = true
	}
	if d.Pay {
		if kept.Owed.Amount > 0 {
			d.Open = kept.Owed.Shown()
		}
		if standing.Card.Kind != "" {
			d.Card = handler.CardName(standing.Card.Kind, standing.Card.Brand, standing.Card.Last4)
			d.Same = !d.Confirm
		}
	}
	d.Next = []handler.FixStep{{Day: handler.Day(since), Says: begins}}
	from, err := o.Behind.countsFrom(o.ID, since)
	if err != nil {
		return d, err
	}
	if again := pay.TriesAgain(from); !standing.Disputed && !standing.Confirm && !noCard && !kept.Seventh && now.Before(again) {
		d.Next = append(d.Next, handler.FixStep{Day: handler.Day(again), Says: "We try again."})
	}
	goes := handler.Isolate(organization.Name) + " goes to the " + handler.Unmarked(first.Name) + " plan"
	what, nameShows := goesWith(has, then)
	goes += thenStops(nil, what, nameShows)
	if standing.Disputed {
		gone, err := o.Behind.lapsesOf(standing.Prices)
		if err != nil {
			return d, err
		}
		switch name := handler.Isolate(organization.Name); {
		case gone.back != "":
			// Compared with the plan that they go back to, and what stays beside it.
			staying := slices.DeleteFunc(slices.Clone(t.extras), func(b bought) bool { return slices.Contains(gone.stopIDs, b.extra.ID) })
			then, err := o.then(gone.to, staying, ends)
			if err != nil {
				return d, err
			}
			what, nameShows := goesWith(has, then)
			if gone.stopsEmail { // named by the extra that gives them
				what = slices.DeleteFunc(what, func(one string) bool { return one == "email" })
			}
			goes = name + " goes back to the " + gone.back + " plan" + thenStops(gone.stops, what, nameShows)
		case len(gone.stops) > 0:
			goes = gone.stopping() + ", and the " + gone.stays + " plan stays"
		}
	}
	d.Next = append(d.Next, handler.FixStep{Day: handler.Day(ends), Says: goes + ". Nothing is deleted."})
	return d, nil
}

// refusedCard is said of a card that was asked with and refused, and refusedAgain where one had
// been refused before for the same payment.
const (
	refusedCard  = "The bank said no. Nothing was charged."
	refusedAgain = "The bank said no again. Nothing was charged."
)

// saidNoTo says that a card was refused, after kept was as it was.
func saidNoTo(kept service.Missing) string {
	if kept.Refused.Kind == "" {
		return refusedCard
	}
	return refusedAgain
}

// Press has the bank asked again with the card there is, or leads to where it is confirmed. One
// press of a page asks once, however often it arrives.
func (o *Organization) Press(w http.ResponseWriter, r *http.Request) {
	// The page of the button can be older than the end of the plan.
	if had, err := o.Main.Standing(o.ID); err == nil && !holds(had, o.Behind.now()) {
		o.over(w, r)
		return
	}
	standing, ok := o.owing(w, r)
	if !ok {
		return
	}
	if standing.Disputed { // it was paid, and the bank has it
		o.toFix(w, r)
		return
	}
	press, err := uuid.Parse(r.PostFormValue("press"))
	if err != nil {
		press = uuid.New()
	}
	ctx, done := o.forStripe(r, payTime)
	defer done()
	release, unsure, err := o.looked(ctx, r)
	defer release()
	if errors.Is(err, errNoTurn) {
		o.back(w, r, fixPage(o.Root), "error", outOfReach)
		return
	}
	if err != nil {
		o.failed(w, r, err)
		return
	}
	no := "" // what is said where the bank refused
	if !unsure {
		// The look may have paid it, with a card that was changed meanwhile.
		var page string
		if page, no, unsure, err = o.try(ctx, press.String()); err != nil {
			o.Broke(w, err)
			return
		}
		if page != "" {
			r, ok := o.anew(w, r, roles.ChangePlan)
			if !ok {
				return
			}
			http.Redirect(w, r, page, http.StatusSeeOther)
			return
		}
	}
	// Whatever the answer was, or where it was lost, it is read how it stands now.
	looked := o.Behind.askAll(ctx, o.ID, why{})
	now, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	r, ok = o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	switch {
	case !holds(now, o.Behind.now()):
		o.over(w, r)
	case !missing(now, o.Behind.now()):
		o.paidAgain(w, r)
	case unsure || looked != nil:
		o.back(w, r, fixPage(o.Root), "error", outOfReach)
	case no != "":
		o.back(w, r, fixPage(o.Root), "error", no)
	default:
		o.toFix(w, r)
	}
}

// try has the open payment tried once for a press, where one is still open. page is where it is
// confirmed, no what is said where the bank refused it, and unsure that nothing is known of what became of
// it. The organization's turn is held.
func (o *Organization) try(ctx context.Context, press string) (page, no string, unsure bool, err error) {
	kept, err := o.Main.Missing(o.ID)
	if err != nil || kept.Invoice == "" {
		return "", "", false, err
	}
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		return "", "", false, err
	}
	got, err := o.till().PayAgain(ctx, strings.Join([]string{"press", kept.Invoice, press}, "/"), kept.Invoice)
	switch {
	case errors.Is(err, pay.ErrNothingToPay):
		return "", "", false, nil
	case err != nil:
		o.unanswered("trying the open payment", err)
		return "", "", true, nil
	case got.Outcome == pay.ToConfirm:
		return got.Page, "", false, nil
	}
	refused := got.Outcome == pay.Refused
	if refused {
		no = saidNoTo(kept)
	}
	return "", no, false, o.Main.MissingTried(o.ID, standing.Card, kept.Seventh, refused)
}

// FixCard sends an owner to Stripe's page of the card, which leads back to the page that puts
// the payment right.
func (o *Organization) FixCard(w http.ResponseWriter, r *http.Request) {
	standing, ok := o.owing(w, r)
	if !ok {
		return
	}
	if standing.Disputed {
		o.toFix(w, r)
		return
	}
	ctx, done := o.forStripe(r, payTime)
	defer done()
	release, ok := o.inTurn(ctx, w, r, fixPage(o.Root))
	defer release()
	if !ok {
		return
	}
	kept, err := o.Main.Missing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	o.Behind.till.leftWith.Store(o.goer(r), kept)
	back := strings.TrimRight(o.BaseURL, "/") + fixPage(o.Root) + "?" + cameFrom + "=" + strconv.FormatInt(standing.Failed.Unix(), 10)
	url, err := o.cardPage(ctx, r, standing.Customer, back)
	if r, ok = o.anew(w, r, roles.ChangePlan); !ok {
		return
	}
	if err != nil {
		o.unanswered("the page of the card", err)
		o.back(w, r, fixPage(o.Root), "error", pageShut)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}
