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

// pageSize is the most that Stripe puts into one answer of a list.
const pageSize = 100

// payments is how many of the last paid invoices a Subscription names, and recent is how many
// invoices are read for them: a change that was dropped leaves a closed one between.
const (
	payments = 12
	recent   = 30
)

// metaOurs marks a product that is sold here, metaOrganization says whose something is.
const (
	metaOurs         = "formward"
	metaBeyond       = "beyond"  // under metaOurs, on what goes back of what was charged beyond what should have been
	metaInvoice      = "invoice" // on a credit on a balance, the invoice that it gives back of
	metaUndone       = "undone"  // under metaOurs, on what takes back what a late purchase did to a balance
	metaOrganization = "organization"
)

// whole reads a list to its end, or not at all.
func whole[T any](ctx context.Context, list *stripe.V1List[T]) ([]T, error) {
	var out []T
	for one, err := range list.All(ctx) {
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// onePage reads the one page of a list that begins behind the thing with the id after, "" for the first: next
// is the id that the page behind it begins after, "" after the last. An after that is no id is errUnsure, and
// nothing is asked. list asks by params, which it is called after they are set.
func onePage[T any](ctx context.Context, params *stripe.ListParams, after string, list func() *stripe.V1List[T], id func(T) string) (all []T, next string, err error) {
	if after != "" {
		if !anID.MatchString(after) {
			return nil, "", errUnsure
		}
		params.StartingAfter = stripe.String(after)
	}
	params.Limit, params.Single = stripe.Int64(pageSize), true
	one := list()
	if all, err = whole(ctx, one); err != nil {
		return nil, "", err
	}
	if one.Meta().HasMore && len(all) > 0 {
		next = id(all[len(all)-1])
	}
	return all, next, nil
}

// moment is a time of Stripe, zero where it has none.
func moment(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}

func price(p *stripe.Price) pay.Price {
	out := pay.Price{ID: p.ID, Sum: pay.Money{Amount: p.UnitAmount, Currency: string(p.Currency)},
		TaxIncluded: p.TaxBehavior == stripe.PriceTaxBehaviorInclusive}
	// A part of a cent has no whole sum, and one in steps has neither.
	out.Monthly = p.BillingScheme == stripe.PriceBillingSchemePerUnit && p.TransformQuantity == nil &&
		p.UnitAmountDecimal.IsInteger() && p.UnitAmountDecimal.IntPart() == p.UnitAmount &&
		p.Recurring != nil && p.Recurring.Interval == stripe.PriceRecurringIntervalMonth && p.Recurring.IntervalCount == 1 &&
		p.Recurring.UsageType == stripe.PriceRecurringUsageTypeLicensed
	if p.Product != nil {
		out.Product = p.Product.ID
	}
	if p.Recurring != nil {
		out.Every, out.Count = string(p.Recurring.Interval), int(p.Recurring.IntervalCount)
	}
	return out
}

// Catalogue is every product with a setting "formward", also those not on sale any more.
func (c *Client) Catalogue(ctx context.Context) ([]pay.Product, error) {
	ctx, done := within(ctx)
	defer done()
	list := &stripe.ProductListParams{}
	list.Limit = stripe.Int64(pageSize)
	products, err := whole(ctx, c.sc.V1Products.List(ctx, list))
	if err != nil {
		return nil, failed(ctx, "reading the products", err)
	}
	onSale := &stripe.PriceListParams{Active: stripe.Bool(true)}
	onSale.Limit = stripe.Int64(pageSize)
	prices, err := whole(ctx, c.sc.V1Prices.List(ctx, onSale))
	if err != nil {
		return nil, failed(ctx, "reading the prices", err)
	}
	of := map[string][]pay.Price{}
	for _, one := range prices {
		p := price(one)
		of[p.Product] = append(of[p.Product], p)
	}
	var out []pay.Product
	for _, one := range products {
		if _, ours := one.Metadata[metaOurs]; ours {
			read := pay.Product{ID: one.ID, Name: one.Name, OnSale: one.Active, Settings: one.Metadata, Prices: of[one.ID]}
			if one.TaxCode != nil {
				read.TaxCode = one.TaxCode.ID
			}
			out = append(out, read)
		}
	}
	return out, nil
}

// state is what Stripe's word means here.
func state(word stripe.SubscriptionStatus) pay.State {
	switch word {
	case stripe.SubscriptionStatusActive:
		return pay.Active
	case stripe.SubscriptionStatusPastDue, stripe.SubscriptionStatusUnpaid:
		return pay.Late
	case stripe.SubscriptionStatusIncomplete:
		return pay.NotBegun
	case stripe.SubscriptionStatusCanceled, stripe.SubscriptionStatusIncompleteExpired:
		return pay.Ended
	}
	return pay.Unsure
}

func items(s *stripe.Subscription) []*stripe.SubscriptionItem {
	if s.Items == nil {
		return nil
	}
	return s.Items.Data
}

// paidUntil is when the month that is paid for, or is to be, ends.
func paidUntil(s *stripe.Subscription) time.Time {
	var until int64
	for _, one := range items(s) {
		until = max(until, one.CurrentPeriodEnd)
	}
	return moment(until)
}

// summary is what a subscription says by itself. The latest invoice has to be expanded for a
// change that waits.
func summary(s *stripe.Subscription) pay.Subscription {
	out := pay.Subscription{ID: s.ID, Organization: s.Metadata[metaOrganization], State: state(s.Status), Word: string(s.Status),
		Began: moment(s.StartDate), PaidUntil: paidUntil(s), EndsAt: moment(s.CancelAt), EndedAt: moment(s.EndedAt), Paused: s.PauseCollection != nil}
	if out.Paused {
		out.PausedByHand, out.PausedFor = s.Metadata[metaPaused] == "", pausedFor(s.Metadata[metaPaused])
	}
	if s.Customer != nil {
		out.Customer = s.Customer.ID
	}
	for _, one := range items(s) {
		if one.Price != nil {
			out.Prices = append(out.Prices, price(one.Price))
		}
	}
	out.Waiting = waiting(s)
	out.Card, out.Method = chargedTo(s)
	return out
}

// theirCard is the method that the customer of a subscription has chosen, for a call that reads
// that customer with it (https://docs.stripe.com/api/customers/object#customer_object-invoice_settings).
const theirCard = "customer.invoice_settings.default_payment_method"

// chargedTo is the way of paying that Stripe charges a subscription to: its own, and where it has
// none the one that its customer has chosen
// (https://docs.stripe.com/api/subscriptions/object#subscription_object-default_payment_method).
// One that was removed is still named for a while, with nobody whose it is, and is none (tried at
// the test account on 2026-12-25 and 2026-12-28). Both have to be expanded.
func chargedTo(s *stripe.Subscription) (card pay.Card, method string) {
	ways := []*stripe.PaymentMethod{s.DefaultPaymentMethod}
	if s.Customer != nil && s.Customer.InvoiceSettings != nil {
		ways = append(ways, s.Customer.InvoiceSettings.DefaultPaymentMethod)
	}
	for _, m := range ways {
		if m == nil || m.Customer == nil {
			continue
		}
		card.Kind = string(m.Type)
		if m.Card != nil {
			card.Brand, card.Last4 = string(m.Card.Brand), m.Card.Last4
		}
		return card, m.ID
	}
	return pay.Card{}, ""
}

// waiting is a change that begins once it is paid. Stripe names only what changes.
func waiting(s *stripe.Subscription) *pay.Waiting {
	p := s.PendingUpdate
	if p == nil {
		return nil
	}
	changed := map[string]*stripe.Price{}
	var added []*stripe.Price
	there := map[string]bool{}
	for _, one := range items(s) {
		there[one.ID] = true
	}
	for _, one := range p.SubscriptionItems {
		if one.Price == nil {
			continue
		}
		if there[one.ID] {
			changed[one.ID] = one.Price
		} else {
			added = append(added, one.Price)
		}
	}
	out := &pay.Waiting{Until: moment(p.ExpiresAt)}
	for _, one := range items(s) {
		if next, ok := changed[one.ID]; ok {
			out.Prices = append(out.Prices, price(next))
		} else if one.Price != nil {
			out.Prices = append(out.Prices, price(one.Price))
		}
	}
	for _, one := range added {
		out.Prices = append(out.Prices, price(one))
	}
	if s.LatestInvoice != nil {
		out.Page, out.Wish = s.LatestInvoice.HostedInvoiceURL, mark(s.LatestInvoice)
	}
	return out
}

// retrieve is one subscription with all that is asked about it by id.
func (c *Client) retrieve(ctx context.Context, id string) (*stripe.Subscription, error) {
	if !anID.MatchString(id) {
		return nil, noSuch("subscription")
	}
	params := &stripe.SubscriptionRetrieveParams{}
	for _, one := range []string{"items.data.price.product", "default_payment_method", theirCard, "latest_invoice", "schedule"} {
		params.AddExpand(one)
	}
	s, err := c.sc.V1Subscriptions.Retrieve(ctx, id, params)
	if err != nil {
		return nil, missing(ctx, "reading the subscription", err)
	}
	if err := entire(ctx, s); err != nil {
		return nil, err
	}
	return s, nil
}

// entire is an error where Stripe says that a subscription has more than what came with it:
// half of what somebody has bought is not it. It was tried with twelve items, which came whole.
func entire(ctx context.Context, s *stripe.Subscription) error {
	if s.Items != nil && s.Items.HasMore {
		return failed(ctx, "reading the items of the subscription", errUnsure)
	}
	return nil
}

// lines are all the lines of an invoice. Stripe puts ten into the invoice itself.
func (c *Client) lines(ctx context.Context, i *stripe.Invoice) ([]*stripe.InvoiceLineItem, error) {
	if i.Lines == nil {
		return nil, nil
	}
	if !i.Lines.HasMore {
		return i.Lines.Data, nil
	}
	params := &stripe.InvoiceListLinesParams{Invoice: stripe.String(i.ID)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1Invoices.ListLines(ctx, params))
	if err != nil {
		return nil, failed(ctx, "reading the lines of an invoice", err)
	}
	return all, nil
}

// charged are the ids of the prices that an invoice asks money for, those that it credits, which
// are what was left, and the days that what is asked for is for. Of a month's own invoice it is
// its own lines alone, not what was carried over from before, and sum is what they ask for with
// the tax that comes on top, and less the discounts.
func (c *Client) charged(ctx context.Context, i *stripe.Invoice) (ids, left []string, sum int64, from, until time.Time, err error) {
	month := i.BillingReason != stripe.InvoiceBillingReasonSubscriptionUpdate
	lines, err := c.lines(ctx, i)
	if err != nil {
		return nil, nil, 0, time.Time{}, time.Time{}, err
	}
	held := lastCredits{}
	for _, line := range lines {
		if month && carried(line) {
			continue
		}
		var price string
		if line.Pricing != nil && line.Pricing.PriceDetails != nil && line.Pricing.PriceDetails.Price != nil {
			price = line.Pricing.PriceDetails.Price.ID
		}
		if line.Amount < 0 && price != "" {
			held.add(line, price)
		}
		if line.Amount <= 0 {
			continue
		}
		if price != "" {
			ids = append(ids, price)
		}
		sum += line.Amount
		for _, tax := range line.Taxes {
			if tax.TaxBehavior == stripe.InvoiceLineItemTaxTaxBehaviorExclusive {
				sum += tax.Amount
			}
		}
		if p := line.Period; p != nil {
			if begins := moment(p.Start); !begins.IsZero() && (from.IsZero() || begins.Before(from)) {
				from = begins
			}
			if ends := moment(p.End); ends.After(until) {
				until = ends
			}
		}
	}
	// What a discount of the invoice takes off is not asked for, so no credit paid it.
	for _, off := range i.TotalDiscountAmounts {
		sum -= off.Amount
	}
	return ids, held.prices(), max(sum, 0), from, until, nil
}

// lastCredits are, of the lines that credit something, the last of each item of a subscription:
// what was there right before. A change that reaches Stripe with a moment of before the one that
// is there credits each that was there since that moment, the earlier ones for the days up to
// the next (tried at the test account on 2026-12-28): the last is that whose days begin last,
// and of two that begin together the one listed later.
type lastCredits []struct {
	item, price string
	from        int64
}

func (held *lastCredits) add(line *stripe.InvoiceLineItem, price string) {
	// A line that names no item goes by its price, so that none takes the place of another.
	item, from := price, int64(0)
	if of := line.Parent; of != nil && of.SubscriptionItemDetails != nil && of.SubscriptionItemDetails.SubscriptionItem != "" {
		item = of.SubscriptionItemDetails.SubscriptionItem
	}
	if line.Period != nil {
		from = line.Period.Start
	}
	for n, one := range *held {
		if one.item == item {
			if from >= one.from {
				(*held)[n].price, (*held)[n].from = price, from
			}
			return
		}
	}
	*held = append(*held, struct {
		item, price string
		from        int64
	}{item, price, from})
}

func (held lastCredits) prices() (out []string) {
	for _, one := range held {
		out = append(out, one.price)
	}
	return out
}

// putBacks are what tells the lines that a putting back of ours leaves in a month: the prices
// that were bought or credited in it, and the moments from which they were. Put back with
// create_prorations from the month's start, Stripe credits each price from the day on which it
// came, so such a line begins at the start of the month or at one of those moments (tried at
// the test account on 2026-12-28). A proration that somebody made by hand begins at neither.
type putBacks struct {
	from   []time.Time
	prices []string
}

// has says whether a proration of these days and this price is one of them.
func (of putBacks) has(begins time.Time, price *stripe.Price) bool {
	return price != nil && slices.Contains(of.prices, price.ID) && slices.ContainsFunc(of.from, begins.Equal)
}

// linePrice is the price of a line of an invoice, nil where it has none.
func linePrice(line *stripe.InvoiceLineItem) *stripe.Price {
	if line.Pricing == nil || line.Pricing.PriceDetails == nil {
		return nil
	}
	return line.Pricing.PriceDetails.Price
}

// ourCarried is what lines of our own putting back added to this month: prorations of the month
// before (putBacks), where a change of that month went back. Somebody's proration in a month
// where nothing went back is none of them.
func ourCarried(lines []*stripe.InvoiceLineItem, month pay.Payment, all []pay.Payment) (sum int64) {
	of, back := putBacks{from: []time.Time{month.From.AddDate(0, -1, 0)}}, false
	for _, p := range all {
		if p.Change && p.Until.Equal(month.From) {
			back = back || wentOrMay(p)
			of.from, of.prices = append(of.from, p.From), append(of.prices, append(pay.IDs(p.Prices), pay.IDs(p.Left)...)...)
		}
	}
	if !back {
		return 0
	}
	for _, line := range lines {
		if !carried(line) || !line.Parent.InvoiceItemDetails.Proration || line.Period == nil || !of.has(moment(line.Period.Start), linePrice(line)) {
			continue
		}
		sum += line.Amount
		for _, tax := range line.Taxes {
			if tax.TaxBehavior == stripe.InvoiceLineItemTaxTaxBehaviorExclusive {
				sum += tax.Amount
			}
		}
	}
	return sum
}

// wentOrMay says of a change that some of it went back or may have, so that it may have been
// put back: paid back, a part of it too, disputed, lost, undone, or a change that took nothing (a late one).
func wentOrMay(p pay.Payment) bool {
	return p.Change && (p.Undone || p.PaidBack.Amount > 0 || p.Sum.Amount == 0 || p.Lapsed || !p.DisputedAt.IsZero())
}

// carried says that a line is one that waited for the invoice: what a change left behind, or what
// somebody wrote by hand.
func carried(line *stripe.InvoiceLineItem) bool {
	return line.Parent != nil && line.Parent.InvoiceItemDetails != nil
}

// known are the prices that a call has already read, so that none is asked for twice.
type known map[string]pay.Price

func (c *Client) price(ctx context.Context, have known, id string) (pay.Price, error) {
	if p, ok := have[id]; ok {
		return p, nil
	}
	if !anID.MatchString(id) {
		return pay.Price{}, failed(ctx, "reading a price", errUnsure)
	}
	p, err := c.sc.V1Prices.Retrieve(ctx, id, nil)
	if err != nil {
		return pay.Price{}, failed(ctx, "reading a price", err)
	}
	have[id] = price(p)
	return have[id], nil
}

// noted is the phase of a schedule that is still to come, where it changes anything.
func noted(s *stripe.Subscription) (ids []string, at time.Time) {
	k := s.Schedule
	if k == nil || k.Status != stripe.SubscriptionScheduleStatusActive {
		return nil, time.Time{}
	}
	until := paidUntil(s)
	for _, phase := range k.Phases {
		if moment(phase.StartDate).Before(until) {
			continue
		}
		for _, one := range phase.Items {
			if one.Price != nil {
				ids = append(ids, one.Price.ID)
			}
		}
		if pay.SameIDs(ids, priceIDs(s)) {
			return nil, time.Time{}
		}
		return ids, moment(phase.StartDate)
	}
	return nil, time.Time{}
}

// Subscription is how one stands.
func (c *Client) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	ctx, done := within(ctx)
	defer done()
	out, waited, err := c.subscription(ctx, id)
	// One that was paid between the two readings would be there with what it bought missing.
	if err == nil && waited != "" && slices.ContainsFunc(out.Payments, func(p pay.Payment) bool { return p.Invoice == waited }) {
		out, _, err = c.subscription(ctx, id)
	}
	return out, err
}

// subscription reads one and then what was paid for it. waited is the invoice that what was to
// change in it waited for, "" where nothing did.
func (c *Client) subscription(ctx context.Context, id string) (_ pay.Subscription, waited string, _ error) {
	s, err := c.retrieve(ctx, id)
	if err != nil {
		return pay.Subscription{}, "", err
	}
	out := summary(s)
	have := known{}
	for _, one := range out.Prices {
		have[one.ID] = one
	}
	out.NotedAsked, out.NotedHere = notedAsked(s, c.now())
	next, at := noted(s)
	for _, id := range next {
		p, err := c.price(ctx, have, id)
		if err != nil {
			return pay.Subscription{}, "", err
		}
		out.Next, out.NextAt = append(out.Next, p), at
	}
	last, err := c.latest(ctx, s.ID)
	if err != nil {
		return pay.Subscription{}, "", err
	}
	for _, one := range last {
		if one.Status != stripe.InvoiceStatusOpen || s.PendingUpdate != nil && s.LatestInvoice != nil && one.ID == s.LatestInvoice.ID {
			continue // the latter is the one of the change that waits
		}
		found := invoice(one) // the last that is found is the oldest, which the days count from
		out.Open = &found
	}
	// How often it was tried says nothing of that: a payment without a card is counted too.
	if out.State == pay.Late && out.Open != nil {
		if err := c.tried(ctx, out.Open); err != nil {
			return pay.Subscription{}, "", err
		}
	}
	if out.Payments, err = c.paid(ctx, have, out.Customer, s.ID, s.Status == stripe.SubscriptionStatusCanceled, last); err != nil {
		return pay.Subscription{}, "", err
	}
	// Only where a change went back can lines of putting it back be left.
	if s.Status == stripe.SubscriptionStatusActive && slices.ContainsFunc(out.Payments, wentOrMay) {
		lines, err := c.loose(ctx, s)
		if err != nil {
			return pay.Subscription{}, "", failed(ctx, "reading the lines that wait", err)
		}
		out.Loose = len(lines) > 0
		for _, one := range lines {
			out.LooseSum = pay.Money{Amount: out.LooseSum.Amount + one.Amount, Currency: string(one.Currency)}
		}
	}
	if s.PendingUpdate != nil && s.LatestInvoice != nil {
		waited = s.LatestInvoice.ID
	}
	return out, waited, nil
}

// notedAsked is when what is noted was chosen, zero for nothing, and whether a request of ours
// said so. An end without a schedule that notes one is on the subscription itself. A note that was
// made by hand says nothing, and counts from the day of its schedule: an old one that was edited since,
// from its first day.
func notedAsked(s *stripe.Subscription, now time.Time) (at time.Time, here bool) {
	k := s.Schedule
	if k != nil && k.Status == stripe.SubscriptionScheduleStatusActive {
		at, here = askedAt(k.Metadata, metaAsked, now, moment(k.Created)), k.Metadata[metaAsked] != ""
	}
	if s.CancelAt != 0 && (k == nil || k.EndBehavior != stripe.SubscriptionScheduleEndBehaviorCancel) {
		at, here = askedAt(s.Metadata, metaEnded, now, moment(s.CanceledAt)), s.Metadata[metaEnded] != ""
	}
	return at, here
}

// latest are the last invoices of a subscription, the newest first.
func (c *Client) latest(ctx context.Context, subscription string) ([]*stripe.Invoice, error) {
	params := &stripe.InvoiceListParams{Subscription: stripe.String(subscription)}
	params.Limit, params.Single = stripe.Int64(recent), true
	out, err := whole(ctx, c.sc.V1Invoices.List(ctx, params))
	if err != nil {
		return nil, failed(ctx, "reading the invoices of the subscription", err)
	}
	return out, nil
}

func (c *Client) invoicesOf(ctx context.Context, subscription string, status stripe.InvoiceStatus) ([]*stripe.Invoice, error) {
	params := &stripe.InvoiceListParams{Subscription: stripe.String(subscription), Status: stripe.String(string(status))}
	params.Limit = stripe.Int64(pageSize)
	out, err := whole(ctx, c.sc.V1Invoices.List(ctx, params))
	if err != nil {
		return nil, failed(ctx, "reading the invoices of the subscription", err)
	}
	return out, nil
}

// tried reads what became of the payment of an open invoice: whether the bank waits for it to be
// confirmed, which the payment itself says (tried at the test account on 2026-12-25), and what
// the bank last said no to, which its last charge says
// (https://docs.stripe.com/api/charges/object#charge_object-payment_method).
func (c *Client) tried(ctx context.Context, open *pay.Invoice) error {
	params := &stripe.InvoicePaymentListParams{Invoice: stripe.String(open.ID)}
	params.Limit = stripe.Int64(pageSize)
	params.AddExpand("data.payment.payment_intent.latest_charge")
	all, err := whole(ctx, c.sc.V1InvoicePayments.List(ctx, params))
	if err != nil {
		return failed(ctx, "reading the payment of an invoice", err)
	}
	for _, one := range all {
		if one.Payment == nil || one.Payment.PaymentIntent == nil {
			continue
		}
		intent := one.Payment.PaymentIntent
		open.Confirm = open.Confirm || intent.Status == stripe.PaymentIntentStatusRequiresAction
		charge := intent.LatestCharge
		if charge == nil || charge.Status != stripe.ChargeStatusFailed || charge.PaymentMethodDetails == nil {
			continue
		}
		open.RefusedMethod, open.RefusedAt = charge.PaymentMethod, time.Unix(charge.Created, 0).UTC()
		open.Refused = pay.Card{Kind: string(charge.PaymentMethodDetails.Type)}
		if card := charge.PaymentMethodDetails.Card; card != nil {
			open.Refused.Brand, open.Refused.Last4 = string(card.Brand), card.Last4
		}
	}
	return nil
}

// money is what became of one payment of an invoice.
type money struct {
	intent           string
	taken, givenBack int64
	// disputed says that the money is gone, or may yet be (lost).
	disputed, charged bool
	// undecided says that a dispute is open: nothing is done about the payment until it is.
	undecided bool
}

// taken are the payments of an invoice that went through.
func (c *Client) taken(ctx context.Context, invoice string) ([]money, error) {
	params := &stripe.InvoicePaymentListParams{Invoice: stripe.String(invoice)}
	params.Limit = stripe.Int64(pageSize)
	params.AddExpand("data.payment.payment_intent.latest_charge")
	all, err := whole(ctx, c.sc.V1InvoicePayments.List(ctx, params))
	if err != nil {
		return nil, failed(ctx, "reading the payments of an invoice", err)
	}
	var out []money
	for _, one := range all {
		if one.Status != "paid" || one.Payment == nil || one.Payment.PaymentIntent == nil {
			continue
		}
		intent := one.Payment.PaymentIntent
		m := money{intent: intent.ID}
		if charge := intent.LatestCharge; charge != nil {
			m.charged, m.taken, m.givenBack = true, charge.Amount, charge.AmountRefunded
			if charge.Disputed {
				is, err := c.disputed(ctx, charge)
				if err != nil {
					return nil, err
				}
				m.disputed, m.undecided = is.open || is.lost, is.open
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// ourMarks is what we have written onto the balance of a customer: how much of each invoice has
// gone back there, and when each that was undone was.
type ourMarks struct {
	beyond map[string]int64
	undone map[string]time.Time
	// all is what is written there, the newest first
	// (https://docs.stripe.com/api/customer_balance_transactions/list).
	all []*stripe.CustomerBalanceTransaction
}

// onBalance reads them. (https://docs.stripe.com/api/customer_balance_transactions/list)
func (c *Client) onBalance(ctx context.Context, customer string) (ourMarks, error) {
	params := &stripe.CustomerBalanceTransactionListParams{Customer: stripe.String(customer)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1CustomerBalanceTransactions.List(ctx, params))
	if err != nil {
		return ourMarks{}, failed(ctx, "reading the balance of a customer", err)
	}
	out := ourMarks{beyond: map[string]int64{}, undone: map[string]time.Time{}, all: all}
	for _, one := range all {
		switch one.Metadata[metaOurs] {
		case metaBeyond:
			out.beyond[one.Metadata[metaInvoice]] -= one.Amount
		case metaUndone:
			out.undone[one.Metadata[metaInvoice]] = moment(one.Created)
		}
	}
	return out, nil
}

// byCredit is how much of an invoice a credit paid: what was asked for, beyond what was taken.
// A change asks for its total; of a month charged are its own lines, without what was carried over.
// A draft has taken nothing yet, and a credit has of it what its total is short of its lines, also
// where that is more than they ask: the rest reaches the balance only when it is charged.
func byCredit(i *stripe.Invoice, charged int64) int64 {
	if i.BillingReason == stripe.InvoiceBillingReasonSubscriptionUpdate {
		charged = i.Total
	}
	if i.Status == stripe.InvoiceStatusDraft {
		return max(charged-i.Total, 0)
	}
	return max(charged-i.AmountPaid, 0)
}

// stranded says that an invoice of a subscription that has ended is a draft, which Stripe then never
// charges, as the month is whose subscription was ended in the hour before: what a credit paid of it
// by a line is on it for good. Until its hour is over it doesn't say so itself (tried at the test
// account on 2026-12-25).
func (c *Client) stranded(ctx context.Context, i *stripe.Invoice) (bool, error) {
	if i.Status != stripe.InvoiceStatusDraft {
		return false, nil
	}
	_, _, charged, _, _, err := c.charged(ctx, i)
	return byCredit(i, charged) > 0, err
}

// payment is an invoice that was paid, without what became of its money.
func (c *Client) payment(ctx context.Context, have known, i *stripe.Invoice) (pay.Payment, error) {
	p := pay.Payment{Invoice: i.ID, Change: i.BillingReason == stripe.InvoiceBillingReasonSubscriptionUpdate,
		Sum: pay.Money{Amount: i.AmountPaid, Currency: string(i.Currency)}, PaidBack: pay.Money{Currency: string(i.Currency)}}
	if p.Change {
		p.Wish = mark(i)
		var metadata map[string]string
		if i.Parent != nil && i.Parent.SubscriptionDetails != nil {
			metadata = i.Parent.SubscriptionDetails.Metadata
		}
		p.Made = moment(i.Created)
		p.Asked = askedAt(metadata, metaAsked, c.now(), p.Made)
	}
	if i.StatusTransitions != nil {
		p.At = moment(i.StatusTransitions.PaidAt)
	}
	ids, left, charged, from, until, err := c.charged(ctx, i)
	if err != nil {
		return pay.Payment{}, err
	}
	p.From, p.Until, p.Charged = from, until, charged
	p.ByCredit = byCredit(i, charged)
	if i.Status == stripe.InvoiceStatusDraft {
		p.Charged = p.ByCredit   // the rest is never asked for
		p.At = moment(i.Created) // it was made then, and is never paid
	}
	if !p.Change {
		left = nil
	}
	for n, id := range append(ids, left...) {
		of, err := c.price(ctx, have, id)
		if err != nil {
			return pay.Payment{}, err
		}
		if n < len(ids) {
			p.Prices = append(p.Prices, of)
		} else {
			p.Left = append(p.Left, of)
		}
	}
	return p, nil
}

// dispute is what became of the disputes of a charge: open while one isn't decided, and lost
// once the bank keeps the money.
type dispute struct {
	open, lost bool
	since      time.Time // when the bank took the money of the oldest open one
	kept       time.Time // when it took that of the oldest one that it keeps
	// Of the won one that had the money longest: when the bank took it, and when it came back.
	wonTaken, wonBack time.Time
}

// disputed reads the disputes of a charge that is marked as disputed. The charge keeps its mark
// when the dispute was won, so it is each dispute's own state that says
// (planning/research/phase-3-stripe.md): one that was won takes nothing, and neither does an
// inquiry, whose state begins with "warning_", while the charge is marked all the same. A marked charge of which Stripe lists none counts as open.
func (c *Client) disputed(ctx context.Context, charge *stripe.Charge) (dispute, error) {
	params := &stripe.DisputeListParams{Charge: stripe.String(charge.ID)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1Disputes.List(ctx, params))
	if err != nil {
		return dispute{}, failed(ctx, "reading the disputes of a charge", err)
	}
	if len(all) == 0 {
		return dispute{open: true, since: moment(charge.Created)}, nil
	}
	var out dispute
	for _, one := range all {
		switch {
		case one.Status == stripe.DisputeStatusWon:
			if taken, back := takenAt(one), cameBack(one); !back.IsZero() && (out.wonBack.IsZero() || back.Sub(taken) > out.wonBack.Sub(out.wonTaken)) {
				out.wonTaken, out.wonBack = taken, back
			}
		case strings.HasPrefix(string(one.Status), "warning_"):
		case one.Status == stripe.DisputeStatusLost:
			out.lost = true
			if at := takenAt(one); out.kept.IsZero() || at.Before(out.kept) {
				out.kept = at
			}
		default:
			if since := takenAt(one); !out.open || since.Before(out.since) {
				out.open, out.since = true, since
			}
		}
	}
	return out, nil
}

// takenAt is when the bank took the money of a dispute: an inquiry that became one is older than
// that. Where no such movement is named, it is when the dispute was made.
func takenAt(d *stripe.Dispute) (first time.Time) {
	for _, one := range d.BalanceTransactions {
		if at := moment(one.Created); one.Amount < 0 && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	if first.IsZero() {
		return moment(d.Created)
	}
	return first
}

// cameBack is when the money of a dispute that was won came back, zero where no such movement is
// named (planning/research/phase-3-stripe.md).
func cameBack(d *stripe.Dispute) (last time.Time) {
	for _, one := range d.BalanceTransactions {
		if at := moment(one.Created); string(one.ReportingCategory) == "dispute_reversal" && at.After(last) {
			last = at
		}
	}
	return last
}

// gone is how much of a charge went back for good, with what its disputes say: all of it once
// one is lost.
func gone(charge *stripe.Charge, is dispute) int64 {
	if is.lost {
		return charge.Amount
	}
	return charge.AmountRefunded
}

// wentBack is when the last part of a charge was paid back. Of one that the bank keeps it is
// when the bank took it, whenever that was decided.
func (c *Client) wentBack(ctx context.Context, charge *stripe.Charge, is dispute) (last time.Time, ours int64, _ error) {
	if is.lost {
		return is.kept, 0, nil
	}
	if charge.AmountRefunded == 0 {
		return last, ours, nil
	}
	params := &stripe.RefundListParams{Charge: stripe.String(charge.ID)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1Refunds.List(ctx, params))
	if err != nil {
		return time.Time{}, 0, failed(ctx, "reading the refunds of a charge", err)
	}
	for _, one := range all {
		if one.Status == stripe.RefundStatusFailed || one.Status == stripe.RefundStatusCanceled {
			continue
		}
		if at := moment(one.Created); at.After(last) {
			last = at
		}
		if one.Metadata[metaOurs] == metaBeyond {
			ours += one.Amount
		}
	}
	return last, ours, nil
}

// GoneBack are the customers of which money was paid back, or a payment disputed, since that
// moment: what tells of it where no news does, for neither changes a subscription. It reads one
// page of each list, the newest first, so the hundred latest of each are seen. One that says
// not when it was made counts as new.
// (https://docs.stripe.com/api/refunds/list, https://docs.stripe.com/api/disputes/list)
func (c *Client) GoneBack(ctx context.Context, since time.Time) ([]string, error) {
	ctx, done := within(ctx)
	defer done()
	var out []string
	add := func(charge *stripe.Charge, created int64) {
		if charge != nil && charge.Customer != nil && (created == 0 || !moment(created).Before(since)) {
			out = append(out, charge.Customer.ID)
		}
	}
	refunds := &stripe.RefundListParams{}
	refunds.Limit, refunds.Single = stripe.Int64(pageSize), true
	refunds.AddExpand("data.charge")
	back, err := whole(ctx, c.sc.V1Refunds.List(ctx, refunds))
	if err != nil {
		return nil, failed(ctx, "reading what was paid back", err)
	}
	for _, one := range back {
		add(one.Charge, one.Created)
	}
	disputes := &stripe.DisputeListParams{}
	disputes.Limit, disputes.Single = stripe.Int64(pageSize), true
	disputes.AddExpand("data.charge")
	open, err := whole(ctx, c.sc.V1Disputes.List(ctx, disputes))
	if err != nil {
		return nil, failed(ctx, "reading the disputes", err)
	}
	for _, one := range open {
		add(one.Charge, one.Created)
	}
	return out, nil
}

// returned hands over each charge of a customer of which money was paid back or is disputed,
// with the invoice that it paid. The charges are one list, and each of those costs one request
// more, which finds its invoice.
func (c *Client) returned(ctx context.Context, customer string, each func(*stripe.Charge, dispute, *stripe.Invoice) error) error {
	params := &stripe.ChargeListParams{Customer: stripe.String(customer)}
	params.Limit = stripe.Int64(pageSize)
	charges, err := whole(ctx, c.sc.V1Charges.List(ctx, params))
	if err != nil {
		return failed(ctx, "reading the charges", err)
	}
	for _, charge := range charges {
		if charge.AmountRefunded == 0 && !charge.Disputed || charge.PaymentIntent == nil {
			continue
		}
		var is dispute
		if charge.Disputed {
			if is, err = c.disputed(ctx, charge); err != nil {
				return err
			}
			if !is.open && !is.lost && is.wonBack.IsZero() && charge.AmountRefunded == 0 {
				continue
			}
		}
		of := &stripe.InvoicePaymentListParams{Payment: &stripe.InvoicePaymentListPaymentParams{
			Type: stripe.String("payment_intent"), PaymentIntent: stripe.String(charge.PaymentIntent.ID)}}
		of.AddExpand("data.invoice")
		found, err := whole(ctx, c.sc.V1InvoicePayments.List(ctx, of))
		if err != nil {
			return failed(ctx, "finding the invoice of a charge", err)
		}
		for _, one := range found {
			if one.Invoice == nil {
				continue
			}
			if err := each(charge, is, one.Invoice); err != nil {
				return err
			}
		}
	}
	return nil
}

// paid are the last paid invoices of a subscription and each earlier one of which money was
// paid back or is disputed, the newest first. The customer's charges say which those are, in
// one list; each of them costs one request more, which finds its invoice.
func (c *Client) paid(ctx context.Context, have known, customer, subscription string, ended bool, last []*stripe.Invoice) ([]pay.Payment, error) {
	var out []pay.Payment
	bills := map[string]*stripe.Invoice{} // those of out
	for _, one := range last {
		if len(out) == payments {
			continue
		}
		if one.Status != stripe.InvoiceStatusPaid {
			// Of one that is stranded nothing was taken, and only what a credit paid of it counts.
			lost := false
			if ended {
				var err error
				if lost, err = c.stranded(ctx, one); err != nil {
					return nil, err
				}
			}
			if !lost {
				continue
			}
		}
		p, err := c.payment(ctx, have, one)
		if err != nil {
			return nil, err
		}
		out, bills[p.Invoice] = append(out, p), one
	}
	err := c.returned(ctx, customer, func(charge *stripe.Charge, is dispute, i *stripe.Invoice) error {
		if i.Parent == nil || i.Parent.SubscriptionDetails == nil || i.Parent.SubscriptionDetails.Subscription == nil ||
			i.Parent.SubscriptionDetails.Subscription.ID != subscription {
			return nil // of another subscription that the customer had
		}
		n := slices.IndexFunc(out, func(p pay.Payment) bool { return p.Invoice == i.ID })
		if n < 0 {
			p, err := c.payment(ctx, have, i)
			if err != nil {
				return err
			}
			n, out, bills[p.Invoice] = len(out), append(out, p), i
		}
		out[n].PaidBack.Amount += gone(charge, is)
		when, ours, err := c.wentBack(ctx, charge, is)
		if err != nil {
			return err
		}
		out[n].Ours += ours
		if when.After(out[n].WentBack) {
			out[n].WentBack = when
		}
		if is.open && (!out[n].Disputed || is.since.Before(out[n].DisputedAt)) {
			out[n].Disputed, out[n].DisputedAt = true, is.since
		}
		if !is.wonBack.IsZero() && is.wonBack.Sub(is.wonTaken) > out[n].WonBack.Sub(out[n].WonTaken) {
			out[n].WonTaken, out[n].WonBack = is.wonTaken, is.wonBack
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Only an invoice that asked for more than it took, or a change that took nothing, can have
	// something of ours on the balance.
	if slices.ContainsFunc(out, func(p pay.Payment) bool { return p.ByCredit > 0 || p.Change && p.Sum.Amount == 0 }) {
		ours, err := c.onBalance(ctx, customer)
		if err != nil {
			return nil, err
		}
		for n := range out {
			out[n].ToBalance = ours.beyond[out[n].Invoice]
			if at, is := ours.undone[out[n].Invoice]; is {
				out[n].Undone, out[n].WentBack = true, at
			}
		}
	}
	for n := range out {
		if out[n].Change {
			continue
		}
		lines, err := c.lines(ctx, bills[out[n].Invoice])
		if err != nil {
			return nil, err
		}
		out[n].Carried = ourCarried(lines, out[n], out)
	}
	for n := range out { // while a part is left it hasn't gone back
		if !pay.WentBack(out[n]) {
			out[n].WentBack = time.Time{}
		}
	}
	slices.SortStableFunc(out, func(a, b pay.Payment) int { return b.At.Compare(a.At) })
	return out, nil
}

// Subscriptions are those of a customer, and with "" all of ours there are, the ended ones too:
// one page of Stripe's list, and in next where the one after it begins, "" after the last.
// after is "" for the first page. A page can be empty and have a next: Stripe's list has those of
// others on the account too. Payments and Open are left out, and of a price in Next all but its
// id: Subscription has them.
func (c *Client) Subscriptions(ctx context.Context, customer, after string) (some []pay.Subscription, next string, err error) {
	return c.page(ctx, customer, after, func(organization string) bool { return organization != "" })
}

// Unnamed are the subscriptions of a customer that name no organization: on a customer of ours
// somebody made them by hand at Stripe. None where Stripe has no such customer. Those of all
// customers come with the reading of the whole list (pay.WithNameless).
func (c *Client) Unnamed(ctx context.Context, customer string) (all []pay.Subscription, err error) {
	if customer == "" {
		return nil, nil
	}
	err = pay.EveryPage(func(after string) ([]pay.Subscription, string, error) {
		return c.page(ctx, customer, after, func(organization string) bool { return organization == "" })
	}, func(some []pay.Subscription) { all = append(all, some...) })
	if errors.Is(err, pay.ErrMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return all, nil
}

// page is one page of Stripe's list, with those that keep wants by whose they say they are.
func (c *Client) page(ctx context.Context, customer, after string, keep func(organization string) bool) (some []pay.Subscription, next string, err error) {
	ctx, done := within(ctx)
	defer done()
	params := &stripe.SubscriptionListParams{Status: stripe.String("all")}
	if customer != "" {
		params.Customer = stripe.String(customer)
	}
	params.AddExpand("data.latest_invoice")
	params.AddExpand("data.schedule")
	params.AddExpand("data.default_payment_method")
	params.AddExpand("data." + theirCard)
	all, next, err := onePage(ctx, &params.ListParams, after,
		func() *stripe.V1List[*stripe.Subscription] { return c.sc.V1Subscriptions.List(ctx, params) },
		func(s *stripe.Subscription) string { return s.ID })
	if err != nil {
		return nil, "", ofCustomer(ctx, "reading the subscriptions", err)
	}
	for _, one := range all {
		if err := entire(ctx, one); err != nil {
			return nil, "", err
		}
		if keep(one.Metadata[metaOrganization]) {
			some = append(some, listed(one))
		} else if customer == "" {
			pay.Nameless(ctx, listed(one))
		}
	}
	return some, next, nil
}

// listed is a summary with what is noted for later: of those prices the id alone is known.
func listed(s *stripe.Subscription) pay.Subscription {
	out := summary(s)
	ids, at := noted(s)
	out.NextAt = at
	for _, id := range ids {
		out.Next = append(out.Next, pay.Price{ID: id})
	}
	return out
}

func invoice(i *stripe.Invoice) pay.Invoice {
	out := pay.Invoice{ID: i.ID, Number: i.Number, At: moment(i.Created), Sum: pay.Money{Amount: i.AmountDue, Currency: string(i.Currency)}, PaidBack: pay.Money{Currency: string(i.Currency)},
		Page: i.HostedInvoiceURL, PDF: i.InvoicePDF, Tries: int(i.AttemptCount), NextTry: moment(i.NextPaymentAttempt)}
	switch i.Status {
	case stripe.InvoiceStatusOpen:
		out.State = pay.InvoiceOpen
		// It is tried as it is finalized: https://docs.stripe.com/invoicing/integration/workflow-transitions.
		if i.StatusTransitions != nil {
			out.OpenSince = moment(i.StatusTransitions.FinalizedAt)
		}
	case stripe.InvoiceStatusPaid:
		out.State = pay.InvoicePaid
	case stripe.InvoiceStatusVoid, stripe.InvoiceStatusUncollectible:
		out.State = pay.InvoiceClosed
		// The bill of a paused month is void without anybody having been asked for it.
		if i.Status == stripe.InvoiceStatusVoid && i.BillingReason == stripe.InvoiceBillingReasonSubscriptionCycle && i.AttemptCount == 0 {
			out.State = pay.InvoiceNotCharged
		}
	}
	return out
}

// Invoices are all of a customer, the newest first.
func (c *Client) Invoices(ctx context.Context, customer string) ([]pay.Invoice, error) {
	ctx, done := within(ctx)
	defer done()
	if !anID.MatchString(customer) {
		return nil, noSuch("customer")
	}
	params := &stripe.InvoiceListParams{Customer: stripe.String(customer)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1Invoices.List(ctx, params))
	if err != nil {
		return nil, ofCustomer(ctx, "reading the invoices", err)
	}
	var out []pay.Invoice
	for _, one := range all {
		out = append(out, invoice(one))
	}
	if len(out) == 0 {
		return out, nil
	}
	err = c.returned(ctx, customer, func(charge *stripe.Charge, is dispute, i *stripe.Invoice) error {
		if n := slices.IndexFunc(out, func(one pay.Invoice) bool { return one.ID == i.ID }); n >= 0 {
			out[n].PaidBack.Amount += gone(charge, is)
			out[n].Disputed = out[n].Disputed || is.open
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Payer is the customer of a payment. The news of a dispute names the payment alone.
func (c *Client) Payer(ctx context.Context, payment string) (string, error) {
	ctx, done := within(ctx)
	defer done()
	if !anID.MatchString(payment) {
		return "", noSuch("payment")
	}
	p, err := c.sc.V1PaymentIntents.Retrieve(ctx, payment, nil)
	if err != nil {
		return "", missing(ctx, "reading who paid", err)
	}
	if p.Customer == nil || p.Customer.ID == "" {
		return "", noSuch("customer of the payment")
	}
	return p.Customer.ID, nil
}

// noSuch is what is not asked about, because Stripe has nothing under such a name.
func noSuch(what string) error {
	return fmt.Errorf("stripepay: no such %s: %w", what, pay.ErrMissing)
}

// mark is the wish of the change that an invoice is of, "" for one that has none.
func mark(i *stripe.Invoice) string {
	if i.Parent == nil || i.Parent.SubscriptionDetails == nil {
		return ""
	}
	return i.Parent.SubscriptionDetails.Metadata[metaChange]
}
