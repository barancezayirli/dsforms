package hosted_test

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How the service hears of the card that a customer has chosen (T31 of phase 3): by the news of the
// customer, whoever made that customer, and by the night where no news came. What Stripe tells was tried at
// a test account on 2026-12-28 (planning/research/phase-3-stripe.md). The driver is in look_test.go,
// till_test.go and failed_test.go.

func visa(last4 string) pay.Card { return pay.Card{Kind: "card", Brand: "visa", Last4: last4} }

// saysNotWhose has a customer say no more whose they are, as one that somebody made at Stripe by hand:
// their subscription alone names the organization.
func (s *shop) saysNotWhose(customer string) {
	s.t.Helper()
	is := s.stripe.Does("POST", "customers/"+customer, "metadata[organization]", "")
	if settings, _ := is["metadata"].(map[string]any); is["error"] != nil || settings["organization"] != nil {
		s.t.Fatalf("the customer is %v, want one that names no organization", is)
	}
}

// TestTheCardOfACustomerMadeByHandIsHeardOf within a minute, chosen, changed and removed.
func TestTheCardOfACustomerMadeByHandIsHeardOf(t *testing.T) { // PAY-AC24, PAY-AC30, design E1, E25
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, subscription := s.buys(0, "small")
	s.saysNotWhose(customer)
	s.stripe.RemovesOwn(subscription)
	s.hears(r)
	r.catchesUp()
	if is := s.standing(0); is.Customer != customer || is.Card != (pay.Card{}) {
		t.Fatalf("it stands with the customer %q and the card %+v, want %q and none", is.Customer, is.Card, customer)
	}
	for _, one := range []struct {
		what string
		does func()
		want pay.Card
	}{
		{"chosen", func() { s.stripe.Chooses(customer, stripetest.Slow) }, visa("7726")},
		{"changed", func() { s.stripe.Chooses(customer, stripetest.Good) }, visa("4242")},
		{"removed", func() { s.stripe.Removes(customer) }, pay.Card{}},
	} {
		one.does()
		s.hears(r)
		r.catchesUp()
		if got := s.standing(0).Card; got != one.want {
			t.Errorf("PAY-AC24 %s, the card is %+v, want %+v", one.what, got, one.want)
		}
		if n := s.waits(pay.ACustomer); n != 0 {
			t.Errorf("PAY-AC30 %s, and looked at, %d news still wait", one.what, n)
		}
	}
}

// TestAMissingMonthIsTriedOnceWithTheCardOfACustomerMadeByHand: with the news at once, and no second time by
// the night, whichever of them comes first, also where both are at it together.
func TestAMissingMonthIsTriedOnceWithTheCardOfACustomerMadeByHand(t *testing.T) { // PAY-AC28, PAY-R12, PAY-R14, design E11
	t.Parallel()
	const before, after = "4242, 0341 no", "4242, 0341 no, 9995 no"
	for order, does := range map[string]func(s *shop, r *running, tried func(what, cards string)){
		"the news, then the night": func(s *shop, r *running, tried func(what, cards string)) {
			s.hears(r)
			r.minute()
			tried("with the news", after)
			s.sleeps(r)
		},
		"the night, then the news": func(s *shop, r *running, tried func(what, cards string)) {
			s.sleeps(r)
			tried("in the night", after)
			s.hears(r)
			r.minute()
		},
		"both at once": func(s *shop, r *running, _ func(what, cards string)) {
			s.nightfall()
			s.hears(r)
			var both sync.WaitGroup
			both.Go(r.round)
			both.Go(r.catchesUp)
			both.Wait()
		},
	} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			customer, subscription := s.buys(0, "small", "mail")
			s.saysNotWhose(customer)
			s.stripe.Chooses(customer, stripetest.Refused)
			s.stripe.RemovesOwn(subscription)
			s.hears(r)
			r.minute()
			s.at(firstTry.Add(5 * time.Minute))
			s.hears(r)
			r.minute()
			tried := func(what, cards string) {
				t.Helper()
				s.is("PAY-R14 "+what+" the cards were", s.cards(customer), cards)
			}
			s.goesOnTo(r, firstTry.Add(2*day))
			tried("before it", before)
			s.stripe.Chooses(customer, stripetest.Poor)
			does(s, r, tried)
			r.minute()
			s.sleeps(r)
			tried("after both", after)

			s.stripe.Chooses(customer, stripetest.Slow)
			s.hears(r)
			r.minute()
			tried("with one that is good", after+", 7726")
			s.stillHas("PAY-AC28 with one that is good", subscription)
		})
	}
}

