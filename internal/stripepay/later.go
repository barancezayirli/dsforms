package stripepay

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/stripe/stripe-go/v87"
)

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

// next is what is noted for the next 1st: these prices, the end, or, where it is neither,
// nothing.
type next struct {
	prices []string
	end    bool
}

// note has this noted in the place of whatever was, by one request that Stripe takes whole or
// not at all: nothing is let go or taken back before it (tried at the test account on
// 2026-12-28: the update of a schedule's phases replaces a note, and an end, in one step). A
// change that waits for the bank is dropped after it. selling gets what the request that has
// prices hold ended with. key is "" where the request does the same however often it is sent.
func (c *Client) note(ctx context.Context, s *stripe.Subscription, want next, key string, selling *error) error {
	if err := c.replace(ctx, s, want, key, selling); err != nil {
		return err
	}
	err := c.drop(ctx, s)
	if err == nil {
		return nil
	}
	// The note is taken: a closing that Stripe refuses is not a refusal of it.
	if err = failed(ctx, "closing a change that waits", err); errors.Is(err, pay.ErrRequest) {
		return fmt.Errorf("%w (%v)", pay.ErrUnclosed, err)
	}
	return fmt.Errorf("%w: %w", pay.ErrUnclosed, err)
}

func (c *Client) replace(ctx context.Context, s *stripe.Subscription, want next, key string, selling *error) (err error) {
	until := paidUntil(s)
	if k := s.Schedule; k != nil && k.EndBehavior != stripe.SubscriptionScheduleEndBehaviorCancel && len(k.Phases) != 1 &&
		!slices.ContainsFunc(k.Phases, func(p *stripe.SubscriptionSchedulePhase) bool { return !moment(p.StartDate).Before(until) }) {
		// Its change has begun, and it takes no other: letting it go loses nothing.
		if err := c.release(ctx, s); err != nil {
			return err
		}
	}
	k := s.Schedule
	endsThen := s.CancelAt != 0 && s.CancelAt == until.Unix()
	note, _ := noted(s)
	switch {
	case want.prices != nil:
		if note != nil && pay.SameIDs(note, want.prices) && !c.chosenSince(ctx, s) {
			return nil
		}
	case want.end && endsThen && (k == nil || k.EndBehavior == stripe.SubscriptionScheduleEndBehaviorCancel):
		if !c.chosenSince(ctx, s) {
			return nil
		}
		if k == nil {
			return c.endThen(ctx, s, true)
		}
	case !want.end && k != nil && note == nil && s.CancelAt == 0: // nothing is noted: at most it is tidied
		c.letGo(ctx, s, k)
		return nil
	case k == nil:
		// An end that somebody noted by hand for a later month doesn't end this one.
		if want.end || s.CancelAt != 0 {
			return c.endThen(ctx, s, want.end)
		}
		return nil
	}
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
	// Read again, right before the update: it sends this month as it is, and with a price that
	// is not the one of now it would take away what was bought since.
	fresh, err := c.retrieve(ctx, s.ID)
	if err != nil {
		return err
	}
	if fresh.Schedule == nil || fresh.Schedule.ID != k.ID || len(fresh.Schedule.Phases) == 0 {
		return errUnsure
	}
	now := fresh.Schedule.Phases[0]
	// Over an end that somebody noted for a later month, the phase goes on to that.
	this := &stripe.SubscriptionScheduleUpdatePhaseParams{StartDate: stripe.Int64(now.StartDate), EndDate: stripe.Int64(min(now.EndDate, until.Unix())), ProrationBehavior: stripe.String("none")}
	for _, one := range priceIDs(fresh) {
		this.Items = append(this.Items, &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(one), Quantity: stripe.Int64(1)})
	}
	params := &stripe.SubscriptionScheduleUpdateParams{EndBehavior: stripe.String("release"), Phases: []*stripe.SubscriptionScheduleUpdatePhaseParams{this}}
	if want.end {
		params.EndBehavior = stripe.String("cancel")
	}
	if want.prices != nil {
		then := &stripe.SubscriptionScheduleUpdatePhaseParams{ProrationBehavior: stripe.String("none"),
			Duration: &stripe.SubscriptionScheduleUpdatePhaseDurationParams{Interval: stripe.String("month"), IntervalCount: stripe.Int64(1)}}
		for _, one := range want.prices {
			then.Items = append(then.Items, &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(one), Quantity: stripe.Int64(1)})
		}
		params.Phases = append(params.Phases, then)
	}
	params.AddMetadata(metaAsked, c.asked(ctx))
	if key != "" {
		keyed(&params.Params, key+"/phases")
	}
	err = inTurn(ctx, func() error {
		made, err := c.sc.V1SubscriptionSchedules.Update(ctx, k.ID, params)
		if err == nil && repeated(made.LastResponse) {
			return errStale
		}
		return err
	})
	if want.prices != nil {
		*selling = err
	}
	// A schedule that notes nothing is tidied away, after a refusal or once it is taken. One
	// that was made over an end stays after a refusal: it holds the end, and the next try uses it.
	var said *stripe.Error
	left, _ := noted(s)
	idle := left == nil && k.EndBehavior != stripe.SubscriptionScheduleEndBehaviorCancel && errors.As(err, &said) && refusal(said)
	if idle || err == nil && want.prices == nil && !want.end {
		c.letGo(ctx, s, k)
	}
	return err
}

