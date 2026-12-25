package hosted_test

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the second look at T27 found of a payment that is missing (phase 3): which card it was, an
// inquiry of a bank, the changes of a month that went back, and what Stripe refuses while no email
// goes out. What is expected was decided on
// 2026-12-25, with what the real Stripe answers in planning/research/phase-3-stripe.md. The driver
// is in failed_test.go, failed_card_test.go and paid_back_test.go.

// notYetSeen is a month that this card didn't pay, a few minutes ago, of which the program knows
// nothing: its news is lost, or still on its way. With "" there was no card at all.
func notYetSeen(t *testing.T, with stripetest.Card) (s *shop, r *running, customer, subscription string) {
	t.Helper()
	s, r = opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	customer, subscription = s.buys(0, "small", "mail")
	if with == "" {
		s.stripe.Removes(customer)
	} else {
		s.paysWith(customer, with)
	}
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(5 * time.Minute))
	return s, r, customer, subscription
}

// TestTheCardThatFailedIsTheOneOfThePayment, and not the one that is there when we first look: that
// one was never asked, so it is tried at once, and nobody reads that the bank said no to it.
func TestTheCardThatFailedIsTheOneOfThePayment(t *testing.T) { // PAY-AC26, PAY-AC28, PAY-R14, design E11, T27 H6
	t.Parallel()
	for failed, before := range map[stripetest.Card]string{stripetest.Refused: "4242, 0341 no", "": "4242"} {
		for _, told := range []bool{true, false} {
			t.Run(fmt.Sprintf("the first was %q, told %v", failed, told), func(t *testing.T) {
				t.Parallel()
				s, r, customer, subscription := notYetSeen(t, failed)
				s.paysWith(customer, stripetest.Slow)
				s.is("before anybody looks the cards were", s.cards(customer), before)
				s.finds(r, told)
				s.is("PAY-AC28 the cards were", s.cards(customer), before+", 7726")
				s.stillHas("PAY-AC28 with a card from before the first look", subscription)
				for _, one := range s.letters {
					if says := bare(one.Intro); strings.Contains(says, "7726") {
						t.Errorf("T27 H6 the owners read of a card that the bank never refused: %q", says)
					}
				}
			})
		}
	}
	t.Run("refused too", func(t *testing.T) {
		t.Parallel()
		s, r, customer, _ := notYetSeen(t, stripetest.Refused)
		s.paysWith(customer, stripetest.Poor)
		s.finds(r, true)
		s.is("PAY-R14 the cards were", s.cards(customer), "4242, 0341 no, 9995 no")
		s.goesOnTo(r, firstTry.Add(6*day))
		s.is("PAY-R14 until the seventh day the cards were", s.cards(customer), "4242, 0341 no, 9995 no")
	})
	t.Run("not tried yet, since Stripe takes none", func(t *testing.T) {
		t.Parallel()
		s, r, customer, _ := notYetSeen(t, stripetest.Refused)
		s.paysWith(customer, stripetest.Slow)
		mended := s.stripe.Breaks("POST /v1/invoices/*/pay", stripetest.Away)
		s.finds(r, true)
		mended()
		if len(s.letters) != 1 || !strings.HasPrefix(bare(s.letters[0].Intro), "The bank said no to Visa ending in 0341.") {
			t.Errorf("T27 H6 the owners read %d emails, want one that names the card of the payment: %+v", len(s.letters), s.letters)
		}
	})
}

