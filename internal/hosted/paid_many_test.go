package hosted_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Many that pay, a Stripe that is slow, and a program that stops in the middle (T67 of phase 6, LCH-R15): each
// difference is told once all the same, within nights that can be counted. The other tests are in
// paid_differs_test.go.

// ofBig is what is told of one that pays for Small and was moved to Big by hand.
const ofBig = "paid Small, has Big"

// eachIsNamedOnce fails unless this was told of each from one number to before another, and once.
func (s *shop) eachIsNamedOnce(what, told string, from, to int) {
	s.t.Helper()
	for n := from; n < to; n++ {
		s.isNamed(what, n, told)
	}
}

// TestASlowNightGoesOnWhereItStopped: Stripe takes so long that a night comes to three of eight, or to two where a
// difference is read once more before it is told. The next one goes on after them, also in a program that was started
// since. Five nights are enough for that, and too few for nights that each begin one further on than the last.
func TestASlowNightGoesOnWhereItStopped(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for n := range 4 {
		starts, inList := n%2 == 1, n < 2 // or the payments alone show it
		t.Run(fmt.Sprintf("starts anew %v, the list shows it %v", starts, inList), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, 8)
				s.at(s.now().Add(time.Hour))
				told := ofBig
				for _, one := range all {
					if inList {
						s.isMovedByHand(one, "big")
					} else {
						told = ofSmall
						s.isUndone(one, func() { s.changesTo(one, "big") })
					}
				}
				s.unheard()
				anew := func() { r.stops(); r = s.starts(setup{till: slowToSay{s.client}}) }
				anew()
				for range 5 {
					s.sleeps(r)
					if starts {
						anew()
					}
				}
				s.eachIsNamedOnce("LCH-R15 after five nights", told, 0, len(all))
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
			r = s.starts(setup{till: s.clientBy(way)})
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
			s.eachIsNamedOnce("LCH-R15 two nights after the stop", ofBig, 0, organizations)
		})
	}
}

// aRealOne is Stripe as far away as it is: each answer takes its time. It notes when each request of
// the comparison came.
type aRealOne struct {
	to    http.RoundTripper
	takes time.Duration // for each answer

	mu   sync.Mutex
	came []time.Time
}

func (w *aRealOne) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	if r.URL.Path != "/v1/products" && r.URL.Path != "/v1/prices" { // which the night reads before it compares anything
		w.came = append(w.came, time.Now())
	}
	w.mu.Unlock()
	time.Sleep(w.takes)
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

// TestAQuickStripeIsAskedNoMoreThanAllowed: one that answers at once is asked as often in a second as a slow one.
func TestAQuickStripeIsAskedNoMoreThanAllowed(t *testing.T) { // LCH-R15
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r, all := manyPay(t, 30)
		r.stops()
		way := &aRealOne{to: s.stripe.Transport(), takes: time.Millisecond}
		r = s.starts(setup{till: s.clientBy(way), compare: time.Hour})
		s.sleeps(r)
		if len(way.came) < 3*len(all) {
			t.Fatalf("the night asks %d times of %d that paid, so this tests nothing", len(way.came), len(all))
		}
		if most := way.inASecond(); most > allowed {
			t.Errorf("LCH-R15 in one second Stripe was asked %d times, want at most %d", most, allowed)
		}
		r.stops()
	})
}

// TestMoreThanOneEmailNamesAreToldInTheNextNight, each once, and the first email says how many are left.
func TestMoreThanOneEmailNamesAreToldInTheNextNight(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	const many, inOne = 53, 50
	s, r, all := manyPay(t, many)
	r.stops()
	r = s.starts(setup{till: s.client, compare: time.Hour}) // on a slow computer its own time is over before all are looked at
	s.at(s.now().Add(time.Hour))
	for _, one := range all {
		s.isMovedByHand(one, "big")
	}
	s.unheard()
	told := func() (n int) {
		for n0 := range all {
			n += len(s.named(n0))
		}
		return n
	}
	s.sleeps(r)
	if got := told(); got != inOne {
		t.Errorf("LCH-R15 in the first night %d are named, want %d", got, inOne)
	}
	if last := s.hasWritten("LCH-R15 in the first night", 1); !strings.Contains(last, fmt.Sprintf("%d more", many-inOne)) {
		t.Errorf("LCH-R15 the email doesn't say that there are %d more:\n%s", many-inOne, last)
	}
	for range 2 {
		s.sleeps(r)
	}
	s.eachIsNamedOnce("LCH-R15 two nights later", ofBig, 0, many)
}

// isLikeTheFirst writes down one more organization, that pays for what the first one does.
func (s *shop) isLikeTheFirst(id string, n int, customer, subscription string) []string {
	return []string{
		fmt.Sprintf("INSERT INTO organizations (id, name, plan, made_by, made_at) SELECT '%s', 'zz-many', plan, 'zz-%d', made_at FROM organizations WHERE id = '%s'", id, n, s.ids[0]),
		fmt.Sprintf(`INSERT INTO subscriptions (organization_id, customer, subscription, state, prices, paid_until, card_kind, card_brand, card_last4, asked, paid_plan)
			SELECT '%s', '%s', '%s', state, prices, paid_until, card_kind, card_brand, card_last4, asked, paid_plan FROM subscriptions WHERE organization_id = '%s'`, id, customer, subscription, s.ids[0]),
	}
}

// TestSlow_FiveThousandThatPaidOnThe1st: five of them differ by Stripe's list, and of five more the payment alone tells
// it, which are the first ones of that day. Each is told of once within four nights, and in no second Stripe is asked
// for more than it allows.
func TestSlow_FiveThousandThatPaidOnThe1st(t *testing.T) { // LCH-R15, LCH-AC14
	t.Parallel()
	const many, inList, differ = 5000, 5, 10
	synctest.Test(t, func(t *testing.T) {
		s, r := opensAt(t, differ, aprilThe(1, 12, 0))
		one := func(n int) string { return fmt.Sprintf("%08x-0000-4000-8000-000000000000", n*(1<<32/many)) }
		var subscriptions []string
		for n := range s.ids {
			_, subscription := s.buys(n, "small")
			subscriptions = append(subscriptions, subscription)
		}
		s.hears(r)
		r.minute()
		r.stops()
		s.at(s.now().Add(time.Hour))
		for _, one := range subscriptions[inList:] {
			s.isUndone(one, func() { s.changesTo(one, "big") })
		}
		// The others are as the first one is, as if each had been looked at.
		var rows []string
		for n := range many - len(s.ids) {
			customer, subscription := s.stripe.Bought(one(n), stripetest.Good, s.priced("small")...)
			rows = append(rows, s.isLikeTheFirst(one(n), n, customer, subscription)...)
		}
		s.sql(-1, "BEGIN;"+strings.Join(rows, ";")+";COMMIT")
		for _, one := range subscriptions[:inList] {
			s.isMovedByHand(one, "big")
		}
		s.unheard()
		way := &aRealOne{to: s.stripe.Transport(), takes: 50 * time.Millisecond}
		client := s.clientBy(way)
		for range 4 { // each in a program of its own, with the time that the service gives it
			r = s.starts(setup{till: client, compare: time.Hour})
			s.sleeps(r)
			r.stops()
		}
		s.eachIsNamedOnce("LCH-R15 of five thousand, after four nights", ofBig, 0, inList)
		s.eachIsNamedOnce("LCH-AC14 of five thousand, after four nights", ofSmall, inList, differ)
		if most := way.inASecond(); most > allowed {
			t.Errorf("LCH-R15 in one second Stripe was asked %d times, want at most %d", most, allowed)
		}
	})
}
