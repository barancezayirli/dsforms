package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A suspended organization is charged nothing (T62 of phase 6). Every way to be charged that is known has its test
// here. What is expected comes from planning/specs/ready-to-launch.md (LCH-R14), the design's E8 to E9, and
// planning/research/phase-6-stripe-pause.md. The drivers are in till_test.go, look_test.go, failed_test.go and
// changer_test.go. Every name and price is made up. A deed is done by another program, as the command does it, and
// the service comes to it in its next minute.

const itsReason = "It sent spam to people who never asked."

// aprilFirst and mayFirst are after the hour in which Stripe's bill of that day is a draft.
var (
	aprilFirst = aprilThe(1, 12, 0)
	mayFirst   = time.Date(2027, time.May, 1, 12, 0, 0, 0, time.UTC)
	juneFirst  = time.Date(2027, time.June, 1, 12, 0, 0, 0, time.UTC)
)

func (f *folder) suspends(n int) {
	f.t.Helper()
	f.by(func(m *service.Main) error { return didIt(m.Suspend(f.ids[n], itsReason, service.By{})) })
}

func (f *folder) restores(n int) {
	f.t.Helper()
	f.by(func(m *service.Main) error { return didIt(m.Restore(f.ids[n], service.By{})) })
}

func didIt(changed bool, err error) error {
	if err == nil && !changed {
		return errors.New("nothing was changed")
	}
	return err
}

// turn is a minute of the service with all that it does in one.
func (r *running) turn() { r.t.Helper(); r.minute(); r.dues() }

// isPausedThere is whether Stripe has a subscription paused.
func (s *shop) isPausedThere(subscription string) bool {
	s.t.Helper()
	return s.stripe.Does("GET", "subscriptions/"+subscription)["pause_collection"] != nil
}

// copies takes a copy of the main database. putBack ends the program, puts the copy in its place and starts anew.
func (s *shop) copies() (putBack func(r *running) *running) {
	s.t.Helper()
	before := filepath.Join(s.t.TempDir(), "before.db")
	s.sql(-1, "VACUUM INTO '"+before+"'")
	return func(r *running) *running {
		s.t.Helper()
		r.stops()
		for _, one := range []string{"-wal", "-shm"} {
			if err := os.Remove(s.file(-1) + one); err != nil && !errors.Is(err, fs.ErrNotExist) {
				s.t.Fatal(err)
			}
		}
		s.must(os.Rename(before, s.file(-1)))
		return s.opens()
	}
}

// pausedIs fails unless these are paused at Stripe, or none of them.
func (s *shop) pausedIs(what string, want bool, subscriptions ...string) {
	s.t.Helper()
	for _, one := range subscriptions {
		if got := s.isPausedThere(one); got != want {
			s.t.Errorf("%s %s is paused at Stripe: %v, want %v", what, one, got, want)
		}
	}
}

// ofDeeds are the emails about a suspension, as "zz-ada: suspended" and "zz-ada: open again".
func (f *folder) ofDeeds() (all []string) {
	f.outside.mu.Lock()
	defer f.outside.mu.Unlock()
	for _, l := range f.letters {
		for _, one := range []string{"suspended", "open again"} {
			if strings.HasSuffix(l.subject, " is "+one) {
				who, _, _ := strings.Cut(l.to, "@")
				all = append(all, who+": "+one)
			}
		}
	}
	return all
}

// ofMoney is what the log says of the money of organization n, in its order: "stop charges waits".
func (f *folder) ofMoney(n int) (all []string) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		lines, err := m.ServiceLog()
		for _, l := range lines {
			if l.About == f.ids[n] && (l.Did == service.DidStopCharges || l.Did == service.DidCharge) {
				all = append(all, l.Did+" "+l.End)
			}
		}
		return err
	})
	return all
}

func (f *folder) moneyLog(what string, n int, want ...string) {
	f.t.Helper()
	if got := f.ofMoney(n); !slices.Equal(got, want) {
		f.t.Errorf("%s the log says of the money %q, want %q", what, got, want)
	}
}

// bothPay is a shop on 20 March in which both organizations pay for the small plan with an extra.
func bothPay(t testing.TB) (s *shop, r *running, customers, subscriptions []string) {
	t.Helper()
	s, r = opensAt(t, 2, march)
	for n := range s.ids {
		customer, subscription := s.buys(n, "small", "mail")
		customers, subscriptions = append(customers, customer), append(subscriptions, subscription)
	}
	s.hears(r)
	r.turn()
	for n := range s.ids {
		s.is("at first it has", s.gets(n), hadAll)
	}
	s.at(march.Add(time.Hour)) // or it would be bought in the second of the deed
	return s, r, customers, subscriptions
}

