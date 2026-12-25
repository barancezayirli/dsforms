package hosted_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A subscription that somebody made by hand at Stripe, on a product that says nothing of what it gives
// (T26 of phase 3). It is a mistake there: nothing changes, and whoever runs the service is told once.
// The driver is in look_test.go and till_test.go.

// byHand is one more subscription of a customer, on a product without our settings. names says that it
// carries the organization, as ours do; without it only the customer is theirs.
func (s *shop) byHand(n int, customer string, names bool) (subscription string) {
	s.t.Helper()
	product, price := s.stripe.Sells("Made by hand", 900, nil)
	s.price[product] = price
	subscription = s.buysAgain(n, customer, product)
	if !names {
		s.stripe.Does("POST", "subscriptions/"+subscription, "metadata[organization]", "")
	}
	return subscription
}

// TestASubscriptionWithoutOurSettingsIsToldOfOnce, however often it is looked at and heard of, and another
// one is told of again.
func TestASubscriptionWithoutOurSettingsIsToldOfOnce(t *testing.T) { // PAY-R2, PAY-AC3, PAY-AC31
	t.Parallel()
	for _, beside := range []bool{true, false} { // the one that is ours goes on, or has ended
		for _, names := range []bool{true, false} {
			for _, news := range []bool{true, false} { // or the night finds it
				t.Run(fmt.Sprintf("beside ours %v, with the organization %v, by news %v", beside, names, news), func(t *testing.T) {
					t.Parallel()
					s, r := opensAt(t, 2, march)
					customer, ours := s.buys(0, "small")
					if !beside {
						s.stripe.Does("DELETE", "subscriptions/"+ours)
					}
					s.hears(r)
					r.catchesUp()
					s.sleeps(r)
					s.hasWritten("before", 0)
					had := s.gets(0)
					finds := func() {
						if news {
							s.hears(r)
							r.catchesUp()
						}
						for range 8 { // each is asked about once a week
							s.sleeps(r)
						}
					}
					s.at(s.now().Add(time.Hour))
					first := s.byHand(0, customer, names)
					finds()
					email := s.hasWritten("with one that was made by hand", 1)
					if !strings.Contains(email, s.ids[0]) || strings.Contains(email, s.ids[1]) {
						t.Errorf("PAY-R2 the email doesn't name the organization alone:\n%s", email)
					}
					if low := strings.ToLower(email); !strings.Contains(low, "subscription") || !strings.Contains(low, "nothing was changed") {
						t.Errorf("PAY-R2 the email doesn't say what is wrong, and that nothing was changed:\n%s", email)
					}
					s.is("PAY-R2 the organization has", s.gets(0), had)
					s.is("PAY-R2 the one that was made by hand is", s.status(first), "active")
					if beside {
						s.is("PAY-R2 ours is", s.status(ours), "active")
					}
					s.is("PAY-R2 of its payments there are", s.money(customer), "2 taken, 0 back")

					r.stops()
					r = s.opens()
					s.stripe.Does("DELETE", "subscriptions/"+first)
					finds()
					s.hasWritten("once it has ended", 1)
					s.byHand(0, customer, names)
					finds()
					s.hasWritten("with another one", 2)
				})
			}
		}
	}
}
