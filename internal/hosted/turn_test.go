package hosted_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Money that went back around the turn of a month, by its moments (T27 of phase 3, I1 to I4), and
// the first look at a payment that is missing (I5). The rule for all of it, and the table of all
// that can come together, are in turn_grid_test.go. What is expected comes from
// planning/specs/payments.md (PAY-R12 to PAY-R14, PAY-AC26, PAY-AC29), the design's E11, E28 and
// E32, and planning/research/phase-3-stripe.md. The driver is in failed_test.go and given_back_test.go.

var (
	lateInMarch = turnMoments["March 31 21:00"]
	inMay       = time.Date(2027, time.May, 2, 12, 0, 0, 0, time.UTC)
	aprilBegins = time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	mayBegins   = time.Date(2027, time.May, 1, 0, 0, 0, 0, time.UTC)
)

// partsBack are the sums that went back of the payment that April was paid with.
func (x ready) partsBack() (cents []int) { x.t.Helper(); return x.partsBackOf(aprilBegins, mayBegins) }

// partsBackOf are those of the payments from one moment to another.
func (x ready) partsBackOf(from, to time.Time) (cents []int) {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "charges", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		c := one.(map[string]any)
		if at := time.Unix(int64(c["created"].(float64)), 0); at.Before(from) || !at.Before(to) {
			continue
		}
		all, _ := x.stripe.Does("GET", "refunds", "payment_intent", c["payment_intent"].(string))["data"].([]any)
		for _, back := range all {
			cents = append(cents, int(back.(map[string]any)["amount"].(float64)))
		}
	}
	return cents
}

// aprilIs fails unless they have what these give in April and in May, each of the two was paid once
// at their price, and what April was charged beyond it went back in one piece.
func (x ready) aprilIs(r *running, what string, charged int, products ...string) {
	x.t.Helper()
	want := costOf(products)
	x.leapsTo(r, turnMoments["April 9"].Add(day))
	for _, month := range []string{"April", "May"} {
		from, to := aprilBegins, mayBegins
		if month == "May" {
			x.leapsTo(r, inMay)
			from, to = mayBegins, mayBegins.AddDate(0, 1, 0)
		}
		x.is(what+" in "+month+" it has", x.gets(0), has(products))
		if got, times := x.paidFor(from, to); got != want || times > 1 {
			x.t.Errorf("%s for %s %d was paid with %d payments, want %d", what, month, got, times, want)
		}
	}
	var back []int
	if charged > want {
		back = []int{charged - want}
	}
	if got := x.partsBack(); !slices.Equal(got, back) {
		x.t.Errorf("%s of April went back %v, want %v", what, got, back)
	}
}

// noneOfItIsTaken has Stripe take no change from now on, until mended is called.
func (x ready) noneOfItIsTaken() (mended func()) {
	x.from(func(n int) (cut, lost bool) { return changes(x.asked(n)), false })
	return func() { x.from(nil) }
}

// TestAChangeThatIsPutBackAfterTheTurn: it went back on the last evening of March, and Stripe takes
// no change until April 2. April was charged as if it were there, and is what it should have been.
func TestAChangeThatIsPutBackAfterTheTurn(t *testing.T) { // PAY-AC29, PAY-R13, design E28, T27 I1
	t.Parallel()
	for name, tc := range map[string]struct {
		came, to, first []string // what they came with, changed to, and wished for the 1st where it is something else
		ends            bool
		since           func(s *shop) // in April, before Stripe takes a change again
		charged         int
		want            []string
	}{
		"a bigger plan":               {came: []string{"small"}, to: []string{"big"}, charged: 3300, want: []string{"small"}},
		"an extra":                    {came: []string{"small"}, to: []string{"small", "mail"}, charged: 1800, want: []string{"small"}},
		"a bigger plan beside Email":  {came: []string{"small", "mail"}, to: []string{"big", "mail"}, charged: 4000, want: []string{"small", "mail"}},
		"Email is to stop on the 1st": {came: []string{"small", "mail"}, to: []string{"big", "mail"}, first: []string{"big"}, charged: 3300, want: []string{"small"}},
		"it is to end on the 1st":     {came: []string{"small"}, to: []string{"big"}, ends: true},
		"Small costs more meanwhile": {came: []string{"small"}, to: []string{"big"}, charged: 3300, want: []string{"small"},
			since: func(s *shop) { s.changesPrice("small", 1400)(); s.sets("small", "place=2") }},
		"Small isn't sold any more": {came: []string{"small"}, to: []string{"big"}, charged: 3300, want: []string{"small"},
			since: func(s *shop) { s.changes("small", "active", "false") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, march.Add(day), stripetest.Good, tc.came...)
			x.changesTo(x.subscription, tc.to...)
			switch {
			case tc.ends:
				x.must(x.client.CancelAtEnd(t.Context(), "zz-ends", x.subscription))
			case tc.first != nil:
				x.must(x.client.ChangeLater(t.Context(), "zz-notes", x.subscription, x.priced(tc.first...)))
			}
			x.heard(x.r)
			x.at(lateInMarch)
			x.paysBack(x.customer, 0, 0)
			mended := x.noneOfItIsTaken()
			x.heard(x.r)
			x.is("design E28 on that evening it has", x.gets(0), has(tc.came))
			x.at(time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC))
			x.r.minute()
			if got, _ := x.paidFor(aprilBegins, mayBegins); got != tc.charged {
				t.Fatalf("Stripe took %d for April, want %d, or this tests nothing", got, tc.charged)
			}
			if tc.since != nil {
				tc.since(x.shop)
			}
			x.at(turnMoments["April 2"])
			mended()
			x.heard(x.r)
			x.r.minute()
			if got, _ := x.paidFor(aprilBegins, mayBegins); got != costOf(tc.want) {
				t.Errorf("T27 I1 a minute after Stripe takes a change again %d is paid for April, want %d", got, costOf(tc.want))
			}
			x.aprilIs(x.r, "T27 I1", tc.charged, tc.want...)
		})
	}
}

