package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The days on which what is paid begins, goes on and ends (T21 of phase 3), with a clock that is
// held on both sides of 00:00 UTC. Stripe turns a month at 10:00 and charges for it an hour
// later. The driver is in look_test.go and till_test.go.

// turns are the first days of some months: after one of 31 days, of 28 and of 29, and of a year.
var turns = []time.Time{
	time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC), time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
	time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC),
}

// onEachTurn does something in a shop of its own nine days before each of them.
func onEachTurn(t *testing.T, organizations int, do func(s *shop, r *running, turn time.Time)) {
	t.Helper()
	on(t, turns, organizations, do)
}

func on(t *testing.T, turns []time.Time, organizations int, do func(s *shop, r *running, turn time.Time)) {
	t.Helper()
	for _, turn := range turns {
		t.Run(turn.Format(time.DateOnly), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, organizations, turn.AddDate(0, 0, -9))
			do(s, r, turn)
		})
	}
}

// TestAMonthTurnsWithoutAGap: Stripe charges for it later in the day, and here nobody notices,
// whenever somebody looks.
func TestAMonthTurnsWithoutAGap(t *testing.T) { // PAY-R14, PAY-AC30, design E22
	t.Parallel()
	const has = "Small with 470 emails"
	onEachTurn(t, 1, func(s *shop, r *running, turn time.Time) {
		customer, _ := s.buys(0, "small", "mail")
		s.hears(r)
		r.catchesUp()
		for _, at := range []time.Duration{-time.Second, 0, 3*time.Hour + 30*time.Minute, 10*time.Hour - time.Second, 10 * time.Hour, 10*time.Hour + 59*time.Minute, 11 * time.Hour, 24 * time.Hour} {
			s.at(turn.Add(at))
			when := s.now().Format(time.DateTime)
			s.is("design E22 at "+when+" it has", s.gets(0), has)
			s.must(s.lookedAt(r, 0))
			s.is("design E22 looked at at "+when+" it has", s.gets(0), has)
		}
		s.is("PAY-R14 there are", s.money(customer), "2 taken, 0 back")
		s.hears(r)
		r.catchesUp()
		s.is("design E22 with all the news it has", s.gets(0), has)
		if got, want := s.standing(0).PaidUntil, turn.AddDate(0, 1, 0).Add(10*time.Hour); !got.Equal(want) {
			s.t.Errorf("PAY-R14 it is paid until %v, want %v", got, want)
		}
	})
}

// TestStripeIsAwayWhileAMonthTurns, for three days: the plan and the extra go on.
func TestStripeIsAwayWhileAMonthTurns(t *testing.T) { // PAY-R14, PAY-R16, design E22
	t.Parallel()
	const has = "Small with 470 emails"
	onEachTurn(t, 1, func(s *shop, r *running, turn time.Time) {
		customer, _ := s.buys(0, "small", "mail")
		s.hears(r)
		r.catchesUp()
		s.at(turn.Add(-time.Hour))
		mended := s.stripe.Breaks("* *", stripetest.Fails)
		for range 3 {
			s.sleeps(r)
			r.catchesUp()
			s.is("design E22 while Stripe is away, on "+s.now().Format(time.DateOnly)+", it has", s.gets(0), has)
		}
		mended()
		s.sleeps(r)
		s.is("design E22 when Stripe is back it has", s.gets(0), has)
		s.is("PAY-R14 there are", s.money(customer), "2 taken, 0 back")
	})
}

// paysWith has a customer pay with another card from now on.
func (s *shop) paysWith(customer string, card stripetest.Card) {
	s.t.Helper()
	page, err := s.client.CardPage(context.Background(), customer, "https://forms.example/back")
	s.must(err)
	s.stripe.Picks(page, card)
}

// TestAMonthThatIsNotPaidGoesOn for now, and since when is kept. What comes of it is T27's.
func TestAMonthThatIsNotPaidGoesOn(t *testing.T) { // PAY-R14, design E11
	t.Parallel()
	onEachTurn(t, 1, func(s *shop, r *running, turn time.Time) {
		customer, _ := s.buys(0, "small", "mail")
		s.paysWith(customer, stripetest.Poor)
		s.hears(r)
		r.catchesUp()
		s.at(turn.Add(36 * time.Hour))
		s.hears(r)
		r.catchesUp()
		s.is("design E11 with a month that isn't paid it has", s.gets(0), "Small with 470 emails")
		is := s.standing(0)
		if is.State != pay.Late || is.Failed.Before(turn) || is.Failed.After(turn.Add(12*time.Hour)) {
			s.t.Errorf("design E11 kept is state %v, and that a payment is missing since %v: want late, since the 1st", is.State, is.Failed)
		}
	})
}

