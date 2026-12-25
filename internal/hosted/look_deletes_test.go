package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a night deletes for good while it isn't known how an organization stands at Stripe
// (second review of T21, C1). Here the plan at first has no messages, so all wait; their last day
// is over, and with what was paid at Stripe there is room for all of them.

const (
	bothIn   = "m1 in, m2 in"
	bothWait = "m1 waits, m2 waits"
)

// slowly is a Stripe that answers right, each page of a list after a while.
type slowly struct {
	hosted.Till
	list time.Duration
}

func (w slowly) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	select {
	case <-time.After(w.list):
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	return w.Till.Subscriptions(ctx, customer, after)
}

// lastDayIsOver is so many organizations whose two messages would go in the next night. The night
// before was a good one, and Stripe was compared in it: that says nothing of the next.
func lastDayIsOver(t *testing.T, organizations int) (*shop, *running) {
	t.Helper()
	s := newShop(t, organizations)
	s.by(func(m *service.Main) error { // the plan that each is on
		_, err := m.SetPlan("theirs", service.PlanChange{Change: hosted.AllOn(20, 20, 0, theirDays)})
		return err
	})
	s.at(march)
	r := s.opens()
	r.catchesUp()
	s.sleeps(r)
	for n := range organizations {
		s.comes(n, 0, s.now().AddDate(0, 0, -40), "m1", "m2")
	}
	return s, r
}

// paysUnnoticed has organization n pay for the big plan, and nobody looks at it. Its customer is
// kept, as it is before a payment page opens. With news it is told, and waits to be looked at.
func (s *shop) paysUnnoticed(r *running, n int, news bool) (subscription string) {
	s.t.Helper()
	customer, subscription := s.buys(n, "big")
	s.customerIs(n, customer)
	if news {
		s.hears(r)
	} else {
		s.unheard()
	}
	s.is("before the night there is", s.where(n), bothWait)
	return subscription
}

// TestNothingIsDeletedForGoodOnAGuess: a bigger plan is paid, and the night hears of it late.
func TestNothingIsDeletedForGoodOnAGuess(t *testing.T) { // PAY-R7, PAY-R16, PAY-AC14, second review C1
	t.Parallel()
	for _, news := range []bool{false, true} {
		for _, takes := range []time.Duration{time.Second, 4 * time.Second} {
			t.Run(fmt.Sprintf("the list takes %v, with news %v", takes, news), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					s, r := lastDayIsOver(t, 1)
					r.stops()
					r = s.starts(setup{till: slowly{s.client, takes}})
					s.paysUnnoticed(r, 0, news)
					s.sleeps(r)
					s.is("PAY-R7 paid, and after the night there is", s.where(0), bothIn)
					r.stops()
				})
			})
		}
		t.Run(fmt.Sprintf("too many questions for a night, with news %v", news), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := lastDayIsOver(t, 1)
				s.paysUnnoticed(r, 0, news)
				mended := s.stripe.Breaks("GET /v1/subscriptions*", stripetest.Busy)
				s.sleeps(r)
				s.is("PAY-R16 paid, and Stripe has too much to do, so there is", s.where(0), bothWait)
				mended()
				s.sleeps(r)
				s.is("PAY-R7 paid, and after a good night there is", s.where(0), bothIn)
				r.stops()
			})
		})
		t.Run(fmt.Sprintf("the program is stopped meanwhile, with news %v", news), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := lastDayIsOver(t, 1)
				r.stops()
				r = s.starts(setup{till: slowly{s.client, 6 * time.Second}})
				s.paysUnnoticed(r, 0, news)
				s.nightfall()
				night := make(chan struct{})
				go func() {
					defer close(night)
					r.Round(t.Context())
				}()
				support.Passes(4 * time.Second) // the night goes on beside Stripe, which isn't done
				r.stops()
				<-night
				s.is("PAY-R7 paid, and stopped in the night there is", s.where(0), bothWait)
				r = s.opens()
				s.sleeps(r)
				s.is("PAY-R7 paid, and after the next night there is", s.where(0), bothIn)
				r.stops()
			})
		})
	}
}

