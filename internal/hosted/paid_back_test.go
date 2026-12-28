package hosted_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Money that went back (T27 of phase 3): paid back in Stripe by whoever runs the service, or taken
// back by the bank of the customer. The driver is in failed_test.go and failed_crossing_test.go,
// and the rules without a program are in internal/pay/missing_test.go. What is expected comes from
// planning/specs/payments.md (PAY-R13, PAY-AC29, PAY-D10), the design's E28 and E32, and the epic's
// T27. Every name, number and price is made up.

// paysBack is somebody at Stripe who gives back so many cents of the last payment of a customer,
// or of the one so many before it, and with 0 all that is left of it.
func (s *shop) paysBack(customer string, before, cents int) {
	s.t.Helper()
	rows, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	form := []string{"payment_intent", rows[before].(map[string]any)["payment_intent"].(string)}
	if cents > 0 {
		form = append(form, "amount", fmt.Sprint(cents))
	}
	if got := s.stripe.Does("POST", "refunds", form...); got["error"] != nil {
		s.t.Fatalf("Stripe gives nothing back: %v", got["error"])
	}
}

// sums are what was taken of a customer, in cents, the oldest first.
func (s *shop) sums(customer string) (all []int) {
	s.t.Helper()
	rows, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		if is := one.(map[string]any); is["paid"] == true {
			all = append(all, int(is["amount"].(float64)))
		}
	}
	return all
}

// paying is a shop in which organization 0 pays, on March 20 or on a day after it.
func paying(t *testing.T, at time.Time, with stripetest.Card, products ...string) ready {
	t.Helper()
	b, s, r := opensBetween(t, march)
	customer, subscription := s.stripe.Bought(s.ids[0], with, s.priced(products...)...)
	s.hears(r)
	r.minute()
	s.leapsTo(r, at)
	return ready{b, s, r, customer, subscription}
}

// decides has the bank decide the one dispute there is.
func (s *shop) decides(won bool) {
	s.t.Helper()
	all, _ := s.stripe.Does("GET", "disputes")["data"].([]any)
	if len(all) != 1 {
		s.t.Fatalf("there are %d disputes, want one", len(all))
	}
	id := all[0].(map[string]any)["id"].(string)
	if won {
		s.stripe.Does("POST", "disputes/"+id, "evidence[uncategorized_text]", "winning_evidence")
	} else {
		s.stripe.Does("POST", "disputes/"+id+"/close")
	}
}

var april = time.Date(2027, time.April, 3, 12, 0, 0, 0, time.UTC)

// TestAMonthThatIsPaidBackEndsAtOnce, all of it, at once or in two parts, with the news of it or
// by the round of the night. A part of it changes nothing.
func TestAMonthThatIsPaidBackEndsAtOnce(t *testing.T) { // PAY-AC29, PAY-R13
	t.Parallel()
	for when, at := range map[string]time.Time{"the first days": march.Add(time.Hour), "a whole month": april} {
		for how, parts := range map[string][]int{"all": {0}, "all, in two parts": {300, 0}, "a part": {300}, "all but a cent": {300, -1}} {
			for _, told := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, %s, told %v", when, how, told), func(t *testing.T) {
					t.Parallel()
					x := paying(t, at, stripetest.Good, "small", "mail")
					had := x.sums(x.customer)
					for n, cents := range parts {
						if cents < 0 {
							cents = had[len(had)-1] - 300 - 1
						}
						x.paysBack(x.customer, 0, cents)
						if told {
							x.hears(x.r)
							x.r.minute()
						} else {
							x.unheard()
							x.sleeps(x.r)
						}
						if n < len(parts)-1 {
							x.stillHas("PAY-AC29 with a part of it back", x.subscription)
						}
					}
					if parts[len(parts)-1] == 0 {
						x.isOver(x.r, "PAY-AC29 with all of it back", x.customer, x.subscription)
						if got := x.sums(x.customer); !slices.Equal(got, had) {
							t.Errorf("PAY-AC29 taken were %v, and then %v", had, got)
						}
					} else {
						x.stillHas("PAY-AC29 with a part of it back", x.subscription)
						x.leapsTo(x.r, time.Date(2027, time.May, 2, 12, 0, 0, 0, time.UTC))
						x.stillHas("PAY-AC29 a month after a part of it went back", x.subscription)
						if got := x.sums(x.customer); got[len(got)-1] != 1800 {
							t.Errorf("PAY-AC29 taken were %v, want the next month as ever", got)
						}
					}
					x.toldOwners("PAY-R13 of what was given back")
				})
			}
		}
	}
}