// TestWhatIsNotedBeginsWithoutStripe: a smaller plan, one without its extra, and a cancellation.
// What was holds until the last second of the month, and what is noted from 00:00 on, by the copy
// alone. Stripe itself turns at 10:00 and still says the old plan until then.
func TestWhatIsNotedBeginsWithoutStripe(t *testing.T) { // PAY-R14, design E9, E22
	t.Parallel()
	const was = "Big with 840 emails"
	noted := []string{onSmall, onBig, onStart}
	for what, away := range map[string]bool{"with Stripe away": true, "with Stripe there": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			days := turns
			if !away { // each of the days is the same by the copy alone
				days = turns[2:4]
			}
			on(t, days, len(noted), func(s *shop, r *running, turn time.Time) {
				ctx := context.Background()
				for n := range noted {
					_, one := s.buys(n, "big", "mail")
					switch n {
					case 0:
						s.must(s.client.ChangeLater(ctx, "wish-0", one, s.priced("small")))
					case 1:
						s.must(s.client.ChangeLater(ctx, "wish-1", one, s.priced("big")))
					case 2:
						s.must(s.client.CancelAtEnd(ctx, "", one))
					}
				}
				s.hears(r)
				r.catchesUp()
				r.looks()
				if away {
					defer s.stripe.Breaks("* *", stripetest.Fails)()
				}
				for _, at := range []time.Duration{-day, -time.Second, 0, 3*time.Hour + 30*time.Minute, 10*time.Hour - time.Second, 10*time.Hour + time.Minute, 2 * day} {
					s.at(turn.Add(at))
					for n, next := range noted {
						want, when := was, s.now().Format(time.DateTime)
						if at >= 0 {
							want = next
						}
						s.is(fmt.Sprintf("design E22 at %s number %d has", when, n), s.gets(n), want)
						if err := s.lookedAt(r, n); err != nil && !away {
							s.t.Error(err)
						}
						s.is(fmt.Sprintf("design E22 looked at at %s number %d has", when, n), s.gets(n), want)
					}
				}
				s.sleeps(r)
				for n, want := range noted {
					s.is(fmt.Sprintf("design E22 after the night number %d has", n), s.gets(n), want)
				}
			})
		})
	}
}

// TestWhatIsTakenBackDoesNotBegin: a cancellation is undone at Stripe before the 1st.
func TestWhatIsTakenBackDoesNotBegin(t *testing.T) { // PAY-R14, PAY-AC30
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, one := s.buys(0, "small")
	s.must(s.client.CancelAtEnd(context.Background(), "", one))
	s.hears(r)
	r.catchesUp()
	if is := s.standing(0); !is.NextAt.Equal(turns[0]) || len(is.Next) != 0 {
		t.Fatalf("design E22 kept is that from %v on it has %v, want nothing from the 1st on", is.NextAt, is.Next)
	}
	s.must(s.client.KeepAsIs(context.Background(), "", one))
	s.hears(r)
	r.catchesUp()
	s.at(turns[0].Add(time.Hour))
	s.is("PAY-AC30 with the cancellation taken back it has", s.gets(0), onSmall)
}

// TestWhatWaitsComesInWithABiggerPlan: the oldest first and up to its number, within a minute,
// with nobody who opens the organization.
func TestWhatWaitsComesInWithABiggerPlan(t *testing.T) { // PAY-R7, PAY-AC14
	t.Parallel()
	s := newShop(t, 1)
	s.sets("small", "submissions=2")
	s.at(march)
	r := s.opens()
	r.catchesUp()
	s.comes(0, 0, march.Add(-3*time.Hour), "m1")
	s.comes(0, 0, march.Add(-2*time.Hour), "s1")
	s.comes(0, 0, march.Add(-time.Hour), "m2", "m3")
	s.buys(0, "small")
	r.looks()
	s.is("PAY-R7 paid, and nobody has looked, there is", s.where(0), "m1 waits, m2 waits, m3 waits, s1 waits")
	s.hears(r)
	r.catchesUp()
	r.looks()
	s.is("PAY-R7 with room for two there is", s.where(0), "m1 in, m2 waits, m3 waits, s1 in")
	r.catchesUp()
	r.looks()
	s.sleeps(r)
	s.is("PAY-R7 looked at again there is", s.where(0), "m1 in, m2 waits, m3 waits, s1 in")
}

// TestALookLetsInWhatWaitsAtOnce, whatever its reason was: whoever is back from the payment page
// sees the messages there and not a minute later.
func TestALookLetsInWhatWaitsAtOnce(t *testing.T) { // PAY-R7, PAY-AC14, review L1
	t.Parallel()
	for what, look := range map[string]func(s *shop, r *running){
		"news":             func(s *shop, r *running) { s.hears(r); r.catchesUp() },
		"back from a page": func(s *shop, r *running) { s.unheard(); s.must(s.lookedAt(r, 0)) },
		"night":            func(s *shop, r *running) { s.unheard(); s.sleeps(r) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := newShop(t, 1)
			s.sets("small", "submissions=2")
			s.sets("big", "submissions=3")
			// Until Stripe is asked it has the plan that was given by hand. A night that waits long
			// for Stripe lets in by that, so it has room for one: the others come in by the look.
			s.by(func(m *service.Main) error {
				_, err := m.SetPlan("theirs", service.PlanChange{Change: hosted.AllOn(20, 20, 1, theirDays)})
				return err
			})
			s.at(march)
			r := s.opens()
			r.catchesUp()
			for n, id := range []string{"m1", "m2", "m3", "m4"} {
				s.comes(0, 0, march.Add(time.Duration(n-9)*time.Hour), id)
			}
			customer, subscription := s.buys(0, "small")
			s.customerIs(0, customer) // as it is before a page opens
			look(s, r)
			s.is("PAY-R7 paid and looked at there is", s.where(0), "m1 in, m2 in, m3 waits, m4 waits")
			s.changesTo(subscription, "big")
			look(s, r)
			s.is("PAY-R7 with a bigger plan there is", s.where(0), "m1 in, m2 in, m3 in, m4 waits")
			r.looks()
			s.is("PAY-R7 a minute later there is", s.where(0), "m1 in, m2 in, m3 in, m4 waits")
		})
	}
}

