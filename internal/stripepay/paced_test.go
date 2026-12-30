package stripepay_test

import (
	"context"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestOnlyWhatAsksIsPaced: a night waits before each question, and never before what changes something, as money that
// goes back.
func TestOnlyWhatAsksIsPaced(t *testing.T) { // LCH-R15
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	waited := 0
	ctx := pay.Paced(t.Context(), func(context.Context) error { waited++; return nil })
	before := len(s.Asked())
	if _, err := s.client.Subscription(ctx, s.subscription); err != nil {
		t.Fatal(err)
	}
	if err := s.client.EndNow(ctx, "zz-end", s.subscription); err != nil {
		t.Fatal(err)
	}
	asks, changes := 0, 0
	for _, one := range s.Asked()[before:] {
		if one.Method == "GET" {
			asks++
		} else {
			changes++
		}
	}
	if asks == 0 || changes == 0 || waited != asks {
		t.Errorf("LCH-R15 of %d questions and %d changes %d waited for their turn, want the questions alone", asks, changes, waited)
	}
}
