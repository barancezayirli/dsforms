package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Two subscriptions of one organization that began in the same second (E6 of planning/designs/phase-3-payments.md):
// neither is the earlier one. The one that is kept here stays, and with none kept the choice doesn't hang
// on the order in which Stripe names them. The drivers are in look_test.go and look_odd_test.go.

// turned is a Stripe that lists the oldest first.
type turned struct{ hosted.Till }

func (l turned) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	all, next, err := l.Till.Subscriptions(ctx, customer, after)
	slices.Reverse(all)
	return all, next, err
}

// inOrder starts the program with a Stripe that lists the newest first, or the oldest.
func (s *shop) inOrder(oldest bool) *running {
	s.t.Helper()
	till := hosted.Till(s.client)
	if oldest {
		till = turned{till}
	}
	r := s.starts(setup{till: till})
	r.catchesUp()
	return r
}

// buysAtOnce buys Big beside a subscription in the same second, for its customer or as another one.
func (s *shop) buysAtOnce(another bool, customer, first string) (payer, second string) {
	s.t.Helper()
	payer = customer
	if another {
		payer, second = s.buys(0, "big")
	} else {
		second = s.buysAgain(0, customer, "big")
	}
	began := func(id string) any { return s.stripe.Does("GET", "subscriptions/"+id)["start_date"] }
	if began(first) != began(second) {
		s.t.Fatalf("they began at %v and %v, so this tests nothing", began(first), began(second))
	}
	return payer, second
}

// TestOfTwoThatBeganAtOnceTheKeptOneStays: Stripe refuses to end the other. The same one stands night after
// night and is never to be ended, and once Stripe takes it the other one ends and is paid back.
func TestOfTwoThatBeganAtOnceTheKeptOneStays(t *testing.T) { // PAY-R14, PAY-AC32, design E6
	t.Parallel()
	for _, another := range []bool{false, true} {
		for _, oldest := range []bool{false, true} {
			t.Run(fmt.Sprintf("as another customer %v, the oldest listed first %v", another, oldest), func(t *testing.T) {
				t.Parallel()
				s := newShop(t, 1)
				s.at(march)
				r := s.inOrder(oldest)
				customer, first := s.buys(0, "small")
				s.hears(r)
				r.catchesUp()
				mended := s.stripe.Breaks("DELETE *", stripetest.Refuses)
				payer, second := s.buysAtOnce(another, customer, first)
				tries := func(id string) (n int) {
					for _, one := range s.stripe.Asked() {
						if one.Method == "DELETE" && one.Path == "/v1/subscriptions/"+id {
							n++
						}
					}
					return n
				}
				stays := func(when string) {
					t.Helper()
					s.is("design E6 "+when+" the kept one is", s.standing(0).Subscription, first)
					s.is("design E6 "+when+" it has", s.gets(0), onSmall)
					if n := tries(first); n > 0 {
						t.Errorf("PAY-R14 %s the one that stands was to be ended %d times", when, n)
					}
				}
				s.hears(r)
				r.catchesUp()
				stays("at once")
				for n := range 4 {
					s.sleeps(r)
					r.catchesUp()
					stays(fmt.Sprintf("after night %d", n+1))
				}
				if tries(second) == 0 {
					t.Error("nobody tried to end the other, so this tests nothing")
				}
				mended()
				s.sleeps(r)
				s.sleeps(r)
				stays("once Stripe takes it")
				s.is("PAY-AC32 the kept one is", s.status(first), "active")
				s.is("PAY-AC32 the other one is", s.status(second), "canceled")
				want := "2 taken, 1 back"
				if another {
					want = "1 taken, 1 back"
				}
				s.is("PAY-AC32 of who paid the other one there are", s.money(payer), want)
			})
		}
	}
}

// TestOfTwoThatBeganAtOnceTheChoiceIsTheSame, with none kept yet, whether the night's list or news names them,
// and in whichever order that is. It stands at each look after that.
func TestOfTwoThatBeganAtOnceTheChoiceIsTheSame(t *testing.T) { // PAY-R14, PAY-AC32, design E6
	t.Parallel()
	for _, another := range []bool{false, true} {
		t.Run(fmt.Sprintf("as another customer %v", another), func(t *testing.T) {
			t.Parallel()
			var was string
			for _, by := range []string{"the list, the newest first", "the list, the oldest first", "news, the newest first", "news, the oldest first"} {
				s := newShop(t, 1)
				s.at(march)
				oldest := by[len(by)-len("oldest first"):] == "oldest first"
				r := s.inOrder(oldest)
				s.stripe.Breaks("DELETE *", stripetest.Refuses)
				customer, first := s.buys(0, "small")
				s.buysAtOnce(another, customer, first)
				if by[0] == 'n' {
					all := slices.Clone(s.stripe.News()[s.told:])
					if !oldest {
						slices.Reverse(all)
					}
					s.tellsAgain(r, all...)
					r.catchesUp()
				} else {
					s.sleeps(r)
				}
				s.unheard()
				chosen := s.gets(0)
				if chosen != onSmall && chosen != onBig {
					t.Fatalf("PAY-AC32 by %s it has %s", by, chosen)
				}
				if was == "" {
					was = chosen
				}
				s.is("design E6 by "+by+" it has", chosen, was)
				for range 3 {
					s.sleeps(r)
					_ = s.lookedAt(r, 0)
					s.is("design E6 by "+by+", at a later look it has", s.gets(0), chosen)
				}
			}
		})
	}
}
