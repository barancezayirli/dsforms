package stripepay

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/barancezayirli/formward/internal/pay"
)

// Every call here looks first at what stands, and asks only for what is missing: the same
// wish asked again, after a lost answer or a day later, ends the same. An end that is noted or
// taken back, an end at once and a stop of tries are the same however often they are asked,
// so their keys aren't sent.

const (
	// metaWish is on a payment page: the key it was opened with, to find it again.
	metaWish = "wish"
	// metaCardPage marks the one setting of Stripe's page of a card that is ours.
	metaCardPage = "card-page"
	// metaChange is the key of a change, whole. Stripe has it on the subscription once the
	// change went through, and each invoice keeps it as it was then.
	metaChange = "change"

	// A payment page lasts a day at most where no end is given, and half an hour at least
	// where one is. A minute is for a clock that isn't quite Stripe's.
	longestPage  = 24 * time.Hour
	shortestPage = 31 * time.Minute
)

// keyed gives a request the key it is asked with.
func keyed(p *stripe.Params, key string) { p.IdempotencyKey = stripe.String(key) }

// Customer is the id of an organization at Stripe. It is made where there is none. There is
// one for an organization whoever asks, so the key it is made with is the organization's own
// and not the caller's, and the email, which differs from owner to owner, is written after. A key
// that begins with pay.After names one that was deleted: the new one has a key of its own, since
// Stripe answers the old key with the deleted one.
func (c *Client) Customer(ctx context.Context, asked, organization, email string) (string, error) {
	ctx, done := within(ctx)
	defer done()
	var there *stripe.Customer
	own := "formward-customer/" + organization
	gone, replaces := strings.CutPrefix(asked, pay.After)
	if replaces {
		own += "/" + asked
	}
	err := eachKey(own, func(key string) error {
		// Stripe's search finds one only about a minute after it was made; the key covers that.
		search := &stripe.CustomerSearchParams{}
		search.Query = fmt.Sprintf("metadata['%s']:'%s'", metaOrganization, quoted(organization))
		search.Limit = stripe.Int64(pageSize)
		for one, err := range c.sc.V1Customers.Search(ctx, search).All(ctx) {
			if err != nil {
				return err
			}
			if one.Metadata[metaOrganization] == organization && one.ID != gone {
				there = one // the oldest, which is the last
			}
		}
		if there != nil {
			return nil
		}
		params := &stripe.CustomerCreateParams{Metadata: map[string]string{metaOrganization: organization}}
		keyed(&params.Params, key)
		return inTurn(ctx, func() error {
			made, err := c.sc.V1Customers.Create(ctx, params)
			if err == nil && repeated(made.LastResponse) { // as it was then: it may have its email by now
				if made, err = c.sc.V1Customers.Retrieve(ctx, made.ID, nil); err == nil && made.Deleted {
					return errStale
				}
			}
			if err == nil {
				there = made
			}
			return err
		})
	})
	if err != nil {
		return "", failed(ctx, "making the customer", err)
	}
	if there.Email == "" && email != "" {
		if _, err := c.sc.V1Customers.Update(ctx, there.ID, &stripe.CustomerUpdateParams{Email: stripe.String(email)}); err != nil {
			return "", failed(ctx, "writing the email of the customer", err)
		}
	}
	return there.ID, nil
}

// quoted is a text inside the quotes of a search.
func quoted(text string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(text)
}

// pages are the payment page of a wish that is still open, and how many of the wish are over.
// One that was paid ends it: nobody pays twice for one wish.
func (c *Client) pages(ctx context.Context, customer, wish string) (open *stripe.CheckoutSession, over int, err error) {
	params := &stripe.CheckoutSessionListParams{Customer: stripe.String(customer)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1CheckoutSessions.List(ctx, params))
	if err != nil {
		return nil, 0, err
	}
	for _, one := range all {
		if one.Metadata[metaWish] != wish {
			continue
		}
		switch one.Status {
		case stripe.CheckoutSessionStatusComplete:
			return nil, 0, paidAlready(one)
		case stripe.CheckoutSessionStatusOpen:
			open = one
		case stripe.CheckoutSessionStatusExpired:
			over++
		default:
			return nil, 0, errUnsure
		}
	}
	return open, over, nil
}

// paidAlready is what a paid page says, where it says which subscription began on it.
func paidAlready(s *stripe.CheckoutSession) error {
	if s.Subscription == nil {
		return errUnsure
	}
	return pay.PaidAlready{Subscription: s.Subscription.ID}
}

