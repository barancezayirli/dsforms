package hosted_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What Stripe takes after an organization was deleted goes back (removing_paid_test.go), also where
// something else is in the way: a second subscription that is owed, a credit, a refusal, or the same
// second (T31, M1, M2, M5 and M6). What whoever runs the service reads is what has happened.

var (
	noonOfApril = time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC)
	noonOfMay   = time.Date(2027, time.May, 1, 12, 0, 0, 0, time.UTC)

	saysItWentBack = regexp.MustCompile(`(?i)\b(paid|given|went|gone) back\b`)
	saysNoneDid    = regexp.MustCompile(`(?i)\bnothing (was|has been) (paid|given) back\b`)
	saysByHand     = regexp.MustCompile(`(?i)\bby hand\b`)
)

// TestASecondSubscriptionIsStillOwedAfterADeletion: it was found beside the first one, and Stripe was
// away before it could be ended. Then the organization was deleted, and April was taken for it. Its days
// of March, which the first one had paid for, go back as they would have without a deletion, and April
// with them.
func TestASecondSubscriptionIsStillOwedAfterADeletion(t *testing.T) { // PAY-AC32, PAY-AC37, design E6, E18, T31 M1
	t.Parallel()
	for _, another := range []bool{false, true} {
		t.Run(fmt.Sprintf("as another customer %v", another), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			customer, first := s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			s.at(march.Add(time.Hour))
			ends := s.stripe.Breaks("DELETE *", stripetest.Away)
			payer, second := customer, ""
			if another {
				payer, second = s.buys(0, "big")
			} else {
				second = s.buysAgain(0, customer, "big")
			}
			// money is what was taken and went back, of both.
			money := func(both, first, second string) {
				t.Helper()
				if !another {
					s.is("PAY-AC32 there are", s.money(customer), both)
					return
				}
				s.is("PAY-AC32 of the earlier customer there are", s.money(customer), first)
				s.is("PAY-AC32 of the later customer there are", s.money(payer), second)
			}
			s.hears(r)
			r.catchesUp()
			s.by(func(m *service.Main) error {
				noted, err := m.Seconds()
				if len(noted) != 1 || noted[0].Subscription != second || noted[0].Organization != s.ids[0] {
					t.Fatalf("noted are %+v, want the second one, or this tests nothing", noted)
				}
				return err
			})
			// The first one is cancelled, and the answer is lost.
			s.cancels(first)
			mended := s.stripe.Breaks("* *", stripetest.Away)
			ends()
			s.by(func(m *service.Main) error {
				stands, err := m.Standing(s.ids[0])
				if err != nil {
					return err
				}
				return m.KeepPaidChange(s.ids[0], service.PaidChange{Key: "zz-cancel", Kind: service.ChangeLess, After: []pay.Price{}, Held: stands.Prices, Turn: stands.PaidUntil})
			})
			s.at(march.Add(2 * time.Hour))
			s.must(r.deletes(0))
			r.settled()
			s.at(noonOfApril)
			money("3 taken, 0 back", "1 taken, 0 back", "2 taken, 0 back")
			mended()
			for range 3 {
				s.sleeps(r)
			}
			s.is("PAY-AC37 the first one and the second one are", s.status(first)+", "+s.status(second), "canceled, canceled")
			money("3 taken, 2 back", "1 taken, 0 back", "2 taken, 2 back") // all of the second one
			said := s.hasWritten("of the second one", 1)
			if !saysItWentBack.MatchString(said) || saysNoneDid.MatchString(said) {
				t.Errorf("PAY-AC32 it went back, and whoever runs the service reads:\n%s", said)
			}
			s.nothingOf("nights later", 0)
			r.stops()
			r = s.opens()
			s.sleeps(r)
			money("3 taken, 2 back", "1 taken, 0 back", "2 taken, 2 back")
			s.hasWritten("after another start", 1)
		})
	}
}