// TestStoppedWhileAChangeIsPutBackAfterTheTurn, at each request that it takes, before it arrives and
// once it has: what is too much goes back once.
func TestStoppedWhileAChangeIsPutBackAfterTheTurn(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 I1
	t.Parallel()
	makes := func(ends bool) func(t *testing.T) ready {
		return func(t *testing.T) ready {
			x := paying(t, march.Add(day), stripetest.Good, "small")
			x.changesTo(x.subscription, "big")
			x.heard(x.r)
			x.at(lateInMarch)
			if ends {
				// The end is noted, and Stripe takes nothing after it was taken back there.
				x.must(x.client.CancelAtEnd(t.Context(), "zz-ends", x.subscription))
			}
			x.paysBack(x.customer, 0, 0)
			back := false
			x.from(func(n int) (cut, lost bool) {
				is := changes(x.asked(n))
				if ends && is && !back {
					back = true
					return false, false
				}
				return is, false
			})
			x.hears(x.r)
			x.r.minute()
			x.at(turnMoments["April 2"])
			x.from(nil)
			if got, _ := x.paidFor(aprilBegins, mayBegins); got != 3300 {
				t.Fatalf("Stripe took %d for April, want 3300, or this tests nothing", got)
			}
			x.hears(x.r)
			return x
		}
	}
	for name, ends := range map[string]bool{"it goes on": false, "it was to end": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, makes(ends), func(_ *testing.T, stopped string, r *running, x ready) {
				var want []string
				if !ends {
					want = []string{"small"}
				}
				x.aprilIs(r, "T27 I1 "+stopped, 3300, want...)
			})
		})
	}
}

// TestAChangeCountsByTheDayItWentBack, and not by when the service first sees it: before Stripe
// turned the month April is without it, and after that it changes nothing.
func TestAChangeCountsByTheDayItWentBack(t *testing.T) { // PAY-AC29, PAY-R13, T27 I2
	t.Parallel()
	for back, counts := range map[string]bool{"March 31 21:00": true, "April 1 05:00": true, "April 1 10:30": false} {
		for _, seen := range []string{"April 1 10:30", "April 2", "April 9"} {
			t.Run("back on "+back+", seen "+seen, func(t *testing.T) {
				t.Parallel()
				x := paying(t, march.Add(day), stripetest.Good, "small")
				x.changesTo(x.subscription, "big")
				x.heard(x.r)
				x.r.stops()
				x.at(turnMoments[back])
				x.paysBack(x.customer, 0, 0)
				x.at(turnMoments[seen])
				r := x.opens()
				x.heard(r)
				// At half past ten April is a draft, which is charged as it is at eleven (tried on 2026-12-25).
				want := []string{"small"}
				if !counts {
					want = []string{"big"}
				}
				x.aprilIs(r, "T27 I2", 3300, want...)
			})
		}
	}
}

