package stripepay

import (
	"context"
	"fmt"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/barancezayirli/formward/internal/pay"
)

// pageSize is the most that Stripe puts into one answer of a list.
const pageSize = 100

// payments is how many of the last paid invoices a Subscription names. Each costs a request,
// and all of them have the ten seconds of one call: more would fail on a slow line. It is far
// past the months in which a payment is disputed.
const payments = 12

// metaOurs marks a product that is sold here, metaOrganization says whose something is.
const (
	metaOurs         = "formward"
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
			out = append(out, pay.Product{ID: one.ID, Name: one.Name, OnSale: one.Active, Settings: one.Metadata, Prices: of[one.ID]})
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
		PaidUntil: paidUntil(s), EndsAt: moment(s.CancelAt), EndedAt: moment(s.EndedAt)}
	if s.Customer != nil {
		out.Customer = s.Customer.ID
	}
	for _, one := range items(s) {
		if one.Price != nil {
			out.Prices = append(out.Prices, price(one.Price))
		}
	}
	out.Waiting = waiting(s)
	return out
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
		out.Page = s.LatestInvoice.HostedInvoiceURL
	}
	return out
}

// retrieve is one subscription with all that is asked about it by id.
func (c *Client) retrieve(ctx context.Context, id string) (*stripe.Subscription, error) {
	if !anID.MatchString(id) {
		return nil, noSuch("subscription")
	}
	params := &stripe.SubscriptionRetrieveParams{}
	for _, one := range []string{"items.data.price.product", "default_payment_method", "latest_invoice", "schedule"} {
		params.AddExpand(one)
	}
	s, err := c.sc.V1Subscriptions.Retrieve(ctx, id, params)
	if err != nil {
		return nil, failed(ctx, "reading the subscription", err)
	}
	return s, nil
}

// known are the prices that a call has already read, so that none is asked for twice.
type known map[string]pay.Price

func (c *Client) price(ctx context.Context, have known, id string) (pay.Price, error) {
	if p, ok := have[id]; ok {
		return p, nil
	}
	if !anID.MatchString(id) {
		return pay.Price{}, noSuch("price")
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
		if same(ids, priceIDs(s)) {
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
	s, err := c.retrieve(ctx, id)
	if err != nil {
		return pay.Subscription{}, err
	}
	out := summary(s)
	have := known{}
	for _, one := range out.Prices {
		have[one.ID] = one
	}
	next, at := noted(s)
	for _, id := range next {
		p, err := c.price(ctx, have, id)
		if err != nil {
			return pay.Subscription{}, err
		}
		out.Next, out.NextAt = append(out.Next, p), at
	}
	if m := s.DefaultPaymentMethod; m != nil {
		out.Card.Kind = string(m.Type)
		if m.Card != nil {
			out.Card.Brand, out.Card.Last4 = string(m.Card.Brand), m.Card.Last4
		}
	}
	open, err := c.invoicesOf(ctx, s.ID, stripe.InvoiceStatusOpen)
	if err != nil {
		return pay.Subscription{}, err
	}
	for _, one := range open {
		if s.PendingUpdate != nil && s.LatestInvoice != nil && one.ID == s.LatestInvoice.ID {
			continue // it is the one of the change that waits
		}
		found := invoice(one)
		out.Open = &found
		break
	}
	if out.Payments, err = c.paid(ctx, have, s.ID); err != nil {
		return pay.Subscription{}, err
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

// money is what became of one payment of an invoice.
type money struct {
	intent            string
	taken, givenBack  int64
	disputed, charged bool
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
			m.charged, m.taken, m.givenBack, m.disputed = true, charge.Amount, charge.AmountRefunded, charge.Disputed
		}
		out = append(out, m)
	}
	return out, nil
}

// paid are the last invoices of a subscription that were paid, the newest first.
func (c *Client) paid(ctx context.Context, have known, subscription string) ([]pay.Payment, error) {
	params := &stripe.InvoiceListParams{Subscription: stripe.String(subscription), Status: stripe.String(string(stripe.InvoiceStatusPaid))}
	params.Limit, params.Single = stripe.Int64(payments), true
	list := c.sc.V1Invoices.List(ctx, params)
	last, err := whole(ctx, list)
	if err != nil {
		return nil, failed(ctx, "reading what was paid", err)
	}
	var out []pay.Payment
	for _, one := range last {
		p := pay.Payment{Invoice: one.ID, Change: one.BillingReason == stripe.InvoiceBillingReasonSubscriptionUpdate,
			Sum: pay.Money{Amount: one.AmountPaid, Currency: string(one.Currency)}, PaidBack: pay.Money{Currency: string(one.Currency)}}
		if one.StatusTransitions != nil {
			p.At = moment(one.StatusTransitions.PaidAt)
		}
		if one.Lines != nil {
			for _, line := range one.Lines.Data {
				// What a line credits is the plan that was left.
				if line.Amount <= 0 || line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil {
					continue
				}
				of, err := c.price(ctx, have, line.Pricing.PriceDetails.Price.ID)
				if err != nil {
					return nil, err
				}
				p.Prices = append(p.Prices, of)
			}
		}
		if one.AmountPaid > 0 {
			taken, err := c.taken(ctx, one.ID)
			if err != nil {
				return nil, err
			}
			for _, m := range taken {
				p.PaidBack.Amount += m.givenBack
				p.Disputed = p.Disputed || m.disputed
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Subscriptions are those of a customer, and with "" all of ours there are, the ended ones too:
// one page of Stripe's list, and in next where the one after it begins, "" after the last.
// after is "" for the first page. A page can be empty and have a next: Stripe's list has those of
// others on the account too. Payments, Open, Next and Card are left out: Subscription has them.
func (c *Client) Subscriptions(ctx context.Context, customer, after string) (some []pay.Subscription, next string, err error) {
	ctx, done := within(ctx)
	defer done()
	params := &stripe.SubscriptionListParams{Status: stripe.String("all")}
	if customer != "" {
		params.Customer = stripe.String(customer)
	}
	params.Limit = stripe.Int64(pageSize)
	params.AddExpand("data.latest_invoice")
	all, err := whole(ctx, c.sc.V1Subscriptions.List(ctx, params))
	if err != nil {
		return nil, "", failed(ctx, "reading the subscriptions", err)
	}
	var out []pay.Subscription
	for _, one := range all {
		if one.Metadata[metaOrganization] != "" {
			out = append(out, summary(one))
		}
	}
	return out, "", nil
}

func invoice(i *stripe.Invoice) pay.Invoice {
	out := pay.Invoice{ID: i.ID, Number: i.Number, At: moment(i.Created), Sum: pay.Money{Amount: i.AmountDue, Currency: string(i.Currency)},
		Page: i.HostedInvoiceURL, PDF: i.InvoicePDF, Tries: int(i.AttemptCount), NextTry: moment(i.NextPaymentAttempt)}
	switch i.Status {
	case stripe.InvoiceStatusOpen:
		out.State = pay.InvoiceOpen
	case stripe.InvoiceStatusPaid:
		out.State = pay.InvoicePaid
	case stripe.InvoiceStatusVoid, stripe.InvoiceStatusUncollectible:
		out.State = pay.InvoiceClosed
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
		return nil, failed(ctx, "reading the invoices", err)
	}
	var out []pay.Invoice
	for _, one := range all {
		out = append(out, invoice(one))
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
		return "", failed(ctx, "reading who paid", err)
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