// TestASuspendedOrganizationIsNotCharged over a 1st and over two, keeps what it bought, and is charged again from
// the 1st after it was restored. Another one pays as ever.
func TestASuspendedOrganizationIsNotCharged(t *testing.T) { // LCH-R14, design E8, E8c
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	s.pausedIs("LCH-R14 suspended", true, subscriptions[0])
	s.pausedIs("LCH-R14 the other one", false, subscriptions[1])
	if !s.standing(0).Paused || s.standing(1).Paused {
		t.Errorf("design E8d here they are paused %v and %v, want the first alone", s.standing(0).Paused, s.standing(1).Paused)
	}
	s.moneyLog("LCH-R14", 0, service.DidStopCharges+" "+service.EndDone)
	for _, first := range []time.Time{aprilFirst, mayFirst} {
		s.goesOnTo(r, first)
		s.is(fmt.Sprintf("LCH-R14 on %v there are", first), s.money(customers[0]), "1 taken, 0 back")
		s.is(fmt.Sprintf("LCH-R14 on %v it has", first), s.gets(0), hadAll)
		s.is(fmt.Sprintf("LCH-R14 on %v at Stripe it is", first), s.status(subscriptions[0]), "active")
	}
	s.is("LCH-R14 the other one has", s.money(customers[1]), "3 taken, 0 back")

	s.at(mayFirst.AddDate(0, 0, 9))
	s.restores(0)
	r.turn()
	s.pausedIs("LCH-R14 restored", false, subscriptions...)
	if s.standing(0).Paused {
		t.Error("design E8d restored it is still said to be paused")
	}
	s.is("LCH-R14 restored there are", s.money(customers[0]), "1 taken, 0 back")
	s.moneyLog("LCH-R14", 0, service.DidStopCharges+" "+service.EndDone, service.DidCharge+" "+service.EndDone)
	s.goesOnTo(r, juneFirst)
	s.is("LCH-R14 on the next 1st there are", s.money(customers[0]), "2 taken, 0 back")
	s.is("LCH-R14 on the next 1st it has", s.gets(0), hadAll)
	s.is("LCH-R14 the other one has", s.money(customers[1]), "4 taken, 0 back")
}

// TestStripeIsAwayAsItIsSuspended, for days or for one request: it is tried again until it is done. The log says
// what waits, and once, not at each try.
func TestStripeIsAwayAsItIsSuspended(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for how, trouble := range map[string]stripetest.Trouble{"away": stripetest.Away, "the answer is lost": stripetest.Lost, "fails": stripetest.Fails, "busy": stripetest.Busy} {
		for _, match := range []string{"POST /v1/subscriptions/*", "GET /v1/subscriptions/*", "* *"} {
			t.Run(how+", "+match, func(t *testing.T) {
				t.Parallel()
				s, r, customers, subscriptions := bothPay(t)
				waits := func(does func(), paused bool, did string) {
					t.Helper()
					had := s.ofMoney(0)
					mended := s.stripe.Breaks(match, trouble)
					does()
					for range 3 {
						r.turn()
						s.at(s.now().Add(time.Minute))
					}
					s.is("another one meanwhile has", s.gets(1), hadAll)
					mended()
					s.goesOnTo(r, s.now().Add(2*day))
					s.pausedIs("design E8 once Stripe answers", paused, subscriptions[0])
					got := s.ofMoney(0)[len(had):]
					// Where what was asked is done all the same, it may be known at the next look.
					if done := did + " " + service.EndDone; !slices.Equal(got, []string{did + " " + service.EndWaits, done}) && !(slices.Equal(got, []string{done}) && trouble == stripetest.Lost) {
						t.Errorf("design E8 the log says %q, want that it waits and then that it is done, each once", got)
					}
				}
				waits(func() { s.suspends(0) }, true, service.DidStopCharges)
				s.goesOnTo(r, aprilFirst)
				s.is("LCH-R14 on the 1st there are", s.money(customers[0]), "1 taken, 0 back")
				waits(func() { s.restores(0) }, false, service.DidCharge)
				s.goesOnTo(r, mayFirst)
				s.is("LCH-R14 on the 1st after it is restored there are", s.money(customers[0]), "2 taken, 0 back")
				s.is("LCH-R14 the other one has", s.money(customers[1]), "3 taken, 0 back")
			})
		}
	}
}

