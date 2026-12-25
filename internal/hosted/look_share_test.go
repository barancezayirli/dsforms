package hosted_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is given back where one of two subscriptions is ended: only what was paid for the same days
// twice (review S1 of T21). April has 30 days, from the 1st at 10:00 on, so three days of Small
// (1100) are 110 and of Big (3300) are 330. The rule alone is in internal/pay/twice_test.go.

// inApril is a moment of the month that these are in.
func inApril(day, hour int) time.Time {
	return time.Date(2027, time.April, day, hour, 0, 0, 0, time.UTC)
}

// cancels ends a subscription for the 1st, as its owner does.
func (s *shop) cancels(subscription string) {
	s.t.Helper()
	s.must(s.client.CancelAtEnd(context.Background(), fmt.Sprint("cancel-", len(s.stripe.Asked())), subscription))
}

// inTheMonth is an organization that has paid since March, on the 2nd of April.
func inTheMonth(t testing.TB, products ...string) (s *shop, r *running, customer, subscription string) {
	t.Helper()
	s, r = opensAt(t, 1, march)
	customer, subscription = s.buys(0, products...)
	s.hears(r)
	r.catchesUp()
	s.at(inApril(2, 12))
	s.hears(r)
	r.catchesUp()
	return s, r, customer, subscription
}

// TestOnlyDaysThatWerePaidTwiceAreGivenBack: whoever cancels and buys anew has used the days
// before, and pays for them.
func TestOnlyDaysThatWerePaidTwiceAreGivenBack(t *testing.T) { // PAY-AC32, design E6, review S1
	t.Parallel()
	for what, tc := range map[string]struct {
		first  []string
		before func(s *shop, customer, subscription string)
		at     time.Time // when it buys anew
		second string
		back   string // of each payment, the oldest first; the first one is March's
		said   string // in all
	}{
		"three days before the end":        {[]string{"small"}, nil, inApril(28, 10), "small", "0 110 0", "1.10 USD"},
		"on the day after the month began": {[]string{"small"}, nil, inApril(2, 14), "small", "0 1058 0", "10.58 USD"}, // 692 of 720 hours
		"a dearer one":                     {[]string{"small"}, nil, inApril(28, 10), "big", "0 110 0", "1.10 USD"},
		"a cheaper one":                    {[]string{"big"}, nil, inApril(28, 10), "small", "0 330 0", "3.30 USD"},
		"with an extra":                    {[]string{"small", "mail"}, nil, inApril(28, 10), "small", "0 180 0", "1.80 USD"},
		"made bigger on the 16th": {[]string{"small"}, func(s *shop, _, subscription string) {
			s.at(inApril(16, 10))
			s.changesTo(subscription, "big")
		}, inApril(28, 10), "big", "0 110 220 0", "3.30 USD"},
		"paid nine days late": {[]string{"small"}, func(s *shop, customer, subscription string) {
			s.at(inApril(10, 12))
			s.paysWith(customer, stripetest.Good)
			is, err := s.client.Subscription(context.Background(), subscription)
			s.must(err)
			if is.Open == nil {
				s.t.Fatal("nothing is to be paid, so this tests nothing")
			}
			_, err = s.client.PayAgain(context.Background(), "zz", is.Open.ID)
			s.must(err)
		}, inApril(16, 10), "small", "0 550 0", "5.50 USD"},
		"a part came back by hand": {[]string{"small"}, func(s *shop, customer, _ string) {
			all, _ := s.stripe.Does("GET", "charges", "customer", customer)["data"].([]any)
			s.stripe.Does("POST", "refunds", "charge", fmt.Sprint(all[0].(map[string]any)["id"]), "amount", "50")
		}, inApril(28, 10), "small", "0 110 0", "1.10 USD"},
	} {
		for _, news := range []bool{true, false} {
			if !news && what != "three days before the end" {
				continue // how it is found is the same for each
			}
			t.Run(fmt.Sprintf("%s, by news %v", what, news), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, march)
				customer, first := s.buys(0, tc.first...)
				if strings.Contains(what, "late") {
					s.paysWith(customer, stripetest.Refused)
				}
				s.hears(r)
				r.catchesUp()
				s.at(inApril(2, 12))
				if tc.before != nil {
					tc.before(s, customer, first)
				}
				s.cancels(first)
				s.at(tc.at)
				s.hears(r)
				r.catchesUp()
				second := s.buysAgain(0, customer, tc.second)
				if news {
					s.hears(r)
					r.catchesUp()
				} else {
					s.unheard()
				}
				for range 2 {
					s.sleeps(r)
				}
				s.is("PAY-AC32 the new one is", s.status(second), "active")
				s.is("PAY-AC32 the one before is", s.status(first), "canceled")
				s.is("PAY-AC32 of each payment there came back", s.back(customer), tc.back)
				s.names("where a part is given back", s.hasWritten("with a second subscription", 1), tc.said)
			})
		}
	}
}

