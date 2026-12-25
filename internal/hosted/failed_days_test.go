package hosted_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A payment that is missing (T27 of phase 3), and time that passes over a step of it: nobody was
// there on the seventh day or at the end, the month turned before it was over, or the bank has
// decided for us and nobody told. The driver is in failed_test.go and paid_back_test.go. What is
// expected comes from planning/specs/payments.md (PAY-R12 to PAY-R14, PAY-AC26 to PAY-AC30,
// PAY-D10), the design's E11, E22 and E32, and the epic's T27. Every name and price is made up.

// passes lets time go by with nobody there: the service is off, or Stripe doesn't answer it. What
// Stripe told meanwhile is lost. It gives what runs from then on.
func (s *shop) passes(r *running, off bool, to time.Time) *running {
	s.t.Helper()
	if off {
		r.stops()
		s.at(to)
		s.unheard()
		r = s.opens()
	} else {
		mended := s.stripe.Breaks("* *", stripetest.Away)
		s.leapsTo(r, to)
		mended()
		s.unheard()
	}
	r.minute()
	s.sleeps(r)
	r.minute()
	return r
}

// TestNobodyIsThereForTheDayOfAStep: the first try, the seventh day, and the end with the month
// after it. What was due is done once it can be, once, with the days counted from the first try.
func TestNobodyIsThereForTheDayOfAStep(t *testing.T) { // PAY-AC26, PAY-AC27, PAY-AC30, design E11, E22
	t.Parallel()
	const twice = "4242, 0341 no, 0341 no"
	for name, tc := range map[string]struct {
		from, to time.Time
		over     bool
		cards    string // then
		inTheEnd string
	}{
		"the first try":                {firstTry.Add(-20 * time.Hour), firstTry.Add(20 * time.Hour), false, "4242, 0341 no", twice},
		"the seventh day":              {firstTry.Add(6 * day), firstTry.Add(8*day + 12*time.Hour), false, twice, twice},
		"the end":                      {twoWeeks.Add(-12 * time.Hour), twoWeeks.Add(12 * time.Hour), true, twice, twice},
		"the end and the month's turn": {twoWeeks.Add(-12 * time.Hour), time.Date(2027, time.March, 2, 12, 0, 0, 0, time.UTC), true, twice + ", 0341 no", twice + ", 0341 no"},
	} {
		for _, off := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, the service is off %v", name, off), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
				var customer, subscription string
				if tc.from.Before(firstTry) {
					customer, subscription = s.buys(0, "small", "mail")
					s.paysWith(customer, stripetest.Refused)
					s.hears(r)
					r.minute()
				} else {
					customer, subscription = s.owes(r, stripetest.Refused)
				}
				s.leapsTo(r, tc.from)
				r = s.passes(r, off, tc.to)
				s.is("design E11 the cards were", s.cards(customer), tc.cards)
				if !tc.over {
					s.is("PAY-AC27 before the end it has", s.gets(0), hadAll)
					if is := s.standing(0); !is.Failed.Equal(firstTry) {
						t.Errorf("design E11 a payment is missing since %v, want %v", is.Failed, firstTry)
					}
					s.leapsTo(r, twoWeeks.Add(-time.Minute))
					s.is("PAY-AC27 a minute before the end it has", s.gets(0), hadAll)
					s.leapsTo(r, twoWeeks.Add(time.Minute))
				}
				s.is("design E11 in the end the cards were", s.cards(customer), tc.inTheEnd)
				s.isOver(r, "PAY-AC27 in the end", customer, subscription)
				s.toldOwners("PAY-AC26 all the while", toEach(didNotGo, "zz-ada")...)
			})
		}
	}
}