// TestStripeIsAwayUntilTheMonthIsPaid: it couldn't be paused in time, so the month goes back. To give a whole month
// back ends a plan otherwise, and here it doesn't: the customer did nothing.
func TestStripeIsAwayUntilTheMonthIsPaid(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.at(marchThe(31, 23, 50))
	mended := s.stripe.Breaks("* *", stripetest.Away)
	s.suspends(0)
	r.turn()
	s.at(aprilFirst) // the bank takes the month without us
	r.turn()
	s.is("LCH-R14 while nobody can stop it there are", s.money(customers[0]), "2 taken, 0 back")
	mended()
	s.hears(r)
	s.goesOnTo(r, aprilFirst.Add(2*day))
	s.is("LCH-R14 with Stripe back there are", s.money(customers[0]), "2 taken, 1 back")
	s.is("LCH-R14 the other one has", s.money(customers[1]), "2 taken, 0 back")
	s.pausedIs("LCH-R14 with Stripe back", true, subscriptions[0])
	s.is("LCH-R14 it still has", s.gets(0), hadAll)
	s.is("LCH-R14 at Stripe it is", s.status(subscriptions[0]), "active")
	s.goesOnTo(r, mayFirst)
	s.is("LCH-R14 on the next 1st there are", s.money(customers[0]), "2 taken, 1 back")
	s.restores(0)
	s.goesOnTo(r, juneFirst)
	s.is("LCH-R14 restored there are", s.money(customers[0]), "3 taken, 1 back")
	s.is("LCH-R14 restored it has", s.gets(0), hadAll)
}

// TestEverySubscriptionOfItIsPaused, however many there are, also one that appears while it is suspended or that
// somebody lets go on by hand at Stripe. One of the same customer for another organization is not.
func TestEverySubscriptionOfItIsPaused(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r := opensAt(t, 3, march)
	customer, first := s.buys(0, "small", "mail")
	s.hears(r)
	r.turn()
	_, others := s.buys(1, "small")
	second := s.buysAgain(0, customer, "small")
	theirs := s.buysFor(s.ids[2], customer)
	s.at(march.Add(time.Hour))
	s.suspends(0)
	s.unheard() // nobody tells of the second one, so that it is found by looking
	r.turn()
	s.goesOnTo(r, march.Add(2*day))
	running := func(what string, all ...string) {
		t.Helper()
		for _, one := range all {
			if s.status(one) != "canceled" && !s.isPausedThere(one) {
				t.Errorf("LCH-R14 %s %s runs and is not paused", what, one)
			}
		}
	}
	running("suspended,", first, second)
	s.pausedIs("LCH-R14 one of another organization", false, theirs, others)
	s.is("LCH-R14 it has", s.gets(0), hadAll)

	later := s.buysAgain(0, customer, "small")
	s.stripe.Does("POST", "subscriptions/"+first, "pause_collection", "")
	s.goesOnTo(r, march.Add(4*day))
	running("later,", first, second, later)
	taken := s.cards(customer)
	s.goesOnTo(r, aprilFirst)
	running("on the 1st,", first, second, later)
	// The one of the other organization is of the same customer, and pays.
	if got := strings.Count(s.cards(customer), "4242") - strings.Count(taken, "4242"); got != 1 {
		t.Errorf("LCH-R14 on the 1st %d payments of this customer were taken, want the one for the other organization", got)
	}
}

// TestASecondOneThatCanNotBeEndedIsPaused: another day it is ended and paid back, and until then it charges nothing
// either.
func TestASecondOneThatCanNotBeEndedIsPaused(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, first := s.buys(0, "small", "mail")
	s.hears(r)
	r.turn()
	s.stripe.Breaks(noEnd, stripetest.Refuses)
	second := s.buysAgain(0, customer, "small")
	s.at(march.Add(time.Hour))
	s.suspends(0)
	r.turn()
	s.goesOnTo(r, march.Add(2*day))
	s.pausedIs("LCH-R14 suspended", true, first, second)
	taken := s.cards(customer)
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 on the 1st the cards that were asked are", s.cards(customer), taken)
}

// TestAnOpenPaymentPageIsEnded, where somebody stands on it as their organization is suspended.
func TestAnOpenPaymentPageIsEnded(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for how, breaks := range map[string]func(s *shop){
		"at once": func(*shop) {},
		"Stripe is away the first time": func(s *shop) {
			s.stripe.Meets("POST /v1/checkout/sessions/*/expire", stripetest.Away)
		},
		"the answer is lost": func(s *shop) { s.stripe.Meets("POST /v1/checkout/sessions/*/expire", stripetest.Lost) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			page, customer := s.opensPage(0)
			other, _ := s.opensPage(1)
			had := s.gets(0)
			breaks(s)
			s.suspends(0)
			r.turn()
			s.at(s.now().Add(10 * time.Minute))
			r.turn()
			s.isClosed("once it is suspended", page)
			s.is("LCH-R14 the page of another one is", s.pageIs(other), "open")
			s.is("LCH-R14 there are", s.money(customer), "0 taken, 0 back")
			s.is("LCH-R14 it has", s.gets(0), had)
		})
	}
}

