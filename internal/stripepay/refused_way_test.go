package stripepay_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestTheOpenInvoiceNamesWhatTheBankSaidNoTo: from the failed charge of its payment, by what it
// looks like and by Stripe's id of the way of paying. One that is there since has its own, also
// where it looks the same, and once the bank said no to that too it is the one that is named.
func TestTheOpenInvoiceNamesWhatTheBankSaidNoTo(t *testing.T) { // T27 H6, H9
	t.Parallel()
	s := opened(t).owes(t, stripetest.Refused)
	first := s.stands(t)
	if first.Open == nil || first.Open.Refused.Last4 != string(stripetest.Refused) || first.Open.Refused.Kind != "card" {
		t.Fatalf("T27 H6 the open invoice is %+v", first.Open)
	}
	if first.Method == "" || first.Open.RefusedMethod != first.Method {
		t.Fatalf("T27 H9 refused was %q, want what the plan is paid with, %q", first.Open.RefusedMethod, first.Method)
	}
	s.picks(stripetest.Refused)
	then := s.stands(t)
	if then.Card != first.Card || then.Method == first.Method || then.Open.RefusedMethod != first.Method {
		t.Fatalf("T27 H9 with another one that looks the same it is %q, %+v, and refused was %q, want %q", then.Method, then.Card, then.Open.RefusedMethod, first.Method)
	}
	if _, err := s.client.PayAgain(t.Context(), "again", s.invoice); err != nil {
		t.Fatal(err)
	}
	if last := s.stands(t); last.Open == nil || last.Open.RefusedMethod != then.Method {
		t.Errorf("T27 H9 after it was tried the open invoice is %+v, want %q as refused", last.Open, then.Method)
	}
}

// TestARefusalOfLinkHasNoDigits, and is told from another Link by Stripe's id alone.
func TestARefusalOfLinkHasNoDigits(t *testing.T) { // T27 H6, H9
	t.Parallel()
	s := opened(t).owes(t, stripetest.PoorLink)
	is := s.stands(t)
	if is.Open == nil || is.Open.Refused.Kind != "link" || is.Open.Refused.Last4 != "" || is.Open.RefusedMethod != is.Method {
		t.Errorf("T27 H6 of Link the open invoice is %+v, want no digits, and %q as refused", is.Open, is.Method)
	}
}