// TestOnlyWhatAPaymentCouldKeepWaitsForStripe: nothing else of a night is held up by a Stripe that
// is away. What waits is kept for everybody until Stripe's list was read: what is known here of who
// paid may be older than the payment. A held message has the days that were written down when it
// came, and no plan makes them more.
func TestOnlyWhatAPaymentCouldKeepWaitsForStripe(t *testing.T) { // PAY-R16, ORG-AC23, second review C1
	t.Parallel()
	t.Run("others", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := lastDayIsOver(t, 2)
			s.paysUnnoticed(r, 1, false)
			long := s.now().AddDate(0, 0, -40)
			for n := range 2 {
				s.holds(n, long, store.Allow(long, 9, 9, theirDays), "h1")
			}
			mended := s.stripe.Breaks("* *", stripetest.Away)
			s.sleeps(r)
			s.is("PAY-R16 with Stripe away, one of which nothing is known has", s.where(0), bothWait)
			s.is("PAY-R16 with Stripe away, one that was on a payment page has", s.where(1), bothWait)
			mended()
			s.sleeps(r)
			s.is("ORG-AC23 with Stripe there again the one that never paid has", s.where(0), "")
			s.is("PAY-R7 with Stripe there again the one that paid has", s.where(1), bothIn)
			r.stops()
		})
	})
	t.Run("one whose subscription alone can't be read", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := lastDayIsOver(t, 2)
			s.customerIs(0, "cus_zz") // was on the payment page, and went away
			one := s.paysUnnoticed(r, 1, false)
			mended := s.stripe.Breaks("GET /v1/subscriptions/"+one, stripetest.Fails)
			s.sleeps(r)
			s.is("ORG-AC23 one that has paid for nothing, as Stripe's list says, has", s.where(0), "")
			s.is("PAY-R16 one that can't be read has", s.where(1), bothWait)
			mended()
			s.sleeps(r)
			s.is("PAY-R7 read again it has", s.where(1), bothIn)
			r.stops()
		})
	})
	t.Run("a service without Stripe", func(t *testing.T) {
		t.Parallel()
		s, r := lastDayIsOver(t, 1)
		r.stops()
		r = s.starts(setup{})
		s.sleeps(r)
		s.is("ORG-AC23 without Stripe there is", s.where(0), "")
	})
	t.Run("a good night", func(t *testing.T) {
		t.Parallel()
		s, r := lastDayIsOver(t, 1)
		customer, subscription := s.buys(0, "small")
		s.sets("small", "submissions=1")
		s.customerIs(0, customer)
		s.sleeps(r)
		s.is("ORG-AC23 the plan that is paid has room for one, so there is", s.where(0), "m1 in")
		s.is("and the subscription is", s.status(subscription), "active")
	})
}

// TestHoweverLongStripeIsAwayNothingIsDeletedOnAGuess, and whoever runs the service is told of it
// once, when nothing could be deleted for seven days. The program is started anew within the week.
func TestHoweverLongStripeIsAwayNothingIsDeletedOnAGuess(t *testing.T) { // PAY-R16, PAY-AC3, second review C1
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r := lastDayIsOver(t, 1)
		s.paysUnnoticed(r, 0, false)
		mended := s.stripe.Breaks("* *", stripetest.Away)
		was := len(s.written()) // that Stripe is away may be told in another email, which is not this one
		var before int          // the emails of the first week
		for n := 1; n <= 14; n++ {
			s.sleeps(r)
			s.is(fmt.Sprintf("PAY-R16 after %d nights there is", n), s.where(0), bothWait)
			switch n {
			case 3:
				r.stops()
				r = s.opens()
			case 7: // six days after the first of them
				if before = len(s.written()); before != was {
					t.Errorf("second review C1 after seven nights there are already %d emails: %q", before-was, s.written()[was:])
				}
			case 8:
				if all := s.written(); len(all) != before+1 {
					t.Errorf("second review C1 seven days after the first such night there came %d emails, want one", len(all)-before)
				} else if last := all[before]; !strings.Contains(last, "Stripe") || !strings.Contains(last, "deleted") {
					t.Errorf("second review C1 the email doesn't say that Stripe is away and that nothing is deleted meanwhile:\n%s", last)
				}
			}
		}
		if all := s.written(); len(all) != before+1 {
			t.Errorf("second review C1 after fourteen nights there came %d emails, want one", len(all)-before)
		}
		mended()
		s.sleeps(r)
		s.is("PAY-R7 with Stripe there again there is", s.where(0), bothIn)
		r.stops()
	})
}

