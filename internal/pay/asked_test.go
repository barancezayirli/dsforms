package pay_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestWhenSomethingWasChosenGoesAlongWithTheRequest, so that of two the newer one can be told however late either arrives.
// Where nobody said it there is no such moment, and nothing takes the one of today for it.
func TestWhenSomethingWasChosenGoesAlongWithTheRequest(t *testing.T) { // PAY-AC13, PAY-AC14, design E30, Q7
	t.Parallel()
	chosen, before := at("2027-03-20 12:00:00"), at("2027-03-20 11:58:00")
	begins := pay.AskedAt(t.Context(), chosen)
	short, cancel := context.WithTimeout(begins, time.Minute) // as each request to Stripe has it
	defer cancel()
	for what, tc := range map[string]struct {
		ctx  context.Context
		want time.Time
	}{
		"nobody said it":                   {t.Context(), time.Time{}},
		"it was said":                      {begins, chosen},
		"the request has its own time":     {short, chosen},
		"what is noted is asked for again": {pay.AskedAt(short, before), before}, // by the moment of the note, and not of the press
		"of the note nothing is known":     {pay.AskedAt(begins, time.Time{}), time.Time{}},
	} {
		if got := pay.Asked(tc.ctx); !got.Equal(tc.want) {
			t.Errorf("design E30 %s: it was chosen at %v, want %v", what, got, tc.want)
		}
	}
	if got := pay.Asked(begins); !got.Equal(chosen) {
		t.Errorf("design E30 after another one was asked for the first was chosen at %v, want %v", got, chosen)
	}
}

// TestWhatNamesNobodyIsNobodys: it is given only to whoever asked for such ones, and to nobody else's reading.
func TestWhatNamesNobodyIsNobodys(t *testing.T) { // PAY-R14, PAY-AC31, design E23, E24
	t.Parallel()
	one := func(id string) pay.Subscription { return pay.Subscription{ID: id, Customer: "cus_" + id} }
	pay.Nameless(t.Context(), one("a")) // nobody wants it
	var night, other []pay.Subscription
	reading, beside := pay.WithNameless(t.Context(), &night), pay.WithNameless(t.Context(), &other)
	if pay.Nameless(reading, one("b")); len(night) != 1 || len(other) != 0 {
		t.Fatalf("design E24 one reading has %+v and the other %+v, want the one of its own and nothing", night, other)
	}
	page, cancel := context.WithCancel(reading) // as each page of the list has it
	defer cancel()
	pay.Nameless(page, one("c"))
	pay.Nameless(beside, one("d"))
	ids := func(all []pay.Subscription) (out []string) {
		for _, s := range all {
			out = append(out, s.ID+" of "+s.Customer)
		}
		return out
	}
	if got := ids(night); !slices.Equal(got, []string{"b of cus_b", "c of cus_c"}) {
		t.Errorf("design E24 the night has %q, want both of its reading, as they were read", got)
	}
	if got := ids(other); !slices.Equal(got, []string{"d of cus_d"}) {
		t.Errorf("design E24 the other reading has %q, want its own", got)
	}
}
