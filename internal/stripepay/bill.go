package stripepay

import (
	"context"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/stripe/stripe-go/v87"
)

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