// Checkout opens a payment page for the days left until the 1st. It can't be paid after it.
// Where the page of this key was paid already, it ends with pay.PaidAlready.
func (c *Client) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	ctx, done := within(ctx)
	defer done()
	var found *stripe.CheckoutSession
	err := eachKey(key, func(asked string) error {
		open, over, err := c.pages(ctx, order.Customer, key)
		if err != nil || open != nil {
			found = open
			return err
		}
		params := &stripe.CheckoutSessionCreateParams{
			Mode:            stripe.String(string(stripe.CheckoutSessionModeSubscription)),
			Customer:        stripe.String(order.Customer),
			ManagedPayments: &stripe.CheckoutSessionCreateManagedPaymentsParams{Enabled: stripe.Bool(true)},
			SuccessURL:      stripe.String(order.Back),
			CancelURL:       stripe.String(order.Left),
			Metadata:        map[string]string{metaOrganization: order.Organization, metaWish: key},
			SubscriptionData: &stripe.CheckoutSessionCreateSubscriptionDataParams{
				// What isn't said of the hour would be that of the sign-up.
				BillingCycleAnchorConfig: &stripe.CheckoutSessionCreateSubscriptionDataBillingCycleAnchorConfigParams{
					DayOfMonth: stripe.Int64(1), Hour: stripe.Int64(10), Minute: stripe.Int64(0), Second: stripe.Int64(0)},
				ProrationBehavior: stripe.String("create_prorations"),
				Metadata:          map[string]string{metaOrganization: order.Organization},
			},
		}
		for _, one := range order.Prices {
			params.LineItems = append(params.LineItems, &stripe.CheckoutSessionCreateLineItemParams{Price: stripe.String(one), Quantity: stripe.Int64(1)})
		}
		now := c.now()
		if until := pay.NextPayment(now); until.Sub(now) < longestPage {
			if soonest := now.Add(shortestPage); until.Before(soonest) {
				until = soonest
			}
			params.ExpiresAt = stripe.Int64(until.Unix())
		}
		keyed(&params.Params, fmt.Sprintf("%s/p%d", asked, over))
		return inTurn(ctx, func() error {
			made, err := c.sc.V1CheckoutSessions.Create(ctx, params)
			if err != nil {
				return err
			}
			if repeated(made.LastResponse) { // as it was then, and it may be over by now
				if made, err = c.sc.V1CheckoutSessions.Retrieve(ctx, made.ID, nil); err != nil {
					return err
				}
				switch made.Status {
				case stripe.CheckoutSessionStatusOpen:
				case stripe.CheckoutSessionStatusComplete:
					return paidAlready(made)
				default:
					return errStale
				}
			}
			found = made
			return nil
		})
	})
	if err != nil {
		return pay.Page{}, failed(ctx, "opening the payment page", err)
	}
	if found.ID == "" || found.URL == "" {
		return pay.Page{}, failed(ctx, "opening the payment page", errUnsure)
	}
	return pay.Page{ID: found.ID, URL: found.URL, Until: moment(found.ExpiresAt)}, nil
}

// EndCheckout has a payment page paid no more, and says whether it was before.
func (c *Client) EndCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	ctx, done := within(ctx)
	defer done()
	if !anID.MatchString(page) {
		return pay.PageEnd{}, noSuch("payment page")
	}
	var refused error
	for range 2 { // once more where it was paid or ran out just as we ended it
		end, err := c.readPage(ctx, page)
		if err != nil || end.State != pay.PageOpen {
			return end, err
		}
		if _, refused = c.sc.V1CheckoutSessions.Expire(ctx, page, nil); refused == nil {
			return pay.PageEnd{State: pay.PageEnded}, nil
		}
	}
	return pay.PageEnd{}, failed(ctx, "ending the payment page", refused)
}

// ReadCheckout says how a payment page stands, and changes nothing. One that isn't there is
// pay.ErrMissing.
func (c *Client) ReadCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	ctx, done := within(ctx)
	defer done()
	if !anID.MatchString(page) {
		return pay.PageEnd{}, noSuch("payment page")
	}
	return c.readPage(ctx, page)
}

// readPage asks how a page stands. A word that nobody knows is an error, and says nothing.
func (c *Client) readPage(ctx context.Context, page string) (pay.PageEnd, error) {
	s, err := c.sc.V1CheckoutSessions.Retrieve(ctx, page, nil)
	if err != nil {
		return pay.PageEnd{}, missing(ctx, "reading the payment page", err)
	}
	switch s.Status {
	case stripe.CheckoutSessionStatusComplete:
		if s.Subscription == nil {
			return pay.PageEnd{}, failed(ctx, "reading the paid page", errStale)
		}
		return pay.PageEnd{State: pay.PagePaid, Subscription: s.Subscription.ID}, nil
	case stripe.CheckoutSessionStatusExpired:
		return pay.PageEnd{State: pay.PageEnded}, nil
	case stripe.CheckoutSessionStatusOpen:
		return pay.PageEnd{State: pay.PageOpen}, nil
	}
	return pay.PageEnd{}, failed(ctx, "reading the payment page", errStale)
}

// priceIDs are the ids of the prices that count now.
func priceIDs(s *stripe.Subscription) (out []string) {
	for _, one := range items(s) {
		if one.Price != nil {
			out = append(out, one.Price.ID)
		}
	}
	return out
}

