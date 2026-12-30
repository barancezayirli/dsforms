package pay

import "context"

// Stripe answers only so many requests in a second, and those who buy have to fit beside what
// the service asks by itself. Whoever has much to ask says on its context what each question
// waits for before it is sent. What changes something there is not held up.

type pacedKey struct{}

// Paced has each question asked with the context wait for await first.
func Paced(ctx context.Context, await func(context.Context) error) context.Context {
	return context.WithValue(ctx, pacedKey{}, await)
}

// Await is what whoever sends a request made with ctx does first.
func Await(ctx context.Context) error {
	if await, paced := ctx.Value(pacedKey{}).(func(context.Context) error); paced {
		return await(ctx)
	}
	return nil
}
