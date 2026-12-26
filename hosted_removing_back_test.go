package main

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Whether an organization can be deleted, and what its pages offer, while a month is put back at Stripe
// (T31 with T27 of phase 3). The rule itself is asked in internal/service/removing_test.go. What is
// expected comes from planning/specs/payments.md and the design's E9 and E28.

// TestThePagesFollowWhatIsWishedBesideAMonthThatIsPutBack: Stripe is away while the month before is put
// back. Whoever wished the end beside it can delete the organization and keep the plan, and whoever goes on
// is to cancel first, whatever the change itself had noted. What is left of another subscription says
// nothing.
func TestThePagesFollowWhatIsWishedBesideAMonthThatIsPutBack(t *testing.T) { // PAY-AC14, PAY-AC29, PAY-AC36, PAY-R21, design E9, E28, T31 with T27
	t.Parallel()
	for name, tc := range map[string]struct {
		later, after []string // short names, nil for nothing noted
		another      bool     // the row is of a subscription that ended
		ends         bool
	}{
		"the end, though the change had none":    {later: []string{}, after: []string{"small"}, ends: true},
		"to go on, though the change had an end": {after: []string{}},
		"a smaller one, the change had an end":   {later: []string{"small"}, after: []string{}},
		"the end, but of the one before":         {later: []string{}, after: []string{}, another: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, aMarchDay, "big")
			ada := c.owner()
			is, err := c.main.Standing(c.acme)
			c.must(err)
			defer c.stripe.Breaks("* *", stripetest.Away)()
			priced := func(shorts []string) []pay.Price {
				if shorts == nil {
					return nil
				}
				all := []pay.Price{}
				for _, short := range shorts {
					all = append(all, pay.Price{ID: c.price[short], Product: c.product[short]})
				}
				return all
			}
			row := service.PaidChange{Key: "zz-back", Kind: service.ChangeBack, Plan: c.product["small"], Prices: priced([]string{"small"}), Held: is.Prices,
				Turn: is.PaidUntil, After: priced(tc.after), Later: priced(tc.later), NextFrom: aprilComes, Subscription: is.Subscription}
			if tc.another {
				row.Subscription = "sub_zz_before"
			}
			c.must(c.main.KeepPaidChange(c.acme, row))
			bill, question := plainly(c.bill(ada)), ada.asksToRemove()
			for _, one := range []struct {
				what     string
				is, want bool
			}{
				{"to cancel is on the page of payment", bill.buttonOf(cancelPlan) != nil, !tc.ends},
				{"to keep it is on the page of payment", bill.buttonOf(keepPlan) != nil, tc.ends},
				{"the question of the deletion asks to cancel first", strings.Contains(question.words, payFirst), !tc.ends},
				{"the question of the deletion has its button", question.buttonOf(removeAll) != nil, tc.ends},
			} {
				if one.is != one.want {
					t.Errorf("PAY-AC36 %s: %v, want %v", one.what, one.is, one.want)
				}
			}
			left, err := c.main.PaidChange(c.acme)
			c.must(err)
			if left.Key != row.Key {
				t.Fatalf("the row is gone or another one: %+v, so this tests nothing", left)
			}
		})
	}
}
