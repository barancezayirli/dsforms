package hosted_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What comes of a customer that was deleted at Stripe, once there is a new one (the second look at the end of
// phase 3, N2). An ended subscription, news, a refund or a dispute of the old one never takes the place of the
// customer that was kept since, and what is owed to the old one still goes to the old one. What is expected
// comes from planning/specs/payments.md (PAY-R14, PAY-AC7, PAY-AC32, PAY-AC37), the design's E6 and E25, and
// what the coordinator decided.

// firstCharge is the id of the oldest payment of a customer.
func (b *buyer) firstCharge(customer string) string {
	b.t.Helper()
	all, _ := b.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	if len(all) == 0 {
		b.t.Fatalf("%q has paid nothing", customer)
	}
	return fmt.Sprint(all[len(all)-1].(map[string]any)["id"])
}

// ofTheOld is what comes of the old customer, by the id of its subscription.
var ofTheOld = []struct {
	name string
	does func(b *buyer, customer, subscription, charge string)
}{
	{"news of its subscription", func(b *buyer, _, subscription, _ string) {
		b.stripe.Does("POST", "subscriptions/"+subscription, "metadata[zz]", "zz")
	}},
	{"a refund", func(b *buyer, _, _, charge string) {
		if is := b.stripe.Does("POST", "refunds", "charge", charge); is["error"] != nil {
			b.t.Fatalf("Stripe refuses the refund: %v", is["error"])
		}
	}},
	{"a dispute", func(b *buyer, _, _, charge string) { b.stripe.Disputes(charge) }},
	{"a dispute that is lost", func(b *buyer, customer, _, charge string) {
		b.stripe.Disputes(charge)
		b.hearsAll()
		b.goes(time.Hour)
		b.stripe.Decides(customer, "lost")
	}},
	{"the night, with no news", func(b *buyer, _, subscription, _ string) {
		b.stripe.Does("POST", "subscriptions/"+subscription, "metadata[zz]", "zz")
		b.unheard()
		b.theNight()
	}},
	{"another start", func(b *buyer, _, _, _ string) { b.startsAgainAt(b.now().Add(time.Minute)) }},
	{"a look", func(b *buyer, _, _, _ string) { b.must(b.r.Look(b.t.Context(), b.ids[0])) }},
}

func TestTheOldCustomerNeverTakesThePlaceOfTheNew(t *testing.T) { // PAY-R14, PAY-AC7, PAY-AC15, design E25, phase 3 N2
	t.Parallel()
	for _, one := range ofTheOld {
		for _, paid := range []bool{false, true} { // whether the new one has paid by then
			name := one.name + ", before the new one pays"
			if paid {
				name = one.name + ", once the new one has paid"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				whoPays(t, "small", func(t *testing.T, b *buyer) {
					was := b.standing(0)
					charge := b.firstCharge(was.Customer)
					gone := b.isDeletedThere()
					b.goes(time.Hour)
					g := b.goesOn(ada, "small")
					p := b.ofStripe("PAY-AC7", g)
					next := b.standing(0).Customer
					if next == "" || next == gone {
						t.Fatalf("phase 3 M2 on the way to pay it has the customer %q, %q was deleted", next, gone)
					}
					if paid {
						b.paysOn(p)
						b.follows(ada, p.back)
						b.hearsAll()
						b.lastsUntilDone()
					}
					one.does(b, gone, was.Subscription, charge)
					b.hearsAll()
					b.lastsUntilDone()
					b.settles()
					b.is("phase 3 N2 it has the customer", b.standing(0).Customer, next)
					if !paid {
						b.is("PAY-R14 it has", b.gets(0), onStart)
						again := b.ofStripe("PAY-AC7 pressed again", b.goesOn(ada, "small"))
						b.paysOn(again)
						b.follows(ada, again.back)
						b.hearsAll()
						b.lastsUntilDone()
					}
					b.theNight()
					is := b.standing(0)
					b.is("phase 3 N2 once it has paid it has the customer", is.Customer, next)
					b.is("PAY-AC7 it has", b.gets(0), smallAndAll)
					b.is("PAY-AC7 at Stripe the new one is", b.status(is.Subscription), "active")
					b.is("PAY-AC15 the new customer has", b.money(next), "1 taken, 0 back")
					if all := b.newCustomers(); len(all) != 2 {
						t.Errorf("phase 3 N2 there are %d customers, want 2", len(all))
					}
				})
			})
		}
	}
}

// TestWhatIsOwedToTheOldCustomerGoesToIt: a second subscription was paid beside the first, and Stripe gives
// nothing back until both are of deleted customers and a new one has paid.
func TestWhatIsOwedToTheOldCustomerGoesToIt(t *testing.T) { // PAY-R14, PAY-AC32, design E6, phase 3 N2
	t.Parallel()
	for _, paid := range []bool{false, true} { // whether the new one has paid by then
		t.Run(fmt.Sprint("the new one has paid ", paid), func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.goes(time.Hour)
				mended := b.stripe.Breaks(backTo, stripetest.Away)
				second, _ := b.buys(0, "mail")
				b.hearsAll()
				b.lastsUntilDone()
				b.stripe.Deletes(second)
				gone := b.isDeletedThere()
				p := b.ofStripe("PAY-AC7", b.goesOn(ada, "small"))
				next := b.standing(0).Customer
				if paid {
					b.paysOn(p)
					b.follows(ada, p.back)
					b.hearsAll()
					b.lastsUntilDone()
				}
				mended()
				b.goes(2 * time.Hour)
				b.settles()
				b.theNight()
				b.is("PAY-AC32 the second one of the old has", b.money(second), "1 taken, 1 back")
				b.is("PAY-R14 the first one of the old has", b.money(gone), "1 taken, 0 back")
				b.is("phase 3 N2 it has the customer", b.standing(0).Customer, next)
				if paid {
					b.is("PAY-AC7 it has", b.gets(0), smallAndAll)
					b.is("PAY-AC15 the new customer has", b.money(next), "1 taken, 0 back")
				}
			})
		})
	}
}