// TestASendingThatStoppedGoesOnWithAnExtra: ten people and four emails, and then more are paid.
func TestASendingThatStoppedGoesOnWithAnExtra(t *testing.T) { // PAY-R7, PAY-AC17, PAY-AC19
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const people, left = 10, 4
		s := newShop(t, 1)
		s.tells = false // the owner hears of the limit too, which isn't what is counted here
		s.sets("small", "emails=4")
		s.unheard()
		s.from(march)
		s.roundAt(s.now().Add(-time.Hour))
		s.goes(0)
		r := s.starts(setup{till: s.client, clock: time.Now, atOnce: 1})
		r.Start()
		s.goes(time.Minute)
		_, one := s.buys(0, "small")
		s.hears(r)
		s.goes(time.Minute)
		s.writes(0, people)
		s.due(s.now(), 0)
		s.goes(time.Hour)
		if n := len(s.emailsOut()); n != left {
			t.Fatalf("PAY-AC19 with %d emails there went out %d", left, n)
		}
		s.changesTo(one, "small", "mail")
		s.goes(time.Hour)
		if n := len(s.emailsOut()); n != left {
			t.Errorf("PAY-R7 paid, and nobody has looked, there went out %d, want still %d", n, left)
		}
		s.hears(r)
		s.goes(5 * time.Minute)
		s.hasTold("PAY-AC17 minutes after the extra is paid", newsOf(0, people)...)
		s.countsEmails("PAY-AC17 then", 0, people)
		r.stops()
	})
}

// TestWhoeverStopsPayingFallsBackAllTheSame: the owner has another organization on the first
// plan, which stays there too. A third one there is refused.
func TestWhoeverStopsPayingFallsBackAllTheSame(t *testing.T) { // PAY-R14, PAY-D11
	t.Parallel()
	s, r := opensAt(t, 2, march)
	var ends []string
	for n := range 2 {
		_, one := s.buys(n, "small")
		ends = append(ends, one)
	}
	s.hears(r)
	r.catchesUp()
	for n, one := range ends {
		s.at(s.now().Add(time.Hour))
		if n == 0 { // by us or at Stripe, now or on the 1st: the same comes of it
			s.must(s.client.EndNow(context.Background(), "", one))
			s.hears(r)
			r.catchesUp()
			s.is("PAY-D11 the first one has", s.gets(0), onStart)
			s.is("PAY-D11 the second one has", s.gets(1), onSmall)
			continue
		}
		s.must(s.client.CancelAtEnd(context.Background(), "", one))
		s.hears(r)
		r.catchesUp()
	}
	s.at(turns[0])
	for range 2 { // by the clock alone, and after the night
		for n := range 2 {
			s.is(fmt.Sprintf("PAY-D11 at %v number %d has", s.now(), n), s.gets(n), onStart)
		}
		s.by(func(m *service.Main) error {
			o, err := m.Organization(s.ids[0])
			s.must(err)
			if _, err := m.CreateOrganization("Third", o.MadeBy); !errors.Is(err, service.ErrOneOnFirstPlan) {
				t.Errorf("PAY-D11 a third one on the first plan: %v, want it refused", err)
			}
			return nil
		})
		s.sleeps(r)
	}
	for n := range 2 { // also written down, and not only by the clock
		if is := s.standing(n); is.State != pay.Ended {
			t.Errorf("PAY-D11 after the night kept of number %d is state %v, want that it ended", n, is.State)
		}
	}
}

// TestAnExceptionHoldsOverWhatStripeSays: what was agreed on with one customer stays agreed.
func TestAnExceptionHoldsOverWhatStripeSays(t *testing.T) { // design E14
	t.Parallel()
	s, r := opensAt(t, 1, march)
	emails := 7
	s.excepts(0, plan.Change{Emails: &emails})
	_, one := s.buys(0, "small", "mail")
	s.hears(r)
	r.catchesUp()
	s.is("design E14 with an exception it has", s.gets(0), "Small with 7 emails")
	s.must(s.client.EndNow(context.Background(), "", one))
	s.hears(r)
	r.catchesUp()
	s.is("design E14 when it ends it has", s.gets(0), strings.Replace(onStart, "0", "7", 1))
}
