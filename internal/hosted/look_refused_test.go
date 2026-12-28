package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
)

// A look at Stripe while the main database refuses one question of it, and the program goes on
// (T21 of phase 3): the next look or the next night ends the same as if nothing had been. A
// program that stops there is in look_stops_test.go, and the driver in look_test.go.

// TestTheNextLookMakesGoodWhatOneCouldNotAsk, of each question that a look by news asks: nobody
// loses what they paid for, nobody pays twice, no news is dropped that wasn't worked on,
// and whoever runs the service is told once.
func TestTheNextLookMakesGoodWhatOneCouldNotAsk(t *testing.T) { // PAY-AC30, PAY-AC32, PAY-R16, E15
	t.Parallel()
	const most = 45 // questions: each is refused to an organization of its own
	for what, tt := range map[string]struct {
		// makes has something happen at Stripe that is told, and nobody has looked at it.
		makes func(s *shop, r *running, n int) (customer string)
		after func(s *shop, n int, customer, when string)
	}{
		"a first payment": {func(s *shop, r *running, n int) string {
			customer, _ := s.buys(n, "small", "mail")
			s.hears(r)
			return customer
		}, func(s *shop, n int, customer, when string) {
			s.is("PAY-AC30 "+when+" it has", s.gets(n), "Small with 470 emails")
			s.is("PAY-AC30 "+when+" there are", s.money(customer), "1 taken, 0 back")
		}},
		"a second subscription": {func(s *shop, r *running, n int) string {
			customer, _ := s.buys(n, "small")
			s.hears(r)
			r.catchesUp()
			s.at(s.now().Add(time.Hour))
			s.buysAgain(n, customer, "big")
			s.hears(r)
			return customer
		}, func(s *shop, n int, customer, when string) {
			s.is("PAY-AC32 "+when+" it has", s.gets(n), onSmall)
			s.is("PAY-AC32 "+when+" the earlier one is", s.status(s.standing(n).Subscription), "active")
			s.is("PAY-AC32 "+when+" there are", s.money(customer), "2 taken, 1 back")
			told := 0
			for _, one := range s.written() {
				if strings.Contains(one, s.ids[n]) {
					told++
				}
			}
			// Once more rather than never, and only where it went out and that couldn't be noted.
			if told != 1 && !(told == 2 && strings.Contains(when, "SecondTold")) {
				s.t.Errorf("PAY-AC32 %s whoever runs the service was told %d times, want once", when, told)
			}
		}},
		"what a deleted organization paid for": {func(s *shop, r *running, n int) string {
			customer, subscription := s.buys(n, "small")
			s.hears(r)
			r.catchesUp()
			s.isDeleted(n)
			s.changesTo(subscription, "small", "mail")
			s.hears(r)
			return customer
		}, func(s *shop, _ int, customer, when string) {
			going, _ := s.stripe.Does("GET", "subscriptions", "customer", customer)["data"].([]any)
			s.is("design E23 "+when+" at Stripe go on", fmt.Sprint(len(going)), "0")
			if is := s.money(customer); !strings.HasSuffix(is, " 0 back") {
				s.t.Errorf("design E23 %s there are %s", when, is)
			}
		}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, most, march)
			q := dbfail.Watch(t, r.base.DB())
			n, customer := 0, ""
			next := func() { q.Unwatched(func() { customer = tt.makes(s, r, n) }) }
			next()
			q.EachAloneOf(t, 0, 1, func() { r.LookAtStripe(context.Background()) }, func(refused string) {
				who := q.Who()[n] // each organization has the next question refused
				q.Unwatched(func() {
					r.settled()
					r.catchesUp()
					r.catchesUp()
					when := "looked at again, after a look " + refused + ", of " + who + ","
					tt.after(s, n, customer, when)
					if left := s.waits(pay.ACustomer); left != 0 {
						t.Errorf("PAY-AC30 %s %d news still wait", when, left)
					}
				})
				if n++; n == most {
					t.Fatalf("a look asks more than %d questions", most-1)
				}
				next()
			})
			r.settled()
			tt.after(s, n, customer, "with nothing refused")
			if n < 6 {
				t.Errorf("%d questions were refused, so this tests little", n)
			}
		})
	}
}

