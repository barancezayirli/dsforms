package stripepay_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Whose card counts (T31 of phase 3). Stripe charges a subscription to its own card, and where it has
// none to the one that its customer has chosen; one that was removed is none in either place. What Stripe
// answers was tried at a test account on 2026-12-28 (planning/research/phase-3-stripe.md). The driver is
// in driver_test.go.

// ownCards are what a subscription and its customer have, and the card that counts.
var ownCards = map[string]struct {
	own, theirs stripetest.Card // "" for none
	gone        string          // the own one was taken away: "named" while Stripe still says it, or "removed"
	want        pay.Card
}{
	"its own":                               {own: stripetest.Good, want: visa("4242")},
	"its own, a link":                       {own: stripetest.ByLink, want: aLink},
	"the customer's":                        {own: stripetest.Good, gone: "removed", theirs: stripetest.Slow, want: visa("7726")},
	"the customer's, a link":                {own: stripetest.Good, gone: "removed", theirs: stripetest.ByLink, want: aLink},
	"both":                                  {own: stripetest.Good, theirs: stripetest.Slow, want: visa("4242")},
	"both, its own a link":                  {own: stripetest.ByLink, theirs: stripetest.Slow, want: aLink},
	"its own is still named":                {own: stripetest.Good, gone: "named", theirs: stripetest.Slow, want: visa("7726")},
	"its own is still named, theirs a link": {own: stripetest.Good, gone: "named", theirs: stripetest.ByLink, want: aLink},
	"its own is still named, and no other":  {own: stripetest.Good, gone: "named"},
	"none":                                  {own: stripetest.Good, gone: "removed"},
}

var aLink = pay.Card{Kind: "link"}

func visa(last4 string) pay.Card { return pay.Card{Kind: "card", Brand: "visa", Last4: last4} }

// hasCards sets up an organization that pays, with these.
func (s *shop) hasCards(own, theirs stripetest.Card, gone string) *shop {
	s.bought(own, s.small)
	if theirs != "" {
		s.Chooses(s.customer, theirs)
	}
	switch gone {
	case "named":
		s.DetachesOwn(s.subscription)
	case "removed":
		s.RemovesOwn(s.subscription)
	}
	return s
}

// asks are the requests of a call, by method and path.
func (s *shop) asks(call func()) (all []string) {
	s.between.from(nil)
	call()
	for _, r := range s.between.requests() {
		all = append(all, r.Method+" "+r.URL.Path)
	}
	return all
}

// TestTheCardIsTheOneThatStripeCharges, for one subscription and in the list that a night reads, by
// Stripe's own word: the next charge is made to the method that is named here. No more is asked for it.
func TestTheCardIsTheOneThatStripeCharges(t *testing.T) { // PAY-AC24, PAY-R12, PAY-R14, design E8, E11
	t.Parallel()
	for what, tc := range ownCards {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := opened(t).hasCards(tc.own, tc.theirs, tc.gone)
			var is pay.Subscription
			alone := s.asks(func() { is = s.stands(t) })
			if is.Card != tc.want || (is.Method == "") != (tc.want == pay.Card{}) {
				t.Errorf("PAY-AC24 the card is %+v, of the method %q, want %+v", is.Card, is.Method, tc.want)
			}

			var all []pay.Subscription
			listed := s.asks(func() {
				var err error
				if all, err = s.subscriptions(t.Context(), ""); err != nil {
					t.Fatal(err)
				}
			})
			if len(all) != 1 {
				t.Fatalf("the list has %d subscriptions, want one", len(all))
			}
			if all[0].Card != tc.want || all[0].Method != is.Method {
				t.Errorf("PAY-AC24 in the list the card is %+v, of the method %q, want %+v and %q", all[0].Card, all[0].Method, tc.want, is.Method)
			}
			if want := []string{"GET /v1/subscriptions"}; !slices.Equal(listed, want) {
				t.Errorf("for the list Stripe is asked %q, want %q", listed, want)
			}

			if want := []string{"GET /v1/subscriptions/" + s.subscription, "GET /v1/invoices", "GET /v1/charges"}; !slices.Equal(alone, want) {
				t.Errorf("for one subscription Stripe is asked %q, want %q", alone, want)
			}

			got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at)
			if want := map[bool]pay.Outcome{true: pay.Refused, false: pay.Done}[tc.want == pay.Card{}]; err != nil || got.Outcome != want {
				t.Fatalf("PAY-AC13 a bigger plan ends with %+v, %v, want %v", got, err, want)
			}
			if tc.want == (pay.Card{}) {
				return
			}
			if last := s.all("charges")[0]; last["payment_method"] != is.Method || last["status"] != "succeeded" {
				t.Errorf("PAY-R14 the bigger plan is charged to %v, which %v, want to the method %q", last["payment_method"], last["status"], is.Method)
			}
		})
	}
}

