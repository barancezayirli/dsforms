package hosted_test

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A step about a payment that is missing, which Stripe refuses for good (T27 of phase 3): nothing
// that comes after it waits for it. Stripe that is away puts all off, and nothing else does. The
// driver is in failed_test.go and paid_back_test.go. What is expected comes from
// planning/specs/payments.md (PAY-R12 to PAY-R14, PAY-R16, PAY-AC26 to PAY-AC29), the design's E11,
// E22 and E32, and what was decided for T27. Every name and price is made up.

const (
	theTry   = "POST /v1/invoices/*/pay"
	theirOwn = "POST /v1/invoices/*" // Stripe's own tries are switched off with it
	backTo   = "POST /v1/refunds"
)

// askedTo is how often something was asked of Stripe since then, as "POST /v1/invoices/*/pay".
func (s *shop) askedTo(since int, method, ends string) (n int) {
	s.t.Helper()
	for _, one := range s.stripe.Asked()[since:] {
		if one.Method == method && strings.HasSuffix(one.Path, ends) {
			n++
		}
	}
	return n
}

// lastsTwoWeeks goes on to the end, which comes on its minute and once, and nobody is written to
// but at first.
func (s *shop) lastsTwoWeeks(r *running, what, customer, subscription string) {
	s.t.Helper()
	s.goesOnTo(r, twoWeeks.Add(-time.Minute))
	s.is(what+", a minute before the end it has", s.gets(0), hadAll)
	since := len(s.stripe.Asked())
	s.goesOnTo(r, twoWeeks.Add(time.Minute))
	s.isOver(r, what, customer, subscription)
	if n := s.askedTo(since, http.MethodDelete, subscription); n != 1 {
		s.t.Errorf("%s, it was ended %d times", what, n)
	}
	s.toldOwners(what, toEach(didNotGo, "zz-ada")...)
	s.is(what+" the money is", s.money(customer), "1 taken, 0 back")
}

// TestWithoutACardNothingIsTried, and the days go on: it was removed after the bank had said no,
// before the seventh day or after it.
func TestWithoutACardNothingIsTried(t *testing.T) { // PAY-AC27, PAY-R12, design E11
	t.Parallel()
	for when, tc := range map[string]struct {
		after time.Duration
		cards string
		named bool // the look comes while Stripe still names the card
	}{"a day later": {day, "4242, 0341 no", false}, "after the seventh day": {9 * day, "4242, 0341 no, 0341 no", false},
		"while it is still named": {day, "4242, 0341 no", true}} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(tc.after))
			since := len(s.stripe.Asked())
			if tc.named {
				s.stripe.Detaches(customer)
				s.finds(r, false)
			}
			s.stripe.Removes(customer)
			s.finds(r, true)
			s.lastsTwoWeeks(r, "PAY-AC27 without a card", customer, subscription)
			if n := s.askedTo(since, http.MethodPost, "/pay"); n != 0 {
				t.Errorf("PAY-R12 without a card Stripe was asked for the money %d times", n)
			}
			s.is("design E11 the cards were", s.cards(customer), tc.cards)
		})
	}

	// With one again it is paid.
	s, r, customer, subscription := owing(t, 1, stripetest.Refused)
	s.goesOnTo(r, firstTry.Add(2*day))
	s.stripe.Removes(customer)
	s.finds(r, true)
	s.goesOnTo(r, firstTry.Add(9*day))
	s.paysWith(customer, stripetest.Slow)
	s.finds(r, true)
	s.stillHas("PAY-AC28 with a card again", subscription)
}

// TestAMonthThatFindsNoCard is one that failed: the owners are told, and the two weeks begin.
func TestAMonthThatFindsNoCard(t *testing.T) { // PAY-AC26, PAY-AC27, PAY-R12, design E11
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	customer, subscription := s.buys(0, "small", "mail")
	s.hears(r)
	r.minute()
	s.stripe.Removes(customer)
	s.finds(r, true)
	s.stillHas("PAY-AC24 without a card, before the month is due,", subscription)
	since := len(s.stripe.Asked())
	s.at(firstTry.Add(5 * time.Minute))
	s.finds(r, true)
	s.lastsTwoWeeks(r, "PAY-AC27 with a month that found no card", customer, subscription)
	if n := s.askedTo(since, http.MethodPost, "/pay"); n != 0 {
		t.Errorf("PAY-R12 without a card Stripe was asked for the money %d times", n)
	}
}

