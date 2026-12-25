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

	// smallest is the least that Stripe takes at once, in cents (research note of phase 3;
	// for other currencies than the dollar it was not checked).
	smallest = 50

	// A payment page lasts a day at most where no end is given, and half an hour at least
	// where one is. A minute is for a clock that isn't quite Stripe's.
	longestPage  = 24 * time.Hour
	shortestPage = 31 * time.Minute
)

// turn is the next 1st at 10:00 UTC after a moment, when a month is paid.
func turn(t time.Time) time.Time {
	t = t.UTC()
	at := time.Date(t.Year(), t.Month(), 1, 10, 0, 0, 0, time.UTC)
	if !at.After(t) {
		at = at.AddDate(0, 1, 0)
	}
	return at
}

// keyed gives a request the key it is asked with.
func keyed(p *stripe.Params, key string) { p.IdempotencyKey = stripe.String(key) }

// Customer is the id of an organization at Stripe. It is made where there is none.
func (c *Client) Customer(ctx context.Context, key, organization, email string) (string, error) {
	ctx, done := within(ctx)
	defer done()
	var id string
	err := eachKey(key, func(key string) error {
		// Stripe's search finds one only about a minute after it was made; the key covers that.
		search := &stripe.CustomerSearchParams{}
		search.Query = fmt.Sprintf("metadata['%s']:'%s'", metaOrganization, quoted(organization))
		search.Limit = stripe.Int64(pageSize)
		for one, err := range c.sc.V1Customers.Search(ctx, search).All(ctx) {
			if err != nil {
				return err
			}
			if one.Metadata[metaOrganization] == organization {
				id = one.ID // the oldest, which is the last
			}
		}
		if id != "" {
			return nil
		}
		params := &stripe.CustomerCreateParams{Email: stripe.String(email), Metadata: map[string]string{metaOrganization: organization}}
		keyed(&params.Params, key)
		return inTurn(ctx, func() error {
			made, err := c.sc.V1Customers.Create(ctx, params)
			if err == nil {
				id = made.ID
			}
			return err
		})
	})
	if err != nil {
		return "", failed(ctx, "making the customer", err)
	}
	return id, nil
}

// quoted is a text inside the quotes of a search.
func quoted(text string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(text)
}

// openPage is the open payment page of a wish, or nil.
func (c *Client) openPage(ctx context.Context, customer, wish string) (*stripe.CheckoutSession, error) {
	params := &stripe.CheckoutSessionListParams{Customer: stripe.String(customer), Status: stripe.String(string(stripe.CheckoutSessionStatusOpen))}
	params.Limit = stripe.Int64(pageSize)
	open, err := whole(ctx, c.sc.V1CheckoutSessions.List(ctx, params))
	if err != nil {
		return nil, err
	}
	for _, one := range open {
		if one.Metadata[metaWish] == wish {
			return one, nil
		}
	}
	return nil, nil
}

