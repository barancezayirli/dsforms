package stripepay

import "context"

// Receipts is the address that a customer's receipts go to, "" where Stripe has none.
func (c *Client) Receipts(ctx context.Context, customer string) (email string, err error) {
	panic("todo")
}

// SendReceipts has a customer's receipts go to another address from now on. It stays the same
// customer, with the same card and invoices.
func (c *Client) SendReceipts(ctx context.Context, customer, email string) error {
	panic("todo")
}
