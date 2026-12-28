package stripepay

import (
	"context"
	"fmt"

	"github.com/stripe/stripe-go/v87"

	"github.com/barancezayirli/formward/internal/pay"
)

// Stripe sends a receipt to the email of the customer object: https://docs.stripe.com/receipts.

// Receipts is the address that a customer's receipts go to, "" where Stripe has none.
func (c *Client) Receipts(ctx context.Context, customer string) (email string, err error) {
	const what = "reading the customer"
	if !anID.MatchString(customer) {
		return "", failed(ctx, what, errUnsure)
	}
	ctx, done := within(ctx)
	defer done()
	got, err := c.sc.V1Customers.Retrieve(ctx, customer, nil)
	if err != nil {
		return "", missing(ctx, what, err)
	}
	if got.Deleted { // answered like one that is there: https://docs.stripe.com/api/customers/retrieve
		return "", fmt.Errorf("stripepay: %s: %w (deleted)", what, pay.ErrMissing)
	}
	return got.Email, nil
}

// SendReceipts has a customer's receipts go to another address from now on. It stays the same
// customer, with the same card and invoices.
func (c *Client) SendReceipts(ctx context.Context, customer, email string) error {
	const what = "writing the email of the customer"
	if !anID.MatchString(customer) || email == "" {
		return failed(ctx, what, errUnsure)
	}
	ctx, done := within(ctx)
	defer done()
	if _, err := c.sc.V1Customers.Update(ctx, customer, &stripe.CustomerUpdateParams{Email: stripe.String(email)}); err != nil {
		return missing(ctx, what, err)
	}
	return nil
}