// TestATryThatStripeRefusesIsOneThatWasMade: the request itself, not the card. It isn't made again
// with the same card and invoice, and the end comes on its day.
func TestATryThatStripeRefusesIsOneThatWasMade(t *testing.T) { // PAY-AC27, PAY-R12, PAY-R14, design E11
	t.Parallel()
	t.Run("on the seventh day", func(t *testing.T) {
		t.Parallel()
		s, r, customer, subscription := owing(t, 1, stripetest.Refused)
		s.stripe.Breaks(theTry, stripetest.Refuses)
		since := len(s.stripe.Asked())
		s.lastsTwoWeeks(r, "PAY-AC27 with the try refused", customer, subscription)
		if n := s.askedTo(since, http.MethodPost, "/pay"); n != 1 {
			t.Errorf("PAY-R14 it was tried %d times, want once", n)
		}
	})
	t.Run("in the last hours, with another card", func(t *testing.T) {
		t.Parallel()
		s, r, customer, subscription := owing(t, 1, stripetest.Refused)
		s.goesOnTo(r, twoWeeks.Add(-3*time.Hour))
		s.paysWith(customer, stripetest.Slow)
		s.unheard()
		s.stripe.Breaks(theTry, stripetest.Refuses)
		since := len(s.stripe.Asked())
		s.at(twoWeeks.Add(time.Minute))
		r.minute()
		s.isOver(r, "PAY-AC27 in the same look", customer, subscription)
		if n := s.askedTo(since, http.MethodPost, "/pay"); n != 1 {
			t.Errorf("PAY-R14 it was tried %d times, want once", n)
		}
	})
	t.Run("and the last one is paid", func(t *testing.T) {
		t.Parallel()
		s, r, customer, subscription := owing(t, 1, stripetest.Refused)
		mended := s.stripe.Breaks(theTry, stripetest.Refuses)
		s.goesOnTo(r, twoWeeks.Add(-3*time.Hour))
		mended()
		s.paysWith(customer, stripetest.Slow)
		s.unheard()
		s.at(twoWeeks.Add(time.Minute))
		r.minute()
		s.stillHas("PAY-AC28 paid by the last try", subscription)
		s.is("PAY-R14 the cards were", s.cards(customer), "4242, 0341 no, 7726")
	})
}

// TestTheLogOfARefusedTry has one line of it, with the organization and nothing of Stripe's.
func TestTheLogOfARefusedTry(t *testing.T) { // PAY-R16
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r, customer, subscription := owing(t, 1, stripetest.Refused)
	s.goesOnTo(r, firstTry.Add(6*day))
	s.stripe.Breaks(theTry, stripetest.Refuses)
	said := ownprocess.Logged(func() { s.goesOnTo(r, firstTry.Add(10*day)) })
	if n := strings.Count(said, s.ids[0]); n != 1 {
		t.Errorf("PAY-R16 the organization is named %d times, want one line of it: %q", n, said)
	}
	for _, word := range []string{"@", "zz-name", customer, subscription, "in_0", "0341", "as it was asked"} {
		if strings.Contains(said, word) {
			t.Errorf("PAY-R16 the log has %q in it: %s", word, said)
		}
	}
}

// TestAwayFromTheThirteenthDayToTheSixteenth: the end is Stripe's, so it waits, and nobody is told
// of one. It comes with the first look that is answered, and nothing is paid for the days between.
func TestAwayFromTheThirteenthDayToTheSixteenth(t *testing.T) { // PAY-AC27, PAY-R16, design E22
	t.Parallel()
	for what, match := range map[string]string{"all of it": "* *", "the try alone": theTry} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(13*day))
			if match == theTry { // so that there is one to make
				s.paysWith(customer, stripetest.Poor)
			}
			mended := s.stripe.Breaks(match, stripetest.Away)
			for _, n := range []int{14, 15, 16} {
				s.goesOnTo(r, firstTry.Add(time.Duration(n)*day+time.Hour))
				s.is(fmt.Sprintf("PAY-R16 on day %d, with Stripe away, it has", n), s.gets(0), hadAll)
				s.is(fmt.Sprintf("PAY-R16 on day %d at Stripe it is", n), s.status(subscription), "past_due")
			}
			mended()
			s.at(s.now().Add(time.Hour))
			s.hears(r)
			r.minute()
			s.isOver(r, "PAY-AC27 with Stripe back", customer, subscription)
			s.is("PAY-R14 the money is", s.money(customer), "1 taken, 0 back")
			s.toldOwners("PAY-AC26 all the while", toEach(didNotGo, "zz-ada")...)
		})
	}
}

