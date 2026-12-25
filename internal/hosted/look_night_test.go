package hosted_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a night costs at Stripe, and what it does when Stripe is slow (review I4 of T21). The
// driver is in look_test.go and till_test.go.

// manyPay is a shop in which so many organizations pay, and it is known here.
func manyPay(t testing.TB, organizations int) (s *shop, r *running, subscriptions []string) {
	t.Helper()
	s, r = opensAt(t, organizations, march)
	for n := range organizations {
		_, one := s.buys(n, "small")
		subscriptions = append(subscriptions, one)
	}
	s.hears(r)
	r.catchesUp()
	return s, r, subscriptions
}

// askedOf are the subscriptions that Stripe was asked about one by one since a request, and how
// many requests there were.
func (s *shop) askedOf(since int) (of map[string]bool, requests int) {
	of = map[string]bool{}
	all := s.stripe.Asked()[since:]
	for _, one := range all {
		if id, single := strings.CutPrefix(one.Path, "/v1/subscriptions/"); single && one.Method == "GET" {
			of[id] = true
		}
	}
	return of, len(all)
}

// TestAQuietNightAsksLittle: Stripe's list says that nothing has changed. Beside it a seventh is
// asked about in full, so that each is once a week, also where the program starts anew each day.
func TestAQuietNightAsksLittle(t *testing.T) { // PAY-AC30, PAY-R16, design E24
	t.Parallel()
	const payers = 14
	s, r, all := manyPay(t, payers)
	week := map[string]bool{}
	for night := range 7 {
		before := len(s.stripe.Asked())
		s.sleeps(r)
		of, requests := s.askedOf(before)
		if len(of) > 5 || requests > payers+4 { // two are a seventh; the list and what is sold are asked for too
			t.Errorf("PAY-AC30 night %d, with %d who pay and nothing new, asks about %d of them, with %d requests", night, payers, len(of), requests)
		}
		for id := range of {
			week[id] = true
		}
		r.stops()
		r = s.opens()
	}
	for n, id := range all {
		if !week[id] {
			t.Errorf("PAY-AC30 in a week of nights nobody asked in full how number %d stands", n)
		}
	}
}

// TestTheNightStopsAskingAStripeThatIsAway or that has too much to do: the others are for the next
// night. The log says so once.
func TestTheNightStopsAskingAStripeThatIsAway(t *testing.T) { // PAY-R16, design E24
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const payers = 8
	for _, tc := range []struct {
		what string
		how  stripetest.Trouble
		most int // are asked about
	}{{"too many questions", stripetest.Busy, 1}, {"no answer", stripetest.Away, 5}, {"failures", stripetest.Fails, 5}} {
		t.Run(tc.what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s, r, all := manyPay(t, payers)
				for _, one := range all {
					s.changesTo(one, "big")
				}
				s.unheard()
				mended := s.stripe.Breaks("GET /v1/subscriptions/*", tc.how)
				before := len(s.stripe.Asked())
				said := ownprocess.Logged(func() { s.sleeps(r) })
				if of, _ := s.askedOf(before); len(of) == 0 || len(of) > tc.most {
					t.Errorf("PAY-R16 with %s the night asks about %d of %d, want %d at most", tc.what, len(of), payers, tc.most)
				}
				if n := strings.Count(said, "Stripe: its subscriptions couldn't be compared"); n != 1 {
					t.Errorf("PAY-R16 with %s the log says %d times that the comparison stopped, want once:\n%s", tc.what, n, said)
				}
				mended()
				s.sleeps(r)
				for n := range payers {
					s.is(fmt.Sprintf("PAY-AC30 the night after %s number %d has", tc.what, n), s.gets(n), onBig)
				}
				r.stops()
			})
		})
	}
}

// TestAStripeThatHangsHoldsNoNight for a minute, however many there are to ask about.
func TestAStripeThatHangsHoldsNoNight(t *testing.T) { // PAY-R16, design E24
	t.Parallel()
	for what, where := range map[string]string{"each one": "GET /v1/subscriptions/*", "the list": "GET /v1/subscriptions", "all": "* *"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, 8) // each has ten seconds for an answer
				for _, one := range all {
					s.changesTo(one, "big")
				}
				s.unheard()
				mended := s.stripe.Breaks(where, stripetest.Never)
				s.nightfall()
				began := time.Now()
				r.round()
				if took := time.Since(began); took >= time.Minute {
					t.Errorf("PAY-R16 the night took %v while Stripe didn't answer", took)
				}
				mended()
				s.sleeps(r)
				s.is("PAY-AC30 the night after it has", s.gets(7), onBig)
				r.stops()
			})
		})
	}
}

// TestTheRestOfTheNightGoesOnBesideStripe: what waits is let in by the limits that are known then,
// and the numbers of the month are taken over, while Stripe still hasn't answered.
func TestTheRestOfTheNightGoesOnBesideStripe(t *testing.T) { // PAY-R16, ORG-AC27
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 1)
		s.sets("small", "submissions=2")
		s.at(march)
		r := s.opens()
		r.catchesUp()
		_, subscription := s.buys(0, "small")
		s.hears(r)
		r.catchesUp()
		s.sql(-1, "DELETE FROM to_look_at") // so that the night has it to do
		s.comes(0, 0, march.Add(-2*time.Hour), "m1")
		s.comes(0, 0, march.Add(-time.Hour), "m2")
		s.comes(0, 0, march, "m3")
		s.changesTo(subscription, "big")
		s.unheard()
		mended := s.stripe.Breaks("GET /v1/subscriptions", stripetest.Never)
		s.nightfall()
		var night sync.WaitGroup
		night.Go(func() { r.Round(t.Context()) })
		support.Passes(5 * time.Second) // Stripe has ten for an answer
		s.is("PAY-R16 while Stripe doesn't answer there is", s.where(0), "m1 in, m2 in, m3 waits")
		if own, main := s.counted(0); own == "" || main != own {
			t.Errorf("ORG-AC27 while Stripe doesn't answer the service counts %q, want %q", main, own)
		}
		night.Wait()
		r.settled()
		s.is("PAY-R16 after the night it has", s.gets(0), onSmall)
		mended()
		s.sleeps(r)
		s.is("PAY-R16 the night after it has", s.gets(0), onBig)
		s.is("PAY-R16 the night after there is", s.where(0), "m1 in, m2 in, m3 in")
		r.stops()
	})
}