// TestAServiceThatBeginsAnewEachDay, at noon and for a minute, and is never there at night, so that
// each start does the round that was missed: they are told once, it is tried again once, and it
// ends on its day.
func TestAServiceThatBeginsAnewEachDay(t *testing.T) { // PAY-AC26, PAY-AC27, PAY-AC30, PAY-R14, design E11
	t.Parallel()
	for _, how := range []string{"nothing is paid", "paid on the ninth day", "disputed, and won on the ninth day"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			card, cards := stripetest.Refused, "4242, 0341 no, 0341 no"
			if strings.HasPrefix(how, "disputed") {
				card, cards = stripetest.Disputed, "4242, 0259"
			}
			customer, subscription := s.owes(r, card)
			told := s.toOwners()
			r.stops()
			right := false
			for n := 6; n <= 15; n++ { // before that nothing is due
				s.at(firstTry.Add(time.Duration(n)*day + time.Hour))
				if n == 9 {
					switch how {
					case "paid on the ninth day":
						s.must(s.stripe.Pays(s.invoices(customer, "open")[0], stripetest.Good))
						right, cards = true, cards+", 4242"
					case "disputed, and won on the ninth day":
						s.stripe.Decides(customer, "won")
						right = true
					}
				}
				s.unheard()
				r = s.opens()
				r.minute()
				r.round() // as Start does it, a day after the last one
				want := hadAll
				if n >= 14 && !right {
					want = onStart
				}
				s.is(fmt.Sprintf("PAY-AC27 %s, on day %d it has", how, n), s.gets(0), want)
				if is := s.standing(0); right && !is.Failed.IsZero() {
					t.Errorf("PAY-AC30 %s, on day %d it is missing since %v", how, n, is.Failed)
				}
				r.stops()
			}
			r = s.opens()
			s.is("design E11 the cards were", s.cards(customer), cards)
			if got := s.toOwners(); len(got) != 1 || !slices.Equal(got, told) {
				t.Errorf("PAY-AC26 the owner was told %q, want once", got)
			}
			if right {
				s.stillHas("PAY-AC28 in the end", subscription)
			} else {
				s.isOver(r, "PAY-AC27 in the end", customer, subscription)
			}
		})
	}
}

// TestADisputeThatIsWonPutsAllBack: the plan, its days and the next month, whoever tells it. Its
// owners hear no more of it. From then on its payment counts as any other: a part of it that is
// paid back changes nothing, and all of it ends the plan.
func TestADisputeThatIsWonPutsAllBack(t *testing.T) { // PAY-R13, PAY-AC28 to PAY-AC30, PAY-D10, design E32
	t.Parallel()
	for _, status := range []string{"won", "warning_closed"} {
		for _, news := range []string{"told", "found in the night", "open and decided, both found in the night"} {
			t.Run(status+", "+news, func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
				var customer, subscription string
				if strings.HasPrefix(news, "open") {
					customer, subscription = s.buys(0, "small", "mail")
					s.paysWith(customer, stripetest.Disputed)
					s.hears(r)
					r.minute()
					s.at(firstTry.Add(5 * time.Minute))
					s.unheard()
					s.sleeps(r)
				} else {
					customer, subscription = s.owes(r, stripetest.Disputed)
				}
				told := s.toOwners()
				if is := s.standing(0); len(told) != 1 || !is.Disputed || !is.Failed.Equal(firstTry) {
					t.Fatalf("design E32 the owner was told %q, and it is missing since %v, disputed: %v", told, is.Failed, is.Disputed)
				}
				s.paysWith(customer, stripetest.Good)
				s.leapsTo(r, firstTry.Add(8*day))
				s.unheard()
				s.stripe.Decides(customer, status)
				if news == "told" {
					s.hears(r)
					r.minute()
				} else {
					s.unheard()
					s.sleeps(r)
				}
				s.stillHas("PAY-D10 once it was won", subscription)
				s.leapsTo(r, twoWeeks.Add(time.Minute))
				s.stillHas("PAY-D10 when its two weeks would be over", subscription)

				if status == "won" {
					s.paysBack(customer, 0, 300)
					s.unheard()
					s.sleeps(r)
					s.stillHas("PAY-AC29 with a part of it paid back", subscription)
					s.paysBack(customer, 0, 0)
					s.unheard()
					s.sleeps(r)
					s.isOver(r, "PAY-AC29 with all of it paid back", customer, subscription)
					s.is("PAY-R14 the money is", s.money(customer), "2 taken, 1 back")
				} else {
					s.leapsTo(r, time.Date(2027, time.March, 2, 12, 0, 0, 0, time.UTC))
					s.stillHas("PAY-AC28 in March", subscription)
					s.is("PAY-R14 the money is", s.money(customer), "3 taken, 0 back")
				}
				if got := s.toOwners(); !slices.Equal(got, told) {
					t.Errorf("PAY-AC26 the owner was told %q, want nothing after %q", got, told)
				}
				if status == "warning_closed" { // a later month is disputed too
					s.paysWith(customer, stripetest.Disputed)
					s.leapsTo(r, time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC))
					s.hears(r)
					r.minute()
					if got := s.toOwners(); len(got) != 2 {
						t.Errorf("PAY-AC26 with April disputed the owner was told %q, want once of each", got)
					}
				}
			})
		}
	}
}