// TestAPartIsGivenBackOnce, whatever stops on the way: the program, Stripe, or the new one too,
// which somebody ends before the money is back.
func TestAPartIsGivenBackOnce(t *testing.T) { // PAY-AC32, PAY-AC10, design E5, E6, review S1
	t.Parallel()
	for _, where := range []string{"DELETE /v1/subscriptions/*", "POST /v1/refunds"} {
		for what, how := range map[string]stripetest.Trouble{"away": stripetest.Away, "its answer lost": stripetest.Lost, "a failure": stripetest.Fails} {
			for _, starts := range []bool{false, true} {
				if starts == (how == stripetest.Away) { // the other way round it is as with a failure
					continue
				}
				t.Run(fmt.Sprintf("%s, %s, started again %v", where, what, starts), func(t *testing.T) {
					t.Parallel()
					s, r, customer, first := inTheMonth(t, "small")
					s.cancels(first)
					s.at(inApril(28, 10))
					s.buysAgain(0, customer, "big")
					s.hears(r)
					s.stripe.Meets(where, how)
					r.catchesUp()
					s.at(inApril(29, 20)) // later, and the days are still those of the 28th
					if starts {
						r.stops()
						r = s.opens()
					}
					for range 2 {
						r.catchesUp()
						s.sleeps(r)
					}
					s.is("PAY-AC32 it has", s.gets(0), onBig)
					s.is("PAY-AC32 there came back", s.back(customer), "0 110 0")
					s.names("where a part is given back", s.hasWritten("with a second subscription", 1), "1.10 USD")
				})
			}
		}
	}
	for _, starts := range []bool{false, true} {
		t.Run(fmt.Sprint("the new one ends meanwhile, started again ", starts), func(t *testing.T) {
			t.Parallel()
			s, r, customer, first := inTheMonth(t, "small")
			s.cancels(first)
			s.at(inApril(28, 10))
			second := s.buysAgain(0, customer, "big")
			s.hears(r)
			mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
			r.catchesUp()
			mended()
			s.stripe.Does("DELETE", "subscriptions/"+second)
			s.unheard()
			if starts {
				r.stops()
				r = s.opens()
			}
			for range 2 {
				r.catchesUp()
				s.sleeps(r)
			}
			s.is("PAY-AC32 there came back", s.back(customer), "0 110 0")
		})
	}
}

// TestCancellingAndBuyingAnewIsNoFreeMonth, ten times over: in the end the month is paid once,
// but for less than a cent each time. (What is left after the 29th is less than Stripe takes at
// once, and comes with the next invoice.)
func TestCancellingAndBuyingAnewIsNoFreeMonth(t *testing.T) { // PAY-AC32, design E6, review S1
	t.Parallel()
	s, r, customer, subscription := inTheMonth(t, "small")
	before := s.kept(customer)
	if before != 423+1100 {
		t.Fatalf("until the 2nd there were %d cents kept, so this tests nothing", before)
	}
	for _, at := range []time.Time{inApril(3, 0), inApril(3, 9), inApril(3, 23), inApril(5, 1), inApril(9, 12), inApril(14, 12), inApril(20, 5), inApril(25, 5), inApril(28, 10), inApril(29, 10)} {
		s.at(at)
		s.cancels(subscription)
		subscription = s.buysAgain(0, customer, "small")
		s.hears(r)
		r.catchesUp()
		s.is("PAY-AC32 bought anew it has", s.gets(0), onSmall)
		if now := s.kept(customer); now < before-15 || now > before+15 {
			t.Fatalf("PAY-AC32 bought anew at %v there are %d cents kept, want %d but for the parts of a cent", at, now, before)
		}
	}
	s.is("PAY-AC32 the last one is", s.status(subscription), "active")
}