// endThen has the subscription end with the paid month, or no longer, and notes in the same
// request when that was chosen.
func (c *Client) endThen(ctx context.Context, s *stripe.Subscription, end bool) error {
	params := &stripe.SubscriptionUpdateParams{CancelAtPeriodEnd: stripe.Bool(end)}
	ended := ""
	if end {
		ended = c.asked(ctx)
	}
	params.AddMetadata(metaEnded, ended)
	_, err := c.sc.V1Subscriptions.Update(ctx, s.ID, params)
	return err
}

// chosenSince says whether what ctx asks for was chosen after what is noted: then what is noted
// already is written once more, so that it counts from that moment.
func (c *Client) chosenSince(ctx context.Context, s *stripe.Subscription) bool {
	at := pay.Asked(ctx)
	noted, _ := notedAsked(s, c.now())
	return !at.IsZero() && at.After(noted)
}

// letGo releases a schedule that notes nothing: one with this month alone, or one whose phases
// all have the prices of now, as from_subscription makes it, each with "release". Where Stripe
// refuses that, or doesn't answer, nothing has failed: such a one stops nothing that is chosen
// next (tried at the test account on 2026-12-28), and until it goes it counts as nothing noted.
func (c *Client) letGo(ctx context.Context, s *stripe.Subscription, k *stripe.SubscriptionSchedule) {
	if _, err := c.sc.V1SubscriptionSchedules.Release(ctx, k.ID, nil); err == nil {
		s.Schedule = nil
	}
}