// TestAFolderFromBeforeThePaymentDeletesNothing: it was put back, and knows no customer of the one
// that has paid since, nor any news of it. Stripe's list does.
func TestAFolderFromBeforeThePaymentDeletesNothing(t *testing.T) { // PAY-R7, PAY-R16, ORG-AC31, third review I1
	t.Parallel()
	for what, how := range map[string]stripetest.Trouble{"": 0, "Stripe is away at first": stripetest.Away, "Stripe has too much to do at first": stripetest.Busy, "Stripe hangs at first": stripetest.Never} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := lastDayIsOver(t, 2)
				s.buys(0, "big")
				s.unheard()
				if is := s.standing(0); is.Customer != "" {
					t.Fatalf("its customer is known here, %+v, so this tests nothing", is)
				}
				if what != "" {
					mended := s.stripe.Breaks("GET /v1/subscriptions", how)
					for range 2 {
						s.sleeps(r)
						s.is("PAY-R16 paid, and Stripe's list can't be read, so there is", s.where(0), bothWait)
						s.is("PAY-R16 not paid, and Stripe's list can't be read, so there is", s.where(1), bothWait)
					}
					mended()
				}
				s.sleeps(r)
				s.is("PAY-R7 paid, and after a good night there is", s.where(0), bothIn)
				s.is("ORG-AC23 not paid, and after a good night there is", s.where(1), "")
				r.stops()
			})
		})
	}
}

// TestWhomTheListDoesNotNameWaitsForNobody: once the list was read and the night went through all of
// them, only those that couldn't be read are put off, however many those are.
func TestWhomTheListDoesNotNameWaitsForNobody(t *testing.T) { // ORG-AC23, PAY-R16, third review I1
	t.Parallel()
	for what, how := range map[string]stripetest.Trouble{"a failure": stripetest.Fails, "an answer that makes no sense": stripetest.Garbled} {
		for _, bad := range []int{1, 3, 4} {
			if bad < 4 && how == stripetest.Garbled {
				continue // how many there are is counted the same
			}
			t.Run(fmt.Sprintf("%s for %d", what, bad), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					s, r := lastDayIsOver(t, bad+2)
					s.customerIs(bad+1, "cus_zz") // was on a payment page, and went away
					for n := range bad {
						s.paysUnnoticed(r, n, false)
					}
					mended := s.stripe.Breaks("GET /v1/subscriptions/*", how)
					s.sleeps(r)
					for n := range bad {
						s.is(fmt.Sprintf("PAY-R16 number %d, which has paid and can't be read, has", n), s.where(n), bothWait)
					}
					s.is("ORG-AC23 one that has paid for nothing, as Stripe's list says, has", s.where(bad), "")
					s.is("ORG-AC23 one that was on the payment page and has paid for nothing has", s.where(bad+1), "")
					mended()
					s.sleeps(r)
					for n := range bad {
						s.is(fmt.Sprintf("PAY-R7 read again number %d has", n), s.where(n), bothIn)
					}
					r.stops()
				})
			})
		}
	}
}

