package stripepay

import "context"

// Pause has the bills of the months of a subscription be void from now on. What is open already, and what is
// paid at once, it does not reach (planning/research/phase-6-stripe-pause.md). One that has ended is as it is.
func (c *Client) Pause(ctx context.Context, subscription string) error { panic("todo") }

// GoOn has the next month be charged again. While a bill of a paused month is still a draft, or on a 1st before
// the month turns at Stripe, it does nothing and is pay.ErrNotYet: Stripe would charge that bill.
func (c *Client) GoOn(ctx context.Context, subscription string) error { panic("todo") }