// TestADisputeThatIsWonIsNotWrittenAbout: the email of it couldn't go out until then.
func TestADisputeThatIsWonIsNotWrittenAbout(t *testing.T) { // PAY-AC26, PAY-R13, design E32
	t.Parallel()
	for _, told := range []bool{true, false} {
		s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
		x := s.refusing("zz-ada", errors.New("451 later"))
		customer, subscription := s.owes(r, stripetest.Disputed)
		if x.of("zz-ada") == 0 {
			t.Fatal("PAY-AC26 nobody tried to write to Ada, so this tests nothing")
		}
		s.stripe.Decides(customer, "won")
		if told {
			s.hears(r)
		} else {
			s.unheard()
		}
		x.refuse("")
		r.minute()
		s.sleeps(r)
		r.minute()
		s.toldOwners(fmt.Sprintf("PAY-AC26 of a dispute that was won, told %v,", told))
		s.stillHas("PAY-D10 once it was won", subscription)
	}
}

// TestADisputeIsWonWhileStripeIsAway, over the end of its two weeks: nothing is taken before
// Stripe was asked, and then there is nothing to take.
func TestADisputeIsWonWhileStripeIsAway(t *testing.T) { // PAY-AC27, PAY-R16, design E22, E32
	t.Parallel()
	for _, status := range []string{"won", "lost", "under_review"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Disputed)
			s.leapsTo(r, twoWeeks.Add(-20*time.Hour))
			mended := s.stripe.Breaks("* *", stripetest.Away)
			s.stripe.Decides(customer, status)
			s.unheard()
			s.goesOnTo(r, twoWeeks.Add(2*day))
			s.is("PAY-AC27 while Stripe is away it has", s.gets(0), hadAll)
			mended()
			s.goesOnTo(r, twoWeeks.Add(3*day))
			if status == "won" {
				s.stillHas("PAY-D10 won while Stripe was away", subscription)
			} else {
				s.isOver(r, "PAY-D10 "+status+" while Stripe was away", customer, subscription)
			}
			s.is("PAY-R14 the money is", s.money(customer), "2 taken, 0 back")
		})
	}
}

// disputedIn is a shop in which organization 0 paid for the first time at a moment, and that is
// disputed at once. The card for the months after it is another one.
func disputedIn(t *testing.T, at time.Time, next stripetest.Card) ready {
	t.Helper()
	b, s, r := opensBetween(t, at)
	customer, subscription := s.stripe.Bought(s.ids[0], stripetest.Disputed, s.priced("small", "mail")...)
	s.paysWith(customer, next)
	s.hears(r)
	r.minute()
	return ready{b, s, r, customer, subscription}
}

// TestTheTwoWeeksEndOnTheFirst of a month: before Stripe makes the bill of the new one at 10:00
// UTC, between that and its try an hour later, and after it. Nobody pays for a month without it.
func TestTheTwoWeeksEndOnTheFirst(t *testing.T) { // PAY-AC27, PAY-R14, design E11, E22, E32
	t.Parallel()
	for clock, money := range map[time.Duration]string{5 * time.Hour: "1 taken, 0 back", 10*time.Hour + 30*time.Minute: "1 taken, 0 back", 11*time.Hour + 30*time.Minute: "2 taken, 1 back"} {
		t.Run(fmt.Sprint(clock), func(t *testing.T) {
			t.Parallel()
			ends := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC).Add(clock)
			x := disputedIn(t, ends.Add(-14*day), stripetest.Good)
			x.leapsTo(x.r, ends.Add(-time.Minute))
			x.is("PAY-D10 a minute before the end it has", x.gets(0), hadAll)
			x.leapsTo(x.r, ends.Add(time.Minute))
			x.isOver(x.r, "PAY-D10 on the 1st", x.customer, x.subscription)
			x.is("PAY-R14 the money is", x.money(x.customer), money)
		})
	}
}