func same(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// wanted is a price that is to hold, with its product.
type wanted struct {
	id      string
	product *stripe.Product
	sum     pay.Money
}

// wanted reads the prices that are to hold: what a subscription has already is not asked for.
func (c *Client) wanted(ctx context.Context, s *stripe.Subscription, prices []string) ([]wanted, error) {
	var out []wanted
	for _, id := range prices {
		var p *stripe.Price
		for _, one := range items(s) {
			if one.Price != nil && one.Price.ID == id {
				p = one.Price
			}
		}
		if p == nil {
			if !anID.MatchString(id) {
				return nil, failed(ctx, "reading a price", errUnsure)
			}
			with := &stripe.PriceRetrieveParams{}
			with.AddExpand("product")
			var err error
			if p, err = c.sc.V1Prices.Retrieve(ctx, id, with); err != nil {
				return nil, failed(ctx, "reading a price", err)
			}
		}
		if p.Product == nil {
			return nil, failed(ctx, "reading a price", errStale)
		}
		out = append(out, wanted{id: p.ID, product: p.Product, sum: pay.Money{Amount: p.UnitAmount, Currency: string(p.Currency)}})
	}
	return out, nil
}

// row is one line of what a change asks for: with an item it takes the place of that one's price.
type row struct{ item, price string }

// rows says which item gets which price. A new price takes the item of one of the same
// product, or else of the same kind (the plan's, an extra's); what is left is added. A change
// at once takes nothing away: a wish that would is from before something else was bought.
func rows(s *stripe.Subscription, to []wanted) ([]row, error) {
	out, left, err := paired(s, to)
	if err == nil && len(left) > 0 {
		err = fmt.Errorf("stripepay: a change at once takes nothing away: %w", pay.ErrChanged)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// paired are the rows, and the items that none of what is wanted takes the place of.
func paired(s *stripe.Subscription, to []wanted) (out []row, old []*stripe.SubscriptionItem, _ error) {
	added := slices.Clone(to)
	for _, item := range items(s) {
		if item.Price == nil || item.Price.Product == nil {
			return nil, nil, errStale
		}
		if n := slices.IndexFunc(added, func(w wanted) bool { return w.id == item.Price.ID }); n >= 0 {
			added = slices.Delete(added, n, n+1)
		} else {
			old = append(old, item)
		}
	}
	for _, alike := range []func(a, b *stripe.Product) bool{
		func(a, b *stripe.Product) bool { return a.ID == b.ID },
		func(a, b *stripe.Product) bool { return a.Metadata[metaOurs] == b.Metadata[metaOurs] },
	} {
		old = slices.DeleteFunc(old, func(item *stripe.SubscriptionItem) bool {
			n := slices.IndexFunc(added, func(w wanted) bool { return alike(w.product, item.Price.Product) })
			if n < 0 {
				return false
			}
			out = append(out, row{item: item.ID, price: added[n].id})
			added = slices.Delete(added, n, n+1)
			return true
		})
	}
	for _, one := range added {
		out = append(out, row{price: one.id})
	}
	return out, old, nil
}

// Preview is what it costs to have these prices from now on.
func (c *Client) Preview(ctx context.Context, subscription string, prices []string) (pay.Preview, error) {
	ctx, done := within(ctx)
	defer done()
	var none pay.Preview
	s, err := c.retrieve(ctx, subscription)
	if err != nil {
		return none, err
	}
	to, err := c.wanted(ctx, s, prices)
	if err != nil {
		return none, err
	}
	change, err := rows(s, to)
	if err != nil {
		return none, failed(ctx, "counting the change", err)
	}
	at := c.now().Unix()
	out := pay.Preview{Today: pay.Money{Currency: string(s.Currency)}, Monthly: pay.Money{Currency: string(s.Currency)}, At: moment(at)}
	for _, one := range to {
		out.Monthly.Amount += one.sum.Amount
	}
	// Where nothing changes there is nothing to ask: Stripe would answer with the invoice of
	// the next month, or with a 404 where an end is noted, and neither is for today.
	if len(change) == 0 {
		return out, nil
	}
	details := &stripe.InvoiceCreatePreviewSubscriptionDetailsParams{ProrationBehavior: stripe.String("always_invoice"), ProrationDate: stripe.Int64(at)}
	for _, one := range change {
		item := &stripe.InvoiceCreatePreviewSubscriptionDetailsItemParams{Price: stripe.String(one.price)}
		if one.item != "" {
			item.ID = stripe.String(one.item)
		}
		details.Items = append(details.Items, item)
	}
	i, err := c.sc.V1Invoices.CreatePreview(ctx, &stripe.InvoiceCreatePreviewParams{Subscription: stripe.String(s.ID), SubscriptionDetails: details})
	if err != nil {
		return none, failed(ctx, "counting the change", err)
	}
	out.Today = pay.Money{Amount: max(i.AmountDue, 0), Currency: string(i.Currency)}
	out.Monthly.Currency = string(i.Currency)
	// Stripe says "due" also of what it won't take today, and where its limit is depends on a
	// bank account that we don't see.
	out.MaybeLater = out.Today.MaybeLater()
	return out, nil
}

// release lets a schedule go, and with it what was noted on it.
func (c *Client) release(ctx context.Context, s *stripe.Subscription) error {
	if s.Schedule == nil {
		return nil
	}
	_, err := c.sc.V1SubscriptionSchedules.Release(ctx, s.Schedule.ID, nil)
	if err != nil {
		return err
	}
	s.Schedule = nil
	return nil
}

// goesOn takes back an end that was noted.
func (c *Client) goesOn(ctx context.Context, s *stripe.Subscription) error {
	if s.CancelAt == 0 {
		return nil
	}
	if _, err := c.sc.V1Subscriptions.Update(ctx, s.ID, &stripe.SubscriptionUpdateParams{CancelAtPeriodEnd: stripe.Bool(false)}); err != nil {
		return err
	}
	s.CancelAt = 0
	return nil
}

// drop takes away a change that waits for the bank, so that its page can't be paid: its
// invoice is closed. Stripe does that by itself only where the next choice is paid at once.
func (c *Client) drop(ctx context.Context, s *stripe.Subscription) error {
	i := s.LatestInvoice
	if s.PendingUpdate == nil || i == nil || i.Status != stripe.InvoiceStatusOpen || i.BillingReason != stripe.InvoiceBillingReasonSubscriptionUpdate {
		return nil
	}
	if _, err := c.sc.V1Invoices.VoidInvoice(ctx, i.ID, nil); err != nil {
		if now, looked := c.sc.V1Invoices.Retrieve(ctx, i.ID, nil); looked != nil || now.Status == stripe.InvoiceStatusOpen {
			return err
		}
	}
	s.PendingUpdate = nil
	return nil
}

// unnote takes back whatever was chosen and hasn't begun. The schedule goes before the end:
// Stripe changes no end while it is on.
func (c *Client) unnote(ctx context.Context, s *stripe.Subscription) error {
	if err := c.drop(ctx, s); err != nil {
		return err
	}
	if err := c.release(ctx, s); err != nil {
		return err
	}
	return c.goesOn(ctx, s)
}

func toConfirm(s *stripe.Subscription) (pay.Result, bool) {
	w := waiting(s)
	if w == nil || w.Page == "" {
		return pay.Result{}, false
	}
	return pay.Result{Outcome: pay.ToConfirm, Page: w.Page, Until: w.Until}, true
}

// waitsFor says whether what waits for the bank is these prices.
func waitsFor(s *stripe.Subscription, prices []string) bool {
	w := waiting(s)
	if w == nil {
		return false
	}
	var ids []string
	for _, one := range w.Prices {
		ids = append(ids, one.ID)
	}
	return same(ids, prices)
}

// aDay is how long a change that was made and then replaced is still answered "done", as long
// as Stripe itself keeps an answer for its key.
const aDay = 24 * time.Hour

// unseen is how old a change that wasn't made may be and still be wanted. What was noted and
// taken back since leaves no trace at Stripe, so only its age can tell.
const unseen = time.Hour

// skew is how far ahead of our clock the moment of a change may be and still be taken for now.
const skew = time.Minute

// since says what has become of a wish: whether an invoice with its mark is paid (made), and
// whether something else was chosen after its moment (newer). Such a wish comes from somebody
// who went back in the browser, and takes nothing back.
func (c *Client) since(ctx context.Context, s *stripe.Subscription, wish string, at time.Time) (made, newer bool, err error) {
	last, err := c.latest(ctx, s.ID)
	if err != nil {
		return false, false, err
	}
	mine := func(i *stripe.Invoice) bool {
		return i.Parent != nil && i.Parent.SubscriptionDetails != nil && i.Parent.SubscriptionDetails.Metadata[metaChange] == wish
	}
	for _, i := range last {
		if !mine(i) {
			continue
		}
		made = made || i.Status == stripe.InvoiceStatusPaid
		if t := moment(i.Created); t.Before(at) { // its moment was a little ahead
			at = t
		}
	}
	newer = s.Schedule != nil && s.Schedule.Created > at.Unix() || s.CancelAt != 0 && s.CanceledAt > at.Unix()
	for _, i := range last {
		// Another change since, whatever became of it.
		newer = newer || !mine(i) && i.BillingReason == stripe.InvoiceBillingReasonSubscriptionUpdate && i.Created > at.Unix()
	}
	return made, newer, nil
}

// periodStart is when the month that runs now began.
func periodStart(s *stripe.Subscription) time.Time {
	var from int64
	for _, one := range items(s) {
		from = max(from, one.CurrentPeriodStart)
	}
	return moment(from)
}

// Change has these prices hold from now on, for the sum that a Preview counted at a moment.
// It ends with pay.ErrNotActive where the subscription isn't paid, and with pay.ErrChanged
// where something else was chosen since (one that was made is still "done" for a day), or where
// it wasn't made and its moment is more than an hour old or from an earlier month, and where
// the moment is more than a minute ahead or not before the end of the paid month. A new
// card is a new wish and needs a new key: under the old one the bank's first answer holds.
func (c *Client) Change(ctx context.Context, wish, subscription string, prices []string, at time.Time) (pay.Result, error) {
	ctx, done := within(ctx)
	defer done()
	var out pay.Result
	var again bool // Stripe repeated a success: only a look says whether it still holds
	err := eachKey(wish, func(key string) error {
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
			return err
		}
		if s.Status != stripe.SubscriptionStatusActive {
			return pay.ErrNotActive
		}
		// From a moment ahead the days left would cost next to nothing.
		now := c.now()
		if at.Sub(now) > skew || !at.Before(paidUntil(s)) {
			return pay.ErrChanged
		}
		at := at // of this try
		if at.After(now) {
			at = now
		}
		if result, ok := toConfirm(s); ok && waitsFor(s, prices) {
			out = result
			return nil
		}
		made, newer, err := c.since(ctx, s, wish, at)
		if err != nil {
			return err
		}
		if newer {
			if made && c.now().Sub(at) <= aDay {
				out = pay.Result{Outcome: pay.Done}
				return nil
			}
			return pay.ErrChanged
		}
		if !made && c.now().Sub(at) > unseen {
			return pay.ErrChanged
		}
		var change []row
		if !same(priceIDs(s), prices) {
			if again {
				return errUnsure
			}
			if at.Before(periodStart(s)) { // Stripe refuses that, with no word of why
				return pay.ErrChanged
			}
			to, err := c.wanted(ctx, s, prices)
			if err != nil {
				return err
			}
			if change, err = rows(s, to); err != nil {
				return err
			}
		}
		if err := c.unnote(ctx, s); err != nil {
			return err
		}
		if len(change) == 0 {
			out = pay.Result{Outcome: pay.Done}
			return nil
		}
		ask := func(behaviour, key string) (made *stripe.Subscription, err error) {
			params := &stripe.SubscriptionUpdateParams{ProrationBehavior: stripe.String("always_invoice"),
				PaymentBehavior: stripe.String(behaviour), ProrationDate: stripe.Int64(at.Unix())}
			for _, one := range change {
				item := &stripe.SubscriptionUpdateItemParams{Price: stripe.String(one.price)}
				if one.item != "" {
					item.ID = stripe.String(one.item)
				}
				params.Items = append(params.Items, item)
			}
			params.AddMetadata(metaChange, wish)
			keyed(&params.Params, key)
			err = inTurn(ctx, func() error {
				made, err = c.sc.V1Subscriptions.Update(ctx, s.ID, params)
				return err
			})
			return made, err
		}
		answer, err := ask("error_if_incomplete", key)
		switch {
		case err == nil && repeated(answer.LastResponse):
			again = true
			return errStale
		case err == nil:
			out = pay.Result{Outcome: pay.Done}
			return nil
		case declined(err), withoutCard(err):
			out = pay.Result{Outcome: pay.Refused}
			return nil
		case !said(err, "subscription_payment_intent_requires_action"):
			return err
		}
		// Only now: for a card that is simply refused this would leave a bill that is tried again.
		waits, err := ask("pending_if_incomplete", key+"/confirm")
		if err != nil {
			return err
		}
		if repeated(waits.LastResponse) { // what waited then may have run out since
			return errStale
		}
		if s, err = c.retrieve(ctx, subscription); err != nil {
			return err
		}
		if result, ok := toConfirm(s); ok {
			out = result
			return nil
		}
		if same(priceIDs(s), prices) {
			out = pay.Result{Outcome: pay.Done}
			return nil
		}
		return errUnsure
	})
	if err != nil {
		return pay.Result{}, failed(ctx, "changing the subscription", err)
	}
	return out, nil
}

// errUnsure is something of which it isn't known how it stands.
var errUnsure = errors.New("it isn't known how it stands")

// ChangeLater notes these prices for the next 1st, in the place of what was noted before.
func (c *Client) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	ctx, done := within(ctx)
	defer done()
	err := eachKey(key, func(key string) error {
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
			return err
		}
		if err := c.drop(ctx, s); err != nil {
			return err
		}
		if s.CancelAt != 0 { // Stripe would take both, and hide the end
			if err := c.unnote(ctx, s); err != nil {
				return err
			}
		}
		if same(priceIDs(s), prices) {
			return c.release(ctx, s)
		}
		until := paidUntil(s)
		if k := s.Schedule; k != nil && !slices.ContainsFunc(k.Phases, func(p *stripe.SubscriptionSchedulePhase) bool { return !moment(p.StartDate).Before(until) }) {
			// Its change has begun, and it takes no other.
			if err := c.release(ctx, s); err != nil {
				return err
			}
		}
		if next, _ := noted(s); next != nil && same(next, prices) {
			return nil
		}
		k := s.Schedule
		if k == nil {
			params := &stripe.SubscriptionScheduleCreateParams{FromSubscription: stripe.String(s.ID)}
			keyed(&params.Params, key+"/schedule")
			if err := inTurn(ctx, func() error {
				k, err = c.sc.V1SubscriptionSchedules.Create(ctx, params)
				return err
			}); err != nil {
				return err
			}
			if repeated(k.LastResponse) { // it may have been let go since
				return errStale
			}
		}
		if len(k.Phases) == 0 {
			return errUnsure
		}
		now := k.Phases[0]
		this := &stripe.SubscriptionScheduleUpdatePhaseParams{StartDate: stripe.Int64(now.StartDate), EndDate: stripe.Int64(now.EndDate), ProrationBehavior: stripe.String("none")}
		for _, one := range now.Items {
			if one.Price == nil {
				return errUnsure
			}
			this.Items = append(this.Items, &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(one.Price.ID), Quantity: stripe.Int64(1)})
		}
		then := &stripe.SubscriptionScheduleUpdatePhaseParams{ProrationBehavior: stripe.String("none"),
			Duration: &stripe.SubscriptionScheduleUpdatePhaseDurationParams{Interval: stripe.String("month"), IntervalCount: stripe.Int64(1)}}
		for _, one := range prices {
			then.Items = append(then.Items, &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(one), Quantity: stripe.Int64(1)})
		}
		params := &stripe.SubscriptionScheduleUpdateParams{EndBehavior: stripe.String("release"), Phases: []*stripe.SubscriptionScheduleUpdatePhaseParams{this, then}}
		keyed(&params.Params, key+"/phases")
		return inTurn(ctx, func() error {
			made, err := c.sc.V1SubscriptionSchedules.Update(ctx, k.ID, params)
			if err == nil && repeated(made.LastResponse) {
				return errStale
			}
			return err
		})
	})
	if err != nil {
		return failed(ctx, "noting the change", err)
	}
	return nil
}