// TestTheCardOfAStrangersCustomerCostsNothing: another product's customers are on the same account. Of
// their cards nothing is written down, Stripe is asked nothing, the log says nothing, and what is ours is
// heard of after them as before. A guard: they cost nothing already.
func TestTheCardOfAStrangersCustomerCostsNothing(t *testing.T) { // PAY-AC31, PAY-R15, design E23
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r := opensAt(t, 1, march)
	customer, _ := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	const many = 100 // more than there may be open at one moment
	for n := range many {
		theirs := s.stripe.Does("POST", "customers", "email", fmt.Sprintf("other-%d@example.com", n))["id"].(string)
		s.stripe.Chooses(theirs, stripetest.Good)
	}
	aside, err := support.Open(s.file(-1))
	s.must(err)
	defer aside.Close()
	aside.SetMaxOpenConns(1)
	version := func() (n int) {
		s.must(aside.QueryRow("PRAGMA data_version").Scan(&n))
		return n
	}
	was, asked, sent := version(), len(s.stripe.Asked()), 0
	said := ownprocess.Logged(func() {
		for _, n := range s.stripe.News()[s.told:] {
			if n.Kind == "customer.updated" {
				sent++
			}
			if got := r.posts(bytes.NewReader(n.Body), s.proof(n.Body)); got != http.StatusOK {
				t.Fatalf("design E23 %s of a stranger is answered %d, want 200", n.Kind, got)
			}
		}
		s.unheard()
		if now := version(); now != was {
			t.Error("PAY-AC31 something was written down about a stranger's card")
		}
		r.catchesUp()
	})
	if sent != many {
		t.Fatalf("%d strangers' cards were told of, want %d", sent, many)
	}
	if n := len(s.stripe.Asked()) - asked; n != 0 {
		t.Errorf("design E23 for strangers' cards Stripe was asked %d times", n)
	}
	if n := s.waits(pay.ACustomer); n != 0 {
		t.Errorf("design E23 %d news about strangers wait", n)
	}
	if said != "" {
		t.Errorf("PAY-R15 of strangers the log says %d lines: %.400s", strings.Count(said, "\n"), said)
	}

	s.paysWith(customer, stripetest.Slow)
	s.hears(r)
	r.catchesUp()
	if got := s.standing(0).Card; got != visa("7726") {
		t.Errorf("PAY-AC24 after them our own card is %+v, want %+v", got, visa("7726"))
	}
}

// TestNewsOfACardThatNobodyCouldLookUpIsToldAgain: while our own database can't say whose customer it is, the
// news is not answered 200, or Stripe would never send it again.
func TestNewsOfACardThatNobodyCouldLookUpIsToldAgain(t *testing.T) { // PAY-AC24, PAY-R14, design E1, E3
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, subscription := s.buys(0, "small")
	s.saysNotWhose(customer)
	s.stripe.RemovesOwn(subscription)
	s.hears(r)
	r.catchesUp()
	s.unheard()
	s.stripe.Chooses(customer, stripetest.Slow)
	all := s.stripe.News()
	news := all[len(all)-1]
	if news.Kind != "customer.updated" {
		t.Fatalf("the last news is %s, want that of the customer, or this tests nothing", news.Kind)
	}
	got := 0
	dbfail.Watch(t, r.base.DB()).Each(t, func() { got = r.posts(bytes.NewReader(news.Body), s.proof(news.Body)) }, func(refused string) {
		if got < 500 {
			t.Errorf("design E3 %s the news of a card is answered %d, want a 5xx", refused, got)
		}
	})
	if got != http.StatusOK {
		t.Fatalf("design E3 told again it is answered %d, want 200", got)
	}
	r.catchesUp()
	if is := s.standing(0).Card; is != visa("7726") {
		t.Errorf("PAY-AC24 told again the card is %+v, want %+v", is, visa("7726"))
	}
}

// TestTheNightFindsAnotherCard whose news never came: whoever has another one is asked about in full, and
// after that a week of nights with nothing new asks no more than before, whatever the card is.
func TestTheNightFindsAnotherCard(t *testing.T) { // PAY-AC24, PAY-AC30, PAY-R16, design E24, E25
	t.Parallel()
	own := func(s *shop, customer, _ string) { s.paysWith(customer, stripetest.Slow) }
	theirs := func(with stripetest.Card) func(s *shop, customer, subscription string) {
		return func(s *shop, customer, subscription string) {
			s.stripe.Chooses(customer, with)
			s.stripe.RemovesOwn(subscription)
		}
	}
	cards := []struct {
		what string
		does func(s *shop, customer, subscription string)
		want pay.Card
	}{
		{"another one of its own", own, visa("7726")},
		{"the customer's alone", theirs(stripetest.Slow), visa("7726")},
		{"a link of the customer's alone", theirs(stripetest.ByLink), pay.Card{Kind: "link"}},
		{"none any more", func(s *shop, customer, _ string) { s.stripe.Removes(customer) }, pay.Card{}},
		{"its own is still named, and is nobody's", func(s *shop, customer, subscription string) {
			s.stripe.Chooses(customer, stripetest.Slow)
			s.stripe.DetachesOwn(subscription)
		}, visa("7726")},
		{"the customer's beside its own", func(s *shop, customer, _ string) { s.stripe.Chooses(customer, stripetest.Slow) }, visa("4242")},
		{"its own as before", func(*shop, string, string) {}, visa("4242")},
	}
	s, r, all := manyPay(t, len(cards))
	for n, one := range cards {
		if is := s.standing(n); is.Card != visa("4242") || is.Subscription != all[n] {
			t.Fatalf("%s: before it the card is %+v, so this tests nothing", one.what, is.Card)
		}
		one.does(s, s.standing(n).Customer, all[n])
	}
	s.unheard()
	before := len(s.stripe.Asked())
	s.sleeps(r)
	if of, requests := s.askedOf(before); requests > mostRequests(of) { // as in TestAQuietNightAsksLittle
		t.Errorf("PAY-R16 the night asks about %d of them, with %d requests, want %d at most", len(of), requests, mostRequests(of))
	}
	for n, one := range cards {
		if got := s.standing(n).Card; got != one.want {
			t.Errorf("PAY-AC24 %s: after the night the card is %+v, want %+v", one.what, got, one.want)
		}
	}
	s.quietWeek(t, r, all)
}
