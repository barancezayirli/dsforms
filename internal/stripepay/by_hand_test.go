package stripepay_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What somebody notes by hand at Stripe beside what the service does (the end of phase 3, M1 and M8): an
// end for a later month, and a discount. What is expected comes from planning/specs/payments.md (PAY-R8,
// PAY-R13, PAY-AC25) and what was tried on 2026-12-27 (stripetest).

// endsLater notes by hand an end for the 1st of a month.
func (s *shop) endsLater(month time.Month) {
	s.Does("POST", "subscriptions/"+s.subscription, "cancel_at", fmt.Sprint(day(month, 1, 10, 0).Unix()), "proration_behavior", "none")
}

func TestAnEndByHandForALaterMonthGivesWayToOurs(t *testing.T) { // PAY-AC25, PAY-R8, phase 3 M1
	t.Parallel()
	for _, one := range []struct {
		name string
		does func(t *testing.T, s *shop)
	}{
		{"for the month after", func(_ *testing.T, s *shop) { s.endsLater(time.March) }},
		{"for a much later one", func(_ *testing.T, s *shop) { s.endsLater(time.July) }},
		{"and asked twice", func(t *testing.T, s *shop) {
			s.endsLater(time.July)
			if err := s.client.CancelAtEnd(t.Context(), "before", s.subscription); err != nil {
				t.Error(err)
			}
		}},
		{"noted over ours", func(t *testing.T, s *shop) {
			if err := s.client.CancelAtEnd(t.Context(), "before", s.subscription); err != nil {
				t.Error(err)
			}
			s.endsLater(time.July)
		}},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			one.does(t, s)
			if err := s.client.CancelAtEnd(t.Context(), aKey, s.subscription); err != nil {
				t.Fatal(err)
			}
			if got, want := s.stands(t), day(time.February, 1, 10, 0); !got.EndsAt.Equal(want) || got.State != pay.Active {
				t.Errorf("PAY-AC25 it ends at %v and is %v, want %v", got.EndsAt, got.State, want)
			}
			s.Advance(day(time.February, 1, 12, 0))
			if got := s.stands(t); got.State != pay.Ended || len(got.Payments) != 1 {
				t.Errorf("PAY-AC25 after the 1st it is %v with %d payments, want ended with one", got.State, len(got.Payments))
			}
		})
	}
	t.Run("and it is kept after all", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		s.endsLater(time.July)
		for _, does := range []error{s.client.CancelAtEnd(t.Context(), aKey, s.subscription), s.client.KeepAsIs(t.Context(), "keep", s.subscription)} {
			if does != nil {
				t.Fatal(does)
			}
		}
		if got := s.stands(t); !got.EndsAt.IsZero() || got.State != pay.Active {
			t.Errorf("PAY-AC14 kept, it ends at %v and is %v", got.EndsAt, got.State)
		}
	})
}

// TestADiscountIsNoCredit: what somebody at Stripe takes off a month was paid by nobody, so it is no money
// to give back. What a credit paid beside it is.
func TestADiscountIsNoCredit(t *testing.T) { // PAY-R13, phase 3 M8
	t.Parallel()
	for _, one := range []struct {
		name          string
		off, had      int64 // taken off by hand, and on the customer's balance
		sum, byCredit int64
	}{
		{"a discount", 400, 0, 600, 0},
		{"a discount and a credit", 400, 250, 350, 250},
		{"a discount and a credit that pay all of it", 400, 900, 0, 600},
		{"a credit alone", 0, 250, 750, 250},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			if one.off > 0 {
				s.Discounts(s.subscription, one.off)
			}
			if one.had > 0 {
				s.Does("POST", "customers/"+s.customer, "balance", fmt.Sprint(-one.had))
			}
			s.Advance(day(time.February, 1, 12, 0))
			balance := func() float64 {
				is, _ := s.Does("GET", "customers/"+s.customer)["balance"].(float64)
				return is
			}
			left := balance()
			var month *pay.Payment
			got := s.stands(t)
			for n, p := range got.Payments {
				if p.From.Equal(day(time.February, 1, 10, 0)) {
					month = &got.Payments[n]
				}
			}
			if month == nil {
				t.Fatalf("there is no payment of February in %+v", got.Payments)
			}
			if month.Sum != usd(one.sum) || month.ByCredit != one.byCredit {
				t.Errorf("PAY-R13 of February %v was paid, and %d by a credit, want %d and %d", month.Sum, month.ByCredit, one.sum, one.byCredit)
			}
			// Asked for all that its lines say, no more than was paid comes back.
			back, err := s.client.PayBackPart(t.Context(), aKey, month.Invoice, usd(1000))
			if want := usd(one.sum + one.byCredit); err != nil || back != want {
				t.Errorf("PAY-R13 all of it given back is %v, %v, want %v", back, err, want)
			}
			if got := balance() - left; got != float64(-one.byCredit) {
				t.Errorf("PAY-R13 the balance moved by %v, want %d", got, -one.byCredit)
			}
		})
	}
}