// CancelAtEnd notes the end for the next 1st, in the place of what was noted before.
func (c *Client) CancelAtEnd(ctx context.Context, _, subscription string) error {
	ctx, done := within(ctx)
	defer done()
	s, err := c.retrieve(ctx, subscription)
	if err != nil {
		return err
	}
	if err := c.drop(ctx, s); err != nil {
		return failed(ctx, "noting the end", err)
	}
	if s.Schedule == nil && s.CancelAt != 0 && s.CancelAt == paidUntil(s).Unix() {
		return nil
	}
	if err := c.release(ctx, s); err != nil {
		return c.unless(ctx, "noting the end", subscription, err, func(s *stripe.Subscription) bool {
			return s.Schedule == nil && s.CancelAt != 0 && s.CancelAt <= paidUntil(s).Unix()
		})
	}
	// One that somebody noted by hand for a later month doesn't end this one.
	if s.CancelAt == 0 || s.CancelAt > paidUntil(s).Unix() {
		if _, err := c.sc.V1Subscriptions.Update(ctx, s.ID, &stripe.SubscriptionUpdateParams{CancelAtPeriodEnd: stripe.Bool(true)}); err != nil {
			return failed(ctx, "noting the end", err)
		}
	}
	return nil
}

// unless is the failure of a step, unless a look finds that it is done all the same: another
// request can have done it in between.
func (c *Client) unless(ctx context.Context, what, subscription string, err error, done func(*stripe.Subscription) bool) error {
	if s, looked := c.retrieve(ctx, subscription); looked == nil && done(s) {
		return nil
	}
	return failed(ctx, what, err)
}