// TestAPagePaidInTheInstantIsPaidBack: whether the deed or the payment was first, by a moment, and whether Stripe
// tells of it or not. A plan that was paid and seen before stays (LCH-R14: nothing of before goes back).
func TestAPagePaidInTheInstantIsPaidBack(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for how, told := range map[string]bool{"Stripe tells of it": true, "nobody tells of it": false} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			page, customer := s.opensPage(0)
			s.suspends(0)
			s.at(march.Add(5 * time.Second))
			s.must(s.stripe.Pays(page.URL, stripetest.Good)) // before the minute of the service
			if told {
				s.hears(r)
			} else {
				s.unheard()
			}
			r.turn()
			s.goesOnTo(r, march.Add(2*day))
			s.is("LCH-R14 there are", s.money(customer), "1 taken, 1 back")
			s.is("LCH-R14 what was bought is", s.ofThem(0), "canceled")
			hasNot := func(when string) {
				if got := s.gets(0); got == onSmall {
					t.Errorf("LCH-R14 %s it has what was paid back: %s", when, got)
				}
			}
			hasNot("suspended,")
			s.restores(0)
			s.goesOnTo(r, aprilFirst)
			s.is("LCH-R14 restored there are", s.money(customer), "1 taken, 1 back")
			hasNot("restored,")
		})
	}
}

// TestWhatWasPaidBeforeStays, also where the service hears of it only after the deed.
func TestWhatWasPaidBeforeStays(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r := opensAt(t, 1, march)
	page, customer := s.opensPage(0)
	s.must(s.stripe.Pays(page.URL, stripetest.Good))
	s.at(march.Add(time.Minute))
	s.suspends(0)
	s.hears(r)
	r.turn()
	s.goesOnTo(r, aprilFirst)
	s.is("design E8 what was paid before is kept:", s.money(customer), "1 taken, 0 back")
	s.is("design E8 it has", s.gets(0), onSmall)
	s.is("LCH-R14 at Stripe it is", s.ofThem(0), "active")
	s.pausedIs("LCH-R14 and", true, s.standing(0).Subscription)
}

// TestAChangeThatTheBankWaitsForIsEnded, so that it can't be confirmed and paid any more.
func TestAChangeThatTheBankWaitsForIsEnded(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for how, away := range map[string]bool{"at once": false, "with Stripe away for an hour": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.paysWith(b.standing(0).Customer, stripetest.Asks)
				had := b.paid()
				invoice := b.chooses(ada, "big").to
				if !strings.HasPrefix(invoice, "https://invoice.example/") {
					t.Fatalf("it leads to %q, want to the invoice that the bank asks about", invoice)
				}
				mended := func() {}
				if away {
					mended = b.stripe.Breaks("* *", stripetest.Away)
				}
				b.goes(time.Minute)
				b.suspends(0)
				b.goes(time.Hour)
				b.r.minute()
				mended()
				b.goes(time.Hour)
				b.hearsAll()
				b.r.minute()
				b.lastsUntilDone()
				if err := b.stripe.Pays(invoice, ""); err == nil {
					t.Error("LCH-R14 the change can still be confirmed")
				}
				b.itIs(aprilThe(1, 12, 0))
				b.lastsUntilDone()
				if got := b.paid(); got != had {
					t.Errorf("LCH-R14 %d more was taken", got-had)
				}
				b.is("LCH-R14 it has", b.gets(0), onSmall)
				b.is("LCH-R14 Stripe has", b.stripeHas(), "small")
				b.pausedIs("LCH-R14", true, b.standing(0).Subscription)
				b.is("LCH-R14 left to be done is", b.changing().Kind, "")
			})
		})
	}
}

// TestAPressThatLandsAfterItIsSuspended: Stripe works on a request that somebody sent a moment before, and charges
// for it afterwards. That goes back.
func TestAPressThatLandsAfterItIsSuspended(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.itIs(marchThe(24, 16, 0))
		had := b.paid()
		_, form, _ := b.offered(ada, "big")
		lands := b.stripe.Late("POST /v1/subscriptions/*", "items[0][price]")
		b.sends(ada, "big", form)
		b.goes(time.Minute)
		b.suspends(0)
		b.goes(2 * time.Minute)
		lands()
		b.hearsAll()
		for range 3 {
			b.r.minute()
			b.goes(20 * time.Minute)
			b.hearsAll()
		}
		b.theNight()
		if got := b.paid(); got != had {
			t.Errorf("LCH-R14 of what was charged after the deed %d is kept, want all of it back", got-had)
		}
		b.pausedIs("LCH-R14", true, b.standing(0).Subscription)
		b.itIs(aprilThe(1, 12, 0))
		b.lastsUntilDone()
		if got := b.paid(); got != had {
			t.Errorf("LCH-R14 after the 1st %d is kept, want nothing more than before", got-had)
		}
	})
}

