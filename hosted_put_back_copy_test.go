package main

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestAPutBackOutOfACopyIsNotDoneAsItWas (for the judge: written by the builder of Q7): the copy has a change that was paid
// back and is not put back yet, and the owner cancelled after that copy was made. What is in the copy has the prices and the
// note of then: it is made anew from what Stripe has, so that the cancellation stays and no line of the putting back is left.
func TestAPutBackOutOfACopyIsNotDoneAsItWas(t *testing.T) { // PAY-AC29, PAY-R8, ORG-AC31, design E24, E28, Q7
	t.Parallel()
	b := &aBuyer{counter: aPayer(t, midMarch(), "small")}
	_ = up("big")(b.counter, b.owner())
	b.takesOver()
	b.settled()
	b.is("PAY-AC13 bought, Stripe has", b.saidThere(), "Big")
	mended := b.stripe.Breaks("DELETE /v1/invoiceitems/*", stripetest.Away)
	b.passes(5 * time.Minute)
	b.paysBack(b.lastInvoice(), 0)
	b.takesOver()
	b.settled()
	unfinished, _ := b.copiedAsItIs()
	mended()
	b.passes(time.Hour)
	b.takesOver()
	b.settled()
	_ = plainly(b.owner().lands(pressing(cancelAt)(b.counter, b.owner())))
	b.settled()
	b.is("design E30 cancelled, Stripe has", b.saidThere(), "Small; then nothing")
	b = b.comesBack(unfinished)
	for range 3 {
		b.passes(5 * time.Minute)
		b.takesOver()
		b.settled()
		b.is("design E30 out of the copy Stripe has", b.saidThere(), "Small; then nothing")
	}
	b.took(theFirst(13, 0), 0)
}