// KeepAsIs takes back whatever was noted.
func (c *Client) KeepAsIs(ctx context.Context, _, subscription string) error {
	ctx, done := within(ctx)
	defer done()
	s, err := c.retrieve(ctx, subscription)
	if err != nil {
		return err
	}
	if err := c.unnote(ctx, s); err != nil {
		return c.unless(ctx, "keeping it as it is", subscription, err, func(s *stripe.Subscription) bool {
			return s.Schedule == nil && s.CancelAt == 0 && s.PendingUpdate == nil
		})
	}
	return nil
}

// PutBack has a subscription for these prices again, for no money either way: what a change
// that was paid back took the place of. Whatever was noted is taken back first. With "none"
// Stripe would go on counting what went back as paid, so the change is prorated, and what that
// leaves for the next invoice is deleted (tried at the test account on 2026-12-25). Between
// the two the same change would cost nothing: it is asked until it ends without an error. A
// price that isn't sold any more is refused with pay.ErrRequest. Lines that aren't deleted before
// the month turns make that month cheaper for the customer: we bear that and never charge it
// later.
func (c *Client) PutBack(ctx context.Context, key, subscription string, prices []string) error {
	ctx, done := within(ctx)
	defer done()
	if err := c.KeepAsIs(ctx, key, subscription); err != nil {
		return err
	}
	err := eachKey(key, func(key string) error {
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
			return err
		}
		if s.Status != stripe.SubscriptionStatusActive {
			return pay.ErrNotActive
		}
		if !same(priceIDs(s), prices) {
			to, err := c.wanted(ctx, s, prices)
			if err != nil {
				return err
			}
			change, left, err := paired(s, to)
			if err != nil {
				return err
			}
			// From the start of the days that are paid, so that what is there again counts as paid
			// for all of them, as it was before the change.
			params := &stripe.SubscriptionUpdateParams{ProrationBehavior: stripe.String("create_prorations"),
				ProrationDate: stripe.Int64(periodStart(s).Unix())}
			for _, one := range change {
				item := &stripe.SubscriptionUpdateItemParams{Price: stripe.String(one.price)}
				if one.item != "" {
					item.ID = stripe.String(one.item)
				}
				params.Items = append(params.Items, item)
			}
			for _, one := range left {
				params.Items = append(params.Items, &stripe.SubscriptionUpdateItemParams{ID: stripe.String(one.ID), Deleted: stripe.Bool(true)})
			}
			// The same key again would be answered and do nothing, where the prices are others once more.
			if s.LatestInvoice != nil {
				key += "/" + s.LatestInvoice.ID
			}
			keyed(&params.Params, key)
			var made *stripe.Subscription
			if err := inTurn(ctx, func() error {
				made, err = c.sc.V1Subscriptions.Update(ctx, s.ID, params)
				return err
			}); err != nil {
				return err
			}
			if repeated(made.LastResponse) {
				return errStale
			}
		}
		return c.dropProrations(ctx, s)
	})
	if err != nil {
		return failed(ctx, "putting a change back", err)
	}
	return nil
}