// TestOfThreeAtOnceEachDayIsPaidOnce: nobody looked while the second and the third were bought.
func TestOfThreeAtOnceEachDayIsPaidOnce(t *testing.T) { // PAY-AC32, design E6, review S1
	t.Parallel()
	s, r, customer, first := inTheMonth(t, "small")
	s.cancels(first)
	s.at(inApril(10, 10))
	second := s.buysAgain(0, customer, "small") // 21 days, 770
	s.cancels(second)
	s.at(inApril(20, 10))
	third := s.buysAgain(0, customer, "small") // 11 days
	s.hears(r)
	for range 2 {
		r.catchesUp()
		s.sleeps(r)
	}
	s.is("PAY-AC32 the one that goes on is", s.status(third), "active")
	s.is("PAY-AC32 the first and the second are", s.status(first)+" and "+s.status(second), "canceled and canceled")
	sum := 0
	for _, cents := range strings.Fields(s.back(customer)) {
		n, err := strconv.Atoi(cents)
		s.must(err)
		sum += n
	}
	if sum != 770+404 { // from the 10th on once, and from the 20th on once more
		t.Errorf("PAY-AC32 there came back %s, want 1174 in all", s.back(customer))
	}
}

// TestOneThatIsPaidStandsBeforeOneThatIsNot, also where it ends with the month, and what is given
// back is counted from the days that the other one was really paid for. A subscription that is
// late began earlier, and its month was never paid (second review of T21, I2).
func TestOneThatIsPaidStandsBeforeOneThatIsNot(t *testing.T) { // PAY-AC32, PAY-R14, design E6, second review I2
	t.Parallel()
	for _, news := range []bool{true, false} {
		look := func(s *shop, r *running) {
			if news {
				s.hears(r)
				r.catchesUp()
				return
			}
			s.unheard()
			s.sleeps(r)
		}
		late := func(t *testing.T) (s *shop, r *running, customer, first string) {
			s, r = opensAt(t, 1, march)
			customer, first = s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			s.paysWith(customer, stripetest.Refused)
			s.at(inApril(2, 12))
			return s, r, customer, first
		}
		t.Run(fmt.Sprint("the paid one ends, by news ", news), func(t *testing.T) {
			t.Parallel()
			s, r, customer, first := late(t)
			second := s.buysAgain(0, customer, "big")
			s.cancels(second)
			look(s, r)
			s.is("PAY-R14 it has", s.gets(0), onBig)
			s.is("PAY-AC32 the one that is paid is", s.status(second), "active")
			s.is("PAY-AC32 the one that is late is", s.status(first), "canceled")
			s.is("PAY-AC32 of each payment there came back", s.back(customer), "0 0")
		})
		t.Run(fmt.Sprint("a third one goes on, by news ", news), func(t *testing.T) {
			t.Parallel()
			s, r, customer, first := late(t)
			second := s.buysAgain(0, customer, "small") // 694 hours of April's 720 for 1060
			s.cancels(second)
			s.at(inApril(20, 12))
			third := s.buysAgain(0, customer, "small")
			look(s, r)
			s.is("PAY-AC32 the one that goes on is", s.status(third), "active")
			s.is("PAY-AC32 the first and the second are", s.status(first)+" and "+s.status(second), "canceled and canceled")
			// From the 20th on both the second and the third are paid: 262 of the 694 hours.
			s.is("PAY-AC32 of each payment there came back", s.back(customer), "0 401 0")
		})
	}
}

// backByHand is what somebody at Stripe gives back of the last payment of a customer.
func (s *shop) backByHand(customer string, cents int) {
	s.t.Helper()
	all, _ := s.stripe.Does("GET", "charges", "customer", customer)["data"].([]any)
	s.stripe.Does("POST", "refunds", "charge", fmt.Sprint(all[0].(map[string]any)["id"]), "amount", fmt.Sprint(cents))
}