// TestTheNextNightMakesGoodWhatOneCouldNotAsk, of each place that the comparison asks from: here
// one has paid, one has ended and one was deleted, and none of it ever came as news. Whoever runs
// the service is told once of each that is ended for the deleted one, and of nothing else, a
// question that failed least of all.
func TestTheNextNightMakesGoodWhatOneCouldNotAsk(t *testing.T) { // PAY-AC30, PAY-AC36, PAY-R16, design E23, E24, E15
	t.Parallel()
	const parts = 3
	for part := range parts {
		t.Run(fmt.Sprintf("part %d of %d", part+1, parts), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 3, march)
			_, ends := s.buys(1, "small")
			_, early := s.buys(2, "small")
			s.hears(r)
			r.catchesUp()
			_, first := s.buys(0, "small")
			s.stripe.Does("DELETE", "subscriptions/"+ends)
			s.isDeleted(2)
			s.unheard()
			before := []string{s.gets(0), s.gets(1)}
			s.nightfall()
			db := r.base.DB()
			kept, q := dbfail.Keep(t, db), dbfail.Watch(t, db)
			evening := func() (left string) { // Stripe keeps what a night ended, so each has one to end
				q.Unwatched(func() {
					kept.Back()
					_, left = s.buys(2, "small")
					s.unheard()
				})
				return left
			}
			read := 0
			tells := func(when string, each ...string) { // of each once since it was asked last, and of nothing else
				t.Helper()
				all := s.written()
				news := strings.Join(all[read:], "\n---\n")
				if len(all)-read != len(each) || strings.Count(news, "A payment for nobody\n") != len(each) {
					t.Errorf("design E23 %s whoever runs the service is told %d times, want of %q:\n%s", when, len(all)-read, each, news)
				}
				for _, one := range each {
					if !strings.Contains(news, one) {
						t.Errorf("design E23 %s whoever runs the service isn't told of %s", when, one)
					}
				}
				read = len(all)
			}
			gone := evening()
			q.During(nil, r.round)
			tells("after a good night", early, gone)
			asked := q.Who()
			var places []string
			for _, who := range asked {
				// The files that were look.go.
				if slices.ContainsFunc([]string{"(look.go:", "(look_byhand.go:", "(seconds.go:", "(warnings.go:", "(compare.go:"}, func(in string) bool {
					return strings.Contains(who, in)
				}) && !slices.Contains(places, who) {
					places = append(places, who)
				}
			}
			if len(places) < 10 {
				t.Fatalf("the comparison asks from %d places: %q", len(places), asked)
			}
			for at := part; at < len(places); at += parts {
				who := places[at]
				left := evening()
				if got := []string{s.gets(0), s.gets(1)}; fmt.Sprint(got) != fmt.Sprint(before) {
					t.Fatalf("before the night they have %q, want %q", got, before)
				}
				// By its place: what is let in is asked for beside the look, so its number is another's
				// in another night.
				if !q.Without(who, r.round) {
					t.Errorf("in this night %s asked nothing, so this tests nothing", who)
				}
				q.Unwatched(r.round)
				when := fmt.Sprintf("after a night with the question of %s refused, and a good one,", who)
				s.is("PAY-AC30 "+when+" who has paid has", s.gets(0), onSmall)
				s.is("PAY-AC30 "+when+" whose has ended has", s.gets(1), onStart)
				s.is("design E23 "+when+" what a deleted one paid for is", s.status(left), "canceled")
				s.is("PAY-AC30 "+when+" what was paid is", s.status(first), "active")
				tells(when, left)
			}
			q.Unwatched(r.round)
			tells("a night later")
		})
	}
}
