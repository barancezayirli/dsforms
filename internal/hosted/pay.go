package hosted

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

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
	// payTime is for all that is asked of Stripe for a press together, and shortly for all of
	// whoever is back from there, who is not to wait for it.
	payTime, shortly = 10 * time.Second, 3 * time.Second
	// paidMark and leftMark are in the addresses that Stripe leads back to. They say nothing
	// about a payment.
	paidMark, leftMark = "paid", "left"
	// givenAgain is for how long a press is led to the page that is open for the same choice.
	givenAgain = time.Hour
)

// paying is what a Background keeps in memory of those who choose a plan, under Background.mu.
type paying struct {
	// turns has the presses of one organization take turns.
	turns map[string]*orgTurn
	// named are, of each person in an organization, the prices that a page has named to them,
	// with the day of the next payment that it named.
	named map[string]map[string]time.Time
	// awaited are the ways that AwaitPayment asks about.
	awaited map[string]bool
	// ways are, of each organization, what is noted of the way that it pays by (await.go).
	ways map[string]notedWay
}

// paid says that an organization has paid for a plan that holds at now, and is paying for it.
func paid(s pay.Standing, now time.Time) bool {
	return s.Subscription != "" && (s.State == pay.Active || s.State == pay.Late) && !s.Over(now)
}

// subscribed says that there is a subscription that may yet go on, so that no other is begun. One
// whose plan is over at now charges nothing any more, whatever Stripe still has of it.
func subscribed(s pay.Standing, now time.Time) bool {
	return s.Subscription != "" && s.State != pay.Ended && s.State != pay.NotBegun && !s.Over(now)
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
// after so long or at a stop. Where the loads of pages have asked too much (page_asks.go) it was
// given up before it begins, nothing is sent, and the page is as with Stripe away.
func (o *Organization) forStripe(r *http.Request, long time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), long)
	ctx, done := o.Behind.endedByStop(ctx)
	release, ok := o.Behind.pageTurn(ctx, r, o.ID)
	end := func() { release(); done(); cancel() }
	if !ok { // given up, also where its time ran out in the wait for a turn
		none, giveUp := context.WithCancel(context.Background())
		giveUp()
		return none, end
	}
	return ctx, end
}

// choice is what somebody wants to pay for.
type choice struct {
	organization service.Organization
	plan         service.Plan
	offered      []service.Extra // all extras on sale
	ticked       []string        // the ids of those that were ticked and are on sale
}

// The plan is the zero one where an extra alone is chosen.
func (c choice) prices() []string {
	var all []string
	if c.plan.Price != "" {
		all = append(all, c.plan.Price)
	}
	for _, one := range c.offered {
		if slices.Contains(c.ticked, one.ID) {
			all = append(all, one.Price)
		}
	}
	return all
}

// today is what the first payment of the choice would be at a moment.
func (c choice) today(at time.Time) (sum int64) {
	sum = pay.DaysLeft(c.plan.Sum, at).Amount
	for _, one := range c.offered {
		if slices.Contains(c.ticked, one.ID) {
			sum += pay.DaysLeft(one.Sum, at).Amount
		}
	}
	return sum
}