// TestALateOneWhoseMonthIsPaidBackEndsAtOnce, though nothing was noted of it: nobody was there when
// a month failed, the next one was paid with another card, and that is given back. The first look
// ends it, and what was open is closed.
func TestALateOneWhoseMonthIsPaidBackEndsAtOnce(t *testing.T) { // T27, PAY-AC29, PAY-R13, PAY-R14
	t.Parallel()
	x := paying(t, march.Add(day), stripetest.Good, "small", "mail")
	x.paysWith(x.customer, stripetest.Refused)
	x.at(april.AddDate(0, 0, 20))
	x.paysWith(x.customer, stripetest.Slow)
	x.at(april.AddDate(0, 1, 0))
	x.is("with a month open and the next one paid it is", x.status(x.subscription), "past_due")
	x.is("the money is", x.money(x.customer), "2 taken, 0 back")
	x.paysBack(x.customer, 0, 0)
	since := len(x.stripe.Asked())
	x.hears(x.r)
	x.r.minute()
	x.isOver(x.r, "PAY-AC29 with the running month back", x.customer, x.subscription)
	if n := x.askedTo(since, http.MethodDelete, x.subscription); n != 1 {
		t.Errorf("PAY-AC29 it was ended %d times, want once", n)
	}
	x.is("PAY-R13 the money is", x.money(x.customer), "2 taken, 1 back")
	x.toldOwners("PAY-R13 of what was given back")
}

// TestAnEarlierMonthThatIsPaidBackChangesNothing.
func TestAnEarlierMonthThatIsPaidBackChangesNothing(t *testing.T) { // PAY-AC29
	t.Parallel()
	x := paying(t, april, stripetest.Good, "small", "mail")
	x.paysBack(x.customer, 1, 0)
	x.hears(x.r)
	x.r.minute()
	x.sleeps(x.r)
	x.stillHas("PAY-AC29 with the month before paid back", x.subscription)
	x.leapsTo(x.r, time.Date(2027, time.May, 2, 12, 0, 0, 0, time.UTC))
	x.stillHas("PAY-AC29 a month later", x.subscription)
	if got := x.sums(x.customer); len(got) != 3 {
		t.Errorf("PAY-AC29 taken were %v, want three payments", got)
	}
}

