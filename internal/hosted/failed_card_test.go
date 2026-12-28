package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Another card, chosen on Stripe's page by somebody who never comes back from there (T27 of phase
// 3): they have done what was asked, and expect to have paid. So the look that follows the news of
// it has the open payment tried with it, or the night where the news was lost. Each card once,
// beside the try that the page promises for the seventh day. What the owner sees who does come
// back is in hosted_failed_test.go, and the driver in failed_test.go and failed_crossing_test.go.
// What is expected was decided for T27, after its first tests.

// finds is the service that hears of what there is to hear, or a night that finds it.
func (s *shop) finds(r *running, told bool) {
	s.t.Helper()
	if told {
		s.hears(r)
		r.minute()
		return
	}
	s.unheard()
	s.sleeps(r)
}

// TestACardPaysWhenNobodyComesBack, before our own try and after it, and in the last night. The
// months after it are paid with that card too.
func TestACardPaysWhenNobodyComesBack(t *testing.T) { // PAY-AC28, PAY-R14
	t.Parallel()
	for after, before := range map[time.Duration]string{
		2 * day:               "4242, 0341 no",
		10 * day:              "4242, 0341 no, 0341 no",
		13*day + 14*time.Hour: "4242, 0341 no, 0341 no", // two hours and a half before the last night
	} {
		for _, told := range []bool{true, false} {
			t.Run(fmt.Sprintf("after %v, told %v", after, told), func(t *testing.T) {
				t.Parallel()
				s, r, customer, subscription := owing(t, 1, stripetest.Refused)
				s.goesOnTo(r, firstTry.Add(after))
				s.is("design E11 before it the cards were", s.cards(customer), before)
				s.paysWith(customer, stripetest.Slow)
				s.finds(r, told)
				s.stillHas("PAY-AC28 with another card", subscription)
				s.is("PAY-AC28 the cards were", s.cards(customer), before+", 7726")
				s.goesOnTo(r, twoWeeks.Add(2*day))
				s.leapsTo(r, time.Date(2027, time.March, 1, 12, 0, 0, 0, time.UTC))
				s.stillHas("PAY-AC28 in March", subscription)
				s.is("PAY-AC28 in March the cards were", s.cards(customer), before+", 7726, 7726")
				s.toldOwners("PAY-AC28 all the while", toEach(didNotGo, "zz-ada")...)
			})
		}
	}
}

// TestTheCustomersCardPaysAMissingMonth, where the plan has none of its own: it is tried on the seventh
// day like any other, and another one that the customer chooses as soon as it is found.
func TestTheCustomersCardPaysAMissingMonth(t *testing.T) { // T31, PAY-AC28, PAY-R12, PAY-R14, design E11
	t.Parallel()
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprint("told ", told), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			customer, subscription := s.buys(0, "small", "mail")
			s.stripe.Chooses(customer, stripetest.Refused)
			s.stripe.RemovesOwn(subscription)
			s.hears(r)
			r.minute()
			s.at(firstTry.Add(5 * time.Minute))
			s.hears(r)
			r.minute()
			s.goesOnTo(r, firstTry.Add(6*day))
			s.is("PAY-R14 before the seventh day the cards were", s.cards(customer), "4242, 0341 no")
			s.goesOnTo(r, firstTry.Add(9*day))
			s.is("PAY-R12 after it the cards were", s.cards(customer), "4242, 0341 no, 0341 no")
			s.stripe.Chooses(customer, stripetest.Slow)
			s.finds(r, told)
			s.is("PAY-AC28 with another one the cards were", s.cards(customer), "4242, 0341 no, 0341 no, 7726")
			s.stillHas("PAY-AC28 with another one", subscription)
			s.toldOwners("PAY-AC28 all the while", toEach(didNotGo, "zz-ada")...)
		})
	}
}

// TestACardIsTriedBeforeThePlanIsEnded: it was chosen in the last hours, its news was lost, and no
// night came between. The look that would end the plan finds it. If the bank says no, it ends.
func TestACardIsTriedBeforeThePlanIsEnded(t *testing.T) { // PAY-AC27, PAY-AC28, design E22
	t.Parallel()
	for card, says := range map[stripetest.Card]string{stripetest.Slow: "7726", stripetest.Poor: "9995 no"} {
		t.Run(says, func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, twoWeeks.Add(-3*time.Hour))
			s.paysWith(customer, card)
			s.unheard()
			s.at(twoWeeks.Add(time.Minute))
			r.minute()
			s.is("PAY-AC28 the cards were", s.cards(customer), "4242, 0341 no, 0341 no, "+says)
			if card == stripetest.Slow {
				s.stillHas("PAY-AC28 with a card of the last hours", subscription)
			} else {
				s.isOver(r, "PAY-AC27 with a card of the last hours that is refused", customer, subscription)
			}
		})
	}
}

