package hosted_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What goes wrong between a suspension and the restoring (T62 of phase 6): a program that is killed, a request that
// Stripe does late, and a log that can't be read. The driver is in suspended_money_test.go.

// TestKilledAsItStopsAndRestoredBeforeTheNextStart, at each step, the one between the pause at Stripe and the line
// that says so among them: it is charged again from the next 1st.
func TestKilledAsItStopsAndRestoredBeforeTheNextStart(t *testing.T) { // LCH-R14, design E8, E8c
	t.Parallel()
	killedAsItStops(t, func(t *testing.T, s *shop, customer, subscription string) {
		s.restores(0)
		r := s.opens()
		r.turn()
		s.pausedIs("design E8c restored", false, subscription)
		if s.standing(0).Paused {
			t.Error("design E8d restored, it is said here to be paused")
		}
		s.goesOnTo(r, aprilFirst)
		s.is("design E8c on the 1st there are", s.money(customer), "2 taken, 0 back")
		s.is("design E8c it has", s.gets(0), onSmall)
		if got := s.ofMoney(0); len(got) == 0 || got[len(got)-1] != service.DidCharge+" "+service.EndDone {
			t.Errorf("design E8 the log says %q, want last that it is charged again", got)
		}
	})
}

// TestALatePauseAfterItIsRestored: what was asked for the suspension, and never answered, lands once it is restored.
// It is charged from the next 1st all the same.
func TestALatePauseAfterItIsRestored(t *testing.T) { // LCH-R14, design E8, E8c
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	lands := s.stripe.Late("POST /v1/subscriptions/*", "pause_collection[behavior]")
	s.suspends(0)
	r.turn()
	s.pausedIs("while Stripe still works on it", false, subscriptions[0])
	s.restores(0)
	r.turn()
	lands()
	s.pausedIs("once it landed", true, subscriptions[0]) // or this tests nothing
	s.goesOnTo(r, march.Add(3*day))
	s.pausedIs("design E8c restored", false, subscriptions[0])
	s.goesOnTo(r, aprilFirst)
	s.is("design E8c on the 1st there are", s.money(customers[0]), "2 taken, 0 back")
}

// TestACopyOfBeforeItWasSuspended is put back: nobody here knows of the suspension any more, and its pause is still at
// Stripe.
func TestACopyOfBeforeItWasSuspended(t *testing.T) { // LCH-R14, design E8, E8c
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	before := filepath.Join(t.TempDir(), "before.db")
	s.sql(-1, "VACUUM INTO '"+before+"'")
	s.suspends(0)
	r.turn()
	s.pausedIs("suspended", true, subscriptions[0]) // or this tests nothing
	r.stops()
	for _, one := range []string{"-wal", "-shm"} {
		if err := os.Remove(s.file(-1) + one); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	s.must(os.Rename(before, s.file(-1)))
	r = s.opens()
	s.goesOnTo(r, march.Add(3*day))
	s.pausedIs("design E8c open, as the copy says", false, subscriptions...)
	s.goesOnTo(r, aprilFirst)
	s.is("design E8c on the 1st there are", s.money(customers[0]), "2 taken, 0 back")
}

// pausesByHand is what somebody does at Stripe, who has no mark of ours to set.
func (s *shop) pausesByHand(subscription string) {
	s.t.Helper()
	s.at(s.now().Add(time.Hour))
	s.stripe.Does("POST", "subscriptions/"+subscription, "pause_collection[behavior]", "void")
}

// TestAPauseSetByHandIsLeftAlone, whatever was suspended and restored around it.
func TestAPauseSetByHandIsLeftAlone(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for name, does := range map[string]func(s *shop, r *running, subscription string){
		"of one that never was suspended": func(s *shop, _ *running, subscription string) { s.pausesByHand(subscription) },
		"before it is suspended": func(s *shop, r *running, subscription string) {
			s.pausesByHand(subscription)
			s.suspends(0)
			r.turn()
			s.restores(0)
		},
		"after it was restored": func(s *shop, r *running, subscription string) {
			s.suspends(0)
			r.turn()
			s.restores(0)
			r.turn()
			s.pausesByHand(subscription)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, customers, subscriptions := bothPay(t)
			does(s, r, subscriptions[0])
			r.turn()
			s.goesOnTo(r, march.Add(3*day))
			s.pausedIs("design E8 by hand,", true, subscriptions[0])
			s.goesOnTo(r, aprilFirst)
			s.is("design E8 on the 1st there are", s.money(customers[0]), "1 taken, 0 back")
			s.is("design E8 the other one has", s.money(customers[1]), "2 taken, 0 back")
		})
	}
}