// TestStoppedWhileAChangeIsPutBackBeforeAprilIsCharged: between ten and eleven of the 1st its invoice
// is a draft, and is charged as it was (tried at the real Stripe on 2026-12-25). What is too much goes
// back then, once, also where the program is stopped at any request, or Stripe is away from then on
// until the next day.
func TestStoppedWhileAChangeIsPutBackBeforeAprilIsCharged(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 I1
	t.Parallel()
	makes := func(offSale bool) func(t *testing.T) ready {
		return func(t *testing.T) ready {
			x := paying(t, march.Add(day), stripetest.Good, "small")
			x.changesTo(x.subscription, "big")
			x.heard(x.r)
			if offSale {
				x.changes("small", "active", "false")
			}
			x.at(lateInMarch)
			x.paysBack(x.customer, 0, 0)
			x.at(time.Date(2027, time.April, 1, 10, 20, 0, 0, time.UTC))
			if _, times := x.paidFor(aprilBegins, mayBegins); times != 0 {
				t.Fatal("April is charged already, so this tests nothing")
			}
			x.hears(x.r)
			return x
		}
	}
	for name, offSale := range map[string]bool{"the former plan is sold": false, "it isn't any more": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, makes(offSale), func(_ *testing.T, stopped string, r *running, x ready) {
				x.aprilIs(r, "T27 I1 "+stopped, 3300, "small")
			})
			t.Run("then Stripe is away", func(t *testing.T) {
				t.Parallel()
				x := makes(offSale)(t)
				x.r.minute()
				x.from(func(int) (cut, lost bool) { return true, false })
				for _, at := range []time.Duration{40 * time.Minute, 2 * time.Hour, 10 * time.Hour} { // eleven and after
					x.at(monthTurns.Add(at))
					x.r.minute()
				}
				x.from(nil)
				x.aprilIs(x.r, "T27 I1 with Stripe away from the draft on", 3300, "small")
			})
		})
	}
}

// heldTwice are Small, then Email, then Big, of which the last went back when Small wasn't sold any
// more: the former plan is noted for the 1st. Then Email goes back too.
func heldTwice(t *testing.T) ready {
	t.Helper()
	x := paying(t, march.Add(day), stripetest.Good, "small")
	x.changesTo(x.subscription, "small", "mail")
	x.heard(x.r)
	x.at(march.Add(2 * day))
	x.changesTo(x.subscription, "big", "mail")
	x.heard(x.r)
	x.changes("small", "active", "false")
	x.at(march.Add(3 * day))
	x.givesBack(0)
	x.r.minute()
	x.is("design E28 with Big given back it has", x.gets(0), hadAll)
	x.at(march.Add(4 * day))
	x.paysBack(x.customer, 1, 0)
	x.hears(x.r)
	return x
}

// TestASecondRefundWhileTheFormerPlanIsHeld: what is noted for the 1st is without that change too.
func TestASecondRefundWhileTheFormerPlanIsHeld(t *testing.T) { // PAY-AC4, PAY-AC29, PAY-R13, design E28, T27 I3
	t.Parallel()
	x := heldTwice(t)
	x.r.minute()
	x.is("T27 I3 with Email given back too it has", x.gets(0), onSmall)
	since := len(x.stripe.Asked())
	for range 3 {
		x.at(x.now().Add(time.Minute))
		x.r.minute()
	}
	if n := x.askedTo(since, "POST", "/v1/subscription_schedules"); n != 0 {
		t.Errorf("T27 I3 it is noted %d times more", n)
	}
	x.aprilIs(x.r, "T27 I3", 1100, "small")
}

// TestStoppedAtASecondRefundWhileTheFormerPlanIsHeld, at each request that it takes.
func TestStoppedAtASecondRefundWhileTheFormerPlanIsHeld(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 I3
	t.Parallel()
	atEachStop(t, heldTwice, func(_ *testing.T, stopped string, r *running, x ready) {
		x.aprilIs(r, "T27 I3 "+stopped, 1100, "small")
	})
}

// TestADisputeCountsByTheDayTheBankTookTheMoney: it was over March, and the service first sees in
// April that it was decided. Lost, the plan has ended with March and what April took goes back. Won,
// it is as if nothing had been.
func TestADisputeCountsByTheDayTheBankTookTheMoney(t *testing.T) { // PAY-R12, PAY-R13, PAY-D10, design E32, T27 I4
	t.Parallel()
	for _, decided := range []string{"March 31 21:00", "April 1 10:30", "April 2"} {
		for _, seen := range []string{"April 2", "April 9"} {
			for _, won := range []bool{false, true} {
				for _, open := range []bool{false, true} { // whether it was seen while it was open
					t.Run(fmt.Sprintf("decided %s, seen %s, won %v, seen open %v", decided, seen, won, open), func(t *testing.T) {
						t.Parallel()
						b, s, r := opensBetween(t, march.Add(8*day))
						customer, subscription := s.stripe.Bought(s.ids[0], stripetest.Disputed, s.priced("small", "mail")...)
						x := ready{b, s, r, customer, subscription}
						x.paysWith(customer, stripetest.Good)
						if open {
							x.heard(r)
							if is := x.standing(0); !is.Disputed {
								t.Fatal("design E32 no dispute is seen, so this tests nothing")
							}
						}
						r.stops()
						x.at(turnMoments[decided])
						x.stripe.Decides(customer, map[bool]string{true: "won", false: "lost"}[won])
						x.at(turnMoments[seen])
						r = x.opens()
						x.heard(r)
						r.minute()
						if won {
							x.stillHas("PAY-D10 once it was won", subscription)
							x.aprilIs(r, "PAY-D10 once it was won", 1800, "small", "mail")
							return
						}
						x.is("T27 I4 it has", x.gets(0), onStart)
						x.is("T27 I4 at Stripe it is", x.status(subscription), "canceled")
						x.aprilIs(r, "T27 I4", 1800)
					})
				}
			}
		}
	}
}

