package stripepay

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/stripe/stripe-go/v87"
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
	// metaAsked is when what a request buys or notes was chosen (pay.AskedAt), on the
	// subscription for a purchase and on the schedule for a note. metaEnded is the same of an
	// end that is noted on the subscription itself.
	metaAsked = "asked"
	metaEnded = "ended"

	// A payment page lasts a day at most where no end is given, and half an hour at least
	// where one is. A minute is for a clock that isn't quite Stripe's.
	longestPage  = 24 * time.Hour
	shortestPage = 31 * time.Minute
)

// keyed gives a request the key it is asked with.
func keyed(p *stripe.Params, key string) { p.IdempotencyKey = stripe.String(key) }

// asked is when the choice was made that ctx is of, in the words of the metadata. Without one it
// is now, to the second as every choice is kept: else it would look newer than one made after it.
func (c *Client) asked(ctx context.Context) string {
	at := pay.Asked(ctx)
	if at.IsZero() {
		at = c.now().Truncate(time.Second)
	}
	return strconv.FormatInt(at.UnixNano(), 10)
}

// askedAt reads what asked wrote, and gives otherwise where it isn't there.
func askedAt(metadata map[string]string, key string, now, otherwise time.Time) time.Time {
	if n, err := strconv.ParseInt(metadata[key], 10, 64); err == nil {
		// One that is ahead of our clock is no moment: it would be newer than all that is chosen.
		if at := time.Unix(0, n).UTC(); at.Sub(now) <= skew {
			return at
		}
	}
	return otherwise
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
	return pay.SameIDs(ids, prices)
}

// aDay is how long a change that was made and then replaced is still answered "done", as long
// as Stripe itself keeps an answer for its key.
const aDay = 24 * time.Hour

// unseen is how old a change that wasn't made may be and still be wanted. What was noted and
// taken back since leaves no trace at Stripe, so only its age can tell.
const unseen = pay.StillWanted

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
	var again bool    // Stripe repeated a success: only a look says whether it still holds
	var selling error // what the request ended with that has the prices hold
	var open bool     // that request was sent, and nothing said that it made nothing
	err := eachKey(wish, func(key string) error {
		selling = nil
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
		if !pay.SameIDs(priceIDs(s), prices) {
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
		// What is noted stays on while this is asked: Stripe takes the change over an end and over
		// a smaller plan (tried at the test account on 2026-12-28), and it is replaced once this is
		// paid. Only an older change that waits for the bank is dropped first.
		if err := c.drop(ctx, s); err != nil {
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
			params.AddMetadata(metaAsked, c.asked(ctx))
			keyed(&params.Params, key)
			err = inTurn(ctx, func() error {
				made, err = c.sc.V1Subscriptions.Update(ctx, s.ID, params)
				return err
			})
			selling, open = err, err == nil || !madeNothing(err)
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
		if pay.SameIDs(priceIDs(s), prices) {
			out = pay.Result{Outcome: pay.Done}
			return nil
		}
		return errUnsure
	})
	if err != nil {
		held, out := sale(selling, failed(ctx, "changing the subscription", err), func() (bool, error) {
			s, err := c.retrieve(ctx, subscription)
			return err == nil && pay.SameIDs(priceIDs(s), prices), err
		})
		if held {
			return pay.Result{Outcome: pay.Done}, nil
		}
		if open {
			out = fmt.Errorf("%w: %w", pay.ErrUnconfirmed, out)
		}
		return pay.Result{}, out
	}
	return out, nil
}

// errUnsure is something of which it isn't known how it stands.
var errUnsure = errors.New("it isn't known how it stands")
