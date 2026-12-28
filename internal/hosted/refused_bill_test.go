package hosted_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestABillThatStripeWillNotCloseIsToldOfOnce: Big went back, and Stripe took no change until May. Then May
// should have been nothing, since they had cancelled: the plan ends at once, and Stripe refuses for good to
// close the bill of May. Whoever runs the service hears of it once, and nothing goes on being asked.
func TestABillThatStripeWillNotCloseIsToldOfOnce(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC29, design E22, E28, phase 3 D1
	t.Parallel()
	for _, mail := range []bool{true, false} { // whether the mail server is there at once
		name := "the mail server is there"
		if !mail {
			name = "the mail server is away at first"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				var mended func()
				x := b.goesBack(aprilThe(2, 12, 0), "big", func(ready) {}, func() { mended = b.stripe.Breaks(overThe1st[1], stripetest.Away) })
				b.itIs(aprilThe(12, 12, 0))
				theyCancel(b)
				b.paysWith(x.customer, stripetest.Refused)
				ends := b.stripe.Breaks("DELETE *", stripetest.Away)
				b.itIs(mayBegins.Add(10*time.Hour + 20*time.Minute))
				b.lastsUntilDone()
				b.itIs(mayBegins.Add(11*time.Hour + 5*time.Minute))
				b.lastsUntilDone()
				open := b.invoices(x.customer, "open")
				if len(open) != 1 || b.status(x.subscription) == "canceled" {
					t.Fatalf("%d bills are open, and it is %s, so this tests nothing", len(open), b.status(x.subscription))
				}
				bill := fmt.Sprint(b.stripe.Does("GET", "subscriptions/"+x.subscription)["latest_invoice"])
				b.stripe.Breaks(toClose, stripetest.Refuses)
				if !mail {
					b.answers(func(string) error { return errAwayMail })
				}
				before := len(b.lettersTo(runner))
				ends()
				mended()
				b.goes(2 * time.Hour)
				b.settles()
				b.theNight()
				b.answers(nil)
				b.theNight()
				b.is("PAY-R14 at Stripe it is", b.status(x.subscription), "canceled")
				b.is("PAY-R14 it has", b.gets(0), has(nil))
				for range 4 { // a bill that is only drafted is waited for so long
					b.theNight()
				}
				about := 0
				for _, one := range b.lettersTo(runner)[before:] {
					if strings.Contains(one, "open invoice") && strings.Contains(one, bill) {
						about++
					}
				}
				if about != 1 {
					t.Errorf("PAY-R16 whoever runs the service has %d emails about the open bill, want one: %q", about, b.lettersTo(runner)[before:])
				}
				if left := b.changing(); left.Key != "" {
					t.Errorf("PAY-R14 left to be done is still %q", left.Kind)
				}
				tried := func() int { return b.asks("POST /v1/invoices/") }
				asked := tried()
				b.theNight()
				b.settles()
				if n := tried() - asked; n != 0 {
					t.Errorf("PAY-R16 told of it, Stripe is asked %d times more to close it", n)
				}
			})
		})
	}
}

var errAwayMail = errors.New("zz the mail server is away")