// firstLook is a month that this card didn't pay, and with it another card that was put in its place
// before the service looked for the first time.
func firstLook(t *testing.T, then stripetest.Card) ready {
	t.Helper()
	b, s, r := opensBetween(t, firstTry.AddDate(0, 0, -9))
	s.people()
	customer, subscription := s.buys(0, "small", "mail")
	s.paysWith(customer, stripetest.Poor)
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(5 * time.Minute))
	s.paysWith(customer, then)
	s.hears(r)
	return ready{b, s, r, customer, subscription}
}

// says are the words of the emails to Ada that a payment is missing.
func (x ready) says() (all []string) {
	for _, l := range x.letters {
		if strings.HasPrefix(l.to, "zz-ada") {
			all = append(all, bare(l.Intro))
		}
	}
	return all
}

// TestACardThatWasNotTriedIsTriedBeforeTheEmail: where it pays nobody is written to, and else the
// email is of that card, and of when it is tried again.
func TestACardThatWasNotTriedIsTriedBeforeTheEmail(t *testing.T) { // PAY-AC26, PAY-R12, design E11, T27 I5
	t.Parallel()
	for name, tc := range map[string]struct {
		then  stripetest.Card
		cards string
		says  string // "" is no email
	}{
		"it pays":       {stripetest.Good, "4242, 9995 no, 4242", ""},
		"it is refused": {stripetest.Refused, "4242, 9995 no, 0341 no", `^The bank said no to Visa ending in 0341\. We try again on February 8\.`},
		"the bank asks": {stripetest.Asks, "4242, 9995 no", `[Cc]onfirm`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := firstLook(t, tc.then)
			x.r.minute()
			if got := x.cards(x.customer); !strings.HasPrefix(got, tc.cards) {
				t.Errorf("T27 I5 the cards were %s, want %s", got, tc.cards)
			}
			x.goesOnTo(x.r, firstTry.Add(2*day))
			all := x.says()
			if tc.says == "" {
				x.stillHas("PAY-AC28 once it was paid", x.subscription)
				if got := x.toOwners(); len(got) != 0 {
					t.Errorf("T27 I5 it was paid, and the owners are told %q: %q", got, all)
				}
				return
			}
			if len(all) != 1 || !regexp.MustCompile(tc.says).MatchString(all[0]) || strings.Contains(all[0], "9995") {
				t.Errorf("T27 I5 the emails to Ada say %q, want one with %s", all, tc.says)
			}
		})
	}
}

// TestStoppedAtTheFirstLookAtAMissingPayment, at each request that it takes: nobody reads twice of
// it, nor that a bank said no to what was paid.
func TestStoppedAtTheFirstLookAtAMissingPayment(t *testing.T) { // PAY-AC26, PAY-AC32, PAY-R14, T27 I5
	t.Parallel()
	for name, card := range map[string]stripetest.Card{"it pays": stripetest.Good, "it is refused": stripetest.Refused} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, func(t *testing.T) ready { return firstLook(t, card) }, func(t *testing.T, stopped string, r *running, x ready) {
				x.goesOnTo(r, firstTry.Add(3*day))
				all := x.says()
				if card == stripetest.Good {
					x.is("PAY-R14 "+stopped+" the cards were", x.cards(x.customer), "4242, 9995 no, 4242")
					if is := x.standing(0); is.State != pay.Active {
						t.Errorf("PAY-AC28 %s it stands as %v, want paid", stopped, is.State)
					}
					if len(all) > 1 || strings.Contains(strings.Join(all, " "), "said no") {
						t.Errorf("T27 I5 %s it was paid, and Ada reads %q", stopped, all)
					}
					return
				}
				x.is("PAY-R14 "+stopped+" the cards were", x.cards(x.customer), "4242, 9995 no, 0341 no")
				if len(all) != 1 || !strings.Contains(all[0], "0341") {
					t.Errorf("T27 I5 %s Ada reads %q, want one email, of 0341", stopped, all)
				}
			})
		})
	}
}