// TestMoreNewsThanOneReadingHoldsPutsNobodyOff: the news of others, which can't be looked at, say
// nothing of an organization that Stripe's list has read.
func TestMoreNewsThanOneReadingHoldsPutsNobodyOff(t *testing.T) { // ORG-AC23, PAY-R16, third review I1
	t.Parallel()
	const oneReading = 1000
	synctest.Test(t, func(t *testing.T) {
		s, r := lastDayIsOver(t, 2)
		s.buys(0, "big")
		s.unheard()
		s.by(func(m *service.Main) error {
			for n := range oneReading + 1 {
				if err := m.NoteNews(pay.News{ID: fmt.Sprint("evt_zz", n), Kind: "charge.refunded", About: pay.ACustomer, Payment: fmt.Sprint("pi_zz", n), At: s.now()}); err != nil {
					return err
				}
			}
			return nil
		})
		s.stripe.Breaks("GET /v1/payment_intents/*", stripetest.Fails)
		s.sleeps(r)
		s.is("PAY-R7 paid, and beside so much news there is", s.where(0), bothIn)
		s.is("ORG-AC23 not paid, and beside so much news there is", s.where(1), "")
		r.stops()
	})
}

// TestTheSevenDaysAreDaysAndNoNights: between two rounds a day can be without any, and one round
// that read all of Stripe's list has the days begin anew.
func TestTheSevenDaysAreDaysAndNoNights(t *testing.T) { // PAY-R16, PAY-AC3, third review M2
	t.Parallel()
	t.Run("a round every second day", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := lastDayIsOver(t, 1)
			s.stripe.Breaks("* *", stripetest.Away)
			was := len(s.written())
			for round := range 12 {
				s.at(s.now().Add(day))
				s.sleeps(r)
				want := 0
				if round*2 >= 7 { // days since the first of them
					want = 1
				}
				if came := len(s.written()) - was; came != want {
					t.Errorf("PAY-AC3 %d days after the first round without Stripe there came %d emails, want %d", round*2, came, want)
				}
				s.is("PAY-R16 there is", s.where(0), bothWait)
			}
			r.stops()
		})
	})
	t.Run("one good night among them", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := lastDayIsOver(t, 1)
			was := len(s.written())
			without := func(nights int) {
				mended := s.stripe.Breaks("* *", stripetest.Away)
				for range nights {
					s.sleeps(r)
				}
				mended()
			}
			without(5)
			s.sleeps(r)
			s.comes(0, 0, s.now().AddDate(0, 0, -40), "m3")
			without(7)
			if came := len(s.written()) - was; came != 0 {
				t.Errorf("PAY-AC3 five nights, a good one and six days more: there came %d emails, want none", came)
			}
			without(1)
			if came := len(s.written()) - was; came != 1 {
				t.Errorf("PAY-AC3 seven days after the good night's next there came %d emails, want one", came)
			}
			r.stops()
		})
	})
}

// TestWhomAShortNightHasNotComeToWaits, also where Stripe's list doesn't name it: it stopped at the
// first of them, since there were too many questions, and of each of them a subscription is known
// here.
func TestWhomAShortNightHasNotComeToWaits(t *testing.T) { // PAY-R16, PAY-AC14, third review I1
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const all = 4
		s, r := lastDayIsOver(t, all)
		s.sets("small", "submissions=0") // so that all still wait
		r.catchesUp()
		_, one := s.buys(0, "small")
		paid, err := s.client.Subscription(context.Background(), one)
		s.must(err)
		s.stripe.Does("DELETE", "subscriptions/"+one)
		s.unheard()
		for n := range all {
			s.by(func(m *service.Main) error {
				return m.Settle(s.ids[n], pay.Standing{Subscription: fmt.Sprint("sub_zz", n), Customer: fmt.Sprint("cus_zz", n), State: pay.Active, Prices: paid.Prices, PaidUntil: s.now().AddDate(0, 0, 9), Asked: s.now()})
			})
			s.is(fmt.Sprintf("before the night number %d has", n), s.where(n), bothWait)
		}
		s.stripe.Breaks("GET /v1/subscriptions/*", stripetest.Busy)
		before := len(s.stripe.Asked())
		s.sleeps(r)
		if of, _ := s.askedOf(before); len(of) != 1 {
			t.Errorf("the night asked about %d of them, want one, or this tests nothing", len(of))
		}
		for n := range all {
			s.is(fmt.Sprintf("PAY-R16 after a night that stopped early number %d has", n), s.where(n), bothWait)
		}
		r.stops()
	})
}