// dropProrations deletes what a change left for the next invoice. A line that somebody wrote by
// hand is no proration and stays.
func (c *Client) dropProrations(ctx context.Context, s *stripe.Subscription) error {
	if s.Customer == nil {
		return errUnsure
	}
	params := &stripe.InvoiceItemListParams{Customer: stripe.String(s.Customer.ID), Pending: stripe.Bool(true)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1InvoiceItems.List(ctx, params))
	if err != nil {
		return err
	}
	for _, one := range all {
		if !one.Proration || one.Parent == nil || one.Parent.SubscriptionDetails == nil || one.Parent.SubscriptionDetails.Subscription != s.ID {
			continue
		}
		if _, err := c.sc.V1InvoiceItems.Delete(ctx, one.ID, nil); err != nil {
			if err := missing(ctx, "deleting a line that waits", err); !errors.Is(err, pay.ErrMissing) {
				return err
			}
		}
	}
	return nil
}

// EndNow ends one at once, and closes what it still owes.
func (c *Client) EndNow(ctx context.Context, _, subscription string) error {
	ctx, done := within(ctx)
	defer done()
	s, err := c.retrieve(ctx, subscription)
	if err != nil {
		return err
	}
	ended := func(s *stripe.Subscription) bool { return s.Status == stripe.SubscriptionStatusCanceled }
	if !ended(s) {
		if _, err := c.sc.V1Subscriptions.Cancel(ctx, s.ID, nil); err != nil {
			if err := c.unless(ctx, "ending the subscription", subscription, err, ended); err != nil {
				return err
			}
		}
	}
	open, err := c.invoicesOf(ctx, s.ID, stripe.InvoiceStatusOpen)
	if err != nil {
		return err
	}
	for _, one := range open {
		if _, err := c.sc.V1Invoices.VoidInvoice(ctx, one.ID, nil); err != nil {
			if now, looked := c.sc.V1Invoices.Retrieve(ctx, one.ID, nil); looked != nil || now.Status == stripe.InvoiceStatusOpen {
				return failed(ctx, "closing what is owed", err)
			}
		}
	}
	return nil
}