// TestWhatACreditPaidAfterADeletionGoesBackToTheBalance, and what the card paid to the card. Whoever
// runs the service reads that it went back, also where the card paid none of it.
func TestWhatACreditPaidAfterADeletionGoesBackToTheBalance(t *testing.T) { // PAY-AC37, T31 M2
	t.Parallel()
	for credit, money := range map[int]string{500: "2 taken, 1 back", 1100: "1 taken, 0 back"} {
		for _, known := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d of 1100, the service knew of it %v", credit, known), func(t *testing.T) {
				t.Parallel()
				s, r, customer, mended := goesOnAfterADeletion(t, known)
				balance := func() string { return fmt.Sprint(s.stripe.Does("GET", "customers/"+customer)["balance"]) }
				s.stripe.Does("POST", "customers/"+customer, "balance", fmt.Sprint(-credit))
				s.at(noonOfApril)
				s.is("Stripe has taken it for April, and of the balance is left", balance(), "0")
				mended()
				for range 3 {
					s.sleeps(r)
				}
				s.is("PAY-AC37 the subscription is", s.ofThem(0), "canceled")
				s.is("PAY-AC37 there are", s.money(customer), money)
				s.is("PAY-AC37 the balance is", balance(), fmt.Sprint(-credit))
				said := s.hasWritten("of a month that a credit paid", 1)
				if !saysItWentBack.MatchString(said) || saysNoneDid.MatchString(said) {
					t.Errorf("PAY-AC37 all of it went back, and whoever runs the service reads:\n%s", said)
				}
			})
		}
	}
}

// goesOnAfterADeletion is a deleted organization that has paid for March, whose subscription goes on at
// Stripe. known is that the service has it, and Stripe is away: else nothing is left of the organization
// here, and its subscription is found by the night, as one that pays for nobody.
func goesOnAfterADeletion(t *testing.T, known bool) (s *shop, r *running, customer string, mended func()) {
	t.Helper()
	if known {
		s, r, _, mended = goesOnAtStripe(t, march.Add(3*time.Hour))
		var all []string
		rows, _ := s.stripe.Does("GET", "subscriptions", "status", "all", "limit", "100")["data"].([]any)
		for _, one := range rows {
			if o := one.(map[string]any); o["metadata"].(map[string]any)["organization"] == s.ids[0] {
				all = append(all, fmt.Sprint(o["customer"]))
			}
		}
		if len(all) != 1 {
			t.Fatalf("it has %d customers, want one", len(all))
		}
		return s, r, all[0], mended
	}
	s, r = opensAt(t, 2, march)
	customer, _ = s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.isDeleted(0)
	return s, r, customer, func() {}
}

// TestWhatIsRefusedAfterADeletionIsLeftByOneEmail: of two months one goes back, and Stripe refuses the
// other for good. Whoever runs the service has one email, by which there is something to do by hand, and
// none by which all of it went back.
func TestWhatIsRefusedAfterADeletionIsLeftByOneEmail(t *testing.T) { // PAY-AC37, PAY-AC3, T31 M5
	t.Parallel()
	for _, known := range []bool{true, false} {
		t.Run(fmt.Sprint("the service knew of it ", known), func(t *testing.T) {
			t.Parallel()
			s, r, customer, mended := goesOnAfterADeletion(t, known)
			s.at(noonOfMay)
			s.is("PAY-AC37 before Stripe is back there are", s.money(customer), "3 taken, 0 back")
			mended()
			s.stripe.Meets("POST /v1/refunds", stripetest.Refuses)
			for range 3 {
				s.sleeps(r)
			}
			s.is("PAY-AC37 the subscription is", s.ofThem(0), "canceled")
			s.is("PAY-AC37 there are", s.money(customer), "3 taken, 1 back")
			said := s.hasWritten("of what was refused", 1)
			if !saysByHand.MatchString(said) || saysNoneDid.MatchString(said) || !strings.Contains(said, s.ids[0]) {
				t.Errorf("PAY-AC3 a part of it is to be done by hand, and whoever runs the service reads:\n%s", said)
			}
			r.stops()
			r = s.opens()
			s.sleeps(r)
			s.hasWritten("after another start", 1)
		})
	}
}