// afterTheList is a Stripe whose whole list was just read when something happens, once.
type afterTheList struct {
	hosted.Till
	happens func()
}

func (a afterTheList) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	some, next, err := a.Till.Subscriptions(ctx, customer, after)
	if customer == "" && next == "" && err == nil {
		a.happens()
	}
	return some, next, err
}

// TestWhoeverPaysAfterTheListWasReadLosesNothing: the news of it is there before anything is
// deleted, and names the organization, its customer or its subscription.
func TestWhoeverPaysAfterTheListWasReadLosesNothing(t *testing.T) { // PAY-R7, PAY-AC14, third review I1
	t.Parallel()
	const oneReading = 1000
	pays := func(s *shop, news func(customer string) pay.News) {
		customer, _ := s.buys(0, "big")
		s.customerIs(0, customer) // as it is before a payment page opens
		one := news(customer)
		one.ID, one.Kind, one.About, one.At = "evt_zz", "customer.subscription.created", pay.ACustomer, s.now()
		s.by(func(m *service.Main) error { return m.NoteNews(one) })
	}
	organization := func(s *shop) { pays(s, func(string) pay.News { return pay.News{Organization: s.ids[0]} }) }
	for what, tc := range map[string]struct {
		before, meanwhile func(s *shop)
		then, later       string // after this night, and after the next
	}{
		"news of the organization": {nil, organization, bothWait, bothIn},
		"news of its customer":     {nil, func(s *shop) { pays(s, func(customer string) pay.News { return pay.News{Customer: customer} }) }, bothWait, bothIn},
		"news of its subscription": {func(s *shop) {
			s.by(func(m *service.Main) error {
				return m.Settle(s.ids[0], pay.Standing{Subscription: "sub_zz", Customer: "cus_zz", State: pay.Ended, PaidUntil: s.now().AddDate(0, 0, -9), Asked: s.now()})
			})
		}, func(s *shop) {
			s.by(func(m *service.Main) error {
				return m.NoteNews(pay.News{ID: "evt_zz", Kind: "customer.subscription.updated", About: pay.ACustomer, Subscription: "sub_zz", At: s.now()})
			})
		}, bothWait, ""},
		"news of it behind more than one reading holds": {func(s *shop) {
			s.stripe.Breaks("GET /v1/payment_intents/*", stripetest.Fails)
			s.by(func(m *service.Main) error {
				for n := range oneReading {
					if err := m.NoteNews(pay.News{ID: fmt.Sprint("evt_zy", n), Kind: "charge.refunded", About: pay.ACustomer, Payment: fmt.Sprint("pi_zz", n), At: s.now()}); err != nil {
						return err
					}
				}
				return nil
			})
		}, organization, bothWait, bothIn},
		"news that can't be read": {nil, func(s *shop) {
			organization(s)
			s.sql(-1, "ALTER TABLE stripe_news RENAME TO zz_news")
		}, bothWait, bothIn},
		"news of nobody that is known": {nil, func(s *shop) {
			s.by(func(m *service.Main) error {
				return m.NoteNews(pay.News{ID: "evt_zz", Kind: "charge.refunded", About: pay.ACustomer, Customer: "cus_zz", Payment: "pi_zz", At: s.now()})
			})
		}, "", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := lastDayIsOver(t, 1)
				r.stops()
				if tc.before != nil {
					tc.before(s)
				}
				happened := false
				r = s.starts(setup{till: afterTheList{s.client, sync.OnceFunc(func() { happened = true; tc.meanwhile(s) })}})
				s.sleeps(r)
				if !happened {
					t.Fatal("the list wasn't read, so this tests nothing")
				}
				s.is("PAY-R7 with "+what+" after the list was read there is", s.where(0), tc.then)
				if strings.Contains(what, "can't be read") {
					s.sql(-1, "ALTER TABLE zz_news RENAME TO stripe_news")
				}
				s.unheard()
				s.sleeps(r)
				s.is("PAY-R7 with "+what+" there is after the next night", s.where(0), tc.later)
				r.stops()
			})
		})
	}
}
