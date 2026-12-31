package hosted_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What whoever runs the service does by hand at Stripe, and what holds here after it (the end of phase 3,
// M1, M2 and M4): an end for a later month, a customer that is deleted, a month that is given up. What is
// expected comes from planning/specs/payments.md (PAY-R8, PAY-R12, PAY-AC14, PAY-AC25, PAY-AC37), the design's
// E9 and E25, and what the coordinator decided for the end of phase 3. The drivers are in buyer_test.go,
// changer_test.go and failed_test.go.

// endsByHand has the plan of organization 0 end on the 1st of a month, noted at Stripe by hand.
func (b *buyer) endsByHand(month time.Month) {
	b.t.Helper()
	at := time.Date(2027, month, 1, 10, 0, 0, 0, time.UTC)
	if is := b.stripe.Does("POST", "subscriptions/"+b.standing(0).Subscription, "cancel_at", fmt.Sprint(at.Unix()), "proration_behavior", "none"); is["error"] != nil {
		b.t.Fatalf("Stripe refuses the end: %v", is["error"])
	}
	b.hearsAll()
	b.lastsUntilDone()
}

// TestCancelledThoughItWasToEndLater: an owner who presses Cancel pays no month more, whatever was noted by
// hand for a later one, and whatever happened to the press.
func TestCancelledThoughItWasToEndLater(t *testing.T) { // PAY-R8, PAY-AC25, design E9, phase 3 M1
	t.Parallel()
	for _, one := range []struct {
		name   string
		has    string
		until  time.Month
		breaks string // as they press
	}{
		{"two months later", "small", time.June, ""},
		{"a month later", "small mail", time.May, ""},
		{"with Stripe away", "small", time.June, "* *"},
		{"with nothing taken", "small", time.June, "POST *"},
		{"with the answer lost", "small", time.June, ""},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.startHasRoom()
				is := b.standing(0)
				b.endsByHand(one.until)
				b.reads("design E9 an end in a later month is no cancelling of this one", b.opens(ada, thePlan), "not: Until March 31 you keep", "not: From April 1 it is the Start plan")
				mended := func() {}
				switch {
				case one.breaks != "":
					mended = b.stripe.Breaks(one.breaks, stripetest.Away)
				case strings.Contains(one.name, "lost"):
					b.stripe.Meets("POST /v1/subscriptions/*", stripetest.Lost)
				}
				theyCancel(b)
				b.lastsUntilDone()
				mended()
				b.settles()
				b.reads("PAY-AC25", b.opens(ada, thePlan), "Until March 31 you keep the Small plan.")
				at := b.stripe.Does("GET", "subscriptions/"+is.Subscription)["cancel_at"]
				if want := aprilThe(1, 10, 0); at != float64(want.Unix()) {
					t.Errorf("PAY-AC25 at Stripe it ends at %v, want %d (%v)", at, want.Unix(), want)
				}
				b.is("PAY-AC25 left to be done is", b.changing().Kind, "")
				b.itIs(aprilThe(1, 12, 0))
				b.lastsUntilDone()
				b.is("PAY-AC25 on April 1 at Stripe it is", b.status(is.Subscription), "canceled")
				b.is("PAY-AC25 on April 1 it has", b.gets(0), onStart)
				b.is("PAY-AC25 paid is", b.money(is.Customer), "1 taken, 0 back")
			})
		})
	}
}

// TestKeptThoughItWasToEndLater: "Keep the plan" takes away the end that an owner chose here. The one by
// hand that was there before it is gone with it.
func TestKeptThoughItWasToEndLater(t *testing.T) { // PAY-AC14, design E9, phase 3 M1
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		is := b.standing(0)
		b.endsByHand(time.June)
		theyCancel(b)
		b.settles()
		if at := b.stripe.Does("GET", "subscriptions/"+is.Subscription)["cancel_at"]; at != float64(aprilThe(1, 10, 0).Unix()) {
			t.Fatalf("PAY-AC25 cancelled, at Stripe it ends at %v, want April 1", at)
		}
		theyKeep(b)
		b.settles()
		b.reads("design E9", b.opens(ada, thePlan), "is on the Small plan.", "not: Until March 31 you keep")
		b.itIs(aprilThe(1, 12, 0))
		b.is("PAY-AC14 on April 1 it is", b.status(is.Subscription), "active")
		b.is("PAY-AC14 on April 1 it has", b.gets(0), smallAndAll)
		b.is("PAY-AC14 paid is", b.money(is.Customer), "2 taken, 0 back")
	})
}

