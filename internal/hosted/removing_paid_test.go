package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What a deletion ends at Stripe, and what whoever runs the service is told of it (T29 of phase 3).
// The steps of a deletion are in removing_test.go, whose driver this uses, and a payment that comes
// once all is gone is in look_odd_test.go.

// buysFor is a second subscription of a customer, made for the organization with this id.
func (s *shop) buysFor(organization, customer string) (subscription string) {
	s.t.Helper()
	subscription = s.buysAgain(2, customer, "small")
	s.stripe.Does("POST", "subscriptions/"+subscription, "metadata[organization]", organization)
	if is, _ := s.stripe.Does("GET", "subscriptions/"+subscription)["metadata"].(map[string]any); fmt.Sprint(is["organization"]) != organization {
		s.t.Fatalf("the subscription is for %v, want %q", is, organization)
	}
	s.unheard()
	return subscription
}

// TestADeletionEndsNothingOfAnother that the same customer pays: only what is for the organization
// that goes is ended. Whoever runs the service is told once that something else is there.
func TestADeletionEndsNothingOfAnother(t *testing.T) { // PAY-AC37, ORG-R6, design E23
	t.Parallel()
	const nobodyKnows = "11111111-2222-4333-8444-555555555555"
	for _, here := range []bool{true, false} {
		t.Run(fmt.Sprint("the other one is here ", here), func(t *testing.T) {
			t.Parallel()
			s := paidBy(t, 3, 2, 1)
			customer, of := s.standing(0).Customer, nobodyKnows
			if here {
				of = s.ids[2]
			}
			other := s.buysFor(of, customer)
			r := s.opens()
			s.must(r.deletes(0))
			r.settled()
			s.nothingOf("where its customer pays for another one", 0)
			check := func(when string) {
				t.Helper()
				s.is("PAY-AC37 "+when+" that of the other one is", s.status(other), "active")
				if n := s.asks("DELETE /v1/subscriptions/" + other); n != 0 {
					t.Errorf("PAY-AC37 %s Stripe was asked %d times to end what another one pays for", when, n)
				}
				if is := s.money(customer); !strings.HasSuffix(is, " 0 back") {
					t.Errorf("PAY-AC37 %s there are %s", when, is)
				}
			}
			check("once it is gone")
			for range 2 {
				s.sleeps(r)
			}
			r.stops()
			r = s.opens()
			s.sleeps(r)
			check("nights later")
			if here {
				s.is("PAY-AC37 the other one has", s.gets(2), onSmall)
			}
			// So that they find it at Stripe: by its own id, or by that of the organization.
			if said := s.hasWritten("where its customer pays for another one", 1); !strings.Contains(said, other) && !strings.Contains(said, of) {
				t.Errorf("design E23 it names neither the subscription nor its organization:\n%s", said)
			}
		})
	}
}

// TestADeletionIsNotDoneBeforeItIsTold: what else its customer pays for is known to the deletion
// alone, so that it stays open while the email doesn't go out, and goes on by itself.
func TestADeletionIsNotDoneBeforeItIsTold(t *testing.T) { // PAY-AC37, design E23
	t.Parallel()
	s := paidBy(t, 3, 2, 1)
	other := s.buysFor(s.ids[2], s.standing(0).Customer)
	s.answers(func(string) error { return fmt.Errorf("zz the mail server is away") })
	r := s.opens()
	s.must(r.deletes(0))
	r.settled()
	open := func(when string, want int) {
		t.Helper()
		if all, err := r.base.BeingDeleted(); err != nil || len(all) != want {
			t.Errorf("PAY-AC37 %s %d deletions are open, want %d: %v", when, len(all), want, err)
		}
	}
	open("with the email still to go out", 1)
	r.nobodyFinds("with the email still to go out", 0)
	s.is("PAY-AC37 at Stripe it is", s.ofThem(0), "canceled")
	s.answers(nil)
	for range 2 {
		s.sleeps(r)
	}
	open("once it went out", 0)
	s.nothingOf("once it went out", 0)
	s.names("once the mail server is back", s.hasWritten("once the mail server is back", 1), other)
	s.is("PAY-AC37 that of the other one is", s.status(other), "active")
}

// foundLater is an organization that has cancelled, with one more payment that nobody here knew
// of when the button was pressed: Stripe didn't answer, and the page was open in another tab. The
// second one is what its owner did with it before. Stripe is still away.
func foundLater(t *testing.T, does func(s *shop, second string)) (s *shop, r *running, customer, second string, mended func()) {
	t.Helper()
	s = cancelled(t, 2)
	customer = s.standing(0).Customer
	page := s.page(0, customer, "big")
	pays := func() {
		s.must(s.stripe.Pays(page.URL, stripetest.Good))
		second = fmt.Sprint(s.stripe.Does("GET", "checkout/sessions/"+page.ID)["subscription"])
	}
	if does != nil {
		pays()
		does(s, second)
	}
	mended = s.stripe.Breaks("* *", stripetest.Away)
	r = s.opens()
	s.must(r.deletes(0))
	r.settled()
	if does == nil {
		pays()
	}
	s.unheard()
	s.hasWritten("while Stripe is away", 0)
	return s, r, customer, second, mended
}

