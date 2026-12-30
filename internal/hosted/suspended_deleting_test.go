package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The owner of a suspended organization deletes it (T62 of phase 6). The page to cancel a plan is closed to them, so
// the deletion ends what they pay: nothing goes back for it, and nothing is charged any more. What is expected comes
// from LCH-R14 and the design's E6 and E8, and from PAY-R21 for all that goes with it. The drivers are in
// removing_test.go and look_stops_test.go; suspends, restores and turn are in suspended_money_test.go.

// suspendedOne is a shop of two that have paid and hold something of each kind, of which the first is suspended a
// moment ago: the service has done nothing about that yet.
func suspendedOne(t testing.TB) *shop {
	t.Helper()
	s := paidBy(t, 2, 2, 0)
	s.suspends(0)
	return s
}

// logged is what the log says was done to an organization, by its id.
func (f *folder) logged(n int) (did []string) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		all, err := m.ServiceLog()
		for _, line := range all {
			if line.About == f.ids[n] {
				did = append(did, line.Did+" "+line.End)
			}
		}
		return err
	})
	return did
}

// endedForGood fails unless organization n is gone with all it holds but its lines in the log, what it paid is ended,
// and the money is this now and after two more months.
func (s *shop) endedForGood(r *running, what string, n int, money string) {
	s.t.Helper()
	is := func(when string) {
		s.t.Helper()
		s.is("LCH-R14 "+what+when+" what it paid is", s.ofThem(n), "canceled")
		s.is("LCH-R14 "+what+when+" there are", s.moneyOf(n), money)
	}
	r.nobodyFinds(what, n)
	is("")
	s.goesOnTo(r, time.Date(s.now().Year(), s.now().Month()+2, 1, 12, 0, 0, 0, time.UTC))
	is(", two months on,")
	s.nothingButNews(what, n)
	if did := s.logged(n); !slices.Contains(did, service.DidSuspend+" "+service.EndDone) {
		s.t.Errorf("LCH-R13 %s the log says of it %q, want that it was suspended", what, did)
	}
}

// TestASuspendedOrganizationIsDeletedWithItsPlan, whether the service has paused what it pays or didn't come to that.
// One that is open has to cancel first, as ever.
func TestASuspendedOrganizationIsDeletedWithItsPlan(t *testing.T) { // LCH-R14, PAY-R21, design E6
	t.Parallel()
	for when, paused := range map[string]bool{"once it is paused": true, "before it is paused": false} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			s := suspendedOne(t)
			r := s.opens()
			if paused {
				r.turn()
			}
			if err := r.deletes(1); !errors.Is(err, service.ErrPaidFor) {
				t.Errorf("PAY-AC36 one that is open and pays is answered %v, want %v", err, service.ErrPaidFor)
			}
			s.must(r.deletes(0))
			r.settled()
			r.turn()
			s.endedForGood(r, when+", deleted", 0, "1 taken, 0 back")
			s.is("LCH-R14 the other one is", s.ofThem(1), "active")
			s.is("LCH-R14 the other one has", s.gets(1), onSmall)
			s.is("LCH-R14 the other one has paid", s.moneyOf(1), "3 taken, 0 back")
			s.hasWritten("where an owner deleted it", 0)
		})
	}
}

// TestASuspendedOrganizationIsDeletedWithAnOpenBill: nobody is asked for it any more, not by Stripe's own tries
// either, and not with a card that would pay it.
func TestASuspendedOrganizationIsDeletedWithAnOpenBill(t *testing.T) { // LCH-R14, PAY-AC37, design E8a
	t.Parallel()
	for when, paused := range map[string]bool{"once it is paused": true, "before it is paused": false} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			s, r, customer, _ := owing(t, 1, stripetest.Refused)
			s.at(firstTry.Add(day))
			s.suspends(0)
			if paused {
				r.turn()
			}
			asked := s.cards(customer)
			s.must(r.deletes(0))
			r.settled()
			if open := s.invoices(customer, "open"); len(open) != 0 {
				t.Errorf("LCH-R14 deleted, these can still be paid: %q", open)
			}
			s.paysWith(customer, stripetest.Good)
			s.endedForGood(r, when+", deleted", 0, "1 taken, 0 back")
			s.is("LCH-R14 the cards that were tried are", s.cards(customer), asked)
		})
	}
}

// TestStripeIsAwayAsASuspendedOneIsDeleted: the owner doesn't wait for it, and what is taken before it answers goes
// back, whether it was taken after the deletion or before.
func TestStripeIsAwayAsASuspendedOneIsDeleted(t *testing.T) { // LCH-R14, PAY-AC37, PAY-R16, design E8
	t.Parallel()
	for name, one := range map[string]struct {
		paused  bool      // before Stripe goes away
		deleted time.Time // and it is back on April 3
		money   string
	}{
		"paused, and deleted before the 1st":         {true, marchThe(31, 12, 0), "1 taken, 0 back"},
		"paused, and deleted after the 1st":          {true, aprilFirst.Add(day), "1 taken, 0 back"},
		"not yet paused, and deleted before the 1st": {false, marchThe(31, 12, 0), "2 taken, 1 back"},
		"not yet paused, and deleted after the 1st":  {false, aprilFirst.Add(day), "2 taken, 1 back"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := paidBy(t, 2, 2, 0)
			r := s.opens()
			s.at(marchThe(31, 9, 0))
			if one.paused {
				s.suspends(0)
				r.turn()
			}
			mended := s.stripe.Breaks("* *", stripetest.Away)
			if !one.paused {
				s.suspends(0)
				r.turn()
			}
			if one.deleted.After(aprilFirst) {
				s.goesOnTo(r, aprilFirst)
			}
			s.at(one.deleted)
			s.must(r.deletes(0))
			r.settled()
			r.nobodyFinds("deleted with Stripe away", 0)
			s.goesOnTo(r, aprilFirst.Add(2*day))
			mended()
			s.hears(r)
			s.sleeps(r)
			s.endedForGood(r, "with Stripe back", 0, one.money)
			s.is("LCH-R14 the other one has paid", s.moneyOf(1), "4 taken, 0 back")
		})
	}
}