// bill reads one invoice.
func (c *Client) bill(ctx context.Context, id string) (*stripe.Invoice, error) {
	if !anID.MatchString(id) {
		return nil, noSuch("invoice")
	}
	i, err := c.sc.V1Invoices.Retrieve(ctx, id, nil)
	if err != nil {
		return nil, missing(ctx, "reading the invoice", err)
	}
	return i, nil
}

// PayAgain has an open invoice tried once more, with the card of the plan. A new card is a new
// wish and needs a new key: under the old one the bank's first answer holds. An invoice that
// is closed ends it with pay.ErrNothingToPay.
func (c *Client) PayAgain(ctx context.Context, key, invoice string) (pay.Result, error) {
	ctx, done := within(ctx)
	defer done()
	var out pay.Result
	err := eachKey(key, func(key string) error {
		i, err := c.bill(ctx, invoice)
		if err != nil {
			return err
		}
		switch i.Status {
		case stripe.InvoiceStatusPaid:
			out = pay.Result{Outcome: pay.Done}
			return nil
		case stripe.InvoiceStatusOpen:
		case stripe.InvoiceStatusVoid, stripe.InvoiceStatusUncollectible:
			return pay.ErrNothingToPay
		default:
			return errUnsure
		}
		params := &stripe.InvoicePayParams{}
		keyed(&params.Params, key)
		var made *stripe.Invoice
		err = inTurn(ctx, func() error {
			made, err = c.sc.V1Invoices.Pay(ctx, invoice, params)
			return err
		})
		switch {
		case err == nil && !repeated(made.LastResponse) && made.Status == stripe.InvoiceStatusPaid:
			out = pay.Result{Outcome: pay.Done}
		case err == nil:
			return errUnsure
		case declined(err):
			out = pay.Result{Outcome: pay.Refused}
		case said(err, "invoice_payment_intent_requires_action"):
			out = pay.Result{Outcome: pay.ToConfirm, Page: i.HostedInvoiceURL}
		default:
			return err
		}
		return nil
	})
	if err != nil {
		return pay.Result{}, failed(ctx, "paying the invoice", err)
	}
	return out, nil
}

// StopTries has Stripe itself try an open invoice no more.
func (c *Client) StopTries(ctx context.Context, _, invoice string) error {
	ctx, done := within(ctx)
	defer done()
	i, err := c.bill(ctx, invoice)
	if err != nil {
		return err
	}
	if i.Status != stripe.InvoiceStatusOpen || !i.AutoAdvance {
		return nil
	}
	if _, err := c.sc.V1Invoices.Update(ctx, invoice, &stripe.InvoiceUpdateParams{AutoAdvance: stripe.Bool(false)}); err != nil {
		return failed(ctx, "stopping the tries", err)
	}
	return nil
}

// cardPageSetting is the one setting of Stripe's page of a card on which nothing but the card
// can be changed. It is made where there is none.
func (c *Client) cardPageSetting(ctx context.Context) (string, error) {
	var id string
	err := eachKey("formward-"+metaCardPage, func(key string) error {
		list := &stripe.BillingPortalConfigurationListParams{Active: stripe.Bool(true)}
		list.Limit = stripe.Int64(pageSize)
		all, err := whole(ctx, c.sc.V1BillingPortalConfigurations.List(ctx, list))
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.Metadata[metaOurs] == metaCardPage {
				id = one.ID
				return nil
			}
		}
		params := &stripe.BillingPortalConfigurationCreateParams{
			Features: &stripe.BillingPortalConfigurationCreateFeaturesParams{
				PaymentMethodUpdate: &stripe.BillingPortalConfigurationCreateFeaturesPaymentMethodUpdateParams{Enabled: stripe.Bool(true)},
				InvoiceHistory:      &stripe.BillingPortalConfigurationCreateFeaturesInvoiceHistoryParams{Enabled: stripe.Bool(false)},
				CustomerUpdate:      &stripe.BillingPortalConfigurationCreateFeaturesCustomerUpdateParams{Enabled: stripe.Bool(false)},
				SubscriptionCancel:  &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionCancelParams{Enabled: stripe.Bool(false)},
				SubscriptionUpdate:  &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateParams{Enabled: stripe.Bool(false)},
			},
			Metadata: map[string]string{metaOurs: metaCardPage},
		}
		keyed(&params.Params, key)
		return inTurn(ctx, func() error {
			made, err := c.sc.V1BillingPortalConfigurations.Create(ctx, params)
			if err == nil {
				id = made.ID
			}
			return err
		})
	})
	return id, err
}

// CardPage is Stripe's page where a customer changes the card, and can do nothing else.
func (c *Client) CardPage(ctx context.Context, customer, back string) (string, error) {
	ctx, done := within(ctx)
	defer done()
	setting, err := c.cardPageSetting(ctx)
	if err != nil {
		return "", failed(ctx, "setting up the page of the card", err)
	}
	// The whole page and not the short form of it, which changes no card of a plan.
	s, err := c.sc.V1BillingPortalSessions.Create(ctx, &stripe.BillingPortalSessionCreateParams{
		Customer: stripe.String(customer), ReturnURL: stripe.String(back), Configuration: stripe.String(setting)})
	if err != nil {
		return "", failed(ctx, "opening the page of the card", err)
	}
	if s.URL == "" {
		return "", failed(ctx, "opening the page of the card", errStale)
	}
	return s.URL, nil
}

