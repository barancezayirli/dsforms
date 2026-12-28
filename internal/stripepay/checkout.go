package stripepay

import (
	"context"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/stripe/stripe-go/v87"
)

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
	var selling error // what the request for a page ended with
	err := eachKey(key, func(asked string) error {
		selling = nil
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
			selling = err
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
		// There is no subscription yet in which anything could hold.
		_, out := sale(selling, failed(ctx, "opening the payment page", err), func() (bool, error) { return false, nil })
		return pay.Page{}, out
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