// ---- it was late with a payment ----

// tries are the times that a card was tried for this customer.
func (s *shop) tries(customer string) int {
	s.t.Helper()
	return len(strings.Fields(s.cards(customer)))
}

// TestTheDaysOfALatePaymentStandStill: no try, no email and no end while it is suspended, whatever card there is.
// Restored, the days that were left begin.
func TestTheDaysOfALatePaymentStandStill(t *testing.T) { // LCH-R14, design E8a
	t.Parallel()
	// Eight days, and as many as are more than the two weeks. Then a 1st lies in the days that were left.
	for _, stood := range []int{8, 20} {
		t.Run(fmt.Sprint(stood, " days"), func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(3*day))
			s.suspends(0)
			r.turn()
			asked, told := s.cards(customer), len(s.toOwners())-len(s.ofDeeds())
			since := s.now()
			stands := time.Duration(stood) * day
			s.goesOnTo(r, since.Add(stands))
			s.is("design E8a while it is suspended the cards that were tried are", s.cards(customer), asked)
			s.is("design E8a while it is suspended it has", s.gets(0), hadAll)
			if got := s.status(subscription); got == "canceled" || got == "unpaid" {
				t.Errorf("design E8a at Stripe it is %s", got)
			}
			s.is("design E8a the emails of the deed are", strings.Join(s.ofDeeds(), ", "), "zz-ada: suspended")
			if got := len(s.toOwners()) - len(s.ofDeeds()); got != told {
				t.Errorf("design E8a %d emails about the payment came while it was suspended: %q", got-told, s.toOwners())
			}

			s.restores(0)
			r.turn()
			s.goesOnTo(r, s.now().Add(10*day)) // of the eleven that were left
			s.is("design E8a ten days after it is restored it has", s.gets(0), hadAll)
			if s.cards(customer) == asked {
				t.Error("design E8a restored, the open bill is not asked for again")
			}
			s.goesOnTo(r, twoWeeks.Add(stands+12*time.Hour))
			s.is("design E8a once the days that were left are over it has", s.gets(0), onStart)
			s.is("design E8a and at Stripe it is", s.status(subscription), "canceled")
			if open := s.invoices(customer, "open"); len(open) != 0 {
				t.Errorf("design E8a these can still be paid: %q", open)
			}
		})
	}
}

// TestANewCardWhileItIsSuspendedIsTriedOnceItIsRestored, and pays the bill that is for the time before.
func TestANewCardWhileItIsSuspendedIsTriedOnceItIsRestored(t *testing.T) { // LCH-R14, design E8a
	t.Parallel()
	s, r, customer, subscription := owing(t, 1, stripetest.Refused)
	s.suspends(0)
	r.turn()
	asked := s.cards(customer)
	s.at(s.now().Add(day))
	s.paysWith(customer, stripetest.Good)
	if len(s.stripe.News()) > s.told {
		s.hears(r)
	}
	s.goesOnTo(r, firstTry.Add(20*day))
	s.is("design E8a with a new card the cards that were tried are", s.cards(customer), asked)
	s.is("design E8a with a new card there are", s.money(customer), "1 taken, 0 back")
	s.is("design E8a with a new card it has", s.gets(0), hadAll)

	s.restores(0)
	s.goesOnTo(r, s.now().Add(5*day)) // before the next 1st
	s.is("design E8a restored, the bill of before is paid:", s.money(customer), "2 taken, 0 back")
	s.is("design E8a restored it has", s.gets(0), hadAll)
	if is := s.standing(0); !is.Failed.IsZero() {
		t.Errorf("design E8a restored and paid, a payment is said to be missing since %v", is.Failed)
	}
	s.is("design E8a at Stripe it is", s.status(subscription), "active")
}

// ---- what was chosen for the 1st, and what somebody at the bank does ----

func TestWhatWasChosenForThe1stHappensWhileItIsSuspended(t *testing.T) { // LCH-R14, design E8b
	t.Parallel()
	for what, one := range map[string]struct {
		has, noted   string
		gets, stripe string // on the 1st
	}{
		"a smaller plan": {"big", "small", onSmall, "small"},
		"an end":         {"big", "nothing", onStart, "nothing"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.hasNoted(one.noted)
				had := b.paid()
				b.goes(time.Minute)
				b.suspends(0)
				b.goes(2 * time.Minute)
				b.r.minute()
				b.itIs(aprilThe(1, 12, 0))
				b.lastsUntilDone()
				b.is("design E8b on the 1st it has", b.gets(0), one.gets)
				b.is("design E8b on the 1st Stripe has", b.stripeHas(), one.stripe)
				if got := b.paid(); got != had {
					t.Errorf("LCH-R14 on the 1st %d is taken, want nothing", got-had)
				}
				b.restores(0)
				b.goes(2 * time.Minute)
				b.r.minute()
				b.lastsUntilDone()
				b.is("design E8b restored it has", b.gets(0), one.gets)
				b.itIs(time.Date(2027, time.May, 1, 12, 0, 0, 0, time.UTC))
				b.lastsUntilDone()
				want := map[string]int{"small": 1100, "nothing": 0}[one.stripe]
				if got := b.paid() - had; got != want {
					t.Errorf("LCH-R14 on the 1st after it is restored %d is taken, want %d", got, want)
				}
			})
		})
	}
}

