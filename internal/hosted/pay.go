package hosted

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// An owner chooses a plan and pays for it at Stripe. What a form sends says which plan and
// which extras and nothing else: the prices, the day and who pays are read here. Whether
// something was paid only Background.Look says.

const (
	// payTime is for all that is asked of Stripe for one answer together.
	payTime = 10 * time.Second
	// paidMark and leftMark are in the addresses that Stripe leads back to. They say nothing
	// about a payment.
	paidMark, leftMark = "paid", "left"
)

// paying is what a Background keeps in memory of those who choose a plan, under Background.mu.
type paying struct {
	// turns has the presses of one organization take turns.
	turns map[string]*orgTurn
	// named are, of each person in an organization, the prices that a page has named to them,
	// with the day of the next payment that it named.
	named map[string]map[string]time.Time
	// awaited are the organizations that AwaitPayment looks at.
	awaited map[string]bool
}

// paid says that an organization has paid for a plan, and is paying for it.
func paid(s pay.Standing) bool {
	return s.Subscription != "" && (s.State == pay.Active || s.State == pay.Late)
}

// subscribed says that there is a subscription that may yet go on, so that no other is begun.
func subscribed(s pay.Standing) bool {
	return s.Subscription != "" && s.State != pay.Ended && s.State != pay.NotBegun
}

// errPaid is that what was to be paid was paid already, on a page that was opened before;
// errChanged that what is sold is not what was chosen any more.
var (
	errPaid    = errors.New("paid already")
	errChanged = errors.New("what is sold has changed")
)

func (o *Organization) till() Till {
	if o.Behind == nil {
		return nil
	}
	return o.Behind.o.Till
}

// forStripe is for the questions of one answer: it goes on where the browser leaves, and ends
// after payTime or at a stop.
func (o *Organization) forStripe(r *http.Request) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), payTime)
	ctx, done := o.Behind.endedByStop(ctx)
	return ctx, func() { done(); cancel() }
}

// choice is what somebody wants to pay for.
type choice struct {
	organization service.Organization
	plan         service.Plan
	offered      []service.Extra // all extras on sale
	ticked       []string        // the ids of those that were ticked and are on sale
}

func (c choice) prices() []string {
	all := []string{c.plan.Price}
	for _, one := range c.offered {
		if slices.Contains(c.ticked, one.ID) {
			all = append(all, one.Price)
		}
	}
	return all
}

// chosen is the plan of the address, where it can be bought by this organization.
func (o *Organization) chosen(r *http.Request) (c choice, sold bool, err error) {
	if c.organization, err = o.Main.Organization(o.ID); err != nil {
		return c, false, err
	}
	plans, extras, err := o.Main.OnSale()
	if err != nil {
		return c, false, err
	}
	c.offered = extras
	for _, one := range plans {
		if one.ID == chi.URLParam(r, "plan") && one.ID != c.organization.Plan && one.Sum.Amount > 0 {
			c.plan, sold = one, true
		}
	}
	return c, sold, nil
}

// elsewhere answers where there is nothing to pay on the page of a plan: it is not sold, or a
// plan is paid already.
func (o *Organization) elsewhere(w http.ResponseWriter, r *http.Request) (c choice, gone bool) {
	c, sold, err := o.chosen(r)
	if err != nil {
		o.Broke(w, err)
		return c, true
	}
	standing, err := o.Main.Standing(o.ID)
	switch {
	case err != nil:
		o.Broke(w, err)
	case subscribed(standing):
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
	case !sold:
		http.Redirect(w, r, o.Root+"/admin/plan/choose", http.StatusSeeOther)
	default:
		return c, false
	}
	return c, true
}

// PayPage is the page before the payment page: what is paid, today and every month.
func (o *Organization) PayPage(w http.ResponseWriter, r *http.Request) {
	if o.paysAlready(w, r) {
		return
	}
	if c, gone := o.elsewhere(w, r); !gone {
		o.showPay(w, r, c, payShows{})
	}
}

// payShows is what the page before the payment says beside the sums.
type payShows struct {
	closed, wasOpen, withdrawn bool
}