// TestTheLogNamesAPauseSetByHand, for whoever runs the service, and says nothing of one of ours.
func TestTheLogNamesAPauseSetByHand(t *testing.T) { // LCH-R14, design E8
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r, _, subscriptions := bothPay(t)
	s.suspends(1)
	s.pausesByHand(subscriptions[0])
	r.turn()
	said := ownprocess.Logged(func() { s.sleeps(r) })
	for line := range strings.Lines(said) {
		if strings.Contains(line, subscriptions[1]) && strings.Contains(line, "pause") {
			t.Errorf("design E8 the log names our own pause: %s", line)
		}
	}
	if !strings.Contains(said, s.ids[0]) || !strings.Contains(said, subscriptions[0]) || !strings.Contains(said, "pause") {
		t.Errorf("design E8 after a night the log should name the pause of %s for %s:\n%s", subscriptions[0], s.ids[0], said)
	}
}

// TestSuspendedThoughALookFails: whatever Stripe or we can't say of what it has, its charges stop, and go on once it is
// restored.
func TestSuspendedThoughALookFails(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for name, breaks := range map[string]func(s *shop, r *running) (mended func()){
		"what it has isn't ours any more": func(s *shop, r *running) func() {
			s.sets("small", "formward=")
			s.hears(r)
			return func() {} // that stays so
		},
		"it holds what never was sold here": func(s *shop, r *running) func() {
			_, price := s.stripe.Sells("Of another shop", 900, nil)
			it := s.standing(0).Subscription
			if got := s.stripe.Does("POST", "subscriptions/"+it, "items[0][price]", price, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete"); got["error"] != nil {
				s.t.Fatalf("Stripe refuses one more thing in it: %v", got["error"])
			}
			s.hears(r)
			return func() {} // that stays so
		},
		"Stripe refuses what is sold":  func(s *shop, _ *running) func() { return s.stripe.Breaks("GET /v1/products", stripetest.Forbids) },
		"Stripe refuses what was paid": func(s *shop, _ *running) func() { return s.stripe.Breaks("GET /v1/invoices", stripetest.Forbids) },
		"another one of it can't be read": func(s *shop, r *running) func() {
			_, other := s.stripe.Bought(s.ids[0], stripetest.Good, s.price["big"])
			mended := s.stripe.Breaks("GET /v1/subscriptions/"+other, stripetest.Refuses)
			s.hears(r)
			return mended
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, customers, subscriptions := bothPay(t)
			mended := breaks(s, r)
			had := s.money(customers[0])
			r.turn()
			s.at(s.now().Add(time.Minute))
			s.suspends(0)
			r.turn()
			s.goesOnTo(r, march.Add(2*day))
			s.pausedIs("design E8 suspended", true, subscriptions[0])
			s.pausedIs("design E8 the other one", false, subscriptions[1])
			s.goesOnTo(r, aprilFirst)
			s.is("LCH-R14 on the 1st there are", s.money(customers[0]), had)
			mended()
			s.restores(0)
			r.turn()
			s.goesOnTo(r, aprilThe(4, 12, 0))
			s.pausedIs("design E8c restored", false, subscriptions[0])
		})
	}
}