// TestAnInquiryChangesNothing: no email, no two weeks, and all goes on, whatever becomes of it. One
// that becomes a dispute has its two weeks from then.
func TestAnInquiryChangesNothing(t *testing.T) { // PAY-R13, PAY-D10, design E32, T27 H7
	t.Parallel()
	inquiry := func(t *testing.T, status string) (*shop, *running, string, string) {
		s, r, customer, subscription := notYetSeen(t, stripetest.Disputed)
		s.stripe.Decides(customer, status)
		s.hears(r)
		r.minute()
		s.stillHas("T27 H7 with "+status, subscription)
		return s, r, customer, subscription
	}
	for _, status := range []string{"warning_needs_response", "warning_under_review", "warning_closed"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := inquiry(t, status)
			s.leapsTo(r, twoWeeks.Add(2*day))
			s.stillHas("T27 H7 after two weeks of "+status, subscription)
			s.toldOwners("PAY-R13 of an inquiry")
			s.is("PAY-R14 the money is", s.money(customer), "2 taken, 0 back")
		})
	}
	t.Run("it becomes a dispute", func(t *testing.T) {
		t.Parallel()
		s, r, customer, subscription := inquiry(t, "warning_needs_response")
		since := firstTry.Add(5 * day)
		s.leapsTo(r, since)
		s.stripe.Decides(customer, "needs_response")
		s.at(since.Add(time.Hour))
		s.hears(r)
		r.minute()
		if is := s.standing(0); is.State != pay.Late || !is.Disputed || !is.Failed.Equal(since) {
			t.Errorf("T27 H7 it stands as %v, disputed %v, missing since %v; want disputed since %v", is.State, is.Disputed, is.Failed, since)
		}
		if told := s.toOwners(); len(told) != 1 {
			t.Errorf("PAY-R13 the owners were told %q, want once", told)
		}
		s.leapsTo(r, since.Add(14*day-time.Minute))
		s.is("PAY-D10 a minute before its two weeks are over it has", s.gets(0), hadAll)
		s.leapsTo(r, since.Add(14*day+time.Minute))
		s.isOver(r, "PAY-D10 with its two weeks over", customer, subscription)
	})
}

// monthAndChanges is somebody who paid for a month and then for two changes of it, of which the
// second is paid back in part, and the month in full.
func monthAndChanges(t *testing.T) ready {
	t.Helper()
	x := paying(t, march.Add(day), stripetest.Good, "small")
	x.changesTo(x.subscription, "small", "mail")
	x.hears(x.r)
	x.r.minute()
	x.at(march.Add(5 * day))
	x.changesTo(x.subscription, "big", "mail")
	x.hears(x.r)
	x.r.minute()
	x.paysBack(x.customer, 0, 100)
	x.paysBack(x.customer, 2, 0)
	return x
}