// TestAMonthFailsWhileTheOneBeforeIsDisputed: once that is won the new one is what is missing,
// with two weeks and an email of its own, and it is tried again on its own seventh day.
func TestAMonthFailsWhileTheOneBeforeIsDisputed(t *testing.T) { // PAY-AC26, PAY-AC27, PAY-D10, design E11, E32
	t.Parallel()
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprint("told ", told), func(t *testing.T) {
			t.Parallel()
			x := disputedIn(t, march, stripetest.Refused)
			first := time.Date(2027, time.April, 1, 11, 0, 0, 0, time.UTC)
			x.leapsTo(x.r, first.Add(day))
			x.stripe.Decides(x.customer, "won")
			if told {
				x.hears(x.r)
				x.r.minute()
			} else {
				x.unheard()
				x.sleeps(x.r)
				x.r.minute()
			}
			if is := x.standing(0); is.Disputed || !is.Failed.Equal(first) {
				t.Errorf("design E32 it is missing since %v, disputed: %v; want since %v, and not", is.Failed, is.Disputed, first)
			}
			x.leapsTo(x.r, march.Add(14*day+time.Hour))
			x.is("PAY-D10 when the two weeks of the dispute would be over it has", x.gets(0), hadAll)
			x.leapsTo(x.r, first.Add(8*day))
			x.is("design E11 after a week the cards were", x.cards(x.customer), "0259, 0341 no, 0341 no")
			x.leapsTo(x.r, first.Add(14*day-time.Minute))
			x.is("PAY-AC27 a minute before the end it has", x.gets(0), hadAll)
			x.leapsTo(x.r, first.Add(14*day+time.Minute))
			x.isOver(x.r, "PAY-AC27 in the end", x.customer, x.subscription)
			of := 0
			for _, one := range x.toOwners() {
				if strings.HasSuffix(one, didNotGo) {
					of++
				}
			}
			if all := x.toOwners(); of != 1 || len(all) != 2 {
				t.Errorf("PAY-AC26 the owner was told %q, want once of the dispute and once of April", all)
			}
		})
	}
}

// TestWhatWasNotedComesWhileItIsDisputed: a smaller plan or an end was chosen for the 1st, and the
// 1st comes before the bank decides. Won or not by then, they have what they chose.
func TestWhatWasNotedComesWhileItIsDisputed(t *testing.T) { // PAY-R12, PAY-R13, PAY-D10, design E22, E32
	t.Parallel()
	for _, ends := range []bool{false, true} {
		t.Run(fmt.Sprint("an end ", ends), func(t *testing.T) {
			t.Parallel()
			x := disputedIn(t, march, stripetest.Good)
			if ends {
				x.must(x.client.CancelAtEnd(t.Context(), "zz-end", x.subscription))
			} else {
				x.must(x.client.ChangeLater(t.Context(), "zz-less", x.subscription, x.priced("small")))
			}
			x.unheard()
			x.sleeps(x.r)
			x.is("PAY-D10 in March it has", strings.Split(x.gets(0), ", from")[0], hadAll)
			x.leapsTo(x.r, time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC))
			has := onSmall
			if ends {
				has = onStart
			}
			x.is("design E22 on the 1st it has", x.gets(0), has)
			x.stripe.Decides(x.customer, "won")
			x.unheard()
			x.sleeps(x.r)
			x.leapsTo(x.r, march.Add(16*day))
			x.is("PAY-D10 once it was won it has", x.gets(0), has)
			if is := x.standing(0); !is.Failed.IsZero() || is.Disputed {
				t.Errorf("PAY-D10 once it was won it is missing since %v", is.Failed)
			}
			if ends {
				x.isOver(x.r, "PAY-AC25 cancelled", x.customer, x.subscription)
				x.is("PAY-R14 the money is", x.money(x.customer), "1 taken, 0 back")
			} else {
				x.is("PAY-R14 the money is", x.money(x.customer), "2 taken, 0 back")
			}
		})
	}
}
