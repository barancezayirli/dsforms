package stripepay_test

import (
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestWhoseMoneyWentBack: a refund and a dispute change no subscription, so the night asks for
// them (T27 of phase 3). The driver is in driver_test.go.
func TestWhoseMoneyWentBack(t *testing.T) { // PAY-AC29, PAY-R13
	t.Parallel()
	for what, with := range map[string]stripetest.Card{"nothing": stripetest.Good, "paid back": stripetest.Good, "disputed": stripetest.Disputed} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.Advance(day(time.January, 20, 12, 0))
			s.bought(with, s.small)
			if what == "paid back" {
				if _, err := s.client.PayBack(t.Context(), aKey, s.stands(t).Payments[0].Invoice); err != nil {
					t.Fatal(err)
				}
			}
			customer := s.stands(t).Customer
			want := []string{customer}
			if what == "nothing" {
				want = nil
			}
			got, err := s.client.GoneBack(t.Context(), s.Now().Add(-time.Hour))
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("GoneBack = %q, %v; want %q", got, err, want)
			}
			// The test's refunds don't say when they were made, and count as new. A dispute does.
			if what == "disputed" {
				if got, err := s.client.GoneBack(t.Context(), s.Now().Add(time.Hour)); err != nil || len(got) != 0 {
					t.Errorf("GoneBack since later = %q, %v; want none", got, err)
				}
			}
		})
	}
}