// TestAChangeOfAMonthThatWentBackGoesBackToo, all that is left of it and once: nobody pays for a
// change of a plan that they no longer have. What was paid for earlier months stays.
func TestAChangeOfAMonthThatWentBackGoesBackToo(t *testing.T) { // PAY-AC29, PAY-R13, PAY-R14, T27 H11
	t.Parallel()
	t.Run("two of them", func(t *testing.T) {
		t.Parallel()
		x := monthAndChanges(t)
		x.hears(x.r)
		x.r.minute()
		x.is("PAY-AC29 it has", x.gets(0), onStart)
		x.is("PAY-AC29 at Stripe it is", x.status(x.subscription), "canceled")
		x.is("T27 H11 kept is", fmt.Sprint(x.kept(x.customer)), "0")
		x.is("T27 H11 went back once is", x.back(x.customer), strings.Join(texts(x.sums(x.customer)), " "))
		x.sleeps(x.r)
		x.is("T27 H11 after a night went back is", x.back(x.customer), strings.Join(texts(x.sums(x.customer)), " "))
	})
	t.Run("not those of the month before", func(t *testing.T) {
		t.Parallel()
		x := paying(t, march.Add(day), stripetest.Good, "small")
		x.changesTo(x.subscription, "big")
		x.hears(x.r)
		x.r.minute()
		x.leapsTo(x.r, april)
		x.changesTo(x.subscription, "big", "mail")
		x.hears(x.r)
		x.r.minute()
		all := x.sums(x.customer)
		x.paysBack(x.customer, 1, 0)
		x.hears(x.r)
		x.r.minute()
		x.isOver(x.r, "PAY-AC29", x.customer, x.subscription)
		x.is("T27 H11 went back is", x.back(x.customer), fmt.Sprintf("0 0 %d %d", all[2], all[3]))
	})
	t.Run("stopped at each step", func(t *testing.T) {
		t.Parallel()
		atEachStop(t, func(t *testing.T) ready {
			x := monthAndChanges(t)
			x.hears(x.r)
			return x
		}, func(t *testing.T, stopped string, _ *running, x ready) {
			x.is("PAY-AC29 "+stopped+" it has", x.gets(0), onStart)
			x.is("T27 H11 "+stopped+" went back is", x.back(x.customer), strings.Join(texts(x.sums(x.customer)), " "))
		})
	})
	t.Run("Stripe is away, and then not", func(t *testing.T) {
		t.Parallel()
		x := monthAndChanges(t)
		mended := x.stripe.Breaks("POST /v1/refunds", stripetest.Away)
		x.hears(x.r)
		x.r.minute()
		x.is("PAY-AC29 meanwhile it has", x.gets(0), onStart)
		mended()
		x.at(x.now().Add(time.Hour))
		x.r.minute()
		x.sleeps(x.r)
		x.is("T27 H11 once it is back went back is", x.back(x.customer), strings.Join(texts(x.sums(x.customer)), " "))
	})
	t.Run("Stripe refuses it for good", func(t *testing.T) {
		t.Parallel()
		x := monthAndChanges(t)
		x.hasWritten("before it whoever runs the service", 0)
		x.stripe.Breaks("POST /v1/refunds", stripetest.Refuses)
		x.hears(x.r)
		x.r.minute()
		x.sleeps(x.r)
		x.toRunnerOnce("T27 H11")
		since := len(x.stripe.Asked())
		x.r.minute()
		x.sleeps(x.r)
		if n := x.askedTo(since, http.MethodPost, "/refunds"); n != 0 {
			t.Errorf("F4 what Stripe refuses is asked %d times more", n)
		}
		x.toRunnerOnce("T27 H11 after another night")
	})
}

// ofStripe is an id of something at Stripe: of a card, a customer, an invoice, a payment.
var ofStripe = regexp.MustCompile(`\b(pm|cus|sub|in|pi|ch|cs|si|price|prod)_[0-9A-Za-z]{6,}`)

// TestAnotherCardIsAnotherWayOfPaying of Stripe's, whatever it looks like: a second Link has no
// digits, and a new card can end in the same four. Each is tried once.
func TestAnotherCardIsAnotherWayOfPaying(t *testing.T) { // PAY-AC28, PAY-R12, PAY-R14, T27 H9
	t.Parallel()
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprintf("another Link, told %v", told), func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.PoorLink)
			for n, with := range []stripetest.Card{stripetest.PoorLink, stripetest.ByLink} {
				s.goesOnTo(r, firstTry.Add(time.Duration(n+1)*day))
				s.paysWith(customer, with)
				s.finds(r, told)
			}
			s.is("PAY-AC28 the ways to pay were", s.cards(customer), "4242, <nil> no, <nil> no, <nil>")
			s.stillHas("PAY-AC28 with another Link", subscription)
		})
		t.Run(fmt.Sprintf("a card that ends in the same four, told %v", told), func(t *testing.T) {
			t.Parallel()
			s, r, customer, _ := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(2*day))
			s.paysWith(customer, stripetest.Refused)
			s.finds(r, told)
			s.is("PAY-R14 the cards were", s.cards(customer), "4242, 0341 no, 0341 no")
			s.goesOnTo(r, firstTry.Add(6*day))
			s.is("PAY-R14 each of them once, until the seventh day:", s.cards(customer), "4242, 0341 no, 0341 no")
			s.goesOnTo(r, firstTry.Add(9*day))
			s.is("PAY-R12 after the seventh day the cards were", s.cards(customer), "4242, 0341 no, 0341 no, 0341 no")
		})
	}
}