func (o *Organization) showPay(w http.ResponseWriter, r *http.Request, c choice, says payShows) {
	now := o.Behind.now()
	next := pay.NextPayment(now)
	today := pay.DaysLeft(c.plan.Sum, now)
	d := handler.PayData{
		PageData: o.Shell(w, r, "Upgrade to the "+handler.Unmarked(c.plan.Name)+" plan", "plan"),
		Plan:     handler.Unmarked(c.plan.Name),
		Action:   o.Root + "/admin/plan/choose/" + c.plan.ID,
		Cancel:   o.Root + "/admin/plan/choose",
		Every:    c.plan.Sum.Shown(),
		Today:    handler.TodaySays(today.Shown(), today.MaybeLater()),
		Next:     handler.FullDay(next),
		Closed:   says.closed, WasOpen: says.wasOpen,
	}
	if says.withdrawn {
		d.Withdrawn = handler.ExtraWithdrawn
	}
	for _, one := range c.offered {
		sum := pay.DaysLeft(one.Sum, now)
		d.Extras = append(d.Extras, handler.ExtraPick{ExtraOffer: offerOf(one), Today: sum.Shown(), Ticked: slices.Contains(c.ticked, one.ID)})
	}
	if !says.closed { // which names no sum of today, and no day
		o.name(r, c, next)
	}
	o.Render(w, "plan_pay.html", d)
}

func offerOf(x service.Extra) handler.ExtraOffer {
	offer := handler.ExtraOffer{ID: x.ID, Name: handler.Unmarked(x.Name), Price: x.Sum.Shown(),
		Gives:  handler.Gives(x.Forms, x.Users, x.Messages, x.Emails),
		Emails: x.Emails > 0 && x.Forms+x.Users+x.Messages == 0}
	offer.Each = offer.Gives
	if offer.Emails {
		offer.Each = sender.Count(x.Emails)
	}
	return offer
}

// who is whom a page names prices to.
func (o *Organization) who(r *http.Request) string {
	user, _ := auth.UserFromContext(r.Context())
	return o.ID + "/" + user.ID
}

// name notes the prices that a page names, the plan's and every extra's, and the day.
func (o *Organization) name(r *http.Request, c choice, next time.Time) {
	who, b := o.who(r), o.Behind
	b.mu.Lock()
	defer b.mu.Unlock()
	named := b.paying.named[who]
	if named == nil {
		named = map[string]time.Time{}
		b.paying.named[who] = named
	}
	for price, day := range named {
		if !day.After(b.now()) {
			delete(named, price)
		}
	}
	named[c.plan.Price] = next
	for _, one := range c.offered {
		named[one.Price] = next
	}
}

// wasNamed says that every price of the choice was named to whoever sent r, with the day that
// the next payment is on now. Until then it can only have got cheaper.
func (o *Organization) wasNamed(r *http.Request, c choice) bool {
	who, b := o.who(r), o.Behind
	next := pay.NextPayment(b.now())
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, price := range c.prices() {
		if day, is := b.paying.named[who][price]; !is || !day.Equal(next) {
			return false
		}
	}
	return true
}

// Pay leads to the payment page of what was chosen. It can be pressed twice, and by two owners:
// there is one page that can be paid.
func (o *Organization) Pay(w http.ResponseWriter, r *http.Request) {
	if o.paysAlready(w, r) {
		return
	}
	c, gone := o.elsewhere(w, r)
	if gone {
		return
	}
	_ = r.FormValue("extra") // reads the form, whatever its type
	withdrawn := false
	for _, id := range r.PostForm["extra"] {
		if slices.ContainsFunc(c.offered, func(x service.Extra) bool { return x.ID == id }) {
			c.ticked = append(c.ticked, id)
		} else {
			withdrawn = true
		}
	}
	if withdrawn || !o.wasNamed(r, c) {
		o.showPay(w, r, c, payShows{withdrawn: withdrawn})
		return
	}
	ctx, done := o.forStripe(r)
	defer done()
	url, wasOpen, err := o.openPage(ctx, r, c)
	switch {
	case err == nil:
		http.Redirect(w, r, url, http.StatusSeeOther)
	case errors.Is(err, errPaid):
		http.Redirect(w, r, o.Root+"/admin/plan?"+paidMark+"=1", http.StatusSeeOther)
	case errors.Is(err, errChanged):
		if now, gone := o.elsewhere(w, r); !gone {
			now.ticked = c.ticked
			o.showPay(w, r, now, payShows{})
		}
	default:
		log.Printf("organization %s: the payment page: %v", o.ID, err)
		o.showPay(w, r, c, payShows{closed: true, wasOpen: wasOpen})
	}
}