// ---- the other steps ----

// TestStripesOwnTriesCanNotBeSwitchedOff, ever: ours is made all the same, and the end comes. Also
// where a payment is disputed and the month after it is the one that is open.
func TestStripesOwnTriesCanNotBeSwitchedOff(t *testing.T) { // PAY-AC27, PAY-R12, PAY-D10, design E11, E32
	t.Parallel()
	t.Run("a month that failed", func(t *testing.T) {
		t.Parallel()
		s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
		s.stripe.Breaks(theirOwn, stripetest.Refuses)
		customer, subscription := s.owes(r, stripetest.Refused)
		since := len(s.stripe.Asked())
		s.lastsTwoWeeks(r, "PAY-AC27 with Stripe's own tries going on", customer, subscription)
		if n := s.askedTo(since, http.MethodPost, "/pay"); n != 1 {
			t.Errorf("design E11 it was tried by us %d times, want once", n)
		}
	})
	t.Run("a dispute, and the next month open", func(t *testing.T) {
		t.Parallel()
		x := disputedIn(t, march, stripetest.Refused)
		x.stripe.Breaks(theirOwn, stripetest.Refuses)
		x.leapsTo(x.r, march.Add(14*day-time.Minute))
		x.is("PAY-D10 a minute before the end it has", x.gets(0), hadAll)
		x.leapsTo(x.r, march.Add(14*day+time.Minute))
		x.isOver(x.r, "PAY-D10 with the two weeks over", x.customer, x.subscription)
	})
}

// toRunnerOnce fails unless whoever runs the service was told once, so that they do it by hand.
func (s *shop) toRunnerOnce(what string) {
	s.t.Helper()
	if all := s.written(); len(all) != 1 {
		s.t.Errorf("PAY-R16 %s whoever runs the service has %d emails, want 1: %q", what, len(all), all)
	} else if !strings.Contains(all[0], s.ids[0]) {
		s.t.Errorf("PAY-R16 %s whoever runs the service isn't told of which organization: %q", what, all[0])
	} else if !regexp.MustCompile(`(?i)by hand|refuse|could not|couldn't`).MatchString(all[0]) {
		s.t.Errorf("PAY-R16 %s whoever runs the service isn't told that Stripe didn't do it: %q", what, all[0])
	}
}

// TestAMonthFailsAndWhatIsOwedCanNotBeGivenBack: a second subscription was ended in January, and
// Stripe refuses to give back what was paid for it. In February the month fails, and that runs as
// it does for anybody.
func TestAMonthFailsAndWhatIsOwedCanNotBeGivenBack(t *testing.T) { // PAY-AC26, PAY-AC27, PAY-R16, design E6
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	customer, subscription := s.buys(0, "small", "mail")
	s.hears(r)
	r.minute()
	s.stripe.Breaks(backTo, stripetest.Refuses)
	s.at(s.now().Add(time.Hour))
	s.buysAgain(0, customer, "small")
	s.hears(r)
	r.minute()
	s.is("design E6 it has", s.gets(0), hadAll)
	s.paysWith(customer, stripetest.Refused)
	s.at(firstTry.Add(5 * time.Minute))
	s.hears(r)
	r.minute()
	if told := s.toOwners(); !slices.Contains(told, toEach(didNotGo, "zz-ada")[0]) { // whoever runs the service is among them
		t.Errorf("PAY-AC26 of the month that failed the owner wasn't told: %q", told)
	}
	s.goesOnTo(r, firstTry.Add(8*day))
	s.is("design E11 after the seventh day the cards were", s.cards(customer), "4242, 4242, 0341 no, 0341 no")
	s.goesOnTo(r, twoWeeks.Add(-time.Minute))
	s.is("PAY-AC27 a minute before the end it has", s.gets(0), hadAll)
	s.goesOnTo(r, twoWeeks.Add(time.Minute))
	s.isOver(r, "PAY-AC27 with the two weeks over", customer, subscription)
	s.toRunnerOnce("of what can't be given back")
	s.names("of what can't be given back", s.hasWritten("in all", 1), "paid twice", "second subscription", "not all given back")
}

