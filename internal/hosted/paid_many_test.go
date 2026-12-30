package hosted_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Many that pay, a Stripe that is slow, and a program that stops in the middle (T67 of phase 6, LCH-R15): each
// difference is told once all the same, within nights that can be counted. The other tests are in
// paid_differs_test.go.

// ofBig is what is told of one that pays for Small and was moved to Big by hand.
const ofBig = "paid Small, has Big"

// eachIsNamedOnce fails unless each of the first so many was told of, and once.
func (s *shop) eachIsNamedOnce(what string, organizations int) {
	s.t.Helper()
	for n := range organizations {
		s.isNamed(what, n, ofBig)
	}
}

// TestASlowNightGoesOnWhereItStopped: Stripe takes so long that a night comes to three of eight. The next one
// begins with the fourth, also in a program that was started since. Three nights are enough for eight, and there
// is one to spare.
func TestASlowNightGoesOnWhereItStopped(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for _, starts := range []bool{false, true} {
		t.Run(fmt.Sprintf("starts anew %v", starts), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, 8)
				s.at(s.now().Add(time.Hour))
				for _, one := range all {
					s.isMovedByHand(one, "big")
				}
				s.unheard()
				anew := func() { r.stops(); r = s.starts(setup{till: slowToSay{s.client}}) }
				anew()
				for range 4 {
					s.sleeps(r)
					if starts {
						anew()
					}
				}
				s.eachIsNamedOnce("LCH-R15 after four nights", len(all))
				r.stops()
			})
		})
	}
}

// TestANightThatIsStoppedGoesOnInTheNext, wherever it was stopped, and nobody is told twice.
func TestANightThatIsStoppedGoesOnInTheNext(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	const organizations = 4
	for stops := 1; stops <= 13; stops += 2 { // a list or two, and three requests for each
		t.Run(fmt.Sprintf("at request %d", stops), func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, organizations)
			s.at(s.now().Add(time.Hour))
			for _, one := range all {
				s.isMovedByHand(one, "big")
			}
			s.unheard()
			r.stops()
			way := &between{to: s.stripe.Transport()}
			client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: way, Now: s.now})
			s.must(err)
			r = s.starts(setup{till: client})
			way.from(func(n int) (cut, lost bool) {
				if n == stops {
					r.work.Stop()
				}
				return n >= stops, false
			})
			s.sleeps(r)
			if came := len(way.requests()); came < stops {
				t.Fatalf("the night asks %d times and was never stopped, so this tests nothing", came)
			}
			r.stops()
			r = s.opens()
			for range 2 {
				s.sleeps(r)
			}
			s.eachIsNamedOnce("LCH-R15 two nights after the stop", organizations)
		})
	}
}

// aRealOne is Stripe as far away as it is: each answer takes its time. It notes when each request came.
type aRealOne struct {
	to http.RoundTripper

	mu   sync.Mutex
	came []time.Time
}

func (w *aRealOne) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.came = append(w.came, time.Now())
	w.mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	return w.to.RoundTrip(r)
}

// inASecond is the most requests that came within any one second.
func (w *aRealOne) inASecond() (most int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	first := 0
	for n, at := range w.came {
		for at.Sub(w.came[first]) >= time.Second {
			first++
		}
		most = max(most, n-first+1)
	}
	return most
}

// allowed is how many requests in a second a night may have. Stripe's own limit is higher, and those who buy
// at that hour have to fit beside it.
const allowed = 25

// isLikeTheFirst writes down one more organization, that pays for what the first one does.
func (s *shop) isLikeTheFirst(id string, n int, customer, subscription string) []string {
	return []string{
		fmt.Sprintf("INSERT INTO organizations (id, name, plan, made_by, made_at) SELECT '%s', 'zz-many', plan, 'zz-%d', made_at FROM organizations WHERE id = '%s'", id, n, s.ids[0]),
		fmt.Sprintf(`INSERT INTO subscriptions (organization_id, customer, subscription, state, prices, paid_until, card_kind, card_brand, card_last4, asked, paid_plan)
			SELECT '%s', '%s', '%s', state, prices, paid_until, card_kind, card_brand, card_last4, asked, paid_plan FROM subscriptions WHERE organization_id = '%s'`, id, customer, subscription, s.ids[0]),
	}
}

// TestSlow_FiveThousandThatPay: five of them differ, far from each other. Each is told of once within four nights,
// and in no second Stripe is asked for more than it allows.
func TestSlow_FiveThousandThatPay(t *testing.T) { // LCH-R15
	t.Parallel()
	const many = 5000
	synctest.Test(t, func(t *testing.T) {
		s, r := opensAt(t, 5, march)
		one := func(n int) string { return fmt.Sprintf("%08x-0000-4000-8000-000000000000", n*(1<<32/many)) }
		var subscriptions []string
		for n := range s.ids {
			_, subscription := s.buys(n, "small")
			subscriptions = append(subscriptions, subscription)
		}
		s.hears(r)
		r.minute()
		r.stops()
		// The others are as the first one is, as if each had been looked at.
		var rows []string
		for n := range many - len(s.ids) {
			customer, subscription := s.stripe.Bought(one(n), stripetest.Good, s.priced("small")...)
			rows = append(rows, s.isLikeTheFirst(one(n), n, customer, subscription)...)
		}
		s.sql(-1, "BEGIN;"+strings.Join(rows, ";")+";COMMIT")
		s.at(s.now().Add(time.Hour))
		for _, one := range subscriptions {
			s.isMovedByHand(one, "big")
		}
		s.unheard()
		way := &aRealOne{to: s.stripe.Transport()}
		client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: way, Now: s.now})
		s.must(err)
		for range 4 { // each in a program of its own
			r = s.starts(setup{till: client})
			s.sleeps(r)
			r.stops()
		}
		s.eachIsNamedOnce("LCH-R15 of five thousand, after four nights", len(s.ids))
		if most := way.inASecond(); most > allowed {
			t.Errorf("LCH-R15 in one second Stripe was asked %d times, want at most %d", most, allowed)
		}
	})
}