// TestASmallerPlanThoughItWasToEndLater: whoever chooses a smaller plan has it from the 1st on, and goes on
// with it: the end by hand is gone.
func TestASmallerPlanThoughItWasToEndLater(t *testing.T) { // PAY-R8, PAY-AC25, design E9, phase 3 M1
	t.Parallel()
	for _, one := range []struct {
		name  string
		until time.Month
		meets string // loses its answer as they press
	}{
		{"two months later", time.June, ""},
		{"a month later", time.May, ""},
		{"with the answer lost to what is noted", time.June, "POST /v1/subscription_schedules"},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				b.startHasRoom()
				is := b.standing(0)
				b.endsByHand(one.until)
				if one.meets != "" {
					b.stripe.Meets(one.meets, stripetest.Lost)
				}
				b.chooses(ada, "small")
				b.lastsUntilDone()
				b.settles()
				b.reads("PAY-AC25", b.opens(ada, thePlan), "Until March 31 you keep the Big plan.", "From April 1 it is the Small plan.")
				b.is("PAY-AC25 at Stripe it is", b.stripeHas(), "big; then small")
				if at := b.stripe.Does("GET", "subscriptions/"+is.Subscription)["cancel_at"]; at != nil {
					t.Errorf("PAY-AC25 at Stripe it still ends at %v", at)
				}
				b.is("PAY-AC25 left to be done is", b.changing().Kind, "")
				for _, month := range []time.Month{time.April, time.May, time.June, time.July} {
					b.itIs(time.Date(2027, month, 1, 12, 0, 0, 0, time.UTC))
					b.lastsUntilDone()
					b.is(fmt.Sprintf("PAY-R8 on %v 1 at Stripe it is", month), b.status(is.Subscription), "active")
					b.is(fmt.Sprintf("PAY-R8 on %v 1 it has", month), b.gets(0), smallAndAll)
					b.is(fmt.Sprintf("PAY-R8 on %v 1 paid is", month), b.money(is.Customer), fmt.Sprintf("%d taken, 0 back", 2+month-time.April))
				}
			})
		})
	}
}

// newCustomers are the customers that were made at Stripe, the oldest first.
func (b *buyer) newCustomers() (all []string) {
	b.t.Helper()
	rows, _ := b.stripe.Does("GET", "customers", "limit", "100")["data"].([]any)
	for _, one := range rows {
		all = append([]string{one.(map[string]any)["id"].(string)}, all...)
	}
	return all
}

// isDeletedThere has the customer of organization 0 deleted at Stripe, and the service know it. It gives
// the id that is gone.
func (b *buyer) isDeletedThere() (gone string) {
	b.t.Helper()
	gone = b.standing(0).Customer
	b.stripe.Deletes(gone)
	b.hearsAll()
	b.lastsUntilDone()
	b.is("PAY-R14 with the customer deleted it has", b.gets(0), onStart)
	return gone
}

// buysOnceMore goes on to payment, pays, and is back with the plan.
func (b *buyer) buysOnceMore(what string, g got, gone ...string) {
	b.t.Helper()
	p := b.ofStripe(what, g)
	b.onlyOpen(what, p.id)
	b.paysOn(p)
	b.follows(ada, p.back)
	b.hearsAll()
	b.lastsUntilDone()
	b.is(what+" it has", b.gets(0), smallAndAll)
	is := b.standing(0)
	for _, one := range gone {
		if is.Customer == "" || is.Customer == one {
			b.t.Errorf("%s it stands with the customer %q, and %q was deleted", what, is.Customer, one)
		}
	}
	b.is(what+" at Stripe it is", b.status(is.Subscription), "active")
	b.is(what+" the new customer has", b.money(is.Customer), "1 taken, 0 back")
}