// TestACardThatIsRefusedTooIsTriedOnce, however often it is told of, in the nights after it and
// after a start. Nothing else changes: since when it is missing, what they have, and no email.
func TestACardThatIsRefusedTooIsTriedOnce(t *testing.T) { // PAY-AC26, PAY-R12, PAY-R14
	t.Parallel()
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprint("told ", told), func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(9*day))
			was := s.standing(0)
			heard := s.told
			s.paysWith(customer, stripetest.Poor)
			s.finds(r, told)
			const once = "4242, 0341 no, 0341 no, 9995 no"
			s.is("PAY-R14 the cards were", s.cards(customer), once)
			for range 2 {
				s.told = heard // Stripe tells all of it again
				s.hears(r)
				r.minute()
				s.sleeps(r)
			}
			r.stops()
			r = s.opens()
			r.minute()
			s.sleeps(r)
			s.is("PAY-R14 told again, in the nights and after a start the cards were", s.cards(customer), once)
			s.is("PAY-AC26 it has", s.gets(0), hadAll)
			if is := s.standing(0); is.State != pay.Late || !is.Failed.Equal(was.Failed) {
				t.Errorf("PAY-AC26 it stands as %v, missing since %v, want since %v as before", is.State, is.Failed, was.Failed)
			}
			s.leapsTo(r, twoWeeks.Add(time.Minute))
			s.toldOwners("PAY-AC26 of the other card", toEach(didNotGo, "zz-ada")...)
			s.isOver(r, "PAY-AC27", customer, subscription)
			s.is("PAY-R14 in the end the cards were", s.cards(customer), once)
		})
	}
}

// TestTheSeventhDayIsKeptBesideAnotherCard: the page has promised it. A card that is found on that
// day has its one try with it, and not two.
func TestTheSeventhDayIsKeptBesideAnotherCard(t *testing.T) { // PAY-AC26, design E11
	t.Parallel()
	t.Run("refused before it", func(t *testing.T) {
		t.Parallel()
		s, r, customer, _ := owing(t, 1, stripetest.Refused)
		s.goesOnTo(r, firstTry.Add(2*day))
		s.paysWith(customer, stripetest.Poor)
		s.finds(r, true)
		s.goesOnTo(r, firstTry.Add(7*day-time.Minute))
		s.is("PAY-R14 until the seventh day the cards were", s.cards(customer), "4242, 0341 no, 9995 no")
		s.goesOnTo(r, firstTry.Add(9*day))
		s.is("design E11 after it the cards were", s.cards(customer), "4242, 0341 no, 9995 no, 9995 no")
	})
	t.Run("found on it", func(t *testing.T) {
		t.Parallel()
		s, r, customer, _ := owing(t, 1, stripetest.Refused)
		s.goesOnTo(r, firstTry.Add(7*day-time.Minute))
		s.paysWith(customer, stripetest.Poor)
		s.unheard()
		s.goesOnTo(r, firstTry.Add(9*day))
		s.is("PAY-R14 after the seventh day the cards were", s.cards(customer), "4242, 0341 no, 9995 no")
	})
}

// newCard is a shop on the tenth day whose next minute hears of another card.
func newCard(card stripetest.Card) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		x := owingUntil(firstTry.Add(10 * day))(t)
		x.paysWith(x.customer, card)
		x.hears(x.r)
		return x
	}
}

// TestTwoOwnersWithTwoCardsPayOnce: Mia chooses hers before each request that the look at Ada's
// takes, whether the bank says yes to Ada's or no.
func TestTwoOwnersWithTwoCardsPayOnce(t *testing.T) { // PAY-AC28, PAY-R14
	t.Parallel()
	for card, says := range map[stripetest.Card]string{stripetest.Slow: "Ada's is good", stripetest.Poor: "Ada's is refused"} {
		t.Run(says, func(t *testing.T) {
			t.Parallel()
			atEachRequest(t, newCard(card), func(t *testing.T, n int, x ready) {
				page, err := x.client.CardPage(context.Background(), x.customer, "https://forms.example/back")
				x.must(err)
				picks := func() { x.stripe.Picks(page, stripetest.Good) }
				chosen := false
				x.from(func(is int) (bool, bool) {
					if is == n && !chosen {
						chosen = true
						picks()
					}
					return false, false
				})
				x.r.minute()
				x.from(nil)
				if !chosen {
					picks()
				}
				x.hears(x.r)
				x.r.minute()
				x.sleeps(x.r)
				x.stillHas("PAY-AC28 with two cards", x.subscription)
				x.is("PAY-R14 the money is", x.money(x.customer), "2 taken, 0 back")
				if got := x.cards(x.customer); strings.Count(got, "9995") > 1 {
					t.Errorf("PAY-R14 the cards were %q, want each once", got)
				}
			})
		})
	}
}

// TestACardForAPlanThatHasEndedPaysNothing: chosen on a page that was still open.
func TestACardForAPlanThatHasEndedPaysNothing(t *testing.T) { // PAY-AC27, PAY-R14
	t.Parallel()
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprint("told ", told), func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			page, err := s.client.CardPage(context.Background(), customer, "https://forms.example/back")
			s.must(err)
			s.leapsTo(r, twoWeeks.Add(time.Minute))
			had := s.cards(customer)
			s.stripe.Picks(page, stripetest.Slow)
			s.finds(r, told)
			s.is("PAY-AC27 the cards were", s.cards(customer), had)
			s.isOver(r, "PAY-AC27 with a card after the end", customer, subscription)
		})
	}
}