// ChangeLater notes these prices for the next 1st, in the place of what was noted before.
func (c *Client) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	ctx, done := within(ctx)
	defer done()
	var selling error
	err := eachKey(key, func(key string) error {
		selling = nil
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
			return err
		}
		want := next{prices: prices}
		if pay.SameIDs(priceIDs(s), prices) { // nothing is to be noted: what is, is taken back
			want = next{}
		}
		return c.note(ctx, s, want, key, &selling)
	})
	if err != nil {
		held, out := sale(selling, failed(ctx, "noting the change", err), func() (bool, error) {
			s, err := c.retrieve(ctx, subscription)
			if err != nil {
				return false, err
			}
			if note, _ := noted(s); note != nil {
				return pay.SameIDs(note, prices), nil
			}
			return pay.SameIDs(priceIDs(s), prices), nil
		})
		if held {
			return nil
		}
		return out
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
	if err := c.note(ctx, s, next{end: true}, "", nil); err != nil {
		return c.unless(ctx, "noting the end", subscription, err, func(s *stripe.Subscription) bool {
			return s.CancelAt != 0 && s.CancelAt <= paidUntil(s).Unix() && s.PendingUpdate == nil
		})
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
	if err := c.note(ctx, s, next{}, "", nil); err != nil {
		return c.unless(ctx, "keeping it as it is", subscription, err, func(s *stripe.Subscription) bool {
			note, _ := noted(s)
			return note == nil && s.CancelAt == 0 && s.PendingUpdate == nil
		})
	}
	return nil
}

// DropWaiting closes the change of this wish where it waits for the bank, and leaves what is
// noted as it is. One that began to wait since is not closed.
func (c *Client) DropWaiting(ctx context.Context, subscription, wish string) error {
	ctx, done := within(ctx)
	defer done()
	s, err := c.retrieve(ctx, subscription)
	if err != nil {
		return err
	}
	if s.LatestInvoice == nil || mark(s.LatestInvoice) != wish {
		return nil
	}
	if err := c.drop(ctx, s); err != nil {
		return failed(ctx, "closing a change that waits", err)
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
		if !pay.SameIDs(priceIDs(s), prices) {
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
	// A schedule that was left on has only this month's phase moved along: a later one would bring
	// back on the 1st what was just put back.
	return c.KeepAsIs(ctx, key, subscription)
}

// prorations are the prorations of this subscription that wait for the next invoice.
func (c *Client) prorations(ctx context.Context, s *stripe.Subscription) ([]*stripe.InvoiceItem, error) {
	if s.Customer == nil {
		return nil, errUnsure
	}
	params := &stripe.InvoiceItemListParams{Customer: stripe.String(s.Customer.ID), Pending: stripe.Bool(true)}
	params.Limit = stripe.Int64(pageSize)
	all, err := whole(ctx, c.sc.V1InvoiceItems.List(ctx, params))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(one *stripe.InvoiceItem) bool {
		return !one.Proration || one.Parent == nil || one.Parent.SubscriptionDetails == nil || one.Parent.SubscriptionDetails.Subscription != s.ID
	}), nil
}

// loose are the lines that putting a change back left for the next invoice. PutBack asks from the
// start of the days that are paid, so one that begins then, of a price that the invoices of these
// days or of the days before them bill, is ours. So are those that Stripe writes beside it for
// what was bought in between, which begin on the day of that (putBacks), and all that were
// written at one moment with one of these (their "date",
// https://docs.stripe.com/api/invoiceitems/object). Somebody's proration of a price that was not
// bought, written at a moment of its own, is theirs.
func (c *Client) loose(ctx context.Context, s *stripe.Subscription) ([]*stripe.InvoiceItem, error) {
	all, err := c.prorations(ctx, s)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	begins := periodStart(s)
	atStart := func(one *stripe.InvoiceItem) bool { return one.Period != nil && moment(one.Period.Start).Equal(begins) }
	of, billed := putBacks{}, []string{}
	invoices, err := c.invoicesOf(ctx, s.ID, stripe.InvoiceStatusPaid)
	if err != nil {
		return nil, err
	}
	for _, i := range invoices {
		lines, err := c.lines(ctx, i)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			price := linePrice(line)
			if line.Period == nil || moment(line.Period.End).Before(begins) || price == nil {
				continue
			}
			billed = append(billed, price.ID)
			if moment(line.Period.Start).After(begins) {
				of.from, of.prices = append(of.from, moment(line.Period.Start)), append(of.prices, price.ID)
			}
		}
	}
	dates := map[int64]bool{}
	ours := func(one *stripe.InvoiceItem) bool {
		if one.Period == nil || one.Pricing == nil || one.Pricing.PriceDetails == nil || one.Pricing.PriceDetails.Price == nil {
			return false
		}
		price := one.Pricing.PriceDetails.Price
		return atStart(one) && slices.Contains(billed, price.ID) || of.has(moment(one.Period.Start), price)
	}
	for _, one := range all {
		if ours(one) {
			dates[one.Date] = true
		}
	}
	return slices.DeleteFunc(all, func(one *stripe.InvoiceItem) bool { return !dates[one.Date] }), nil
}

// dropProrations deletes them, those that charge something first, so that what stays over the
// turn is in the customer's favour. Each is asked by itself: one that is refused holds up none
// of the others.
func (c *Client) dropProrations(ctx context.Context, s *stripe.Subscription) error {
	all, err := c.loose(ctx, s)
	if err != nil {
		return err
	}
	slices.SortStableFunc(all, func(a, b *stripe.InvoiceItem) int { return cmp.Compare(b.Amount, a.Amount) })
	var stay []error
	for _, one := range all {
		if _, err := c.sc.V1InvoiceItems.Delete(ctx, one.ID, nil); err != nil {
			if err := missing(ctx, "deleting a line that waits", err); !errors.Is(err, pay.ErrMissing) {
				stay = append(stay, err)
			}
		}
	}
	if len(stay) > 0 || len(all) == 0 {
		return errors.Join(stay...)
	}
	// Looked at once more: one that was written with these and is there still says that this
	// isn't done.
	left, err := c.prorations(ctx, s)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(left, func(one *stripe.InvoiceItem) bool {
		return slices.ContainsFunc(all, func(of *stripe.InvoiceItem) bool { return of.Date == one.Date })
	}) {
		return errUnsure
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