// TestWhoeverWasDeletedAtStripeBuysAgain: Stripe gives the deleted customer back for the key that made it,
// for a day, and opens no page for it. So there is a new one, one for each that was deleted, whoever
// presses and however often.
func TestWhoeverWasDeletedAtStripeBuysAgain(t *testing.T) { // PAY-AC7, PAY-AC15, PAY-AC37, design E25, phase 3 M2
	t.Parallel()
	const asks = "POST /v1/customers"
	for _, one := range []struct {
		name  string
		after time.Duration
		does  func(b *buyer, gone string)
	}{
		{"at once", 0, func(b *buyer, gone string) { b.buysOnceMore("phase 3 M2", b.goesOn(ada, "small"), gone) }},
		{"three days later", 3 * day, func(b *buyer, gone string) { b.buysOnceMore("phase 3 M2", b.goesOn(ada, "small"), gone) }},
		{"the answer is lost", 0, func(b *buyer, gone string) {
			b.stripe.Meets(asks, stripetest.Lost)
			if g := b.goesOn(ada, "small"); g.code != http.StatusOK || !g.says(noPageNow) || !g.says(nothingWasPaid) {
				b.t.Errorf("PAY-AC10 with the answer lost she is answered %d: %s", g.code, g.words)
			}
			b.buysOnceMore("pressed again", b.presses(ada, "small"), gone)
		}},
		{"Stripe is away for it", 0, func(b *buyer, gone string) {
			b.stripe.Meets(asks, stripetest.Away)
			if g := b.goesOn(ada, "small"); g.code != http.StatusOK || !g.says(noPageNow) {
				b.t.Errorf("PAY-AC10 with Stripe away she is answered %d: %s", g.code, g.words)
			}
			b.buysOnceMore("pressed again", b.presses(ada, "small"), gone)
		}},
		{"the program is another", 0, func(b *buyer, gone string) {
			b.stripe.Meets(asks, stripetest.Lost)
			b.says1("PAY-AC10 with the answer lost", b.goesOn(ada, "small"), noPageNow)
			b.startsAgainAt(b.now().Add(time.Minute))
			b.buysOnceMore("after another start", b.goesOn(ada, "small"), gone)
		}},
		{"two owners at once", 0, func(b *buyer, gone string) {
			answers := make([]got, 2)
			owners := []string{ada, mia}
			for _, who := range owners {
				b.opens(who, b.payFor("small"))
			}
			var both sync.WaitGroup
			for n, who := range owners {
				both.Go(func() { answers[n] = b.presses(who, "small") })
			}
			both.Wait()
			first, second := b.ofStripe("PAY-AC15 of the first owner", answers[0]), b.ofStripe("PAY-AC15 of the second", answers[1])
			if first.id != second.id {
				b.t.Errorf("PAY-AC15 the two are led to %s and %s, want to one page", first.id, second.id)
			}
			b.buysOnceMore("of two at once", answers[0], gone)
		}},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				gone := b.isDeletedThere()
				had := len(b.newCustomers())
				b.goes(one.after)
				one.does(b, gone)
				if made := len(b.newCustomers()) - had; made != 1 {
					t.Errorf("phase 3 M2 %d customers were made, want one", made)
				}
			})
		})
	}
	t.Run("and deleted once more", func(t *testing.T) {
		t.Parallel()
		whoPays(t, "small", func(t *testing.T, b *buyer) {
			var gone []string
			for n := range 3 {
				gone = append(gone, b.isDeletedThere())
				b.buysOnceMore(fmt.Sprintf("phase 3 M2 deleted %d times", n+1), b.goesOn(ada, "small"), gone...)
			}
			if made := len(b.newCustomers()); made != 4 {
				t.Errorf("phase 3 M2 there are %d customers, want 4: one at first, and one for each that was deleted", made)
			}
		})
	})
	t.Run("before anything was paid", func(t *testing.T) {
		t.Parallel()
		atTheTill(t, func(t *testing.T, b *buyer) {
			b.ofStripe("the first way", b.goesOn(ada, "big"))
			gone := b.standing(0).Customer
			b.stripe.Deletes(gone)
			b.buysOnceMore("phase 3 M2", b.goesOn(ada, "small"), gone)
			if made := len(b.newCustomers()); made != 2 {
				t.Errorf("phase 3 M2 there are %d customers, want 2", made)
			}
		})
	})
}

// TestThePageOfTheCardOfADeletedCustomer opens for a new one, from wherever it is pressed: nobody told the
// service yet that the plan has ended with the customer.
func TestThePageOfTheCardOfADeletedCustomer(t *testing.T) { // PAY-AC24, design E25, phase 3 M2
	t.Parallel()
	for _, one := range []struct {
		name string
		path func(b *buyer) string
	}{
		{"on the page of payment", func(*buyer) string { return theCard }},
		{"on the page of a plan", func(b *buyer) string { return b.payFor("big") + "/card" }},
		{"on the page of an extra", func(b *buyer) string { return b.extraPage() + "/card" }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				gone := b.standing(0).Customer
				b.stripe.Deletes(gone)
				for _, who := range []string{ada, mia} {
					if g := b.posts(who, one.path(b)); g.code != http.StatusSeeOther || !strings.HasPrefix(g.to, "https://card.example/p/") {
						t.Errorf("phase 3 M2 %s is answered %d, to %q, want to Stripe's page of the card: %s", who, g.code, g.to, g.words)
					}
				}
				if is, made := b.standing(0).Customer, len(b.newCustomers()); is == gone || made != 2 {
					t.Errorf("phase 3 M2 it stands with the customer %q, %q was deleted, and there are %d", is, gone, made)
				}
				b.hearsAll()
				b.lastsUntilDone()
				b.is("PAY-R14 once it is known it has", b.gets(0), onStart)
				b.buysOnceMore("PAY-AC7", b.goesOn(ada, "small"), gone)
			})
		})
	}
}

