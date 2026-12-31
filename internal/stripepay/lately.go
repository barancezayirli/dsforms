package stripepay

import (
	"context"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/barancezayirli/formward/internal/pay"
)

// PaidSince is one page of the invoices that are paid, down to the ones that were made before
// since, and in next where the page after it begins, "" after the last. after is "" for the first.
// Stripe lists invoices by when they were made, the newest first
// (https://docs.stripe.com/api/invoices/list), and a credit pays one as money does, which a list
// of charges would not show.
func (c *Client) PaidSince(ctx context.Context, since time.Time, after string) (some []pay.Paid, next string, err error) {
	const what = "reading what was paid"
	ctx, done := within(ctx)
	defer done()
	params := &stripe.InvoiceListParams{Status: stripe.String(string(stripe.InvoiceStatusPaid))}
	all, next, err := onePage(ctx, &params.ListParams, after,
		func() *stripe.V1List[*stripe.Invoice] { return c.sc.V1Invoices.List(ctx, params) },
		func(i *stripe.Invoice) string { return i.ID })
	if err != nil {
		return nil, "", failed(ctx, what, err)
	}
	for _, one := range all {
		if one.Created != 0 && moment(one.Created).Before(since) {
			return some, "", nil
		}
		if one.Customer == nil {
			continue
		}
		at := moment(one.Created)
		if one.StatusTransitions != nil && one.StatusTransitions.PaidAt != 0 {
			at = moment(one.StatusTransitions.PaidAt)
		}
		some = append(some, pay.Paid{Customer: one.Customer.ID, At: at})
	}
	return some, next, nil
}