// Checkout opens a payment page for the days left until the 1st. It can't be paid after it.
func (c *Client) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	ctx, done := within(ctx)
	defer done()
	var found *stripe.CheckoutSession
	err := eachKey(key, func(asked string) error {
		var err error
		if found, err = c.openPage(ctx, order.Customer, key); err != nil || found != nil {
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
				BillingCycleAnchorConfig: &stripe.CheckoutSessionCreateSubscriptionDataBillingCycleAnchorConfigParams{DayOfMonth: stripe.Int64(1), Hour: stripe.Int64(10)},
				ProrationBehavior:        stripe.String("create_prorations"),
				Metadata:                 map[string]string{metaOrganization: order.Organization},
			},
		}
		for _, one := range order.Prices {
			params.LineItems = append(params.LineItems, &stripe.CheckoutSessionCreateLineItemParams{Price: stripe.String(one), Quantity: stripe.Int64(1)})
		}
		now := c.now()
		if until := turn(now); until.Sub(now) < longestPage {
			if soonest := now.Add(shortestPage); until.Before(soonest) {
				until = soonest
			}
			params.ExpiresAt = stripe.Int64(until.Unix())
		}
		keyed(&params.Params, asked)
		return inTurn(ctx, func() error {
			made, err := c.sc.V1CheckoutSessions.Create(ctx, params)
			if err != nil {
				return err
			}
			if repeated(made.LastResponse) { // as it was then, and it may be over by now
				if made, err = c.sc.V1CheckoutSessions.Retrieve(ctx, made.ID, nil); err != nil {
					return err
				}
				if made.Status != stripe.CheckoutSessionStatusOpen {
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
		return pay.Page{}, failed(ctx, "opening the payment page", errStale)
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
		s, err := c.sc.V1CheckoutSessions.Retrieve(ctx, page, nil)
		if err != nil {
			return pay.PageEnd{}, failed(ctx, "reading the payment page", err)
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
			if _, refused = c.sc.V1CheckoutSessions.Expire(ctx, page, nil); refused == nil {
				return pay.PageEnd{State: pay.PageEnded}, nil
			}
		default:
			return pay.PageEnd{}, failed(ctx, "reading the payment page", errStale)
		}
	}
	return pay.PageEnd{}, failed(ctx, "ending the payment page", refused)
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
				return nil, noSuch("price")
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

var errTakesAway = errors.New("stripepay: a change at once takes nothing away: note it for the 1st")

// rows says which item gets which price. A new price takes the item of one of the same
// product, or else of the same kind (the plan's, an extra's); what is left is added.
func rows(s *stripe.Subscription, to []wanted) ([]row, error) {
	var out []row
	var old []*stripe.SubscriptionItem
	added := slices.Clone(to)
	for _, item := range items(s) {
		if item.Price == nil || item.Price.Product == nil {
			return nil, errStale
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
	if len(old) > 0 {
		return nil, errTakesAway
	}
	for _, one := range added {
		out = append(out, row{price: one.id})
	}
	return out, nil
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
		return none, cannot(ctx, "counting the change", err)
	}
	at := c.now().Unix()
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
	currency := string(i.Currency)
	out := pay.Preview{Today: pay.Money{Currency: currency}, Later: pay.Money{Currency: currency}, Monthly: pay.Money{Currency: currency}, At: moment(at)}
	switch due := i.AmountDue; {
	case due >= smallest:
		out.Today.Amount = due
	case due > 0: // Stripe says "due" also of what it won't take today
		out.Later.Amount = due
	}
	for _, one := range to {
		out.Monthly.Amount += one.sum.Amount
	}
	return out, nil
}

// cannot is a failure of ours to say what was wanted, which keeps its own words.
func cannot(ctx context.Context, what string, err error) error {
	if errors.Is(err, errTakesAway) {
		return err
	}
	return failed(ctx, what, err)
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

// unnote takes back whatever was noted. The schedule goes first: Stripe changes no end while
// it is on.
func (c *Client) unnote(ctx context.Context, s *stripe.Subscription) error {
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

// Change has these prices hold from now on, for the sum that a Preview counted at a moment.
func (c *Client) Change(ctx context.Context, key, subscription string, prices []string, at time.Time) (pay.Result, error) {
	ctx, done := within(ctx)
	defer done()
	var out pay.Result
	var again bool // Stripe repeated a success: only a look says whether it still holds
	err := eachKey(key, func(key string) error {
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
			return err
		}
		if err := c.unnote(ctx, s); err != nil {
			return err
		}
		if same(priceIDs(s), prices) {
			out = pay.Result{Outcome: pay.Done}
			return nil
		}
		if w := waiting(s); w != nil {
			var waits []string
			for _, one := range w.Prices {
				waits = append(waits, one.ID)
			}
			if result, ok := toConfirm(s); ok && same(waits, prices) {
				out = result
				return nil
			}
		}
		if again {
			return errUnsure
		}
		to, err := c.wanted(ctx, s, prices)
		if err != nil {
			return err
		}
		change, err := rows(s, to)
		if err != nil {
			return err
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
			keyed(&params.Params, key)
			err = inTurn(ctx, func() error {
				made, err = c.sc.V1Subscriptions.Update(ctx, s.ID, params)
				return err
			})
			return made, err
		}
		made, err := ask("error_if_incomplete", key)
		switch {
		case err == nil && repeated(made.LastResponse):
			again = true
			return errStale
		case err == nil:
			out = pay.Result{Outcome: pay.Done}
			return nil
		case said(err, "card_declined"):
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
		return pay.Result{}, cannot(ctx, "changing the subscription", err)
	}
	return out, nil
}

// errUnsure is a change of which it isn't known whether it was made.
var errUnsure = errors.New("it isn't known whether it was done")

// ChangeLater notes these prices for the next 1st, in the place of what was noted before.
func (c *Client) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	ctx, done := within(ctx)
	defer done()
	err := eachKey(key, func(key string) error {
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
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
	if s.Schedule == nil && s.CancelAt != 0 && s.CancelAt == paidUntil(s).Unix() {
		return nil
	}
	if err := c.release(ctx, s); err != nil {
		return c.unless(ctx, "noting the end", subscription, err, func(s *stripe.Subscription) bool { return s.Schedule == nil && s.CancelAt != 0 })
	}
	if s.CancelAt == 0 {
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
		return c.unless(ctx, "keeping it as it is", subscription, err, func(s *stripe.Subscription) bool { return s.Schedule == nil && s.CancelAt == 0 })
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
		return nil, failed(ctx, "reading the invoice", err)
	}
	return i, nil
}

// PayAgain has an open invoice tried once more, with the card of the plan.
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
		default:
			return errNothingToPay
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
		case said(err, "card_declined"):
			out = pay.Result{Outcome: pay.Refused}
		case said(err, "invoice_payment_intent_requires_action"):
			out = pay.Result{Outcome: pay.ToConfirm, Page: i.HostedInvoiceURL}
		default:
			return err
		}
		return nil
	})
	if errors.Is(err, errNothingToPay) {
		return pay.Result{}, err
	}
	if err != nil {
		return pay.Result{}, failed(ctx, "paying the invoice", err)
	}
	return out, nil
}

var errNothingToPay = errors.New("stripepay: the invoice is closed: there is nothing to pay")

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

// PayBack gives back all that was paid for an invoice.
func (c *Client) PayBack(ctx context.Context, key, invoice string) error {
	ctx, done := within(ctx)
	defer done()
	if _, err := c.bill(ctx, invoice); err != nil {
		return err
	}
	err := eachKey(key, func(key string) error {
		taken, err := c.taken(ctx, invoice)
		if err != nil {
			return err
		}
		for _, m := range taken {
			if !m.charged || m.givenBack >= m.taken {
				continue
			}
			params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(m.intent)}
			keyed(&params.Params, key+"/"+m.intent)
			err := inTurn(ctx, func() error {
				made, err := c.sc.V1Refunds.Create(ctx, params)
				if err == nil && repeated(made.LastResponse) { // what is still to give back was looked at just now
					return errStale
				}
				return err
			})
			if err != nil && !said(err, "charge_already_refunded") {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return failed(ctx, "paying back", err)
	}
	return nil
}