// aPointer stands in a letter as it is printed, and is of its button, whose words are printed after it.
var aPointer = regexp.MustCompile(`0x[0-9a-f]+`)

// TestADisputeWhileItIsSuspended stands as it does for one that is open, and charges nothing.
func TestADisputeWhileItIsSuspended(t *testing.T) { // LCH-R14, design E8b
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	for _, customer := range customers {
		s.stripe.Disputes(s.charge(customer, 0))
	}
	s.hears(r)
	s.goesOnTo(r, march.Add(3*day))
	if a, b := s.standing(0), s.standing(1); a.Disputed != b.Disputed || !a.Paused {
		t.Errorf("design E8b suspended it stands disputed %v, paused %v; an open one disputed %v", a.Disputed, a.Paused, b.Disputed)
	}
	s.is("design E8b it has", s.gets(0), s.gets(1))
	s.pausedIs("design E8b", true, subscriptions[0])
	// It has a day by which the bank wants an answer.
	told := func(n int) (all []string) {
		for _, one := range s.lettersTo("zz-ada@people.example") {
			if name := fmt.Sprint("zz-name ", n); strings.Contains(one, "disputed") && strings.Contains(one, name) {
				all = append(all, aPointer.ReplaceAllString(strings.NewReplacer(name, "NAME", s.ids[n], "ID").Replace(one), ""))
			}
		}
		return all
	}
	if a, b := told(0), told(1); len(b) == 0 || !slices.Equal(a, b) {
		t.Errorf("design E8b suspended, its owner is told of the dispute %q, want what one of an open one is: %q", a, b)
	}
	taken := strings.Split(s.money(customers[0]), ",")[0]
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 on the 1st there are", strings.Split(s.money(customers[0]), ",")[0], taken)
}

// TestAMonthGivenBackWhileItIsSuspended, by somebody at Stripe, ends what it is for, as in any other.
func TestAMonthGivenBackWhileItIsSuspended(t *testing.T) { // LCH-R14, design E8b
	t.Parallel()
	s, r, customers, _ := bothPay(t)
	s.suspends(0)
	r.turn()
	for _, customer := range customers {
		s.backByHand(customer, s.kept(customer))
	}
	s.hears(r)
	s.goesOnTo(r, march.Add(3*day))
	s.is("design E8b it has what an open one has:", s.gets(0), s.gets(1))
	s.is("design E8b at Stripe it is as an open one:", s.ofThem(0), s.ofThem(1))
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 on the 1st there are", s.money(customers[0]), "1 taken, 1 back")
}

// ---- restored on a 1st, and what follows ----

// TestRestoredAroundThe1st: whenever on that day it is restored, the bill of the day is not charged, and the next
// one is. Until the bill is void the log says what waits.
func TestRestoredAroundThe1st(t *testing.T) { // LCH-R14, design E8c
	t.Parallel()
	for _, one := range []struct {
		at     time.Time
		inTime bool // so that April is paid, as nobody waited for it
		waits  bool
	}{
		{at: marchThe(31, 23, 50), inTime: true},
		{at: aprilThe(1, 0, 5), waits: true},
		{at: aprilThe(1, 9, 59), waits: true},
		{at: aprilThe(1, 10, 30), waits: true},
		{at: aprilThe(1, 11, 5)},
		{at: aprilThe(2, 12, 0)},
	} {
		t.Run(one.at.Format("2 January 15.04"), func(t *testing.T) {
			t.Parallel()
			s, r, customers, subscriptions := bothPay(t)
			s.suspends(0)
			r.turn()
			s.goesOnTo(r, one.at)
			s.restores(0)
			for minute := range 5 {
				r.turn()
				s.pausedIs(fmt.Sprintf("design E8c %d minutes after", minute), one.waits, subscriptions[0])
				s.at(s.now().Add(time.Minute))
			}
			want := []string{service.DidStopCharges + " " + service.EndDone, service.DidCharge + " " + service.EndDone}
			if one.waits {
				s.moneyLog("design E8c meanwhile", 0, want[0], service.DidCharge+" "+service.EndWaits)
				want = slices.Insert(want, 1, service.DidCharge+" "+service.EndWaits)
			}
			s.goesOnTo(r, aprilThe(3, 12, 0))
			s.pausedIs("design E8c two days on", false, subscriptions[0])
			s.moneyLog("design E8c two days on", 0, want...)
			april := map[bool]string{true: "2 taken, 0 back", false: "1 taken, 0 back"}[one.inTime]
			s.is("design E8c for April there are", s.money(customers[0]), april)
			s.goesOnTo(r, mayFirst)
			s.is("design E8c with May there are", s.money(customers[0]), map[bool]string{true: "3 taken, 0 back", false: "2 taken, 0 back"}[one.inTime])
			s.is("design E8c it has", s.gets(0), hadAll)
		})
	}
}