// TestTheLogOfAnotherCardHasNoIdOfStripe, where it is tried, refused, and not taken at all.
func TestTheLogOfAnotherCardHasNoIdOfStripe(t *testing.T) { // PAY-R16, T27 H9
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r, customer, subscription := owing(t, 1, stripetest.Refused)
	for _, id := range []string{customer, subscription} {
		if ofStripe.FindString("tried: "+id) != id {
			t.Fatalf("an id such as %q isn't seen, so this tests nothing", id)
		}
	}
	said := ownprocess.Logged(func() {
		s.goesOnTo(r, firstTry.Add(2*day))
		s.paysWith(customer, stripetest.Poor)
		s.finds(r, true)
		s.stripe.Breaks(theTry, stripetest.Refuses)
		s.paysWith(customer, stripetest.PoorLink)
		s.finds(r, true)
	})
	if !strings.Contains(said, s.ids[0]) {
		t.Fatalf("the log has no line of it, so this tests nothing: %q", said)
	}
	if ids := ofStripe.FindAllString(said, -1); len(ids) != 0 {
		t.Errorf("T27 H9 the log has %q in it: %s", ids, said)
	}
}

// TestARefusalForGoodIsNotedBeforeItsEmail: while the mail server is away nothing is asked of Stripe
// again, not at night and not after a start, and the email goes out once it is back.
func TestARefusalForGoodIsNotedBeforeItsEmail(t *testing.T) { // PAY-R16, PAY-R14, T27 H10
	t.Parallel()
	for what, tc := range map[string]struct {
		refuses, method, ends string
		makes                 func(t *testing.T) ready
	}{
		"to end it, with the month paid back": {"DELETE /v1/subscriptions/*", http.MethodDelete, "", func(t *testing.T) ready {
			x := paying(t, march.Add(day), stripetest.Good, "small", "mail")
			x.paysBack(x.customer, 0, 0)
			x.hears(x.r)
			return x
		}},
		"to give a change of it back": {backTo, http.MethodPost, "/refunds", func(t *testing.T) ready {
			x := monthAndChanges(t)
			x.hears(x.r)
			return x
		}},
		"to give back what came late": {backTo, http.MethodPost, "/refunds", disputedOverTheFirst},
		"to close it": {"POST /v1/invoices/*/void", http.MethodPost, "/void", func(t *testing.T) ready {
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, twoWeeks.Add(-time.Minute))
			s.at(twoWeeks.Add(time.Minute))
			return ready{nil, s, r, customer, subscription}
		}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			x := tc.makes(t)
			x.stripe.Breaks(tc.refuses, stripetest.Refuses)
			x.answers(func(string) error { return errors.New("the mail server is away") })
			since := len(x.stripe.Asked())
			x.r.minute()
			x.r.minute()
			if n := x.askedTo(since, tc.method, tc.ends); n == 0 {
				t.Fatal("PAY-R14 it was never asked for, so this tests nothing")
			}
			since = len(x.stripe.Asked())
			for range 5 {
				x.at(x.now().Add(time.Minute))
				x.r.minute()
			}
			if n := len(x.stripe.Asked()) - since; n != 0 {
				t.Errorf("T27 H10 in five minutes with only an email to send Stripe is asked %d times", n)
			}
			x.sleeps(x.r)
			x.r.stops()
			x.r = x.opens()
			x.r.catchesUp()
			if n := x.askedTo(since, tc.method, tc.ends); n != 0 {
				t.Errorf("T27 H10 after a night and a start it is asked for %d times more", n)
			}
			x.hasWritten("T27 H10 with the mail server away whoever runs the service", 0)

			x.answers(nil)
			x.at(x.now().Add(time.Hour))
			x.r.minute()
			x.sleeps(x.r)
			x.toRunnerOnce("T27 H10 with the mail server back")
			if n := x.askedTo(since, tc.method, tc.ends); n != 0 {
				t.Errorf("T27 H10 with the mail server back it is asked for %d times more", n)
			}
		})
	}
}

func texts(all []int) (out []string) {
	for _, one := range all {
		out = append(out, fmt.Sprint(one))
	}
	return out
}