// TestWhatIsLeftOfAPlanCanNotBeDone: it has ended, and Stripe refuses to give back a month that was
// paid meanwhile, or to close the one that is open. Another plan that they buy is as anybody's, and
// it isn't asked for each minute from then on.
func TestWhatIsLeftOfAPlanCanNotBeDone(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC29, design E28, E32
	t.Parallel()
	for what, tc := range map[string]struct {
		refuses, ends string
		makes         func(t *testing.T) ready
	}{
		"to give it back": {backTo, "/refunds", disputedOverTheFirst},
		"to close it": {"POST /v1/invoices/*/void", "/void", func(t *testing.T) ready {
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
			since := len(x.stripe.Asked())
			x.r.minute()
			x.r.minute()
			x.is("PAY-AC27 with the two weeks over it has", x.gets(0), onStart)
			x.is("PAY-AC27 at Stripe it is", x.status(x.subscription), "canceled")
			if n := x.askedTo(since, http.MethodPost, tc.ends); n == 0 {
				t.Fatal("PAY-R14 it was never asked for, so this tests nothing")
			}
			since = len(x.stripe.Asked())
			for range 5 {
				x.at(x.now().Add(time.Minute))
				x.r.minute()
			}
			if n := x.askedTo(since, http.MethodPost, tc.ends); n > 1 {
				t.Errorf("PAY-R16 in five minutes it was asked for %d times more", n)
			}

			// Another plan, and then a bigger one, which is paid back: so the first is noted for the 1st.
			customer, subscription := x.buys(0, "small")
			x.hears(x.r)
			x.r.minute()
			x.at(x.now().Add(time.Hour))
			x.changesTo(subscription, "big")
			x.hears(x.r)
			x.r.minute()
			x.is("PAY-AC8 with another plan it has", x.gets(0), onBig)
			x.paysBack(customer, 0, 0)
			x.hears(x.r)
			x.r.minute()
			x.is("design E28 with the bigger one paid back it has", x.gets(0), "Small with 40 emails")
			had := x.sums(customer)
			x.leapsTo(x.r, time.Date(x.now().Year(), x.now().Month()+1, 2, 12, 0, 0, 0, time.UTC))
			if more := x.sums(customer)[len(had):]; !slices.Equal(more, []int{1100}) {
				t.Errorf("design E28 for the next month %v was taken, want 1100, for what they have", more)
			}
			x.sleeps(x.r)
			x.toRunnerOnce("of what is left of the plan")
		})
	}
}

// TestEachOfSeveralIsGivenBack, though Stripe refuses one of them for good.
func TestEachOfSeveralIsGivenBack(t *testing.T) { // PAY-R14, PAY-D10, design E32
	t.Parallel()
	x := disputedUntilTheEnd(t)
	x.changesTo(x.subscription, "big", "mail") // one more payment, of the days left of April
	x.hears(x.r)
	x.r.minute()
	x.is("the money is", x.money(x.customer), "3 taken, 0 back")
	x.at(march.Add(14*day + time.Minute))
	x.stripe.Breaks(backTo, stripetest.Refuses)
	since := len(x.stripe.Asked())
	x.r.minute()
	of := map[string]bool{}
	for _, one := range x.stripe.Asked()[since:] {
		if one.Method == http.MethodPost && strings.HasSuffix(one.Path, "/refunds") {
			of[one.Form.Get("payment_intent")] = true
		}
	}
	if len(of) != 2 {
		t.Errorf("PAY-R14 %d payments were to be given back, want both", len(of))
	}
}