// TestRestoredThe31stWithStripeAwayUntilTheDraft: it has to be paused still when the bill is a draft, or it is
// charged for a month in which it was suspended when it began.
func TestRestoredThe31stWithStripeAwayUntilTheDraft(t *testing.T) { // LCH-R14, design E8c
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	s.at(marchThe(31, 23, 0))
	mended := s.stripe.Breaks("* *", stripetest.Away)
	s.restores(0)
	r.turn()
	s.at(aprilThe(1, 10, 20))
	mended()
	r.turn()
	s.pausedIs("design E8c while the bill is a draft", true, subscriptions[0])
	s.goesOnTo(r, aprilThe(3, 12, 0))
	s.pausedIs("design E8c after it is void", false, subscriptions[0])
	s.is("design E8c for April there are", s.money(customers[0]), "1 taken, 0 back")
	s.goesOnTo(r, mayFirst)
	s.is("design E8c with May there are", s.money(customers[0]), "2 taken, 0 back")
}

// TestABiggerPlanInAMonthThatWasNotCharged costs what the page says, and nothing goes back by mistake.
func TestABiggerPlanInAMonthThatWasNotCharged(t *testing.T) { // LCH-R14, design E8c
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.goes(time.Minute)
		b.suspends(0)
		b.goes(2 * time.Minute)
		b.r.minute()
		b.itIs(aprilThe(1, 12, 0))
		b.itIs(aprilThe(10, 12, 0))
		b.restores(0)
		b.goes(2 * time.Minute)
		b.r.minute()
		b.itIs(aprilThe(16, 10, 0)) // half of April is left
		had := b.paid()
		g, form, _ := b.offered(ada, "big")
		said := b.today(g)
		// As in any month: the rest of the old one is counted against it, 3300 and 1100 for 15 of 30 days.
		if said != 1100 {
			t.Errorf("design E8c the page says %d for today, want 1100", said)
		}
		b.sends(ada, "big", form)
		b.hearsAll()
		b.lastsUntilDone()
		if got := b.paid() - had; got != said {
			t.Errorf("design E8c taken is %d, and the page said %d", got, said)
		}
		b.theNight()
		b.theNight()
		if got := b.paid() - had; got != said {
			t.Errorf("design E8c two nights later %d of it is kept, want %d", got, said)
		}
		b.is("design E8c it has", b.gets(0), onBig)
		b.itIs(mayFirst)
		b.lastsUntilDone()
		if got := b.paid() - had - said; got != 3300 {
			t.Errorf("design E8c in May %d is taken, want 3300", got)
		}
	})
}

// TestAMonthThatWasNotChargedIsShownSo in the list of bills, and no reader takes it for one that is missing.
func TestAMonthThatWasNotChargedIsShownSo(t *testing.T) { // LCH-R14, design E8d
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.goes(time.Minute)
		b.suspends(0)
		b.goes(2 * time.Minute)
		b.r.minute()
		b.itIs(aprilThe(1, 12, 0))
		b.itIs(aprilThe(20, 12, 0))
		b.restores(0)
		b.goes(2 * time.Minute)
		b.r.minute()
		b.theNight()
		g := b.opens(ada, billing)
		b.reads("design E8d", g, "ot charged", "not: closed", "not: not paid", "not: did not go through")
		if got := strings.Count(strings.ToLower(g.words), "not charged"); got != 1 {
			t.Errorf("design E8d %d months are shown as not charged, want April: %s", got, g.words)
		}
		if is := b.standing(0); !is.Failed.IsZero() || is.Paused {
			t.Errorf("design E8d it stands with a payment missing since %v, paused %v", is.Failed, is.Paused)
		}
		b.is("design E8d it has", b.gets(0), onSmall)
	})
}

// ---- more ways to be charged, which the design does not name ----

