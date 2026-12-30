package stripepay

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/stripe/stripe-go/v87"
)

// A month of a subscription begins on the 1st at 10:00 UTC with a bill that is a draft for an hour, and
// Stripe judges the pause as that hour ends (planning/research/phase-6-stripe-pause.md). Neither call has a
// key of ours: Stripe gives the answer of a key again for a day, and these two are asked in turn.

// metaPaused marks a pause that we set: it is set and taken away in the request of the pause itself, so that
// there is never one of ours without it. A pause without it was set by hand, and is nobody's to end here.
// It says since when the organization was suspended for which the pause was set, by which the log is found
// that it is of. Another word than such a moment is a mark of ours all the same, of a suspension that isn't
// known.
const metaPaused = "formward_pause"

// pausedFor is the moment that such a mark says, and zero where it says none.
func pausedFor(mark string) time.Time {
	at, err := time.Parse(time.RFC3339, mark)
	if err != nil {
		return time.Time{}
	}
	return at.UTC()
}

// billsMadeBy is the hour of a 1st, in UTC, from which the bill of the day is no draft any more.
const billsMadeBy = 11

// Pause has the bills of the months of a subscription be void from now on, for an organization that is
// suspended since then. What is open already, and what is paid at once, it does not reach. One that has ended
// is as it is, and so is one that is paused already: that pause stays whose it is.
func (c *Client) Pause(ctx context.Context, subscription string, since time.Time) error {
	ctx, done := within(ctx)
	defer done()
	s, err := c.retrieve(ctx, subscription)
	if err != nil || state(s.Status) == pay.Ended || s.PauseCollection != nil {
		return err
	}
	params := &stripe.SubscriptionUpdateParams{PauseCollection: &stripe.SubscriptionUpdatePauseCollectionParams{Behavior: stripe.String("void")}}
	params.AddMetadata(metaPaused, since.UTC().Format(time.RFC3339))
	if _, err = c.sc.V1Subscriptions.Update(ctx, s.ID, params); err != nil {
		return c.unless(ctx, "pausing a subscription", s.ID, err, func(is *stripe.Subscription) bool { return is.PauseCollection != nil })
	}
	return nil
}

// GoOn has the next month be charged again. While a bill of a paused month is still a draft, or on a 1st before
// it can't be one, it does nothing and is pay.ErrNotYet: Stripe would charge that bill.
func (c *Client) GoOn(ctx context.Context, subscription string) error {
	ctx, done := within(ctx)
	defer done()
	s, err := c.retrieve(ctx, subscription)
	if err != nil || state(s.Status) == pay.Ended || s.PauseCollection == nil {
		return err
	}
	if now := c.now().UTC(); now.Day() == 1 && now.Hour() < billsMadeBy {
		return fmt.Errorf("stripepay: letting a subscription go on: %w", pay.ErrNotYet)
	}
	drafts, err := c.invoicesOf(ctx, s.ID, stripe.InvoiceStatusDraft)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(drafts, func(i *stripe.Invoice) bool { return i.BillingReason == stripe.InvoiceBillingReasonSubscriptionCycle }) {
		return fmt.Errorf("stripepay: letting a subscription go on: %w", pay.ErrNotYet)
	}
	params := &stripe.SubscriptionUpdateParams{}
	params.AddExtra("pause_collection", "") // as Stripe takes a pause away
	params.AddMetadata(metaPaused, "")      // and a setting
	if _, err = c.sc.V1Subscriptions.Update(ctx, s.ID, params); err != nil {
		return c.unless(ctx, "letting a subscription go on", s.ID, err, func(is *stripe.Subscription) bool { return is.PauseCollection == nil })
	}
	return nil
}
