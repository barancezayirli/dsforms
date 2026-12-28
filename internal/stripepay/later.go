package stripepay

import (
	"context"
	"errors"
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

// ChangeLater notes these prices for the next 1st, in the place of what was noted before.
func (c *Client) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	ctx, done := within(ctx)
	defer done()
	var selling error // what the request ended with that has a price hold
	err := eachKey(key, func(key string) error {
		selling = nil
		s, err := c.retrieve(ctx, subscription)
		if err != nil {
			return err
		}
		if err := c.drop(ctx, s); err != nil {
			return err
		}
		if pay.SameIDs(priceIDs(s), prices) { // nothing is to be noted: what is, is taken back
			return c.unnote(ctx, s)
		}
		// A noted end stays until the phases are taken, which replace it in one step (tried at
		// the test account on 2026-12-28): taken away first, a refusal would leave none.
		until := paidUntil(s)
		if k := s.Schedule; k != nil && k.EndBehavior != stripe.SubscriptionScheduleEndBehaviorCancel && !slices.ContainsFunc(k.Phases, func(p *stripe.SubscriptionSchedulePhase) bool { return !moment(p.StartDate).Before(until) }) {
			// Its change has begun, and it takes no other.
			if err := c.release(ctx, s); err != nil {
				return err
			}
		}
		if next, _ := noted(s); next != nil && pay.SameIDs(next, prices) {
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
		// Over an end that somebody noted for a later month, the phase goes on to that.
		this := &stripe.SubscriptionScheduleUpdatePhaseParams{StartDate: stripe.Int64(now.StartDate), EndDate: stripe.Int64(min(now.EndDate, until.Unix())), ProrationBehavior: stripe.String("none")}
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
		err = inTurn(ctx, func() error {
			made, err := c.sc.V1SubscriptionSchedules.Update(ctx, k.ID, params)
			if err == nil && repeated(made.LastResponse) {
				return errStale
			}
			return err
		})
		selling = err
		// A schedule that notes nothing is not left behind by a refusal. One that was made over
		// an end stays: it holds the end, and the next try uses it.
		var said *stripe.Error
		if note, _ := noted(s); note == nil && k.EndBehavior != stripe.SubscriptionScheduleEndBehaviorCancel && errors.As(err, &said) && refusal(said) {
			if _, let := c.sc.V1SubscriptionSchedules.Release(ctx, k.ID, nil); let != nil {
				return let
			}
		}
		return err
	})
	if err != nil {
		return sale(selling, failed(ctx, "noting the change", err))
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
	// Also by a schedule that ends it, which a refused change leaves behind.
	ending := s.Schedule == nil || s.Schedule.EndBehavior == stripe.SubscriptionScheduleEndBehaviorCancel
	if ending && s.CancelAt != 0 && s.CancelAt == paidUntil(s).Unix() {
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