// TestSuspendedAndRestoredWithinADay any number of times: Stripe keeps the answer of a key for a day.
func TestSuspendedAndRestoredWithinADay(t *testing.T) { // LCH-R14, design E8, E9
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.at(marchThe(31, 12, 0))
	for range 3 {
		s.suspends(0)
		r.turn()
		s.pausedIs("LCH-R14 suspended", true, subscriptions[0])
		s.at(s.now().Add(5 * time.Minute))
		s.restores(0)
		r.turn()
		s.pausedIs("LCH-R14 restored", false, subscriptions[0])
		s.at(s.now().Add(5 * time.Minute))
	}
	s.suspends(0)
	r.turn()
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 on the 1st there are", s.money(customers[0]), "1 taken, 0 back")
}

// TestALateGoOnAfterASecondSuspension: what was asked for the restoring lands once it is suspended again. The next
// look finds it.
func TestALateGoOnAfterASecondSuspension(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	lands := s.stripe.Late("POST /v1/subscriptions/*", "pause_collection")
	s.restores(0)
	r.turn()
	s.suspends(0)
	r.turn()
	lands()
	s.goesOnTo(r, march.Add(3*day))
	s.pausedIs("LCH-R14 suspended again", true, subscriptions[0])
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 on the 1st there are", s.money(customers[0]), "1 taken, 0 back")
}

// TestRestoredAndSuspendedAgainWithStripeAway ends as the last deed says, with nothing of the first left over.
func TestRestoredAndSuspendedAgainWithStripeAway(t *testing.T) { // LCH-R14, design E8, E9
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	mended := s.stripe.Breaks("* *", stripetest.Away)
	for range 2 {
		s.restores(0)
		r.turn()
		s.suspends(0)
		r.turn()
	}
	mended()
	s.goesOnTo(r, march.Add(2*day))
	s.pausedIs("LCH-R14 suspended last", true, subscriptions[0])
	mended = s.stripe.Breaks("* *", stripetest.Away)
	s.restores(0)
	r.turn()
	mended()
	s.goesOnTo(r, march.Add(4*day))
	s.pausedIs("LCH-R14 restored last", false, subscriptions[0])
	s.is("LCH-R14 there are", s.money(customers[0]), "1 taken, 0 back")
}

// killedAsItStops has the program be killed at each step of stopping the charges of an organization that pays, in
// a shop of its own. after has what it is at Stripe.
func killedAsItStops(t *testing.T, after func(t *testing.T, s *shop, customer, subscription string)) {
	t.Helper()
	atStripe := map[*shop][2]string{}
	killedAnywhere(t, func(t *testing.T) *shop {
		s, r := opensAt(t, 1, march)
		customer, subscription := s.buys(0, "small")
		s.hears(r)
		r.turn()
		r.stops()
		s.at(march.Add(time.Hour))
		s.suspends(0)
		made.Lock()
		atStripe[s] = [2]string{customer, subscription}
		made.Unlock()
		return s
	}, func(r *running) { r.minute(); r.LookAtChanges(context.Background()) }, func(t *testing.T, s *shop) {
		made.Lock()
		is := atStripe[s]
		made.Unlock()
		after(t, s, is[0], is[1])
	})
}

// TestKilledAtEachStepOfStoppingTheCharges: the next start goes on where it was. One owner gets one email, and a
// second one only where the program was killed right after it went out.
func TestKilledAtEachStepOfStoppingTheCharges(t *testing.T) { // LCH-R14, design E8, E9
	t.Parallel()
	killedAsItStops(t, func(t *testing.T, s *shop, customer, subscription string) {
		r := s.opens()
		r.turn()
		s.goesOnTo(r, march.Add(2*day))
		s.pausedIs("design E8 after the next start", true, subscription)
		if got := len(s.ofDeeds()); got != 1 && got != 2 {
			t.Errorf("design E9 %d emails went out, want one: %q", got, s.ofDeeds())
		}
		if got := s.ofMoney(0); len(got) == 0 || got[len(got)-1] != service.DidStopCharges+" "+service.EndDone || slices.Index(got, service.DidStopCharges+" "+service.EndDone) != len(got)-1 {
			t.Errorf("design E8 the log says %q, want that it is done, once and last", got)
		}
		s.goesOnTo(r, aprilFirst)
		s.is("LCH-R14 on the 1st there are", s.money(customer), "1 taken, 0 back")
	})
}

// TestAnOrganizationThatPaysNothing is suspended and restored without a word to Stripe, and so is each where Stripe
// isn't set up.
func TestAnOrganizationThatPaysNothing(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r := opensAt(t, 1, march)
	asked := len(s.stripe.Asked())
	s.suspends(0)
	r.turn()
	s.restores(0)
	r.turn()
	for _, one := range s.stripe.Asked()[asked:] {
		if one.Method != "GET" {
			t.Errorf("LCH-R14 Stripe is asked to do something for one that pays nothing: %s %s", one.Method, one.Path)
		}
	}
	s.is("LCH-R11 the emails are", strings.Join(s.ofDeeds(), ", "), "zz-ada: suspended, zz-ada: open again")
}