// TestADeletedCustomerHoldsNoDeletion of its organization, whether they bought again or not.
func TestADeletedCustomerHoldsNoDeletion(t *testing.T) { // PAY-AC37, design E18, E25, phase 3 M2
	t.Parallel()
	for _, one := range []struct {
		name   string
		before func(b *buyer) (subscription string)
	}{
		{"nobody told of it", func(b *buyer) string {
			is := b.standing(0)
			b.stripe.Deletes(is.Customer)
			return is.Subscription
		}},
		{"it is known", func(b *buyer) string { is := b.standing(0); b.isDeletedThere(); return is.Subscription }},
		{"on the way to pay again", func(b *buyer) string {
			is := b.standing(0)
			b.isDeletedThere()
			b.goesOn(ada, "small")
			return is.Subscription
		}},
		{"they pay again, and cancel", func(b *buyer) string {
			gone := b.isDeletedThere()
			b.buysOnceMore("phase 3 M2", b.goesOn(ada, "small"), gone)
			theyCancel(b) // a plan that goes on holds the deletion, whoever paid for it
			b.lastsUntilDone()
			return b.standing(0).Subscription
		}},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.goes(time.Hour) // or it was paid in the second of the deletion
				subscription := one.before(b)
				b.unheard()
				b.must(b.r.deletes(0))
				b.r.settled()
				b.lastsUntilDone()
				b.nothingOf("PAY-AC37", 0)
				b.is("PAY-AC37 at Stripe it is", b.status(subscription), "canceled")
				b.onlyOpen("once it is deleted", "")
				if all := b.lettersTo(runner); len(all) != 0 {
					t.Errorf("PAY-AC37 whoever runs the service has %q", all)
				}
			})
		})
	}
}

// TestAMissedMonthThatIsGivenUpByHand: whoever runs the service voids the month that is missing, or marks it
// as uncollectible. Then nothing is owed: the notice is gone, the two weeks end nothing, and the next month
// is charged as any other.
func TestAMissedMonthThatIsGivenUpByHand(t *testing.T) { // PAY-R12, PAY-AC27, PAY-AC28, design E11, phase 3 M4
	t.Parallel()
	for _, how := range []string{"void", "mark_uncollectible"} {
		for _, one := range []struct {
			name   string
			days   int
			silent bool            // Stripe's news of it is lost, so the night finds it
			then   stripetest.Card // for the next month
			money  string          // after that
			cards  string          // that were asked until the next month
		}{
			{"on the third day", 2, false, stripetest.Good, "2 taken, 0 back", "4242, 0341 no"},
			{"after the seventh day", 9, false, stripetest.Good, "2 taken, 0 back", "4242, 0341 no, 0341 no"},
			{"and nobody tells", 2, true, stripetest.Good, "2 taken, 0 back", "4242, 0341 no"},
			{"and the next one is missing too", 2, false, stripetest.Refused, "1 taken, 0 back", "4242, 0341 no"},
		} {
			t.Run(how+" "+one.name, func(t *testing.T) {
				t.Parallel()
				s, r, customer, subscription := owing(t, 1, stripetest.Refused)
				notice := func() map[string]any {
					says, err := r.Owed(s.ids[0])("/o/" + s.ids[0])
					s.must(err)
					return says
				}
				s.goesOnTo(r, firstTry.AddDate(0, 0, one.days))
				if notice() == nil {
					t.Fatal("no page says that the month is missing, so this tests nothing")
				}
				toOwners := func() string { // whoever runs the service has an email of their own
					return strings.Join(slices.DeleteFunc(s.toOwners(), func(line string) bool { return strings.Contains(line, runner) }), "\n")
				}
				told := toOwners()
				open := s.stripe.Does("GET", "invoices", "customer", customer, "status", "open")["data"].([]any)
				s.stripe.Does("POST", "invoices/"+open[0].(map[string]any)["id"].(string)+"/"+how)
				if one.silent {
					s.unheard()
				} else {
					s.hears(r)
				}
				s.sleeps(r)
				r.minute()
				s.stillHas("PAY-AC28 given up", subscription)
				if says := notice(); says != nil {
					t.Errorf("PAY-AC28 a page still says %v", says)
				}
				s.by(func(m *service.Main) error {
					left, err := m.Missing(s.ids[0])
					if left != (service.Missing{}) {
						t.Errorf("PAY-AC28 noted is still %+v", left)
					}
					return err
				})
				s.goesOnTo(r, twoWeeks.AddDate(0, 0, 3))
				s.stillHas("PAY-AC27 after the two weeks", subscription)
				s.is("PAY-R12 the cards were", s.cards(customer), one.cards)
				s.is("PAY-R12 the owners were told", toOwners(), told)
				s.isNamed("LCH-R15 nobody paid for the month, and", 0, "paid nothing, has Small and Email")
				s.paysWith(customer, one.then)
				s.at(time.Date(2027, time.March, 1, 11, 5, 0, 0, time.UTC))
				s.hears(r)
				r.minute()
				s.is("PAY-R12 on the next 1st the money is", s.money(customer), one.money)
				s.is("PAY-R12 on the next 1st it has", s.gets(0), hadAll)
				s.isNamed("LCH-R15 on the next 1st", 0, "paid nothing, has Small and Email")
				if missing := notice() != nil; missing != (one.then == stripetest.Refused) {
					t.Errorf("PAY-R12 on the next 1st, that a month is missing is %v", missing)
				}
				if one.then == stripetest.Refused { // which has its own two weeks
					if is := s.standing(0); !is.Failed.Equal(time.Date(2027, time.March, 1, 11, 0, 0, 0, time.UTC)) {
						t.Errorf("PAY-R12 it is missing since %v, want March 1", is.Failed)
					}
				}
			})
		}
	}
}