// TestAPaymentThatTheDeletionFindsIsToldOf once, as one that comes when all is gone: it is ended,
// and whoever runs the service sees whether to pay it back.
func TestAPaymentThatTheDeletionFindsIsToldOf(t *testing.T) { // PAY-AC37, PAY-R7, design E18, E23
	t.Parallel()
	for _, refuses := range []bool{false, true} {
		t.Run(fmt.Sprint("the mail server refuses ", refuses), func(t *testing.T) {
			t.Parallel()
			s, r, customer, second, mended := foundLater(t, nil)
			if refuses {
				s.answers(func(string) error { return fmt.Errorf("zz the mail server is away") })
			}
			mended()
			s.sleeps(r)
			s.nothingOf("once Stripe is back", 0)
			s.is("PAY-AC37 they are", s.ofThem(0), "canceled canceled")
			if refuses {
				s.answers(nil)
				r.stops()
				r = s.opens()
				s.sleeps(r)
			}
			s.names("of what the deletion found", s.hasWritten("of what the deletion found", 1), second)
			s.stripeTellsAll(r)
			r.catchesUp()
			for range 2 {
				s.sleeps(r)
			}
			s.hasWritten("nights later", 1)
			s.is("design E23 there are", s.money(customer), "2 taken, 0 back")
			if n := s.asks("DELETE /v1/subscriptions/" + second); n != 1 {
				t.Errorf("PAY-AC37 Stripe was asked %d times to end it, want once", n)
			}
			s.is("PAY-AC37 the other one has", s.gets(1), onSmall)
		})
	}
}

// TestWhatItsOwnerCancelledIsEndedInSilence, also where nobody here had heard of it.
func TestWhatItsOwnerCancelledIsEndedInSilence(t *testing.T) { // PAY-AC37, PAY-R21
	t.Parallel()
	for what, does := range map[string]func(s *shop, second string){
		"cancelled": func(s *shop, second string) { s.must(s.client.CancelAtEnd(context.Background(), "", second)) },
		"ended":     func(s *shop, second string) { s.stripe.Does("DELETE", "subscriptions/"+second) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r, _, second, mended := foundLater(t, does)
			mended()
			for range 2 {
				s.sleeps(r)
			}
			s.nothingOf("once Stripe is back", 0)
			s.is("PAY-AC37 one that its owner had "+what+" is", s.status(second), "canceled")
			s.hasWritten("of one that its owner had "+what, 0)
		})
	}
}

// TestKilledAtEachStepOfADeletionThatFindsAPayment: it is ended, and whoever runs the service is
// told of it, whatever step was the last.
func TestKilledAtEachStepOfADeletionThatFindsAPayment(t *testing.T) { // PAY-AC37, PAY-R7, design E18, E23
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop {
		s := cancelled(t, 2)
		customer := s.standing(0).Customer
		s.by(func(m *service.Main) error { return m.DeleteOrganization(s.ids[0], called(0), s.ada) })
		s.at(s.now().Add(time.Hour))
		s.buysAgain(0, customer, "big")
		s.unheard()
		return s
	}, func(r *running) {
		r.Round(context.Background())
		r.settled()
	}, func(t *testing.T, s *shop, unsure bool) {
		s.t = t
		r := s.opens()
		for range 2 {
			s.sleeps(r)
		}
		s.nothingOf("after the next night", 0)
		s.is("PAY-AC37 what it paid is", s.ofThem(0), "canceled canceled")
		s.is("PAY-AC37 the other one's is", s.ofThem(1), "active")
		if n := len(s.written()); n != 1 && !(unsure && n == 2) { // handed over and not noted: once more rather than never
			t.Errorf("PAY-AC37 whoever runs the service was told %d times, want once", n)
		}
	})
}

// TestWithoutStripeWhatHasEndedIsGoneAtOnce: there is nothing to be ended, so nothing waits for a
// Stripe that may never be set up again. One whose plan goes on stays, for nobody could end that.
func TestWithoutStripeWhatHasEndedIsGoneAtOnce(t *testing.T) { // PAY-AC37, PAY-R4, PAY-AC36
	t.Parallel()
	for what, does := range map[string]func(s *shop, r *running){
		"it never paid, and is known at Stripe": func(s *shop, _ *running) {
			s.customerIs(0, s.stripe.Does("POST", "customers", "metadata[organization]", s.ids[0])["id"].(string))
		},
		"its subscription has ended": func(s *shop, r *running) {
			_, one := s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			s.stripe.Does("DELETE", "subscriptions/"+one)
		},
		"its plan goes on": func(s *shop, _ *running) { s.buys(0, "small") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			does(s, r)
			s.buys(1, "small")
			s.hears(r)
			r.catchesUp()
			stands := s.standing(0)
			goesOn := stands.GoesOn()
			if stands.Customer == "" || goesOn != (what == "its plan goes on") {
				t.Fatalf("where %s it stands as %+v", what, stands)
			}
			r.stops()
			asked := len(s.stripe.Asked())
			r = s.starts(setup{})
			err := r.deletes(0)
			r.settled()
			if goesOn {
				if !errors.Is(err, service.ErrPaidFor) {
					t.Errorf("PAY-AC36 without Stripe one that pays is answered with %v, want %v", err, service.ErrPaidFor)
				}
				s.sleeps(r)
				if _, err := r.base.Organization(s.ids[0]); err != nil {
					t.Errorf("PAY-AC36 refused, and afterwards it isn't there: %v", err)
				}
			} else {
				s.must(err)
				s.nothingOf("without Stripe, where "+what, 0)
			}
			if _, err := r.base.Organization(s.ids[1]); err != nil {
				t.Errorf("PAY-AC37 the other one isn't there: %v", err)
			}
			if n := len(s.stripe.Asked()) - asked; n != 0 {
				t.Errorf("PAY-R4 without Stripe it was asked %d times", n)
			}
		})
	}
}