// TestAChangeThatIsPaidBackGivesBackWhatWas: they have what was paid before it, and the next month
// is paid for that. Nothing is taken or given back for it now. An end that was noted stays.
func TestAChangeThatIsPaidBackGivesBackWhatWas(t *testing.T) { // PAY-AC29, PAY-R13, design E28
	t.Parallel()
	const smallAgain, inApril = "Small with 40 emails", 1100
	for name, tc := range map[string]struct {
		to    []string
		cents int
		ends  bool
		has   string
	}{
		"a bigger plan":                       {[]string{"big"}, 0, false, smallAgain},
		"an extra":                            {[]string{"small", "mail"}, 0, false, smallAgain},
		"both at once":                        {[]string{"big", "mail"}, 0, false, smallAgain},
		"a part of a bigger plan":             {[]string{"big"}, 100, false, onBig},
		"a bigger plan that was cancelled":    {[]string{"big"}, 0, true, smallAgain},
		"a part of one that was cancelled":    {[]string{"big"}, 100, true, onBig},
		"an extra of one that was cancelled":  {[]string{"small", "mail"}, 0, true, smallAgain},
		"a part of an extra, which goes on":   {[]string{"small", "mail"}, 100, false, hadAll},
		"a part of all, of one that is ended": {[]string{"big", "mail"}, 100, true, "Big with 840 emails"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, march.Add(day), stripetest.Good, "small")
			x.changesTo(x.subscription, tc.to...)
			if tc.ends {
				x.must(x.client.CancelAtEnd(t.Context(), "zz-end", x.subscription))
			}
			x.hears(x.r)
			x.r.minute()
			taken := x.sums(x.customer)
			x.paysBack(x.customer, 0, tc.cents)
			x.hears(x.r)
			x.r.minute()
			x.is("design E28 with it paid back it has", x.gets(0), tc.has)
			x.sleeps(x.r)
			x.leapsTo(x.r, time.Date(2027, time.March, 31, 23, 59, 0, 0, time.UTC))
			x.is("design E28 on the last day it has", x.gets(0), tc.has)
			if got := x.sums(x.customer); !slices.Equal(got, taken) {
				t.Errorf("design E28 taken were %v, and then %v", taken, got)
			}
			x.leapsTo(x.r, april)
			got := x.sums(x.customer)[len(taken):]
			if tc.ends {
				x.is("PAY-AC25 in April it has", x.gets(0), onStart)
				if len(got) != 0 {
					t.Errorf("PAY-AC25 in April %v was taken of a plan that was cancelled", got)
				}
				return
			}
			x.is("design E28 in April it has", x.gets(0), tc.has)
			if tc.cents == 0 && !slices.Equal(got, []int{inApril}) {
				t.Errorf("design E28 in April %v was taken, want %d, for what they have", got, inApril)
			}
			if tc.cents != 0 && (len(got) != 1 || got[0] <= inApril) {
				t.Errorf("design E28 in April %v was taken, want the month of all they have", got)
			}
		})
	}
}

// TestStoppedWhileWhatIsPaidBackEnds: at each request that it takes, before it arrives and once it
// has. The next start does what is missing, and nothing goes back twice.
func TestStoppedWhileWhatIsPaidBackEnds(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R14
	t.Parallel()
	t.Run("the month", func(t *testing.T) {
		t.Parallel()
		atEachStop(t, func(t *testing.T) ready {
			x := paying(t, march.Add(time.Hour), stripetest.Good, "small", "mail")
			x.paysBack(x.customer, 0, 0)
			x.hears(x.r)
			return x
		}, func(t *testing.T, stopped string, r *running, x ready) {
			x.isOver(r, "PAY-AC29 "+stopped, x.customer, x.subscription)
			x.is("PAY-R14 "+stopped+" the money is", x.money(x.customer), "1 taken, 1 back")
		})
	})
	t.Run("a change", func(t *testing.T) {
		t.Parallel()
		atEachStop(t, func(t *testing.T) ready {
			x := paying(t, march.Add(time.Hour), stripetest.Good, "small")
			x.changesTo(x.subscription, "big")
			x.hears(x.r)
			x.r.minute()
			x.paysBack(x.customer, 0, 0)
			x.hears(x.r)
			return x
		}, func(t *testing.T, stopped string, r *running, x ready) {
			x.is("design E28 "+stopped+" it has", x.gets(0), onSmall)
			x.leapsTo(r, april)
			x.is("design E28 "+stopped+" in April it has", x.gets(0), onSmall)
			if got := x.sums(x.customer); len(got) != 3 || got[2] != 1100 {
				t.Errorf("design E28 %s taken were %v, want 1100 in April", stopped, got)
			}
		})
	})
}