// TestADiscountByHandDoesNotGoBackAsMoney: of a month that was taken after its organization was deleted all
// that was paid goes back, and what somebody at Stripe had taken off it was paid by nobody.
func TestADiscountByHandDoesNotGoBackAsMoney(t *testing.T) { // PAY-AC37, PAY-R13, phase 3 M8
	t.Parallel()
	for _, known := range []bool{true, false} {
		t.Run(fmt.Sprintf("the service knew of it %v", known), func(t *testing.T) {
			t.Parallel()
			s, r, customer, mended := goesOnAfterADeletion(t, known)
			all := s.stripe.Does("GET", "subscriptions", "customer", customer)["data"].([]any)
			s.stripe.Discounts(all[0].(map[string]any)["id"].(string), 400)
			s.at(noonOfApril)
			mended()
			for range 3 {
				s.sleeps(r)
			}
			s.is("PAY-AC37 the subscription is", s.ofThem(0), "canceled")
			s.is("PAY-AC37 there are", s.money(customer), "2 taken, 1 back")
			s.is("PAY-R13 on the balance is", fmt.Sprint(s.stripe.Does("GET", "customers/"+customer)["balance"]), "0")
			s.hasWritten("of what was taken after the deletion", 1)
		})
	}
}

// TestADiscountOnAPlanAndAnExtraDoesNotGoBackAsMoney: the month is given back in full, which is what was paid for
// both and nothing on the balance.
func TestADiscountOnAPlanAndAnExtraDoesNotGoBackAsMoney(t *testing.T) { // PAY-AC37, PAY-R13, phase 3 M8
	t.Parallel()
	for _, off := range []int64{900, 1000} { // of 1800
		t.Run(fmt.Sprint(off), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			customer, subscription := s.buys(0, "small", "mail")
			s.hears(r)
			r.catchesUp()
			s.isDeleted(0)
			s.stripe.Discounts(subscription, off)
			s.at(noonOfApril)
			for range 3 {
				s.sleeps(r)
			}
			s.is("PAY-AC37 the subscription is", s.ofThem(0), "canceled")
			s.is("PAY-AC37 there are", s.money(customer), "2 taken, 1 back")
			s.is("PAY-R13 of the first month and of April went back", s.back(customer), fmt.Sprintf("0 %d", 1800-off))
			s.is("PAY-R13 on the balance is", fmt.Sprint(s.stripe.Does("GET", "customers/"+customer)["balance"]), "0")
			s.hasWritten("of what was taken after the deletion", 1)
		})
	}
}
