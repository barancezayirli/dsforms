package hosted

import "context"

// Look asks Stripe how the subscription of an organization stands, and writes that down. It is
// the only way in: news, somebody who is back from the payment page and the round of the night
// have it look, and none of them writes anything of what it was told. Two looks at one
// organization take turns, and those at two don't wait for each other.
//
// The error says that it isn't known now how it stands, and then all stays as it was. There is
// none where there is nothing to ask: without Stripe, and for an organization that Stripe
// doesn't know as a customer.
func (b *Background) Look(ctx context.Context, organization string) error { panic("todo") }