// TestOnlyWhatTheOtherOneKeepsWasPaidTwice: the first one is paid for April, the other one from the
// 10th on, and it is seen on the 20th. Of the 1100 for 30 days there go back those that the other
// one paid for and keeps, and those after the first one is ended.
func TestOnlyWhatTheOtherOneKeepsWasPaidTwice(t *testing.T) { // PAY-AC32, design E6, E28, E32, second review S2
	t.Parallel()
	paidTwice := func(t *testing.T, card stripetest.Card) (s *shop, r *running, customer string) {
		s, r, customer, first := inTheMonth(t, "small")
		s.cancels(first)
		s.at(inApril(10, 10))
		page := s.page(0, customer, "small")
		s.must(s.stripe.Pays(page.URL, card))
		return s, r, customer
	}
	for what, tc := range map[string]struct {
		card stripetest.Card
		hand int // cents that came back of the other one's 770
		back string
		bank string // what became of its dispute since
	}{
		"it keeps all":           {stripetest.Good, 0, "0 770 0", ""},        // 21 days
		"it is disputed":         {stripetest.Disputed, 0, "0 404 0", ""},    // the 11 days from the 20th on
		"it was paid back":       {stripetest.Good, 770, "0 404 770", ""},    // the same
		"a part of it came back": {stripetest.Good, 550, "0 624 550", ""},    // the 6 days that it keeps, and those 11
		"its dispute was won":    {stripetest.Disputed, 0, "0 770 0", "won"}, // it keeps all
		"a warning was closed":   {stripetest.Disputed, 0, "0 770 0", "warning_closed"},
		"its dispute was lost":   {stripetest.Disputed, 0, "0 404 0", "lost"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r, customer := paidTwice(t, tc.card)
			if tc.hand > 0 {
				s.backByHand(customer, tc.hand)
			}
			if tc.bank != "" {
				s.stripe.Decides(customer, tc.bank)
			}
			s.at(inApril(20, 10))
			s.hears(r)
			for range 2 {
				r.catchesUp()
			}
			s.is("PAY-AC32 of each payment there came back", s.back(customer), tc.back)
		})
	}
	for _, starts := range []bool{false, true} {
		t.Run(fmt.Sprint("its money comes back between two tries, started again ", starts), func(t *testing.T) {
			t.Parallel()
			s, r, customer := paidTwice(t, stripetest.Good)
			s.at(inApril(20, 10))
			s.hears(r)
			mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
			r.catchesUp() // the first one is ended, and how much goes back is known
			mended()
			s.backByHand(customer, 770)
			if starts {
				r.stops()
				r = s.opens()
			}
			for range 2 {
				r.catchesUp()
			}
			s.is("PAY-AC32 of each payment there came back", s.back(customer), "0 770 770")
		})
	}
}

// TestOfThreeAtOnceItIsAllTheSameWhoseCustomerPays: one customer has all three, or each its own.
// The first is paid for April (1100 for 30 days), the second from the 10th on (770 for 21) and the
// third from the 20th on, when it is seen. So of the first 21 days come back, and of the second 11.
func TestOfThreeAtOnceItIsAllTheSameWhoseCustomerPays(t *testing.T) { // PAY-AC32, design E6, third review I4
	t.Parallel()
	for _, customers := range []int{1, 3} {
		three := func(t *testing.T) (s *shop, r *running, all []string) {
			s, r, a, first := inTheMonth(t, "small")
			all = []string{a}
			next := func(before string) (subscription string) {
				s.cancels(before)
				if customers == 1 {
					return s.buysAgain(0, a, "small")
				}
				customer, subscription := s.buys(0, "small")
				all = append(all, customer)
				return subscription
			}
			s.at(inApril(10, 10))
			second := next(first)
			s.at(inApril(20, 10))
			next(second)
			return s, r, all
		}
		back := func(s *shop, all []string) string {
			var out []string
			for _, customer := range all {
				out = append(out, s.back(customer))
			}
			return strings.Join(out, " ")
		}
		const want = "0 770 404 0"
		for _, news := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d customers, by news %v", customers, news), func(t *testing.T) {
				t.Parallel()
				s, r, all := three(t)
				if news {
					s.hears(r)
				} else {
					s.unheard()
				}
				for range 2 {
					r.catchesUp()
					s.sleeps(r)
				}
				s.is("PAY-AC32 of each payment there came back", back(s, all), want)
			})
		}
		t.Run(fmt.Sprintf("%d customers, noted before the first is ended", customers), func(t *testing.T) {
			t.Parallel()
			s, r, all := three(t)
			s.hears(r)
			ends, letGo := s.stripe.Holds("DELETE /v1/subscriptions/*")
			defer letGo()
			turn := make(chan struct{})
			go func() { defer close(turn); r.LookAtStripe(context.Background()) }()
			support.Within(t, support.Hangs, ends, "the first of them to be ended")
			noted, err := s.reading().Seconds()
			s.must(err)
			if len(noted) != 2 {
				t.Errorf("PAY-AC32 as the first of them is ended %d are noted, want both", len(noted))
			}
			letGo()
			support.Within(t, support.Hangs, turn, "the end of the turn")
			r.settled()
			s.is("PAY-AC32 of each payment there came back", back(s, all), want)
		})
		t.Run(fmt.Sprintf("%d customers, nothing can be given back before the next start", customers), func(t *testing.T) {
			t.Parallel()
			s, r, all := three(t)
			s.hears(r)
			mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
			r.catchesUp()
			r.stops()
			mended()
			r = s.opens()
			for range 2 {
				r.catchesUp()
				s.sleeps(r)
			}
			s.is("PAY-AC32 after the next start, of each payment there came back", back(s, all), want)
		})
	}
}

