package pay

import (
	"context"
	"time"
)

type askedKey struct{}

// AskedAt says when the choice was made that is asked for with ctx. A request that has something
// bought or noted sends it along, so that of two it can be told which is newer, however late
// either reached Stripe.
func AskedAt(ctx context.Context, at time.Time) context.Context {
	return context.WithValue(ctx, askedKey{}, at)
}

// Asked is what AskedAt gave ctx, zero where nothing.
func Asked(ctx context.Context) time.Time {
	at, _ := ctx.Value(askedKey{}).(time.Time)
	return at
}
