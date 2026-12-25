package pay

import "context"

// Stripe's whole list of subscriptions is read once a night. What names no organization is no
// organization's, and the list leaves it out, so that nobody gets one by accident. Whoever wants
// those too says so on the context of the reading, and no second walk of the list is needed.

type namelessKey struct{}

// WithNameless has a reading of the whole list put into into what names no organization.
func WithNameless(ctx context.Context, into *[]Subscription) context.Context {
	return context.WithValue(ctx, namelessKey{}, into)
}

// Nameless is what whoever reads the list does with one that it leaves out.
func Nameless(ctx context.Context, one Subscription) {
	if into, asked := ctx.Value(namelessKey{}).(*[]Subscription); asked {
		*into = append(*into, one)
	}
}