// TestTheEmailOfASecondOneSaysWhatHolds: which of them stands is no matter of which came first
// alone, and what came back is not always for days that both were paid for.
func TestTheEmailOfASecondOneSaysWhatHolds(t *testing.T) { // PAY-AC32, design E6, third review M4
	t.Parallel()
	says := func(t *testing.T, s *shop, sum string, never ...string) {
		t.Helper()
		last := s.hasWritten("with a second subscription", 1)
		s.names("about a second one", last, sum, s.ids[0])
		for _, one := range never {
			if strings.Contains(last, one) {
				t.Errorf("PAY-AC32 the email says %q, which doesn't hold here:\n%s", one, last)
			}
		}
	}
	t.Run("the earlier one was late, and nothing comes back", func(t *testing.T) {
		t.Parallel()
		s, r := opensAt(t, 1, march)
		customer, first := s.buys(0, "small")
		s.hears(r)
		r.catchesUp()
		s.paysWith(customer, stripetest.Refused)
		s.at(inApril(2, 12))
		s.cancels(s.buysAgain(0, customer, "big"))
		s.hears(r)
		r.catchesUp()
		s.is("PAY-AC32 the earlier one is", s.status(first), "canceled")
		says(t, s, "nothing was paid twice", "the earlier one", "are given back")
	})
	t.Run("the other one is disputed, and the days after the end come back", func(t *testing.T) {
		t.Parallel()
		s, r, customer, first := inTheMonth(t, "small")
		s.cancels(first)
		s.at(inApril(10, 10))
		s.must(s.stripe.Pays(s.page(0, customer, "small").URL, stripetest.Disputed))
		s.at(inApril(20, 10))
		s.hears(r)
		r.catchesUp()
		says(t, s, "4.04 USD", "both were paid for")
	})
}

// TestWhatIsOwedOfAPaymentWhoseDisputeWasWonIsGivenBack: it is the first one's own payment that was
// disputed. Once that is won its days are paid twice as any others are.
func TestWhatIsOwedOfAPaymentWhoseDisputeWasWonIsGivenBack(t *testing.T) { // PAY-AC32, design E6, E32
	t.Parallel()
	for status, back := range map[string]string{"won": "404 0", "lost": "0 0"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, inApril(10, 10))
			customer := fmt.Sprint(s.stripe.Does("POST", "customers", "email", "zz@people.example")["id"])
			page := s.page(0, customer, "small") // 21 days, 770
			s.must(s.stripe.Pays(page.URL, stripetest.Disputed))
			first := fmt.Sprint(s.stripe.Does("GET", "checkout/sessions/"+page.ID)["subscription"])
			s.stripe.Decides(customer, status)
			s.hears(r)
			r.catchesUp()
			if status == "won" {
				s.cancels(first)
			} else { // all of the running month went back for good, which ends the plan
				s.is("PAY-AC29 with the dispute lost the first one is", s.status(first), "canceled")
			}
			s.at(inApril(20, 10))
			s.buysAgain(0, customer, "small") // 11 days
			s.hears(r)
			for range 2 {
				r.catchesUp()
			}
			s.is("PAY-AC32 the first one is", s.status(first), "canceled")
			s.is("PAY-AC32 of each payment there came back", s.back(customer), back)
		})
	}
}