// planOn is the plan that an organization is on at this moment: the first one where the one that
// it paid for is over, though nobody has written that down yet.
func (o *Organization) planOn(organization service.Organization, standing pay.Standing) (string, error) {
	if !standing.Over(o.Behind.now()) {
		return organization.Plan, nil
	}
	all, err := o.Main.Plans()
	if at := slices.IndexFunc(all, func(p service.Plan) bool { return p.First }); at >= 0 {
		return all[at].ID, err
	}
	return organization.Plan, err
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
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		return c, false, err
	}
	on, err := o.planOn(c.organization, standing)
	if err != nil {
		return c, false, err
	}
	c.offered = extras
	for _, one := range plans {
		if one.ID == chi.URLParam(r, "plan") && one.ID != on && one.Sum.Amount > 0 {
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
	case subscribed(standing, o.Behind.now()):
		o.back(w, r, o.Root+"/admin/plan", "error", alreadyPaid(c.organization))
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
		PageData: o.underPlan(w, r, "Upgrade to the "+handler.Unmarked(c.plan.Name)+" plan"),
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
	stops, err := o.stops(c.plan, c.ticked, now)
	if err != nil {
		o.Broke(w, err)
		return
	}
	// Where an extra that can be ticked here adds emails, nothing says that they stop. A page
	// that doesn't open has no box to tick, and what was ticked counts.
	if !says.closed && slices.ContainsFunc(c.offered, func(x service.Extra) bool { return x.Emails > 0 }) {
		stops = slices.DeleteFunc(stops, func(s handler.Stops) bool { return s.Head == emailsStop })
	}
	d.Stops = stops
	o.Render(w, "plan_pay.html", d)
}

func offerOf(x service.Extra) handler.ExtraOffer {
	offer := handler.ExtraOffer{ID: x.ID, Name: handler.Unmarked(x.Name), Price: x.Sum.Shown(),
		Gives:  handler.Gives(x.Forms, x.Users, x.Messages, x.Emails),
		Emails: x.Emails > 0 && x.Forms+x.Users+x.Messages == 0}
	offer.Each, offer.Icon = offer.Gives, "plus-circle"
	if x.Emails > 0 {
		offer.Icon = "envelope-simple"
	}
	if offer.Emails { // alone they are counted by the month, which the other words don't say
		offer.Each = sender.Count(x.Emails) + " a month"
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
	o.toPaymentPage(w, r, c, func(c choice, closed, wasOpen bool) {
		o.showPay(w, r, c, payShows{closed: closed, wasOpen: wasOpen})
	}, func() {
		if now, gone := o.elsewhere(w, r); !gone {
			now.ticked = c.ticked
			o.showPay(w, r, now, payShows{})
		}
	})
}

// toPaymentPage leads to the payment page of a choice. show is the page that it was made on,
// where Stripe opens none, and changed answers where what is sold is not what was chosen.
func (o *Organization) toPaymentPage(w http.ResponseWriter, r *http.Request, c choice, show func(c choice, closed, wasOpen bool), changed func()) {
	ctx, done := o.forStripe(r, payTime)
	defer done()
	url, wasOpen, err := o.openPage(ctx, r, c)
	// Stripe was asked: whatever is answered, it is to whoever may still have it.
	r, ok := o.anew(w, r, roles.ChangePlan)
	if !ok {
		return
	}
	switch {
	case err == nil:
		http.Redirect(w, r, url, http.StatusSeeOther)
	case errors.Is(err, service.ErrNotFound) || errors.As(err, new(mayNot)):
		o.failed(w, r, err)
	case errors.Is(err, errPaid):
		http.Redirect(w, r, o.Root+"/admin/plan?"+paidMark+"=1", http.StatusSeeOther)
	case errors.Is(err, errChanged):
		changed()
	default:
		log.Printf("organization %s: the payment page: %v", o.ID, err)
		show(c, true, wasOpen)
	}
}

// openPage is the address of the payment page of a choice: the one that is open for it, or else
// a new one, after whatever was open before was ended. wasOpen says that somebody was led to a
// page before, which may have been paid.
func (o *Organization) openPage(ctx context.Context, r *http.Request, c choice) (url string, wasOpen bool, err error) {
	// A choice that still waits is brought to Stripe before anybody is sent to pay, so that what
	// it ends is never charged beside what is bought now.
	switch change, err := o.Main.PaidChange(o.ID); {
	case err != nil:
		return "", false, err
	case change.Key != "":
		release, _, err := o.looked(ctx, r)
		release()
		if err != nil && !errors.Is(err, errNoTurn) {
			return "", false, err
		}
	}
	release, err := o.payTurn(ctx, r, o.Behind.paying.turns, nil)
	if errors.Is(err, errNoTurn) {
		return "", true, ctx.Err() // another press is at it, which may be led there
	}
	if err != nil {
		return "", false, err
	}
	defer release()
	url, key, wasOpen, err := o.wayTo(ctx, r, c)
	// What was paid on it and has ended since is no payment of this press: a new way is begun.
	if o.spent(ctx, err) {
		if err := o.Main.CheckoutOver(o.ID, key); err != nil {
			return "", wasOpen, err
		}
		url, _, _, err = o.wayTo(ctx, r, c)
	}
	if err == nil {
		kept, err := o.Main.Checkout(o.ID)
		if err != nil {
			return "", wasOpen, err
		}
		o.Behind.paysBy(o.ID, kept)
	}
	return url, wasOpen, o.paidMeanwhile(err)
}

// spent says that err is of a page that was paid, for a subscription that has ended.
func (o *Organization) spent(ctx context.Context, err error) bool {
	var already pay.PaidAlready
	if !errors.As(err, &already) {
		return false
	}
	began, err := o.till().Subscription(ctx, already.Subscription)
	return err == nil && pay.Stands(began, o.Behind.now()).State == pay.Ended
}

// wayTo is openPage in the organization's turn. key is that of the way it went by.
func (o *Organization) wayTo(ctx context.Context, r *http.Request, c choice) (url, key string, wasOpen bool, err error) {
	kept, err := o.Main.Checkout(o.ID)
	if err != nil {
		return "", "", true, err
	}
	key, wasOpen = kept.Key, kept.Page != ""
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		return "", key, wasOpen, err
	}
	if subscribed(standing, o.Behind.now()) {
		return "", key, wasOpen, errPaid
	}
	prices, now := c.prices(), o.Behind.now()
	// A page asks for what it did when it was opened, which soon is more than what is named now.
	same := kept.Key != "" && kept.Plan == c.plan.ID && pay.SameIDs(kept.Extras, c.ticked) && pay.SameIDs(kept.Prices, prices) &&
		now.Sub(kept.Since) < givenAgain && c.today(kept.Since) == c.today(now)
	if !same {
		if err := o.Behind.endPage(ctx, kept, o.order(standing.Customer, kept.Prices)); err != nil {
			return "", key, wasOpen, err
		}
		user, _ := auth.UserFromContext(r.Context())
		kept = service.Checkout{Key: uuid.NewString(), By: user.ID, Plan: c.plan.ID, Extras: c.ticked, Prices: prices, Since: now}
		key = kept.Key
		// Before the first question, so that what is asked for and not answered is known.
		if err := o.Main.KeepCheckout(o.ID, kept); err != nil {
			return "", key, wasOpen, err
		}
	}
	customer := standing.Customer
	if customer == "" {
		user, _ := auth.UserFromContext(r.Context())
		if customer, err = o.till().Customer(ctx, "customer/"+o.ID, o.ID, user.Username); err != nil {
			return "", key, wasOpen, err
		}
		if err := o.Main.KeepCustomer(o.ID, customer); err != nil {
			return "", key, wasOpen, err
		}
	}
	var page pay.Page
	err = o.asCustomer(ctx, r, customer, func(customer string) (err error) {
		page, err = o.till().Checkout(ctx, kept.Key, o.order(customer, prices))
		return err
	})
	if errors.Is(err, pay.ErrRequest) || errors.Is(err, pay.ErrBeside) {
		err = errors.Join(err, o.Behind.givenUp(ctx, o.ID, kept))
	}
	switch {
	case errors.Is(err, pay.ErrRequest):
		err = o.whatIsSold(ctx, c, err)
		if !errors.Is(err, errChanged) {
			o.Behind.pageRefused(c)
		}
		return "", key, wasOpen, err
	case err != nil:
		return "", key, wasOpen, err
	}
	o.Behind.pageOpened(c)
	if err := o.Main.KeepPage(o.ID, kept.Key, page); err != nil {
		return "", key, wasOpen, err
	}
	return page.URL, key, wasOpen, nil
}

// givenUp forgets a way that Stripe refused: nothing was made under its key, and Stripe would
// answer that key with the same for a day. The next press goes under a new one. A page that was
// opened by it before is ended first.
func (b *Background) givenUp(ctx context.Context, organization string, kept service.Checkout) error {
	if err := b.endPage(ctx, kept, pay.Order{}); err != nil {
		return err
	}
	return b.o.Main.CheckoutOver(organization, kept.Key)
}

// productsOf are the products of what was chosen.
func productsOf(c choice) (ids, names []string) {
	if c.plan.Price != "" {
		ids, names = append(ids, c.plan.Product), append(names, c.plan.Name)
	}
	for _, one := range c.offered {
		if slices.Contains(c.ticked, one.ID) {
			ids, names = append(ids, one.Product), append(names, one.Name)
		}
	}
	return ids, names
}

// pageRefused tells whoever runs the service that Stripe opens no payment page for what was
// chosen, once for each of its products until a page opens for it again. It can't be read from a
// product why: a tax code that Managed Payments doesn't take is one reason.
func (b *Background) pageRefused(c choice) {
	b.tellRefused(productsOf(c))
}

// notSold is the same for a change of what is paid already: of what was wanted beside what there
// is. What is sold is read again first, which finds a product without a tax code.
func (b *Background) notSold(ctx context.Context, has, want []pay.Price) {
	if err := b.readAgain(ctx); err != nil {
		log.Printf("Stripe: after a refusal: %v", err)
	}
	// Those that are off sale too: one that Stripe has archived is off sale here by now.
	plans, err := b.o.Main.Plans()
	if err != nil {
		log.Printf("Stripe: after a refusal: %v", err)
		return
	}
	extras, err := b.o.Main.Extras()
	if err != nil {
		log.Printf("Stripe: after a refusal: %v", err)
		return
	}
	named := map[string]string{}
	for _, one := range plans {
		named[one.Product] = one.Name
	}
	for _, one := range extras {
		named[one.Product] = one.Name
	}
	var ids, names []string
	for _, one := range want {
		if !hasProduct(has, one.Product) {
			ids, names = append(ids, one.Product), append(names, cmp.Or(named[one.Product], one.Product))
		}
	}
	b.tellRefused(ids, names)
}

// tellRefused writes once of each of these products, beside whoever asked.
func (b *Background) tellRefused(ids, names []string) {
	b.o.Work.Go("", func() {
		b.till.turn <- struct{}{}
		untaxed := b.till.untaxed
		<-b.till.turn
		var kinds, of []string
		for n, id := range ids {
			if !untaxed[id] {
				kinds, of = append(kinds, refusedPageKind+id), append(of, names[n])
			}
		}
		b.warnOfNew(kinds, func(untold []int) email {
			var named []string
			for _, n := range untold {
				named = append(named, `"`+of[n]+`"`)
			}
			return refusedPageEmail(named)
		})
	})
}

// pageOpened forgets that a page was refused for these products.
func (b *Background) pageOpened(c choice) {
	ids, _ := productsOf(c)
	notes := b.warningNotes()
	for _, id := range ids {
		b.mendedOf(notes, refusedPageKind+id)
	}
}

const refusedPageKind = "page refused/"

func refusedPageEmail(products []string) email {
	return written("Stripe doesn't sell a product", "Stripe doesn't sell a product",
		"Stripe refuses to sell what somebody chose, and asking again doesn't help. See in Stripe that each of these products is active and has an eligible tax code, one that Managed Payments takes.",
		"", "", "The products are these: "+sender.OneLine(strings.Join(products, ", "), sender.BreaksOrTurns))
}

// asCustomer asks Stripe as this customer. Where that one was deleted there, a new one is made,
// kept in its place and asked once more.
func (o *Organization) asCustomer(ctx context.Context, r *http.Request, customer string, ask func(customer string) error) error {
	refused := ask(customer)
	if !errors.Is(refused, pay.ErrBeside) && !errors.Is(refused, pay.ErrMissing) {
		return refused
	}
	// Something else may be what is gone: only of the customer does this say so.
	if _, err := o.till().Receipts(ctx, customer); !errors.Is(err, pay.ErrMissing) {
		return refused
	}
	user, _ := auth.UserFromContext(r.Context())
	next, err := o.till().Customer(ctx, pay.After+customer, o.ID, user.Username)
	if err != nil {
		return err
	}
	if err := o.Main.KeepCustomer(o.ID, next); err != nil {
		return err
	}
	return ask(next)
}

// cardPage is Stripe's page of the card, for the customer that is kept or the one in its place.
func (o *Organization) cardPage(ctx context.Context, r *http.Request, customer, back string) (url string, err error) {
	err = o.asCustomer(ctx, r, customer, func(customer string) (err error) {
		url, err = o.till().CardPage(ctx, customer, back)
		return err
	})
	return url, err
}

// order is what a payment page is asked with.
func (o *Organization) order(customer string, prices []string) pay.Order {
	return orderAt(o.BaseURL, o.Root, o.ID, customer, prices)
}

// orderAt is an order of the service at base, whose pages of the organization are under root: the
// addresses are those of the service as it is set up, whatever host a request names.
func orderAt(base, root, organization, customer string, prices []string) pay.Order {
	plan := strings.TrimRight(base, "/") + root + "/admin/plan"
	return pay.Order{Customer: customer, Organization: organization, Prices: prices,
		Back: plan + "?" + paidMark + "=1", Left: plan + "/choose?" + leftMark + "=1"}
}

// paidMeanwhile is errPaid where Stripe said that a page was paid, and else err.
func (o *Organization) paidMeanwhile(err error) error {
	var already pay.PaidAlready
	if errors.As(err, &already) {
		return errPaid
	}
	return err
}

// endPage has whatever is open of the way that was kept paid no more. order is what its page was
// asked with; it has no customer where Stripe was never asked for one. A page that was paid is a
// pay.PaidAlready.
func (b *Background) endPage(ctx context.Context, kept service.Checkout, order pay.Order) error {
	page := kept.Page
	// Asked for and never answered: it may be there all the same.
	if page == "" && kept.Key != "" && order.Customer != "" {
		found, err := b.o.Till.Checkout(ctx, kept.Key, order)
		switch {
		case errors.Is(err, pay.ErrRequest), errors.Is(err, pay.ErrBeside): // Stripe would make none, so none was there
		case err != nil:
			return err
		default:
			page = found.ID
		}
	}
	if page == "" {
		return nil
	}
	end, err := b.o.Till.EndCheckout(ctx, page)
	switch {
	case errors.Is(err, pay.ErrMissing):
		return nil
	case err != nil:
		return err
	case end.State == pay.PagePaid:
		return pay.PaidAlready{Subscription: end.Subscription}
	case end.State != pay.PageEnded:
		return pay.ErrAway
	}
	return nil
}

// readAgain reads anew what is sold, in its turn, after Stripe refused a price of it.
func (b *Background) readAgain(ctx context.Context) error {
	select {
	case b.till.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-b.till.turn }()
	return b.takeOver(ctx, true)
}

// whatIsSold reads again what is sold, after Stripe refused a page: a price may be another one
// there by now. It is errChanged where the choice is not what it was.
func (o *Organization) whatIsSold(ctx context.Context, c choice, refused error) error {
	if err := o.Behind.readAgain(ctx); err != nil {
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
	if !pay.SameIDs(now.prices(), c.prices()) {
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
	left, again := false, false
	if r.URL.Query().Has(leftMark) && !subscribed(standing, o.Behind.now()) {
		var back, ok bool
		left, back = o.leftUnpaid(r)
		again = turnedAway(r)
		if r, ok = o.anew(w, r, roles.ChangePlan); !ok {
			return
		}
		if back {
			http.Redirect(w, r, o.Root+"/admin/plan?"+paidMark+"=1", http.StatusSeeOther)
			return
		}
	}
	sold, _, err := o.Main.OnSale()
	if err != nil {
		o.Broke(w, err)
		return
	}
	on, err := o.planOn(organization, standing)
	if err != nil {
		o.Broke(w, err)
		return
	}
	theirs := func(p service.Plan) bool { return p.ID == on }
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
	d := handler.ChooseData{PageData: o.underPlan(w, r, "Choose a plan"), Left: left, Again: again}
	var has terms
	if paid(standing, o.Behind.now()) {
		if has, err = o.terms(); err != nil {
			o.Broke(w, err)
			return
		}
		theirs = func(p service.Plan) bool { return p.ID == has.plan.ID }
	}
	for _, one := range sold {
		card := cardOf(one)
		card.Theirs = theirs(one)
		switch {
		case card.Theirs || !one.OnSale:
		case standing.State == pay.Active && subscribed(standing, o.Behind.now()):
			card.To, card.Down = o.Root+"/admin/plan/choose/"+one.ID, !isMore(has, one)
		case one.Sum.Amount > 0 && !subscribed(standing, o.Behind.now()):
			card.To = o.Root + "/admin/plan/choose/" + one.ID
		}
		d.Plans = append(d.Plans, card)
	}
	if !paid(standing, o.Behind.now()) {
		if has, err = o.terms(); err != nil {
			o.Broke(w, err)
			return
		}
	}
	if d.Extras, err = o.extraRows(has); err != nil {
		o.Broke(w, err)
		return
	}
	o.Render(w, "plan_choose.html", d)
}

// cardOf is a plan as a page shows it, in the app and on the website alike.
func cardOf(one service.Plan) handler.PlanCard {
	card := handler.PlanCard{ID: one.ID, Name: handler.Unmarked(one.Name), Lines: lines(one.Plan, one.Plan)}
	if one.Sum.Currency != "" {
		card.Price = one.Sum.Shown()
	}
	return card
}

// ForSale is what the website says is sold: what "Choose a plan" offers to whoever has the
// free plan. It reads what is kept, in one go, and asks Stripe nothing.
func ForSale(main interface {
	OnSale() ([]service.Plan, []service.Extra, error)
}) (handler.ForSale, error) {
	plans, extras, err := main.OnSale()
	if err != nil || len(plans) == 0 {
		return handler.ForSale{}, err
	}
	sold := handler.ForSale{OwnPrice: pay.Money{Currency: plans[0].Sum.Currency}.Shown()}
	for _, one := range plans {
		card := cardOf(one)
		card.Free, card.Choose = one.Sum.Amount == 0, "/signup"
		if !card.Free {
			card.Choose += "?" + url.Values{planAsked: {one.ID}}.Encode()
		}
		sold.Plans = append(sold.Plans, card)
	}
	for _, one := range extras {
		sold.Extras = append(sold.Extras, offerOf(one))
	}
	return sold, nil
}

// leftUnpaid reads how the page that is kept stands, for somebody who came back without paying,
// and says whether Stripe said that nothing was paid on it; or paid, that it was. It ends no
// page: somebody else may be paying on it, or they themselves in another tab.
func (o *Organization) leftUnpaid(r *http.Request) (unpaid, wasPaid bool) {
	ctx, done := o.forStripe(r, shortly)
	defer done()
	kept, err := o.Main.Checkout(o.ID)
	if err != nil || kept.Page == "" {
		if err != nil {
			log.Printf("organization %s: %v", o.ID, err)
		}
		return false, false
	}
	end, err := o.Behind.standsAt(ctx, o.ID, kept)
	if err != nil {
		log.Printf("organization %s: the payment page that was left: %v", o.ID, err)
		return false, false
	}
	return end.State != pay.PagePaid, end.State == pay.PagePaid
}

// confirming says on d, for an owner who is back from the payment page, where that payment
// isn't confirmed yet. Coming back asks Stripe once; after that the page shows what is kept,
// and AwaitPayment alone asks. Where the payment has just been confirmed, the address that
// Stripe led to is left for the plain one, and done says so; on the plain one said is what the
// page says once. The address alone says nothing: that somebody came back is written down once
// Stripe says that the page was paid.
func (o *Organization) confirming(w http.ResponseWriter, r *http.Request, d *handler.PlanData) (now *http.Request, said string, done bool) {
	if o.till() == nil || !o.Can(r, roles.ChangePlan) {
		return r, "", false
	}
	b := o.Behind
	back := r.URL.Query().Has(paidMark)
	kept, err := o.Main.Checkout(o.ID)
	if err != nil {
		o.Broke(w, err)
		return r, "", true
	}
	if kept.Key != "" {
		b.paysBy(o.ID, kept)
	}
	way := b.wayOf(o.ID)
	if way.key == "" || !back && !way.back && kept.Back.IsZero() {
		return r, "", false
	}
	standing, err := o.Main.Standing(o.ID)
	if err != nil {
		o.Broke(w, err)
		return r, "", true
	}
	if !paid(standing, o.Behind.now()) {
		if kept.Page == "" {
			return r, "", false
		}
		if kept.Back.IsZero() && !way.unheard {
			var over, ok bool
			standing, over, err = o.cameFrom(r, kept)
			// Whoever is no owner any more has the page of the plan as they have it now.
			if r, ok = o.anew(w, r, roles.SeePlan); !ok {
				return r, "", true
			}
			if !o.Can(r, roles.ChangePlan) {
				return r, "", false
			}
			if err != nil {
				o.Broke(w, err)
				return r, "", true
			} else if over {
				return r, "", false
			}
		}
	}
	if !paid(standing, o.Behind.now()) {
		if b.now().Before(kept.Until) {
			if !turnedAway(r) {
				b.AwaitPayment(o.ID)
			}
			d.Waits, d.WaitsLong = true, b.waitedFor(o.ID, kept.Key) >= time.Minute
		}
		return r, "", false
	}
	// It ends the way, and says once what came in: a look leaves that to the page loaded anew.
	if handler.OnlyLooks(r) {
		return r, "", false
	}
	if said, err = o.confirmed(r, way); err != nil {
		o.Broke(w, err)
		return r, "", true
	}
	if !back {
		return r, said, false
	}
	flash.Set(w, o.SecretKey, o.Root, "success", said)
	http.Redirect(w, r, o.Root+"/admin/plan", http.StatusSeeOther)
	return r, "", true
}

// cameFrom asks Stripe, once, how the page of a way stands for somebody who is back from it,
// and has what was paid taken over. standing is what the organization has after that. over says
// that there is nothing of a payment to say: nothing was paid, or what was paid has ended.
func (o *Organization) cameFrom(r *http.Request, kept service.Checkout) (standing pay.Standing, over bool, err error) {
	ctx, done := o.forStripe(r, shortly)
	defer done()
	b := o.Behind
	end, unsure := b.standsAt(ctx, o.ID, kept)
	switch {
	case unsure != nil:
		log.Printf("organization %s: the payment that somebody is back from: %v", o.ID, unsure)
		unheard := !turnedAway(r) // else nobody was asked: the next load asks for itself
		b.ofWay(o.ID, kept.Key, func(way *notedWay) { way.back, way.unheard = true, unheard })
	case end.State != pay.PagePaid:
		return standing, true, nil // ended, or open with nothing paid on it
	default:
		b.ofWay(o.ID, kept.Key, func(way *notedWay) { way.back = true })
		if err := o.Main.CameBack(o.ID, kept.Key, b.now()); err != nil {
			return standing, false, err
		}
		if err := b.Look(ctx, o.ID); err != nil {
			log.Printf("organization %s: the payment that somebody is back from: %v", o.ID, err)
		}
	}
	if standing, err = o.Main.Standing(o.ID); err != nil {
		return standing, false, err
	}
	if unsure == nil && !paid(standing, o.Behind.now()) && o.spent(ctx, pay.PaidAlready{Subscription: end.Subscription}) {
		b.forgetWay(o.ID, kept.Key)
		if err := o.Main.CheckoutOver(o.ID, kept.Key); err != nil {
			log.Printf("organization %s: %v", o.ID, err)
		}
		return standing, true, nil
	}
	return standing, false, nil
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
	if asking.Changes {
		d.Billing = o.billingPage()
	}
	sells := subscribed(standing, o.Behind.now()) || len(extras) > 0 || slices.ContainsFunc(plans, func(p service.Plan) bool { return p.Sum.Amount > 0 })
	switch {
	case !sells:
	case !asking.Changes:
		d.Whom = asking.WhoChanges()
	default:
		d.Sells, d.Paid = true, subscribed(standing, o.Behind.now())
		t, err := o.terms()
		if err == nil {
			d.Extras, err = o.extraRows(t)
		}
		if err != nil {
			log.Printf("organization %s: the plan's page: its extras: %v", o.ID, err)
			d.Degraded = true
			return
		}
		// Where all is to end, nothing is paid next.
		if standing.State == pay.Active && !standing.PaidUntil.IsZero() && !ends(standing) && (t.note == nil || len(t.note) > 0) {
			d.NextOn = handler.FullDay(standing.PaidUntil)
		}
	}
}

// added says what was just added: the extras that were chosen, or, for whoever paid nothing
// and pays for no plan now, those that are paid. It is "" where a plan was bought.
func (o *Organization) added(extras []service.Extra) (string, error) {
	if len(extras) == 0 {
		t, err := o.terms()
		if err != nil || t.price != nil {
			return "", err
		}
		for _, one := range t.extras {
			extras = append(extras, one.extra)
		}
	}
	var all []string
	for _, one := range extras {
		all = append(all, isOn(one))
	}
	return strings.Join(all, " "), nil
}

// confirmed is what the page of the plan says once of what was bought: after what waited has
// been let in, so that it is in the inbox by then. All that came in since the page was opened
// is counted, whoever let it in. The way to the payment page is over.
func (o *Organization) confirmed(r *http.Request, way notedWay, extras ...service.Extra) (said string, err error) {
	limits := NewLimits(o.Main, o.ID, o.Store, o.Behind.o.Work, o.Behind.o.Now)
	if _, err := o.Behind.letIn(context.WithoutCancel(r.Context()), limits, limits.copyTally, nil); err != nil {
		log.Printf("organization %s: let in what waits: %v", o.ID, err)
	}
	o.Behind.forgetWay(o.ID, way.key)
	if err := o.Main.CheckoutOver(o.ID, way.key); err != nil {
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
	if said, err = o.added(extras); err != nil {
		return "", err
	}
	if said == "" {
		said = handler.Isolate(organization.Name) + " is on the " + may.Name + " plan now."
	}
	came, err := o.Store.LetInSince(way.since)
	if err != nil {
		log.Printf("organization %s: what came in: %v", o.ID, err)
	}
	if says := handler.CameIn(came); says != "" {
		said += " " + says
	}
	return said, nil
}

// alreadyPaid is said to whoever would pay for the first time where that was done.
func alreadyPaid(organization service.Organization) string {
	return handler.Unmarked(organization.Name) + " already has a paid plan."
}