// openPage is the address of the payment page of a choice: the one that is open for it, or else
// a new one, after whatever was open before was ended. wasOpen says that somebody was led to a
// page before, which may have been paid.
func (o *Organization) openPage(ctx context.Context, r *http.Request, c choice) (url string, wasOpen bool, err error) {
	release, ok := o.Behind.turnIn(ctx, o.Behind.paying.turns, o.ID)
	if !ok {
		return "", true, ctx.Err() // another press is at it, which may be led there
	}
	defer release()
	kept, err := o.Main.Checkout(o.ID)
	if err != nil {
		return "", true, err
	}
	wasOpen = kept.Page != ""
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		return "", wasOpen, err
	}
	if subscribed(standing) {
		return "", wasOpen, errPaid
	}
	prices := c.prices()
	same := kept.Key != "" && kept.Plan == c.plan.ID && sameSet(kept.Extras, c.ticked) && sameSet(kept.Prices, prices)
	if !same {
		if err := o.endPage(ctx, kept, standing.Customer); err != nil {
			return "", wasOpen, o.paidMeanwhile(err)
		}
		user, _ := auth.UserFromContext(r.Context())
		kept = service.Checkout{Key: uuid.NewString(), By: user.ID, Plan: c.plan.ID, Extras: c.ticked, Prices: prices, Since: o.Behind.now()}
		// Before the first question, so that what is asked for and not answered is known.
		if err := o.Main.KeepCheckout(o.ID, kept); err != nil {
			return "", wasOpen, err
		}
	}
	customer := standing.Customer
	if customer == "" {
		user, _ := auth.UserFromContext(r.Context())
		if customer, err = o.till().Customer(ctx, "customer/"+o.ID, o.ID, user.Username); err != nil {
			return "", wasOpen, err
		}
		if err := o.Main.KeepCustomer(o.ID, customer); err != nil {
			return "", wasOpen, err
		}
	}
	page, err := o.till().Checkout(ctx, kept.Key, o.order(customer, kept.Key, prices))
	switch {
	case errors.Is(err, pay.ErrRequest):
		return "", wasOpen, o.whatIsSold(ctx, c, err)
	case err != nil:
		return "", wasOpen, o.paidMeanwhile(err)
	}
	if page.ID != kept.Page {
		kept.Back = time.Time{}
	}
	kept.Page, kept.URL, kept.Until = page.ID, page.URL, page.Until
	if err := o.Main.KeepCheckout(o.ID, kept); err != nil {
		return "", wasOpen, err
	}
	return page.URL, wasOpen, nil
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// order is what a payment page is asked with. Its addresses are those of the service as it is
// set up, whatever host a request names.
func (o *Organization) order(customer, key string, prices []string) pay.Order {
	plan := strings.TrimRight(o.BaseURL, "/") + o.Root + "/admin/plan"
	return pay.Order{Customer: customer, Organization: o.ID, Prices: prices,
		Back: plan + "?" + paidMark + "=1", Left: plan + "/choose?" + leftMark + "=" + markOf(key)}
}

// markOf names a way to the payment page in an address without giving its key away, so that
// an old link ends no page but its own.
func markOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// paidMeanwhile is errPaid where Stripe said that a page was paid, and else err.
func (o *Organization) paidMeanwhile(err error) error {
	var already pay.PaidAlready
	if errors.As(err, &already) {
		return errPaid
	}
	return err
}

// endPage has whatever is open of the way that was kept paid no more. customer is "" where
// Stripe was never asked for a page. One that was paid is errPaid.
func (o *Organization) endPage(ctx context.Context, kept service.Checkout, customer string) error {
	page := kept.Page
	// Asked for and never answered: it may be there all the same.
	if page == "" && kept.Key != "" && customer != "" {
		found, err := o.till().Checkout(ctx, kept.Key, o.order(customer, kept.Key, kept.Prices))
		switch {
		case errors.Is(err, pay.ErrRequest): // Stripe would make none, so none was there
		case err != nil:
			return err
		default:
			page = found.ID
		}
	}
	if page == "" {
		return nil
	}
	end, err := o.till().EndCheckout(ctx, page)
	switch {
	case errors.Is(err, pay.ErrMissing):
		return nil
	case err != nil:
		return err
	case end.State == pay.PagePaid:
		return errPaid
	case end.State != pay.PageEnded:
		return pay.ErrAway
	}
	return nil
}

