package stripepay_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestOfAChangeOfWhichAPartIsBackTheLinesAreReadToo: it stays bought, and may have been put back at Stripe all the same.
// So what waits for the next invoice is looked for, and so is what stands on the next month. Where nothing of any change
// went back such lines are somebody's own.
func TestOfAChangeOfWhichAPartIsBackTheLinesAreReadToo(t *testing.T) { // PAY-AC29, PAY-R13, PAY-R14, design E28, T31
	t.Parallel()
	for what, tc := range map[string]struct {
		back func(took int64) int64
		is   bool
	}{
		"nothing":        {nil, false},
		"a cent":         {func(int64) int64 { return 1 }, true},
		"all but a cent": {func(took int64) int64 { return took - 1 }, true},
		"all":            {func(took int64) int64 { return took }, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			chosen := day(time.January, 22, 12, 0)
			s.Advance(chosen)
			if _, err := s.client.Change(t.Context(), "zz-big", s.subscription, []string{s.big}, chosen); err != nil {
				t.Fatal(err)
			}
			paid := s.stands(t).Payments[0]
			if !paid.Change || paid.Sum.Amount < 100 {
				t.Fatalf("the last payment is %+v, want that of the change, or this tests nothing", paid)
			}
			s.Advance(day(time.January, 23, 12, 0))
			if tc.back != nil {
				if _, err := s.client.PayBackPart(t.Context(), "zz-part", paid.Invoice, usd(tc.back(paid.Sum.Amount))); err != nil {
					t.Fatal(err)
				}
			}
			// Put back from the moment of the change on, with its lines left for the 1st.
			item := s.all("subscription_items", "subscription", s.subscription)[0]["id"].(string)
			if got := s.Does("POST", "subscriptions/"+s.subscription, "items[0][id]", item, "items[0][price]", s.small,
				"proration_behavior", "create_prorations", "proration_date", fmt.Sprint(chosen.Unix())); got["error"] != nil {
				t.Fatalf("Stripe doesn't put it back: %v", got["error"])
			}
			waits := int64(0)
			for _, one := range s.all("invoiceitems", "customer", s.customer, "pending", "true") {
				waits += int64(one["amount"].(float64))
			}
			if waits == 0 {
				t.Fatal("no line waits, so this tests nothing")
			}
			want := waits
			if !tc.is {
				want = 0
			}
			if got := s.stands(t); got.Loose != tc.is || got.LooseSum.Amount != want {
				t.Errorf("design E28 with %s back, lines of ours wait: %v, of %d; want %v, of %d", what, got.Loose, got.LooseSum.Amount, tc.is, want)
			}
			s.Advance(day(time.February, 1, 12, 0))
			if got := s.stands(t).Payments[0]; got.Change || got.Carried != want {
				t.Errorf("design E28 with %s back, lines of ours added %d to February, want %d: %+v", what, got.Carried, want, got)
			}
		})
	}
}
