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

// nameless is one more subscription of a customer, on a product of ours, that somebody made at Stripe
// without saying for which organization.
func (s *shop) nameless(n int, customer, product string) (subscription string) {
	s.t.Helper()
	subscription = s.buysAgain(n, customer, product)
	s.stripe.Does("POST", "subscriptions/"+subscription, "metadata[organization]", "")
	return subscription
}

// TestASubscriptionThatNamesNoOrganizationIsToldOfOnce, though it is for something that is sold here: the
// customer pays, and nobody gets anything for it. In the same night there is one for a product without
// our settings, and each is told of in its own words, since another thing has to be done about it.
func TestASubscriptionThatNamesNoOrganizationIsToldOfOnce(t *testing.T) { // PAY-R2, PAY-AC3, PAY-AC31
	t.Parallel()
	for what, one := range map[string]struct {
		product      string
		sold, beside bool // still on sale; the one that is ours goes on
	}{
		"a plan":                      {"big", true, true},
		"the plan that they have":     {"small", true, true},
		"an extra":                    {"mail", true, true},
		"a plan that was sold":        {"big", false, true},
		"a plan, and theirs is ended": {"big", true, false},
	} {
		for _, news := range []bool{true, false} { // or the night finds it
			t.Run(fmt.Sprintf("%s, by news %v", what, news), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 2, march)
				customer, ours := s.buys(0, "small")
				if !one.beside {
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
				first := s.nameless(0, customer, one.product)
				if !one.sold {
					s.changes(one.product, "active", "false")
				}
				s.byHand(0, customer, false)
				finds()
				s.hasWritten("with one of ours that names nobody, and one that isn't ours", 2)
				var ofOurs, ofTheOther string
				for _, email := range s.written() {
					if strings.Contains(email, "names no organization") {
						ofOurs = email
					} else {
						ofTheOther = email
					}
				}
				if ofOurs == "" || ofTheOther == "" {
					t.Fatalf("PAY-AC3 the two are not told of each in its own words:\n%s", strings.Join(s.written(), "\n---\n"))
				}
				for name, email := range map[string]string{"ours": ofOurs, "the other": ofTheOther} {
					if !strings.Contains(email, s.ids[0]) || strings.Contains(email, s.ids[1]) {
						t.Errorf("PAY-AC3 the email about %s doesn't name the organization, and no other:\n%s", name, email)
					}
					s.names("about "+name, email, "Nothing was changed", "End it")
				}
				if strings.Contains(ofOurs, "settings") || !strings.Contains(ofTheOther, "without the settings") {
					t.Errorf("PAY-AC3 only the product of the other one lacks the settings:\n%s\n---\n%s", ofOurs, ofTheOther)
				}
				s.is("PAY-R2 the organization has", s.gets(0), had)
				s.is("PAY-R2 the one that names nobody is", s.status(first), "active")
				if one.beside {
					s.is("PAY-R2 ours is", s.status(ours), "active")
				}
				s.is("PAY-R2 of its payments there are", s.money(customer), "3 taken, 0 back")

				r.stops()
				r = s.opens()
				s.stripe.Does("DELETE", "subscriptions/"+first)
				finds()
				s.hasWritten("once it has ended", 2)
			})
		}
	}
}