// whatIsSold reads again what is sold, after Stripe refused a page: a price may be another one
// there by now. It is errChanged where the choice is not what it was.
func (o *Organization) whatIsSold(ctx context.Context, c choice, refused error) error {
	b := o.Behind
	select {
	case b.till.turn <- struct{}{}:
	case <-ctx.Done():
		return refused
	}
	err := b.takeOver(ctx, true)
	<-b.till.turn
	if err != nil {
		return errors.Join(refused, err)
	}
	plans, extras, err := o.Main.OnSale()
	if err != nil {
		return err
	}
	now := choice{offered: extras, ticked: c.ticked}
	for _, one := range plans {
		if one.ID == c.plan.ID {
			now.plan = one
		}
	}
	if !sameSet(now.prices(), c.prices()) {
		return errChanged
	}
	return refused
}

// ChoosePlan is the page of the plans that are sold.
func (o *Organization) ChoosePlan(w http.ResponseWriter, r *http.Request) {
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	left := false
	if mark := r.URL.Query().Get(leftMark); mark != "" && !subscribed(standing) {
		var back bool
		if left, back = o.leftUnpaid(r, mark); back {
			http.Redirect(w, r, o.Root+"/admin/plan?"+paidMark+"=1", http.StatusSeeOther)
			return
		}
	}
	sold, extras, err := o.Main.OnSale()
	if err != nil {
		o.Broke(w, err)
		return
	}
	theirs := func(p service.Plan) bool { return p.ID == organization.Plan }
	if !slices.ContainsFunc(sold, theirs) { // they keep one that is not sold any more
		all, err := o.Main.Plans()
		if err != nil {
			o.Broke(w, err)
			return
		}
		if at := slices.IndexFunc(all, theirs); at >= 0 {
			one := all[at]
			after := slices.IndexFunc(sold, func(p service.Plan) bool { return p.Place > one.Place })
			if after < 0 {
				after = len(sold)
			}
			sold = slices.Insert(sold, after, one)
		}
	}
	d := handler.ChooseData{PageData: o.Shell(w, r, "Choose a plan", "plan"), Left: left}
	var has terms
	if paid(standing) {
		if has, err = o.terms(); err != nil {
			o.Broke(w, err)
			return
		}
		theirs = func(p service.Plan) bool { return p.ID == has.plan.ID }
	}
	for _, one := range sold {
		card := handler.PlanCard{ID: one.ID, Name: handler.Unmarked(one.Name), Theirs: theirs(one), Lines: lines(one.Plan, one.Plan)}
		if one.Sum.Currency != "" {
			card.Price = one.Sum.Shown()
		}
		switch {
		case card.Theirs || !one.OnSale:
		case standing.State == pay.Active && subscribed(standing):
			card.To, card.Down = o.Root+"/admin/plan/choose/"+one.ID, !isMore(has, one)
		case one.Sum.Amount > 0 && !subscribed(standing):
			card.To = o.Root + "/admin/plan/choose/" + one.ID
		}
		d.Plans = append(d.Plans, card)
	}
	for _, one := range extras {
		d.Extras = append(d.Extras, offerOf(one))
	}
	o.Render(w, "plan_choose.html", d)
}

// leftUnpaid ends the page that somebody came back from without paying, and says whether
// Stripe said that nothing was paid on it; or paid, that it was.
func (o *Organization) leftUnpaid(r *http.Request, mark string) (unpaid, wasPaid bool) {
	ctx, done := o.forStripe(r)
	defer done()
	release, ok := o.Behind.turnIn(ctx, o.Behind.paying.turns, o.ID)
	if !ok {
		return false, false
	}
	defer release()
	kept, err := o.Main.Checkout(o.ID)
	if err != nil || kept.Page == "" || markOf(kept.Key) != mark {
		if err != nil {
			log.Printf("organization %s: %v", o.ID, err)
		}
		return false, false
	}
	switch err := o.endPage(ctx, kept, ""); {
	case errors.Is(err, errPaid):
		return false, true
	case err != nil:
		log.Printf("organization %s: the payment page that was left: %v", o.ID, err)
		return false, false
	}
	return true, false
}