// TestACardIsTriedOnlyWhereAPaymentIsOpen: changed from the page of the invoices, with all paid or
// with a payment that is disputed, Stripe is asked how it stands and to do nothing.
func TestACardIsTriedOnlyWhereAPaymentIsOpen(t *testing.T) { // PAY-AC24, PAY-R14, design E32
	t.Parallel()
	for card, cards := range map[stripetest.Card]string{stripetest.Good: "4242, 4242", stripetest.Disputed: "4242, 0259"} {
		for _, told := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, told %v", cards, told), func(t *testing.T) {
				t.Parallel()
				s, r, customer, _ := owing(t, 1, card)
				s.goesOnTo(r, firstTry.Add(3*day))
				s.paysWith(customer, stripetest.Slow)
				before := len(s.stripe.Asked())
				s.finds(r, told)
				for _, one := range s.stripe.Asked()[before:] {
					if one.Method != http.MethodGet {
						t.Errorf("PAY-AC24 with nothing open Stripe is asked to %s %s", one.Method, one.Path)
					}
				}
				s.is("PAY-AC24 the cards were", s.cards(customer), cards)
				s.is("PAY-AC24 it has", s.gets(0), hadAll)
			})
		}
	}
}

// TestACardIsTriedWhereTheBankAsked for a yes to the first one.
func TestACardIsTriedWhereTheBankAsked(t *testing.T) { // PAY-AC28, design E33
	t.Parallel()
	s, r, customer, subscription := owing(t, 1, stripetest.Asks)
	s.goesOnTo(r, firstTry.Add(9*day))
	s.paysWith(customer, stripetest.Slow)
	s.finds(r, true)
	s.stillHas("design E33 with another card", subscription)
	s.is("PAY-R14 the money is", s.money(customer), "2 taken, 0 back")
}

// TestACardThatCouldNotBeTried is tried as soon as Stripe takes it, and once: also where it took
// it at first, and its answer was lost.
func TestACardThatCouldNotBeTried(t *testing.T) { // PAY-AC28, PAY-R14, PAY-R16
	t.Parallel()
	const pays = "POST /v1/invoices/*/pay"
	for _, how := range []stripetest.Trouble{stripetest.Away, stripetest.Fails, stripetest.Busy} {
		t.Run(fmt.Sprint(how), func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(9*day))
			s.paysWith(customer, stripetest.Slow)
			mended := s.stripe.Breaks(pays, how)
			s.finds(r, true)
			s.is("PAY-R16 while it can't be tried it has", s.gets(0), hadAll)
			mended()
			s.sleeps(r)
			s.stillHas("PAY-AC28 once it could be tried", subscription)
			s.is("PAY-R14 the cards were", s.cards(customer), "4242, 0341 no, 0341 no, 7726")
		})
	}
	t.Run("the answer is lost", func(t *testing.T) {
		t.Parallel()
		s, r, customer, subscription := owing(t, 1, stripetest.Refused)
		s.goesOnTo(r, firstTry.Add(9*day))
		s.paysWith(customer, stripetest.Slow)
		s.stripe.Meets(pays, stripetest.Lost)
		s.finds(r, true)
		s.sleeps(r)
		s.stillHas("PAY-AC28 with the answer lost", subscription)
		s.is("PAY-R14 the cards were", s.cards(customer), "4242, 0341 no, 0341 no, 7726")
	})
}

// TestStoppedWhileACardIsTried, and killed below: the next start has it tried where it wasn't, and
// not where it was.
func TestStoppedWhileACardIsTried(t *testing.T) { // PAY-AC32, PAY-R14
	t.Parallel()
	for card, says := range map[stripetest.Card]string{stripetest.Slow: "7726", stripetest.Poor: "9995 no"} {
		t.Run(says, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, newCard(card), func(t *testing.T, stopped string, r *running, x ready) {
				x.sleeps(r)
				x.is("PAY-R14 "+stopped+" the cards were", x.cards(x.customer), "4242, 0341 no, 0341 no, "+says)
				x.is("PAY-AC28 "+stopped+" it has", x.gets(0), hadAll)
			})
		})
	}
}

func TestKilledAtEachStepOfAnotherCard(t *testing.T) { // PAY-AC26, PAY-AC32, PAY-R14
	t.Parallel()
	killedOwing(t, firstTry.Add(10*day), []string{"zz-ada"}, func(s *shop, r *running, customer, _ string) {
		s.sleeps(r)
		s.sleeps(r) // Stripe forgets after a day that it was asked
		s.is("PAY-R14 the cards were", s.cards(customer), "4242, 0341 no, 0341 no, 9995 no")
		s.is("PAY-AC26 it has", s.gets(0), hadAll)
	}, func(s *shop, r *running, customer string) {
		s.paysWith(customer, stripetest.Poor)
		s.hears(r)
	})
}