// PayBack gives back all that was paid for an invoice, and says how much of it has come back
// in all, also by an earlier call. Nothing of a payment whose money is gone by a dispute, or
// may yet be (lost).
func (c *Client) PayBack(ctx context.Context, key, invoice string) (pay.Money, error) {
	ctx, done := within(ctx)
	defer done()
	i, err := c.bill(ctx, invoice)
	if err != nil {
		return pay.Money{}, err
	}
	out := pay.Money{Currency: string(i.Currency)}
	err = eachKey(key, func(key string) error {
		taken, err := c.taken(ctx, invoice)
		if err != nil {
			return err
		}
		for _, m := range taken {
			// Of a disputed payment the bank has its part, or decides about it yet.
			if !m.charged || m.disputed || m.givenBack >= m.taken {
				continue
			}
			params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(m.intent)}
			keyed(&params.Params, key+"/"+m.intent)
			if err := c.refund(ctx, params); err != nil {
				return err
			}
		}
		if taken, err = c.taken(ctx, invoice); err != nil {
			return err
		}
		out.Amount = 0
		for _, m := range taken {
			out.Amount += m.givenBack
		}
		return nil
	})
	if err != nil {
		return pay.Money{}, failed(ctx, "paying back", err)
	}
	return out, nil
}

// PayBackPart gives back so much of an invoice that this sum has come back in all, and says how
// much has: first on the payment, and what is beyond what was paid, which a credit paid, onto the
// customer's balance, which Stripe takes off the next invoices. What came back by an earlier call
// or by hand counts, so twice is the same as once. Nothing is asked of the card of a disputed
// payment, and nothing at all while the bank still decides.
func (c *Client) PayBackPart(ctx context.Context, key, invoice string, inAll pay.Money) (pay.Money, error) {
	ctx, done := within(ctx)
	defer done()
	i, err := c.bill(ctx, invoice)
	if err != nil {
		return pay.Money{}, err
	}
	out := pay.Money{Currency: string(i.Currency)}
	if inAll.Currency != out.Currency {
		return pay.Money{}, failed(ctx, "paying back a part in another currency", errUnsure)
	}
	// What a credit paid of it: what its lines asked for, beyond what it took.
	var credited int64
	if i.Customer != nil && inAll.Amount > i.AmountPaid {
		_, _, charged, _, _, err := c.charged(ctx, i)
		if err != nil {
			return pay.Money{}, err
		}
		credited = min(byCredit(i, charged), inAll.Amount-i.AmountPaid)
	}
	err = eachKey(key, func(key string) error {
		taken, err := c.taken(ctx, invoice)
		if err != nil {
			return err
		}
		var onBalance int64
		if credited > 0 {
			all, err := c.onBalance(ctx, i.Customer.ID)
			if err != nil {
				return err
			}
			onBalance = all[invoice]
		}
		rest := inAll.Amount - onBalance
		for _, m := range taken {
			rest -= m.givenBack
		}
		for _, m := range taken {
			if !m.charged || m.disputed || m.givenBack >= m.taken || rest <= 0 {
				continue
			}
			part := min(rest, m.taken-m.givenBack)
			params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(m.intent), Amount: stripe.Int64(part)}
			// Told apart from what goes back by hand, or by the bank (pay.Payment.Ours).
			// (https://docs.stripe.com/api/refunds/create)
			params.AddMetadata(metaOurs, metaBeyond)
			keyed(&params.Params, key+"/"+m.intent)
			if err := c.refund(ctx, params); err != nil {
				return err
			}
			rest -= part
		}
		if credit := min(rest, credited-onBalance); credit > 0 && !slices.ContainsFunc(taken, func(m money) bool { return m.undecided }) {
			if err := c.toBalance(ctx, key, i, credit); err != nil {
				return err
			}
			onBalance += credit
		}
		if taken, err = c.taken(ctx, invoice); err != nil {
			return err
		}
		out.Amount = onBalance
		for _, m := range taken {
			out.Amount += m.givenBack
		}
		return nil
	})
	if err != nil {
		return pay.Money{}, failed(ctx, "paying back a part", err)
	}
	return out, nil
}

// toBalance writes a credit of so much onto the balance of the customer of an invoice, marked
// with that invoice. (https://docs.stripe.com/api/customer_balance_transactions/create)
func (c *Client) toBalance(ctx context.Context, key string, i *stripe.Invoice, cents int64) error {
	params := &stripe.CustomerBalanceTransactionCreateParams{Customer: stripe.String(i.Customer.ID),
		Amount: stripe.Int64(-cents), Currency: stripe.String(string(i.Currency)),
		Metadata: map[string]string{metaOurs: metaBeyond, metaInvoice: i.ID}}
	keyed(&params.Params, key+"/balance")
	return inTurn(ctx, func() error {
		made, err := c.sc.V1CustomerBalanceTransactions.Create(ctx, params)
		switch {
		case err != nil:
			return err
		case repeated(made.LastResponse): // what is there already was read just now
			return errStale
		}
		return nil
	})
}

// refund asks for one. Where it was given back already, or is disputed by now, that is no
// failure.
func (c *Client) refund(ctx context.Context, params *stripe.RefundCreateParams) error {
	err := inTurn(ctx, func() error {
		made, err := c.sc.V1Refunds.Create(ctx, params)
		switch {
		case err != nil:
			return err
		case repeated(made.LastResponse): // what is still to give back was looked at just now
			return errStale
		case made.Status != stripe.RefundStatusSucceeded && made.Status != stripe.RefundStatusPending:
			return errUnsure
		}
		return nil
	})
	if said(err, "charge_already_refunded", "charge_disputed") {
		return nil
	}
	return err
}