// TestAPagePaidInTheInstantGoesBackThoughItIsDeleted before the service has heard of the payment.
func TestAPagePaidInTheInstantGoesBackThoughItIsDeleted(t *testing.T) { // LCH-R14, PAY-AC37, design E8
	t.Parallel()
	s, r := opensAt(t, 1, march)
	page, customer := s.opensPage(0)
	s.suspends(0)
	s.at(march.Add(5 * time.Second))
	s.must(s.stripe.Pays(page.URL, stripetest.Good))
	s.at(march.Add(10 * time.Second))
	s.must(r.deletes(0))
	r.settled()
	s.hears(r)
	r.turn()
	s.sleeps(r)
	s.is("LCH-R14 there are", s.money(customer), "1 taken, 1 back")
	s.is("LCH-R14 what was bought is", s.ofThem(0), "canceled")
}

// TestKilledAtEachStepOfDeletingASuspendedOne: the program that is started next has it whole and suspended, or goes on
// to the end of it. Nothing is taken and nothing goes back.
func TestKilledAtEachStepOfDeletingASuspendedOne(t *testing.T) { // LCH-R14, PAY-AC37, PAY-AC32
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop { return suspendedOne(t) }, func(r *running) {
		_ = r.deletes(0)
		r.settled()
		r.LookAtStripe(context.Background()) // as it does a minute later
	}, func(t *testing.T, s *shop) {
		s.t = t
		there := false
		s.by(func(m *service.Main) error {
			is, err := m.Suspended(s.ids[0])
			if errors.Is(err, service.ErrNotFound) {
				return nil
			}
			if there = err == nil; there && is.At.IsZero() {
				t.Error("LCH-R14 with nothing deleted it is open again")
			}
			return err
		})
		r := s.opens()
		if there {
			s.is("LCH-R14 with nothing deleted it holds", s.where(0), "h1 held, m1 in, m2 waits, s1 in")
			s.must(r.deletes(0)) // pressed again
			r.settled()
		} else {
			s.sleeps(r)
		}
		s.endedForGood(r, "after the stop", 0, "1 taken, 0 back")
		s.is("LCH-R14 the other one is", s.ofThem(1), "active")
	})
}

// TestRestoredBeforeTheButton: the question was read while it was suspended. It is open now, so what it pays is
// cancelled first, and it goes on being paid.
func TestRestoredBeforeTheButton(t *testing.T) { // LCH-R14, PAY-AC36
	t.Parallel()
	s := suspendedOne(t)
	r := s.opens()
	r.turn()
	s.restores(0)
	if err := r.deletes(0); !errors.Is(err, service.ErrPaidFor) {
		t.Errorf("PAY-AC36 restored, the button is answered %v, want %v", err, service.ErrPaidFor)
	}
	r.settled()
	s.goesOnTo(r, aprilFirst)
	s.is("LCH-R14 what it pays is", s.ofThem(0), "active")
	s.is("LCH-R14 on the 1st there are", s.moneyOf(0), "2 taken, 0 back")
	s.is("LCH-R14 it has", s.gets(0), onSmall)
}

// TestRestoredAndDeletedAtTheSameMoment is one of the two and all of it: never one that is gone and paid for, nor one
// that is there and whose plan was ended.
func TestRestoredAndDeletedAtTheSameMoment(t *testing.T) { // LCH-R11, LCH-R14, PAY-AC37
	t.Parallel()
	for n := range 6 {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			s := suspendedOne(t)
			r := s.opens()
			r.turn()
			var both sync.WaitGroup
			var restored, deleted error
			both.Go(func() { _, restored = r.base.Restore(s.ids[0], service.By{}) })
			both.Go(func() { deleted = r.deletes(0) })
			both.Wait()
			r.settled()
			switch {
			case deleted == nil:
				if restored != nil && !errors.Is(restored, service.ErrNotFound) {
					t.Errorf("LCH-R11 to restore one that is deleted: %v", restored)
				}
				s.sleeps(r)
				s.endedForGood(r, "deleted", 0, "1 taken, 0 back")
			case errors.Is(deleted, service.ErrPaidFor) && restored == nil:
				s.goesOnTo(r, aprilFirst)
				s.is("LCH-R14 restored, what it pays is", s.ofThem(0), "active")
				s.is("LCH-R14 restored, on the 1st there are", s.moneyOf(0), "2 taken, 0 back")
			default:
				t.Errorf("LCH-R11 both at once: restored %v, deleted %v", restored, deleted)
			}
			if told := s.lettersTo("zz-ada@people.example"); deleted == nil && slices.ContainsFunc(told, func(l string) bool { return strings.Contains(l, "is open again") }) && restored != nil {
				t.Errorf("LCH-R11 it was not restored, and its owner is told so: %q", told)
			}
		})
	}
}