// TestAPaymentInTheSecondOfADeletionGoesBack: both moments are whole seconds, of two machines, so none
// of them says which came first. Whoever deletes pays for nothing more.
func TestAPaymentInTheSecondOfADeletionGoesBack(t *testing.T) { // PAY-AC37, T31 M6
	t.Parallel()
	s, r := opensAt(t, 2, march)
	s.must(r.deletes(0))
	r.settled()
	customer, _ := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	r.Round(context.Background())
	r.settled()
	s.is("PAY-AC37 the subscription is", s.ofThem(0), "canceled")
	s.is("PAY-AC37 of a payment in the same second there are", s.money(customer), "1 taken, 1 back")
	if said := s.hasWritten("of a payment in the same second", 1); saysNoneDid.MatchString(said) {
		t.Errorf("PAY-AC37 it went back, and whoever runs the service reads:\n%s", said)
	}
}

// TestWhatIsTakenAfterADeletionIsToldOfThoughTheMonthBeforeWentBack: March was given back at Stripe, which
// nobody here has heard of, and April is taken before the subscription could be ended.
func TestWhatIsTakenAfterADeletionIsToldOfThoughTheMonthBeforeWentBack(t *testing.T) { // PAY-AC37, PAY-R13, design E18, T31 Q2
	t.Parallel()
	s := cancelled(t, 2)
	is := s.standing(0)
	mended := s.stripe.Breaks("* *", stripetest.Away)
	s.paysBack(is.Customer, 0, 0)
	r := s.opens()
	s.at(s.now().Add(time.Hour))
	s.must(r.deletes(0))
	r.settled()
	s.stripe.Does("POST", "subscriptions/"+is.Subscription, "cancel_at_period_end", "false")
	s.at(noonOfApril)
	s.unheard()
	s.is("PAY-AC37 before Stripe is back there are", s.money(is.Customer), "2 taken, 1 back")
	mended()
	for range 3 {
		s.sleeps(r)
	}
	s.is("PAY-AC37 the subscription is", s.status(is.Subscription), "canceled")
	s.is("PAY-AC37 there are", s.money(is.Customer), "2 taken, 2 back")
	said := s.hasWritten("of what was taken after the deletion", 1)
	if !saysItWentBack.MatchString(said) || saysNoneDid.MatchString(said) {
		t.Errorf("PAY-AC37 April went back, and whoever runs the service reads:\n%s", said)
	}
}

// TestTwoThingsThatAreRefusedOfOneSubscriptionAreBothToldOf: April was taken after a deletion and can't be
// given back, and the bill of May is open and can't be closed. Whoever runs the service has both to do by
// hand, and reads of each once.
func TestTwoThingsThatAreRefusedOfOneSubscriptionAreBothToldOf(t *testing.T) { // PAY-AC3, PAY-AC37, PAY-R16, T31 Q3
	t.Parallel()
	s, r, customer, mended := goesOnAfterADeletion(t, true)
	s.at(noonOfApril)
	mended() // and nothing here looks until the night
	s.paysWith(customer, stripetest.Refused)
	s.at(noonOfMay)
	s.unheard()
	if open := s.invoices(customer, "open"); len(open) != 1 || s.money(customer) != "2 taken, 0 back" {
		t.Fatalf("%d bills are open, and there are %s, so this tests nothing", len(open), s.money(customer))
	}
	s.stripe.Breaks("POST /v1/refunds", stripetest.Refuses)
	s.stripe.Breaks(toClose, stripetest.Refuses)
	for range 3 {
		s.sleeps(r)
	}
	s.is("PAY-AC37 the subscription is", s.ofThem(0), "canceled")
	for _, when := range []string{"nights later", "after another start"} {
		for what, words := range map[string]string{"the bill": "could not be closed", "the money": "not all given back"} {
			n := 0
			for _, one := range s.written() {
				if saysByHand.MatchString(one) && strings.Contains(one, words) {
					n++
				}
			}
			if n != 1 {
				t.Errorf("T31 Q3 %s whoever runs the service has %d emails about %s, want 1:\n%s", when, n, what, strings.Join(s.written(), "\n"))
			}
		}
		r.stops()
		r = s.opens()
		s.sleeps(r)
	}
}