// TestAnOpenPaymentIsPaidWithTheCustomersCard: the bank says no to it, and once the customer has chosen
// another one that is the method there now, and the one that pays.
func TestAnOpenPaymentIsPaidWithTheCustomersCard(t *testing.T) { // PAY-AC28, PAY-R12, PAY-R14, design E11
	t.Parallel()
	s := opened(t).hasCards(stripetest.Good, stripetest.Refused, "removed")
	s.Advance(day(2, 1, 12, 0))
	was := s.stands(t)
	if was.State != pay.Late || was.Open == nil || was.Open.Refused != visa("0341") || was.Card != visa("0341") {
		t.Fatalf("PAY-R12 the month is %q with %+v, and the card %+v, want that the bank said no to the customer's", was.Word, was.Open, was.Card)
	}
	if got, err := s.client.PayAgain(t.Context(), "1", was.Open.ID); err != nil || got.Outcome != pay.Refused {
		t.Errorf("PAY-R12 with the same card it ends with %+v, %v, want refused", got, err)
	}
	s.Chooses(s.customer, stripetest.Slow)
	is := s.stands(t)
	if is.Card != visa("7726") || is.Method == was.Method {
		t.Errorf("PAY-AC24 with another one the card is %+v, of the method %q, which was %q", is.Card, is.Method, was.Method)
	}
	if got, err := s.client.PayAgain(t.Context(), "2", was.Open.ID); err != nil || got.Outcome != pay.Done {
		t.Errorf("PAY-AC28 with another one it ends with %+v, %v, want paid", got, err)
	}
	if last := s.all("charges")[0]; last["payment_method"] != is.Method {
		t.Errorf("PAY-R14 it is charged to %v, want to the method %q", last["payment_method"], is.Method)
	}
}

// TestNewsOfACardNamesTheCustomer, also of one that somebody made by hand without saying whose it is:
// their subscription may say it, so whether that is ours is known by who has it. Nothing else of such a
// customer is news.
func TestNewsOfACardNamesTheCustomer(t *testing.T) { // PAY-AC24, PAY-AC30, PAY-AC31, design E1, E23
	t.Parallel()
	s := opened(t)
	customer := s.Does("POST", "customers", "email", "by-hand@example.com")["id"].(string)
	s.Chooses(customer, stripetest.Slow)
	s.Removes(customer)
	seen := 0
	for _, one := range s.News() {
		got, err := s.hears(one.Body, stripetest.Proof(one.Body, stripetest.Secret, s.Now()))
		if err != nil {
			t.Fatalf("%s is refused: %v", one.Kind, err)
		}
		if !strings.Contains(string(one.Body), customer) {
			continue
		}
		want := pay.News{ID: got.ID, Kind: one.Kind, At: got.At}
		if one.Kind == "customer.updated" {
			want.About, want.Customer = pay.ACustomer, customer
			seen++
		}
		if got != want {
			t.Errorf("%s of a customer without an organization is %+v, want %+v", one.Kind, got, want)
		}
	}
	if seen != 2 {
		t.Errorf("their card was chosen and removed, and that is told %d times, want twice", seen)
	}
}

// TestACustomerWhoWasDeletedHasNoCard: what they had stays in the list, and little is left of them there.
// A guard: it is so already.
func TestACustomerWhoWasDeletedHasNoCard(t *testing.T) { // PAY-AC24, PAY-AC30
	t.Parallel()
	s := opened(t).hasCards(stripetest.Good, stripetest.Slow, "removed")
	s.Deletes(s.customer)
	all, err := s.subscriptions(t.Context(), "")
	if err != nil || len(all) != 1 || all[0].State != pay.Ended || all[0].Card != (pay.Card{}) || all[0].Customer != s.customer {
		t.Errorf("PAY-AC30 the list has %+v, %v, want the one that has ended, of that customer and without a card", all, err)
	}
	if is := s.stands(t); is.Card != (pay.Card{}) || is.Method != "" || is.Customer != s.customer {
		t.Errorf("PAY-AC30 it stands as %+v, want of that customer and without a card", is)
	}
}