// TestWhatCouldNotGoBackWhileItWasSuspendedGoesOnceItIsRestored: a month was paid all the same, since Stripe could not
// be asked in time, and it takes no paying back until after the opening.
func TestWhatCouldNotGoBackWhileItWasSuspendedGoesOnceItIsRestored(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.at(marchThe(31, 12, 0))
	away := s.stripe.Breaks("* *", stripetest.Away)
	s.suspends(0)
	r.turn()
	s.goesOnTo(r, aprilFirst)
	away()
	s.is("LCH-R14 with Stripe away there are", s.money(customers[0]), "2 taken, 0 back") // or this tests nothing
	refuses := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
	s.goesOnTo(r, aprilThe(2, 13, 0))
	s.pausedIs("design E8 suspended", true, subscriptions[0])
	s.restores(0)
	r.turn()
	refuses()
	s.goesOnTo(r, aprilThe(6, 12, 0))
	s.is("LCH-R14 restored, there are", s.money(customers[0]), "2 taken, 1 back")
	s.is("LCH-R14 of the other one there are", s.money(customers[1]), "2 taken, 0 back")
}

// longLog gives the log more lines than anybody reads at once: of what an agent asks, of organization 0 and another.
func (f *folder) longLog() {
	f.t.Helper()
	f.sql(-1, fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 100100)
		INSERT INTO service_log (at, agent, did, about, ended) SELECT '2027-03-01 00:00:00', 'zz', 'zz-ask', CASE i %% 2 WHEN 0 THEN '%s' ELSE '%s' END, 'done' FROM n`, f.ids[0], f.ids[1]))
}

// TestALongLogHidesNoDeed: it only grows, so one day it is longer than any limit.
func TestALongLogHidesNoDeed(t *testing.T) { // LCH-R11, LCH-R13, LCH-R14, design E8, E9
	t.Parallel()
	s, r, _, subscriptions := bothPay(t)
	s.longLog()
	s.suspends(0)
	r.turn()
	s.pausedIs("design E8 suspended", true, subscriptions[0])
	s.is("design E9 the emails are", strings.Join(s.ofDeeds(), ", "), "zz-ada: suspended")
	s.restores(0)
	r.turn()
	s.pausedIs("design E8c restored", false, subscriptions[0])
	s.is("design E9 the emails are", strings.Join(s.ofDeeds(), ", "), "zz-ada: suspended, zz-ada: open again")
}

// TestALineOfAnotherHoldsNobodyUp: what is no deed isn't read for one, so a line that can't be read is nobody's trouble.
func TestALineOfAnotherHoldsNobodyUp(t *testing.T) { // LCH-R13, LCH-R14, design E8
	t.Parallel()
	s, r, customers, subscriptions := bothPay(t)
	s.sql(-1, "INSERT INTO service_log (at, did, about, ended) VALUES ('zz', 'zz-ask', '"+s.ids[1]+"', 'done')")
	s.suspends(0)
	r.turn()
	s.pausedIs("design E8 suspended", true, subscriptions[0])
	s.is("design E9 the emails are", strings.Join(s.ofDeeds(), ", "), "zz-ada: suspended")
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 on the 1st there are", s.money(customers[0]), "1 taken, 0 back")
	s.is("LCH-R14 the other one has", s.money(customers[1]), "2 taken, 0 back")
}

// TestWithoutTheLogALatePaymentEndsNothing: a payment is missing for longer than two weeks, most of them while the
// organization was suspended. As long as nobody can read how many, no plan ends and nobody is told so.
func TestWithoutTheLogALatePaymentEndsNothing(t *testing.T) { // LCH-R14, design E8a
	t.Parallel()
	s, r, _, subscription := owing(t, 1, stripetest.Refused)
	s.goesOnTo(r, firstTry.Add(3*day))
	s.suspends(0)
	r.turn()
	s.goesOnTo(r, s.now().Add(20*day))
	s.restores(0)
	r.turn()
	told := len(s.toOwners())
	s.sql(-1, "ALTER TABLE service_log RENAME COLUMN at TO zz_at")
	s.goesOnTo(r, s.now().Add(2*day))
	s.is("design E8a without the log it has", s.gets(0), hadAll)
	if got := s.status(subscription); got == "canceled" || got == "unpaid" {
		t.Errorf("design E8a without the log at Stripe it is %s", got)
	}
	for _, one := range s.toOwners()[told:] {
		if strings.Contains(one, "ended") {
			t.Errorf("design E8a without the log an owner is told %q", one)
		}
	}
	s.sql(-1, "ALTER TABLE service_log RENAME COLUMN zz_at TO at")
	s.goesOnTo(r, s.now().Add(8*day)) // ten of the eleven that were left
	s.is("design E8a with the log again it has", s.gets(0), hadAll)
	s.goesOnTo(r, twoWeeks.Add(20*day+12*time.Hour))
	s.is("design E8a once the days that were left are over it has", s.gets(0), onStart)
}

// TestWithoutTheLogNoEmailNamesALastDay: an owner's email about a late payment still waits for the mail server as the days
// of a suspension can't be read. A last day that is too early is worse than an email that comes later.
func TestWithoutTheLogNoEmailNamesALastDay(t *testing.T) { // LCH-R14, design E8a
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	s.people()
	x := s.refusing("zz-ben", errors.New("451 later"))
	customer, _ := s.buys(0, "small", "mail")
	s.paysWith(customer, stripetest.Refused)
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(5 * time.Minute))
	s.suspends(0) // before we hear of it, so that the email is of after
	s.hears(r)
	s.goesOnTo(r, s.now().Add(8*day))
	s.restores(0)
	s.goesOnTo(r, s.now().Add(time.Minute))
	if x.of("zz-ben") == 0 {
		t.Fatal("restored, nobody tried to write to Ben, so this tests nothing")
	}
	ofThePayment := func() (all []string) {
		for _, one := range s.lettersTo("zz-ben@people.example") {
			if strings.Contains(one, "payment") {
				all = append(all, one)
			}
		}
		return all
	}
	s.sql(-1, "ALTER TABLE service_log RENAME COLUMN at TO zz_at")
	x.refuse("")
	r.turn()
	s.sleeps(r)
	if got := ofThePayment(); len(got) != 0 {
		t.Errorf("design E8a without the log he is told %q", got)
	}
	s.sql(-1, "ALTER TABLE service_log RENAME COLUMN zz_at TO at")
	r.turn()
	s.sleeps(r)
	s.sleeps(r)
	if got := ofThePayment(); len(got) != 1 || !strings.Contains(got[0], "On February 23 ") {
		t.Errorf("design E8a with the log again he is told %q, want one email that names February 23, eight days later than without the suspension", got)
	}
}

// TestAnEmailOfALatePaymentWaitsOutASuspension: it was on its way as the organization was suspended, or the payment failed
// just before and we heard of it after. It names a last day that stands still, so it comes once that goes on, and it comes.
func TestAnEmailOfALatePaymentWaitsOutASuspension(t *testing.T) { // LCH-R14, design E8a
	t.Parallel()
	for what, onItsWay := range map[string]bool{"on its way": true, "heard of since": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			s.people()
			x := s.refusing("zz-ben", errors.New("451 later"))
			told := func() int {
				return len(slices.DeleteFunc(s.lettersTo("zz-ben@people.example"), func(one string) bool { return !strings.HasPrefix(one, didNotGo) }))
			}
			if onItsWay {
				s.owes(r, stripetest.Refused)
				if x.of("zz-ben") == 0 {
					t.Fatal("nobody tried to write to Ben, so this tests nothing")
				}
			} else {
				customer, _ := s.buys(0, "small", "mail")
				s.paysWith(customer, stripetest.Refused)
				s.hears(r)
				r.minute()
				s.at(firstTry.Add(5 * time.Minute))
			}
			s.suspends(0)
			x.refuse("")
			if !onItsWay {
				s.hears(r)
			}
			r.minute()
			s.goesOnTo(r, s.now().Add(3*day))
			if got := told(); got != 0 {
				t.Errorf("design E8a while it is suspended he has %d emails about the payment", got)
			}
			s.restores(0)
			s.goesOnTo(r, s.now().Add(2*day))
			if got := told(); got != 1 {
				t.Errorf("design E8a two days after it is restored he has %d emails about the payment, want one: %q", got, s.lettersTo("zz-ben@people.example"))
			}
		})
	}
}