// confirming has Stripe asked for an owner who is back from the payment page, and says on d
// where that payment isn't confirmed yet. Where it has just been confirmed, the address that
// Stripe led to is left for the plain one, and done says so; on the plain one said is what the
// page says once.
func (o *Organization) confirming(w http.ResponseWriter, r *http.Request, d *handler.PlanData) (said string, done bool) {
	if o.till() == nil || !o.Can(r, roles.ChangePlan) {
		return "", false
	}
	kept, err := o.Main.Checkout(o.ID)
	if err != nil {
		o.Broke(w, err)
		return "", true
	}
	if kept.Back.IsZero() && kept.Page != "" && r.URL.Query().Has(paidMark) {
		kept.Back = o.Behind.now()
		if err := o.Main.KeepCheckout(o.ID, kept); err != nil {
			o.Broke(w, err)
			return "", true
		}
	}
	if kept.Back.IsZero() {
		return "", false
	}
	// Counted before Stripe is asked: from then on they may be let in at any moment.
	waiting := o.messagesWaiting()
	standing, err := o.Main.Standing(o.ID)
	var unsure error
	if err == nil && !paid(standing) {
		ctx, over := o.forStripe(r)
		unsure = o.Behind.Look(ctx, o.ID)
		over()
		standing, err = o.Main.Standing(o.ID)
	}
	switch {
	case err != nil:
		o.Broke(w, err)
		return "", true
	case paid(standing):
		if said, err = o.confirmed(r, kept.Key, waiting); err != nil {
			o.Broke(w, err)
			return "", true
		}
		if !r.URL.Query().Has(paidMark) {
			return said, false
		}
		flash.Set(w, o.SecretKey, o.Root, "success", said)
		http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
		return "", true
	case unsure == nil && o.Behind.now().After(kept.Until): // it can't be paid, and wasn't
		if err := o.Main.CheckoutOver(o.ID, kept.Key); err != nil {
			log.Printf("organization %s: %v", o.ID, err)
		}
	default:
		o.Behind.AwaitPayment(o.ID)
		d.Waits = true
	}
	return "", false
}

// offers puts on the page of the plan what there is where something is sold: the button to
// the plans for an owner, and for anybody else who has it.
func (o *Organization) offers(d *handler.PlanData, asking handler.Asking) {
	if o.till() == nil {
		return
	}
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		log.Printf("organization %s: the plan's page: how it is paid: %v", o.ID, err)
		d.Degraded = true
		return
	}
	plans, extras, err := o.Main.OnSale()
	if err != nil {
		log.Printf("organization %s: the plan's page: what is sold: %v", o.ID, err)
		d.Degraded = true
	}
	sells := subscribed(standing) || len(extras) > 0 || slices.ContainsFunc(plans, func(p service.Plan) bool { return p.Sum.Amount > 0 })
	switch {
	case !sells:
	case !asking.Changes:
		d.Whom = asking.WhoChanges()
	default:
		d.Sells, d.Paid = true, subscribed(standing)
		if standing.State == pay.Active && !standing.PaidUntil.IsZero() {
			d.NextOn = handler.FullDay(standing.PaidUntil)
		}
	}
}

// messagesWaiting is how many messages wait for room, 0 where that can't be read.
func (o *Organization) messagesWaiting() (n int) {
	days, err := o.Store.Waiting(access.AllForms())
	if err != nil {
		log.Printf("organization %s: what waits: %v", o.ID, err)
		return 0
	}
	for _, one := range days {
		if one.FormID != "" {
			n += one.Count
		}
	}
	return n
}

// confirmed is what the page of the plan says once of what was bought: after what waited has
// been let in, so that it is in the inbox by then. The way to the payment page is over.
func (o *Organization) confirmed(r *http.Request, key string, waiting int) (said string, err error) {
	limits := NewLimits(o.Main, o.ID, o.Store, o.Behind.o.Work, o.Behind.o.Now)
	if _, err := o.Behind.letIn(context.WithoutCancel(r.Context()), limits, limits.copyTally); err != nil {
		log.Printf("organization %s: let in what waits: %v", o.ID, err)
	}
	if err := o.Main.CheckoutOver(o.ID, key); err != nil {
		log.Printf("organization %s: %v", o.ID, err)
	}
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		return "", err
	}
	may, err := o.Main.InForce(o.ID)
	if err != nil {
		return "", err
	}
	said = handler.Isolate(organization.Name) + " is on the " + may.Name + " plan now."
	if came := handler.CameIn(waiting - o.messagesWaiting()); came != "" {
		said += " " + came
	}
	return said, nil
}
