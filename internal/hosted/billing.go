package hosted

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Payment and invoices: what was asked for and what became of it, the card and the receipts,
// and the way out of a plan. Stripe is asked for the invoices, the receipts and the page of the
// card; all else is what is known here, so that it stands where Stripe doesn't answer.

const (
	fromCard = "card" // the mark of the way back from Stripe's page
	// invoicesAtOnce has years on one page: most have none to turn.
	invoicesAtOnce = 100
)

// billingPage is the address of the page of payment and invoices.
func (o *Organization) billingPage() string { return o.Root + "/admin/plan/payment" }

// notReached is said where Stripe didn't answer a press, and so nothing is known of what holds.
const notReached = "We can't reach our payment provider right now. Look again in a few minutes."

// planHasEnded is said on the page of payment to whoever presses a button of a plan that is over.
const planHasEnded = "Your plan has ended."

// ends says that nothing is paid after the month that runs.
func ends(s pay.Standing) bool {
	return len(s.Next) == 0 && !s.NextAt.IsZero() && !s.NextAt.After(s.PaidUntil)
}

// live says that something is paid for: a plan, or an extra.
func (t terms) live(now time.Time) bool { return paid(t.standing, now) && len(t.current()) > 0 }

// Billing is the page of payment and invoices.
func (o *Organization) Billing(w http.ResponseWriter, r *http.Request) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	// Whoever comes back from the page of the card sees at once what was chosen there.
	if r.URL.Query().Get("from") == fromCard {
		if standing, err := o.Main.Standing(o.ID); err == nil && paid(standing, o.Behind.now()) {
			release, _, err := o.looked(ctx, r) // without an answer what is known stays
			release()
			if err != nil && !errors.Is(err, errNoTurn) {
				o.failed(w, r, err)
				return
			}
		}
	}
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	may, err := o.Main.InForce(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	name := handler.Isolate(organization.Name)
	d := handler.BillData{Says: name + " is on the " + may.Name + " plan."}
	switch {
	case forBank(t.change): // nothing comes before the owner did it, as the page of the plan says
		d.Confirm, d.ConfirmBy = o.bankWaits(t)
	case t.toConfirm():
		d.Changing = beingConfirmed
	}
	if t.standing.Customer != "" {
		o.invoices(ctx, r, &d, t.standing.Customer)
	}
	if t.standing.State != pay.Late { // an invoice is open also while the bank is waited for
		d.Open = ""
	}
	if t.live(o.Behind.now()) {
		if err := o.payment(ctx, r, &d, t, name); err != nil {
			o.Broke(w, err)
			return
		}
		if d.Away && d.Changing != "" {
			d.Changing = notReached + " " + d.Changing
		}
	} else {
		d.Plans = o.Root + "/admin/plan/choose"
		d.Nothing = !d.Away && len(d.Invoices) == 0
	}
	r, ok := o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	d.PageData = o.knowing(t.standing).underPlan(w, r, "Payment and invoices")
	o.Render(w, "plan_billing.html", d)
}

// beingConfirmed is said of a choice that Stripe hasn't taken yet.
const beingConfirmed = "Your change is being confirmed. It usually takes a few seconds, and you can leave this page."