// TestADisputeRunsLikeAFailedMonth: all goes on for 14 whole days, and then it is the first plan.
// Won before that it is as if nothing had been, and lost it is as paid back. Nothing is tried
// again, since it was paid, and what the bank has isn't given back a second time.
func TestADisputeRunsLikeAFailedMonth(t *testing.T) { // PAY-R13, PAY-D10, design E32
	t.Parallel()
	for _, how := range []string{"open", "won", "lost", "won too late"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			s.people()
			customer, subscription := s.owes(r, stripetest.Disputed)
			told := s.toOwners()
			if len(told) != 2 || strings.Contains(told[0], "zz-ada") == strings.Contains(told[1], "zz-ada") {
				t.Fatalf("PAY-R13 of a dispute the owners were told %q, want each once", told)
			}
			if is := s.standing(0); !is.Disputed || !is.Failed.Equal(firstTry) {
				t.Errorf("design E32 it stands as %+v, want disputed since %v", is, firstTry)
			}
			s.leapsTo(r, firstTry.Add(3*day))
			s.is("PAY-D10 after three days it has", s.gets(0), hadAll)
			switch how {
			case "won", "lost":
				s.decides(how == "won")
				s.hears(r)
				r.minute()
			}
			if how == "lost" {
				s.isOver(r, "PAY-D10 with the dispute lost", customer, subscription)
			}
			if how == "won" {
				s.stillHas("PAY-D10 with the dispute won", subscription)
				s.paysWith(customer, stripetest.Good)
				s.leapsTo(r, twoWeeks.Add(2*day))
				s.stillHas("PAY-D10 long after it was won", subscription)
			}
			if how == "open" || how == "won too late" {
				s.leapsTo(r, twoWeeks.Add(-time.Minute))
				s.is("PAY-D10 a minute before the two weeks are over it has", s.gets(0), hadAll)
				s.leapsTo(r, twoWeeks.Add(time.Minute))
				if how == "won too late" {
					s.decides(true)
					s.hears(r)
					r.minute()
				}
				s.isOver(r, "PAY-D10 with the two weeks over", customer, subscription)
			}
			s.is("PAY-R14 the money is", s.money(customer), "2 taken, 0 back")
			s.is("design E32 the cards were", s.cards(customer), "4242, 0259")
			if got := s.toOwners(); !slices.Equal(got, told) {
				t.Errorf("PAY-AC26 of one dispute the owners were told %q", got)
			}
		})
	}
}

// disputedOverTheFirst is a payment of March 20 that is disputed at once, while the card for April
// is good: the month turns within the two weeks, and is paid.
func disputedOverTheFirst(t *testing.T) ready {
	x := disputedUntilTheEnd(t)
	x.at(march.Add(14*day + time.Minute))
	return x
}

// disputedUntilTheEnd is the same two hours before the two weeks are over.
func disputedUntilTheEnd(t *testing.T) ready {
	t.Helper()
	x := paying(t, march.Add(time.Hour), stripetest.Disputed, "small", "mail")
	x.paysWith(x.customer, stripetest.Good)
	x.leapsTo(x.r, march.Add(14*day-2*time.Hour))
	x.is("PAY-D10 before the two weeks are over it has", x.gets(0), hadAll)
	x.is("April was paid, so the money is", x.money(x.customer), "2 taken, 0 back")
	return x
}

// TestAMonthPaidWhileAnotherIsDisputed: with the two weeks over the plan ends, and what was paid
// for the month that runs goes back, also through a stop. The disputed one is the bank's.
func TestAMonthPaidWhileAnotherIsDisputed(t *testing.T) { // PAY-R14, PAY-D10, design E32
	t.Parallel()
	atEachStop(t, disputedOverTheFirst, func(t *testing.T, stopped string, r *running, x ready) {
		x.isOver(r, "PAY-D10 "+stopped, x.customer, x.subscription)
		x.is("PAY-R14 "+stopped+" the money is", x.money(x.customer), "2 taken, 1 back")
		if got, _ := x.stripe.Does("GET", "charges", "customer", x.customer)["data"].([]any); got[0].(map[string]any)["amount_refunded"] != got[0].(map[string]any)["amount"] {
			t.Error("PAY-R14 it isn't April that was given back")
		}
	})

	// Lost after the month has turned, it counts from when the bank took the money (T27 I4): March went
	// back in March, so the plan is over since then, and April goes back.
	x := paying(t, march.Add(time.Hour), stripetest.Disputed, "small", "mail")
	x.paysWith(x.customer, stripetest.Good)
	x.leapsTo(x.r, time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC))
	x.decides(false)
	x.hears(x.r)
	x.r.minute()
	if got, _ := x.paidFor(aprilBegins, mayBegins); got != 0 {
		t.Errorf("PAY-AC29 with the dispute of March lost in April %d of April is kept, want all of it back", got)
	}
	x.isOver(x.r, "PAY-AC29 with the dispute of March lost in April", x.customer, x.subscription)
}
