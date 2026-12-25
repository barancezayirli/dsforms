package stripepay_test

import (
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestAPaymentSaysWhatItBroughtAndWhatItTookThePlaceOf: the invoice of a change asks money for what
// is new and credits what was left, and names nothing that stayed.
func TestAPaymentSaysWhatItBroughtAndWhatItTookThePlaceOf(t *testing.T) { // PAY-AC29, design E28, T27 H1
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	for n, prices := range [][]string{{s.small, s.extra}, {s.big, s.extra}} {
		s.Advance(day(time.January, 21+n, 12, 0))
		if _, err := s.client.Change(t.Context(), []string{"zz-first", "zz-second"}[n], s.subscription, prices, s.Now()); err != nil {
			t.Fatal(err)
		}
	}
	all := s.stands(t).Payments
	if len(all) != 3 {
		t.Fatalf("%d payments, want 3", len(all))
	}
	for n, want := range []struct {
		change        bool
		brought, left []string
	}{{true, []string{s.big}, []string{s.small}}, {true, []string{s.extra}, nil}, {false, []string{s.small}, nil}} {
		if p := all[n]; p.Change != want.change || !slices.Equal(ids(p.Prices), want.brought) || !slices.Equal(ids(p.Left), want.left) {
			t.Errorf("payment %d from the last: a change %v, for %q in the place of %q, want %+v", n, p.Change, ids(p.Prices), ids(p.Left), want)
		}
	}
}

// TestAPaymentSaysWhenItWentBack: when the last part of it did, whenever it is read. While a part
// is left, or the bank gives it back, it hasn't.
func TestAPaymentSaysWhenItWentBack(t *testing.T) { // PAY-AC29, PAY-R13, T27 H3
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	reads := func(what string, want time.Time) {
		t.Helper()
		if got := s.stands(t).Payments[0].WentBack; !got.Equal(want) {
			t.Errorf("PAY-AC29 %s it went back at %v, want %v", what, got, want)
		}
	}
	reads("with nothing paid back", time.Time{})
	invoice := s.stands(t).Payments[0].Invoice
	s.Advance(day(time.January, 22, 9, 0))
	if _, err := s.client.PayBackPart(t.Context(), "zz-part", invoice, usd(100)); err != nil {
		t.Fatal(err)
	}
	reads("with a part paid back", time.Time{})
	s.Advance(day(time.January, 25, 23, 50))
	if _, err := s.client.PayBack(t.Context(), "zz-rest", invoice); err != nil {
		t.Fatal(err)
	}
	s.Advance(day(time.January, 30, 12, 0))
	reads("five days after the rest", day(time.January, 25, 23, 50))
}