// invoices puts the list of a customer on the page, a page of it at a time. A draft isn't one
// yet.
func (o *Organization) invoices(ctx context.Context, r *http.Request, d *handler.BillData, customer string) {
	all, err := o.invoicesOf(ctx, customer)
	if err != nil {
		d.Away = true
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	var open pay.Money
	for _, one := range all {
		if one.State == pay.InvoiceOpen {
			open.Amount, open.Currency = open.Amount+one.Sum.Amount, one.Sum.Currency
		}
	}
	if open.Amount > 0 {
		d.Open = open.Shown()
	}
	d.Pager, d.URL = handler.NewPagination(page, invoicesAtOnce, len(all)), o.billingPage()+"?size="+strconv.Itoa(invoicesAtOnce)+"&page="
	if len(all) == 0 {
		return
	}
	for _, one := range all[d.Pager.From-1 : d.Pager.To] {
		row := handler.BillRow{Date: handler.FullDay(one.At), Sum: one.Sum.Shown(), State: stateOf(one)}
		if one.PDF != "" {
			row.File = o.Root + "/admin/plan/invoices/" + one.ID
		}
		d.Invoices = append(d.Invoices, row)
	}
}

// invoicesOf are those of a customer that stand for something: not the ones that Stripe still
// works on.
func (o *Organization) invoicesOf(ctx context.Context, customer string) ([]pay.Invoice, error) {
	all, err := o.till().Invoices(ctx, customer)
	if errors.Is(err, pay.ErrMissing) { // Stripe has no such customer, so no invoice either
		return nil, nil
	}
	if err != nil {
		o.unanswered("the invoices", err)
		return nil, err
	}
	return slices.DeleteFunc(all, func(one pay.Invoice) bool { return one.State == pay.InvoiceUnsure }), nil
}

// unanswered logs what Stripe didn't answer, unless somebody just stopped waiting.
func (o *Organization) unanswered(what string, err error) {
	if !errors.Is(err, context.Canceled) {
		log.Printf("organization %s: %s: %v", o.ID, what, err)
	}
}

func stateOf(i pay.Invoice) string {
	switch {
	case i.State == pay.InvoiceOpen:
		return "not paid"
	case i.State == pay.InvoiceClosed:
		return "closed"
	case i.State == pay.InvoiceNotCharged:
		return "not charged"
	case i.State != pay.InvoicePaid:
		return "unknown" // nothing but one that was paid reads as paid
	case i.Disputed:
		return "disputed"
	case i.PaidBack.Amount <= 0:
		return "paid"
	case i.PaidBack.Amount < i.Sum.Amount:
		return "partly paid back"
	}
	return "paid back"
}

// named is these prices in words, the plan before its extras, and what they cost a month.
func (t terms) named(prices []pay.Price) (what []string, sum pay.Money) {
	var extras []string
	for _, one := range prices {
		if p, is := t.planFor(one); is {
			what = append(what, handler.Unmarked(p.Name)+" plan")
		} else if i := slices.IndexFunc(t.extras, func(b bought) bool { return b.price.Product == one.Product }); i >= 0 {
			extras = append(extras, handler.Unmarked(t.extras[i].extra.Name))
		}
	}
	return append(what, extras...), pay.Sum("", prices)
}

// ending says that nothing is wanted from the 1st on, by what is noted and not by Stripe's copy
// alone: what waits to be asked of Stripe counts.
func (t terms) ending() bool {
	// The stop of the last thing beside a plan that goes on is no cancelling of the plan, while it
	// waits to be asked of Stripe.
	stop := pending(t.change) && t.change.Kind == service.ChangeLess && t.price != nil &&
		slices.ContainsFunc(t.extras, func(one bought) bool { return one.extra.ID == t.change.Plan })
	return t.note != nil && len(t.note) == 0 && !t.begun && !stop
}

// payment puts on the page how a plan is paid and the way out of it.
func (o *Organization) payment(ctx context.Context, r *http.Request, d *handler.BillData, t terms, name string) (err error) {
	what, sum := t.named(t.current())
	now := o.Behind.now()
	turn := t.standing.Turn(now)
	last := turn.AddDate(0, 0, -1)
	d.Paid = true
	d.Card = handler.CardName(t.standing.Card.Kind, t.standing.Card.Brand, t.standing.Card.Last4)
	if email, err := o.till().Receipts(ctx, t.standing.Customer); err != nil {
		o.unanswered("where the receipts go", err)
	} else {
		d.Receipts = email
		if user, _ := auth.UserFromContext(r.Context()); !strings.EqualFold(email, user.Username) {
			d.SendToMe = true
		}
	}
	if t.ending() {
		until := what[0]
		if t.price == nil { // an extra alone is the plan that is cancelled
			until += " plan"
		}
		d.Says = until + " until " + handler.FullDay(last) + "."
		d.Next = "None"
		d.Ends = "Your plan ends on " + handler.Day(last) + ". After that " + name + " is on " + t.planOf(nil).Name + ", and nothing is deleted."
		d.KeepHidden = pending(t.change) && t.change.Kind == service.ChangeMore
		return nil
	}
	d.Says = sqlfile.List(what) + ", " + sum.Shown() + " every month."
	d.Next = handler.FullDay(turn)
	if len(t.note) > 0 && !t.begun && !pay.SamePrices(t.note, t.current()) {
		then, cost := t.named(t.note)
		d.Then = sqlfile.List(then) + " from " + handler.Day(turn) + ", " + cost.Shown() + " every month."
		d.Next += ", " + cost.Shown()
	}
	// What was stopped by itself says until when it works, on every page that shows what goes on.
	var stopping []string
	for _, one := range t.extras {
		if t.ends(one) {
			stopping = append(stopping, handler.Unmarked(one.extra.Name))
		}
	}
	if len(stopping) > 0 {
		d.Then = strings.TrimSpace(d.Then + " " + sqlfile.List(stopping) + " until " + handler.Day(last) + ".")
	}
	kept := "the plan"
	if len(t.extras) > 0 && t.price != nil {
		kept += " and its extras"
	}
	d.Keeps = "You keep " + kept + " until " + handler.Day(last) + "."
	if pay.Turning(turn, now) {
		d.Keeps = "If you cancel, the plan ends at once."
	}
	d.Cancel = true
	d.Ask, err = o.cancelQuestion(t, name)
	return err
}

// cancelQuestion is what is asked before a plan is cancelled. In the first hours of a month the
// one that was paid for is over, and nothing of the new one is, so it ends at once.
func (o *Organization) cancelQuestion(t terms, name string) (handler.Question, error) {
	now := o.Behind.now()
	turn, first := t.standing.Turn(now), t.planOf(nil).Name
	text := "You keep the plan and its extras until " + handler.Day(turn.AddDate(0, 0, -1)) + ". After that " +
		name + " is on " + first + ", and nothing is deleted."
	if len(t.extras) == 0 || t.price == nil {
		text = strings.Replace(text, " and its extras", "", 1)
	}
	if pay.Turning(turn, now) {
		text = "The plan ends at once. " + name + " is then on " + first + ", and nothing is deleted."
	}
	if then, is := t.noted(); is {
		text += " The change to the " + handler.Unmarked(then.Name) + " plan is dropped."
	}
	// The extras end with the plan, so none of them stays.
	stops, err := o.stops(t.planOf(nil), nil, pay.MonthBegins(turn))
	return handler.Question{Title: "Cancel the plan?", Text: text, Yes: "Cancel the plan", No: "Keep the plan", Stops: stops}, err
}

// Invoice sends an owner on to the file of an invoice of the organization's own. Its address at
// Stripe stands in no page of ours and in nothing that a browser keeps.
func (o *Organization) Invoice(w http.ResponseWriter, r *http.Request) {
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	if standing.Customer == "" {
		o.NotFound(w, r)
		return
	}
	ctx, done := o.forStripe(r, payTime)
	defer done()
	all, err := o.invoicesOf(ctx, standing.Customer)
	r, ok := o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	if err != nil {
		o.back(w, r, o.billingPage(), "error", "That invoice can't be had right now. Try again in a few minutes.")
		return
	}
	id := chi.URLParam(r, "invoice")
	i := slices.IndexFunc(all, func(one pay.Invoice) bool { return one.ID == id && one.PDF != "" })
	if i < 0 {
		o.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, all[i].PDF, http.StatusSeeOther)
}

// payer is the organization that pays. For any other the answer is the page, and ok is false.
func (o *Organization) payer(w http.ResponseWriter, r *http.Request) (standing pay.Standing, ok bool) {
	standing, err := o.Main.Standing(o.ID)
	switch {
	case err != nil:
		o.Broke(w, err)
	case !paid(standing, o.Behind.now()):
		http.Redirect(w, r, o.billingPage(), http.StatusSeeOther)
	default:
		return standing, true
	}
	return standing, false
}

// inTurn takes the turn for a press that asks no look first, and asks in it what the front door
// asked (payTurn). Where ok is false the answer is given: without the turn it goes back to page.
func (o *Organization) inTurn(ctx context.Context, w http.ResponseWriter, r *http.Request, page string) (release func(), ok bool) {
	release, err := o.payTurn(ctx, r, o.Behind.till.looks, nil)
	switch {
	case errors.Is(err, errNoTurn):
		o.back(w, r, page, "error", couldNotBe)
	case err != nil:
		o.failed(w, r, err)
	default:
		return release, true
	}
	return release, false
}

// BillCard sends an owner to Stripe's page of the card, which leads back to ours.
func (o *Organization) BillCard(w http.ResponseWriter, r *http.Request) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	release, ok := o.inTurn(ctx, w, r, o.billingPage())
	defer release()
	if !ok {
		return
	}
	standing, ok := o.payer(w, r)
	if !ok {
		return
	}
	url, err := o.cardPage(ctx, r, standing.Customer, strings.TrimRight(o.BaseURL, "/")+o.billingPage()+"?from="+fromCard)
	// Stripe was asked: whatever it answered, it is to whoever may still have it.
	r, ok = o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	if err != nil {
		o.unanswered("the page of the card", err)
		o.back(w, r, o.billingPage(), "error", pageShut)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// pageShut is said where Stripe didn't open a page of its own.
var pageShut = handler.PayShut(false)

// SendReceipts has the receipts go to whoever presses, and nowhere that a form names.
func (o *Organization) SendReceipts(w http.ResponseWriter, r *http.Request) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	release, ok := o.inTurn(ctx, w, r, o.billingPage())
	defer release()
	if !ok {
		return
	}
	standing, ok := o.payer(w, r)
	if !ok {
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	if err := o.till().SendReceipts(ctx, standing.Customer, user.Username); err != nil {
		o.unanswered("where the receipts go", err)
		// It may have been done all the same, so nothing is said of where they go now.
		flash.Set(w, o.SecretKey, o.Root, "error", notReached)
	}
	http.Redirect(w, r, o.billingPage(), http.StatusSeeOther)
}

// Cancel has the plan and its extras end with the month that was paid for, once somebody has
// said yes to the question. It is written down as every choice is, and done by the same way.
func (o *Organization) Cancel(w http.ResponseWriter, r *http.Request) {
	if _, ok := o.payer(w, r); !ok {
		return
	}
	to := func() { http.Redirect(w, r, o.billingPage(), http.StatusSeeOther) }
	if handler.Unasked(r) { // a question writes nothing, and asks Stripe nothing
		t, err := o.terms()
		if err != nil {
			o.Broke(w, err)
			return
		}
		organization, err := o.Main.Organization(o.ID)
		if err != nil {
			o.Broke(w, err)
			return
		}
		if !t.live(o.Behind.now()) || t.ending() {
			to()
			return
		}
		question, err := o.cancelQuestion(t, handler.Isolate(organization.Name))
		if err != nil {
			o.Broke(w, err)
			return
		}
		o.knowing(t.standing).ask(w, r, "Plan", "plan", handler.AskData{Question: question,
			Below: "plan/cancel", Back: "plan/payment"})
		return
	}
	ctx, done := o.forStripe(r, payTime)
	defer done()
	// Where Stripe doesn't answer, the end is written down all the same, and a later look does
	// it.
	release, _, err := o.looked(ctx, r)
	defer release()
	switch {
	case errors.Is(err, errNoTurn): // without the organization's turn nothing is written
		o.back(w, r, o.billingPage(), "error", couldNotBe)
		return
	case err != nil:
		o.failed(w, r, err)
		return
	}
	t, err := o.terms()
	if err != nil {
		o.Broke(w, err)
		return
	}
	// One that ends already is cancelled again all the same: it counts from now (finishOne).
	if !t.live(o.Behind.now()) {
		to()
		return
	}
	at := o.Behind.now()
	turn := t.standing.Turn(at)
	change := service.PaidChange{Key: uuid.NewString(), Kind: service.ChangeLess, Plan: t.planOf(nil).ID,
		Turn: turn, Until: confirmableUntil(at, turn), Before: t.note, After: []pay.Price{}, Held: t.current()}
	o.later(ctx, w, r, t, change, o.billingPage())
}
