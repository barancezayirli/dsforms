package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An organization is deleted (T29 of phase 3): all steps of it, against a Stripe of the tests.
// What is expected comes from PAY-R21, AC36, AC37 and D13 of planning/specs/payments.md, and from
// E18, E23 to E25 of the design. The driver is in background_test.go, till_test.go, look_test.go
// and look_stops_test.go. Every name, number and price is made up.

func called(n int) string { return fmt.Sprint("zz-name ", n) }

// deletes is the button, pressed by the owner of organization n. What it began is still going on.
func (r *running) deletes(n int) error {
	return r.Delete(context.Background(), r.ids[n], called(n), r.ada)
}

// aFile is how the files with everything of an organization are made here.
func aFile(_ context.Context, w io.Writer, _ *service.Main, id string, _ *store.Store) error {
	_, err := fmt.Fprint(w, "everything of ", id)
	return err
}

// files is what stands in one folder of the service.
func (f *folder) files(in string) (names []string) {
	f.t.Helper()
	all, err := os.ReadDir(filepath.Join(f.dir, in))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.t.Fatal(err)
	}
	for _, one := range all {
		names = append(names, one.Name())
	}
	return names
}

// leftOf is everything that is still there of organization n, on the disk and in the main
// database. It is asked with nothing under way.
func (f *folder) leftOf(n int) (left []string) {
	f.t.Helper()
	for _, name := range f.files("orgs") {
		if strings.Contains(name, f.ids[n]) {
			left = append(left, name)
		}
	}
	db, err := support.Open(f.file(-1))
	f.must(err)
	defer db.Close()
	known := f.list(-1, "SELECT id FROM exports")
	for _, name := range f.files("exports") {
		if id, _, _ := strings.Cut(name, "."); !strings.Contains(known, id) {
			left = append(left, "exports/"+name)
		}
	}
	return append(left, dbfail.Left(f.t, db, f.ids[n], called(n))...)
}

func (f *folder) nothingOf(what string, n int) {
	f.t.Helper()
	if left := f.leftOf(n); len(left) > 0 {
		f.t.Errorf("PAY-AC37 %s there is still %q", what, left)
	}
}

// nothingButNews is nothingOf once Stripe has told of it again: its id stands in that news, which
// is forgotten after a month (design §2).
func (f *folder) nothingButNews(what string, n int) {
	f.t.Helper()
	if left := slices.DeleteFunc(f.leftOf(n), func(one string) bool { return one == "stripe_news.organization" }); len(left) > 0 {
		f.t.Errorf("PAY-AC37 %s there is still %q", what, left)
	}
}

// besides is every row of everybody but organization n, and the files with everything of them.
func (f *folder) besides(n int) (all []string) {
	f.t.Helper()
	db, err := support.Open(f.file(-1))
	f.must(err)
	all = dbfail.RowsWithout(f.t, db, f.ids[n], called(n))
	_ = db.Close()
	for i, id := range f.ids {
		if i == n {
			continue
		}
		db, err := support.Open(f.file(i))
		f.must(err)
		for _, row := range dbfail.RowsWithout(f.t, db) {
			all = append(all, fmt.Sprint(i, " ", row))
		}
		_ = db.Close()
		for _, name := range f.files("exports") {
			if body, err := os.ReadFile(filepath.Join(f.dir, "exports", name)); err == nil && string(body) == "everything of "+id {
				all = append(all, "file "+name)
			}
		}
	}
	return all
}

// nobodyFinds fails unless organization n is found by nobody now.
func (r *running) nobodyFinds(what string, n int) {
	r.t.Helper()
	if _, err := r.base.Organization(r.ids[n]); !errors.Is(err, service.ErrNotFound) {
		r.t.Errorf("PAY-AC37 %s it is found: %v", what, err)
	}
	if of, err := r.base.OrganizationAt(fmt.Sprint("f", n)); !errors.Is(err, service.ErrNotFound) {
		r.t.Errorf("PAY-AC37 %s its form is %q's, %v", what, of, err)
	}
}

// ofThem is Stripe's word for each subscription of an organization, the oldest first.
func (s *shop) ofThem(n int) string {
	s.t.Helper()
	all, _ := s.stripe.Does("GET", "subscriptions", "status", "all", "limit", "100")["data"].([]any)
	var out []string
	for _, one := range slices.Backward(all) {
		if o := one.(map[string]any); o["metadata"].(map[string]any)["organization"] == s.ids[n] {
			out = append(out, fmt.Sprint(o["status"]))
		}
	}
	return strings.Join(out, " ")
}

// cancelled is a shop whose organizations have paid for a month, and in which the first one has
// cancelled: that is known here. Each has a file and messages in every place.
func cancelled(t testing.TB, organizations int) *shop {
	return paidBy(t, organizations, organizations, 1)
}

// paidBy is cancelled where so many have paid and the others never have, and where so many of
// those who paid have cancelled. An hour has passed since.
func paidBy(t testing.TB, organizations, payers, ends int) *shop {
	t.Helper()
	s := newShop(t, organizations)
	s.exports = &hosted.ExportOptions{TakeOut: aFile}
	s.at(march)
	r := s.opens()
	r.catchesUp()
	var paid []string
	for n := range payers {
		_, one := s.buys(n, "small")
		paid = append(paid, one)
	}
	for _, one := range paid[:ends] {
		s.must(s.client.CancelAtEnd(context.Background(), "", one))
	}
	s.hears(r)
	r.catchesUp()
	r.looks()
	for n, id := range s.ids { // once nobody looks any more what the plan has room for
		s.comes(n, 2, march.Add(-time.Hour), "m1", "s1", "m2")
		s.holds(n, march.Add(-time.Hour), store.Allow(march, 9, 9, theirDays), "h1")
		// As if each had been asked for at another time: one person has so many at one moment (P1).
		_, _, err := r.base.AskExport(id, s.ada)
		s.must(err)
		_, err = r.files.Of(id)
		s.must(err)
	}
	r.settled()
	r.stops()
	if n := len(s.files("exports")); n != len(s.ids) {
		t.Fatalf("there are %d files, want one of each", n)
	}
	s.at(march.Add(time.Hour))
	return s
}

// TestAnOrganizationIsGoneWithAllItHolds: its database, its file with everything, its rows, and
// what it has at Stripe. Nothing of another changes, and nobody is told anything.
func TestAnOrganizationIsGoneWithAllItHolds(t *testing.T) { // PAY-AC37, PAY-R21, design E18
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s := cancelled(t, 3)
	r := s.opens()
	others, told := s.besides(0), len(s.asTold())
	s.must(r.orgs.Use(context.Background(), s.ids[0], func(*orgs.Org) error { return nil })) // it is open
	s.must(r.deletes(0))
	r.nobodyFinds("once the button was pressed", 0)
	r.settled()
	s.nothingOf("a moment later", 0)
	dbfail.SameRows(t, "PAY-AC37 the others", s.besides(0), others)
	s.is("PAY-AC37 its subscription is", s.ofThem(0), "canceled")
	s.is("PAY-AC37 the others are", s.ofThem(1)+" "+s.ofThem(2), "active active")

	// And nothing that goes on by itself looks for it or brings it back.
	opened := r.ready[s.ids[0]]
	said := ownprocess.Logged(func() {
		s.stripeTellsAll(r)
		r.catchesUp()
		r.looks()
		r.SendMail(context.Background())
		r.settled()
		s.sleeps(r)
	})
	if strings.Contains(said, s.ids[0]) || strings.Contains(said, called(0)) {
		t.Errorf("PAY-AC37 the log speaks of it:\n%s", said)
	}
	if now := r.ready[s.ids[0]]; now != opened {
		t.Errorf("PAY-AC37 afterwards it was opened %d times", now-opened)
	}
	s.nothingButNews("after the next night", 0)
	s.is("PAY-AC37 its subscription is still", s.ofThem(0), "canceled")
	for n := 1; n < 3; n++ {
		s.is(fmt.Sprintf("PAY-AC37 number %d has", n), s.gets(n), onSmall)
	}
	s.hasWritten("where an owner deleted it", 0)
	for _, line := range s.asTold()[told:] {
		if strings.Contains(line, " 0@people.example ") || strings.Contains(line, "hook.example/0 ") {
			t.Errorf("PAY-AC37 of one that is gone somebody was told %q", line)
		}
	}
	s.roundWas("PAY-AC37 the night with one that is gone", s.now())
}

// stripeTellsAll sends what Stripe has to tell, also of what the service did itself. News of one
// that is gone is taken as any other (design E23).
func (s *shop) stripeTellsAll(r *running) {
	s.t.Helper()
	if len(s.stripe.News()) > s.told {
		s.hears(r)
	}
}

// TestKilledAtEachStepOfADeletion: the program that is started next has all of it, or nothing. It
// is never in between for longer than a night, and Stripe ends a subscription and takes money once.
func TestKilledAtEachStepOfADeletion(t *testing.T) { // PAY-AC37, PAY-AC32, design E18
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop { return cancelled(t, 2) }, func(r *running) {
		_ = r.deletes(0)
		r.settled()
		r.LookAtStripe(context.Background()) // as it does a minute later
	}, func(t *testing.T, s *shop) {
		s.t = t
		var there bool
		s.by(func(m *service.Main) error {
			_, err := m.Organization(s.ids[0])
			there = err == nil
			if errors.Is(err, service.ErrNotFound) {
				return nil
			}
			return err
		})
		r := s.opens()
		if there {
			s.is("PAY-AC37 with nothing deleted its subscription is", s.ofThem(0), "active")
			s.is("PAY-AC37 with nothing deleted it holds", s.where(0), "h1 held, m1 in, m2 waits, s1 in")
			if n := len(s.files("exports")); n != 2 {
				t.Errorf("PAY-AC37 with nothing deleted there are %d files, want both", n)
			}
			s.must(r.deletes(0)) // pressed again
			r.settled()
		} else {
			r.nobodyFinds("after the stop", 0)
			s.sleeps(r)
		}
		s.nothingOf("after the next night", 0)
		s.is("PAY-AC37 its subscription is", s.ofThem(0), "canceled")
		s.is("PAY-AC37 the other one's is", s.ofThem(1), "active")
		s.is("PAY-AC37 the other one has", s.gets(1), onSmall)
		if n := len(s.files("exports")); n != 1 || !slices.Contains(s.files("orgs"), s.ids[1]+".db") {
			t.Errorf("PAY-AC37 the other one's files: %q, %q", s.files("exports"), s.files("orgs"))
		}
		s.hasWritten("of what an owner deleted", 0)
	})
}

// TestAStartGoesOnWithADeletion, without waiting for the night.
func TestAStartGoesOnWithADeletion(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	s := cancelled(t, 2)
	s.by(func(m *service.Main) error {
		return errors.Join(m.DeleteOrganization(s.ids[0], called(0), s.ada), m.RoundDone(s.now()))
	})
	r := s.opens()
	r.Start()
	support.Comes(t, "nothing to be left to do", func() (any, bool) {
		all, err := r.base.BeingDeleted()
		return fmt.Sprint(all, err), err == nil && len(all) == 0
	})
	r.stops()
	s.nothingOf("after a start", 0)
	s.is("PAY-AC37 after a start its subscription is", s.ofThem(0), "canceled")
	s.is("PAY-AC37 the other one's is", s.ofThem(1), "active")
}

// TestTheNightFinishesADeletionThatWasCutOff, after each of its steps and however Stripe is that
// night. One that never paid needs no Stripe. One that did waits until its subscription can be
// ended, is found by nobody meanwhile, and holds up no other. No start finishes them here before.
func TestTheNightFinishesADeletionThatWasCutOff(t *testing.T) { // PAY-AC37, PAY-R16, PAY-AC5, design E18
	t.Parallel()
	// The last step that was done, of one that paid and of one that never did.
	steps := []func(s *shop, r *running, n int) error{
		func(s *shop, r *running, n int) error { return r.base.DeleteOrganization(s.ids[n], called(n), s.ada) },
		func(s *shop, r *running, n int) error {
			if one := s.standing(n).Subscription; one != "" {
				return s.client.EndNow(context.Background(), "", one)
			}
			return nil
		},
		func(s *shop, r *running, n int) error { return r.orgs.Remove(s.ids[n]) },
		func(s *shop, r *running, n int) error { return r.files.Drop(s.ids[n]) },
	}
	stays := len(steps)
	never := stays + 1
	for how, stripe := range map[string]struct {
		none   bool                             // the service has no Stripe that night
		breaks func(subscription string) string // the questions it doesn't answer, by that of the one that stays
		by     stripetest.Trouble
		waits  bool // those that paid
	}{
		"with Stripe away": {breaks: func(string) string { return "* *" }, by: stripetest.Away, waits: true},
		"without Stripe":   {none: true, waits: true},
		// It has the list, and stops at the first one that it asks about.
		"with the comparison stopped early": {breaks: func(one string) string { return "GET /v1/subscriptions/" + one }, by: stripetest.Busy},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s := paidBy(t, never+len(steps), never, stays)
			r := s.opens()
			for last := range steps {
				for _, n := range []int{last, never + last} {
					for _, do := range steps[:last+1] {
						s.must(do(s, r, n))
					}
				}
			}
			r.stops()
			other := s.standing(stays).Subscription
			s.changesTo(other, "big") // so that the comparison asks about it
			s.unheard()

			mended := func() {}
			if stripe.none {
				r = s.starts(setup{})
			} else {
				mended = s.stripe.Breaks(stripe.breaks(other), stripe.by)
				r = s.opens()
			}
			asked := len(s.stripe.Asked())
			s.sleeps(r)
			var waiting []string
			for last := range steps {
				s.nothingOf(fmt.Sprintf("%s, of one that never paid, cut off after step %d,", how, last+1), never+last)
				what := fmt.Sprintf("%s, of one that paid, cut off after step %d,", how, last+1)
				r.nobodyFinds(what, last)
				if stripe.waits {
					waiting = append(waiting, s.ids[last])
				} else {
					s.nothingOf(what, last)
					s.is("PAY-AC37 "+what+" the subscription is", s.ofThem(last), "canceled")
				}
			}
			all, err := r.base.BeingDeleted()
			s.must(err)
			var left []string
			for _, one := range all {
				left = append(left, one.ID)
			}
			slices.Sort(left)
			slices.Sort(waiting)
			if !slices.Equal(left, waiting) {
				t.Errorf("PAY-AC37 %s still to be done are %q, want %q", how, left, waiting)
			}
			if n := len(s.stripe.Asked()) - asked; stripe.none && n != 0 {
				t.Errorf("PAY-R4 without Stripe it was asked %d times", n)
			}
			s.is("PAY-AC30 "+how+" nobody came to the one that stays, and it has", s.gets(stays), onSmall)
			r.stops()

			mended()
			r = s.opens()
			s.sleeps(r)
			for n := range steps {
				s.nothingOf("in a night with Stripe", n)
				s.is("PAY-AC37 with Stripe its subscription is", s.ofThem(n), "canceled")
			}
			if n := s.asks("DELETE /v1/subscriptions"); n != len(steps) {
				t.Errorf("PAY-AC37 %d subscriptions were ended, want each of %d once", n, len(steps))
			}
			s.is("PAY-AC37 the one that stays is", s.ofThem(stays), "active")
			s.is("PAY-AC37 the one that stays has", s.gets(stays), onBig)
			s.is("PAY-AC37 the one that stays holds", s.where(stays), "h1 held, m1 in, m2 in, s1 in")
			s.hasWritten("of what an owner deleted", 0)
		})
	}
}

// TestWithStripeAwayForADay it is deleted for everybody at once, and its subscription is ended
// when Stripe is there again, whatever happens to the service meanwhile.
func TestWithStripeAwayForADay(t *testing.T) { // PAY-AC37, PAY-R16, design E18
	t.Parallel()
	for name, how := range map[string]stripetest.Trouble{"away": stripetest.Away, "with errors": stripetest.Fails} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := cancelled(t, 2)
			mended := s.stripe.Breaks("* *", how)
			r := s.opens()
			if err := r.deletes(0); err != nil {
				t.Fatalf("PAY-R16 with Stripe %s: %v", name, err)
			}
			r.settled()
			r.nobodyFinds("with Stripe "+name, 0)
			s.sleeps(r)
			r.stops()
			r = s.opens()
			s.sleeps(r)
			r.nobodyFinds("a day later", 0)
			s.is("PAY-AC37 at Stripe it is still", s.ofThem(0), "active")
			mended()
			s.sleeps(r)
			s.is("PAY-AC37 with Stripe back it is", s.ofThem(0), "canceled")
			s.nothingOf("with Stripe back", 0)
			s.is("PAY-AC37 the other one's is", s.ofThem(1), "active")
			s.is("PAY-AC37 the other one has", s.gets(1), onSmall)
			s.hasWritten("of what an owner deleted", 0)
		})
	}
}

// TestAnAnswerThatIsLostEndsItOnce: Stripe has done it, and nobody here heard so.
func TestAnAnswerThatIsLostEndsItOnce(t *testing.T) { // PAY-AC37, PAY-AC32
	t.Parallel()
	s := cancelled(t, 2)
	s.stripe.Meets("DELETE /v1/subscriptions/*", stripetest.Lost)
	r := s.opens()
	s.must(r.deletes(0))
	r.settled()
	s.is("PAY-AC37 it is", s.ofThem(0), "canceled")
	s.sleeps(r)
	s.nothingOf("after the next night", 0)
}

// TestADeletionDoesNotWaitForStripe longer than a call takes: whoever pressed the button sees the
// page.
func TestADeletionDoesNotWaitForStripe(t *testing.T) { // PAY-AC36, PAY-R16
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := cancelled(t, 2)
		mended := s.stripe.Breaks("* *", stripetest.Never)
		r := s.opens()
		began := time.Now()
		s.must(r.deletes(0))
		if took := time.Since(began); took > 20*time.Second { // a call ends after ten, and there may be another
			t.Errorf("PAY-R16 it took %v while Stripe didn't answer", took)
		}
		r.nobodyFinds("while Stripe doesn't answer", 0)
		r.settled()
		mended()
		s.sleeps(r)
		s.nothingOf("after the next night", 0)
		s.is("PAY-AC37 it is", s.ofThem(0), "canceled")
		r.stops()
	})
}

// TestStripeIsAskedWhetherItIsCancelled: it may have changed there a moment ago, and what is kept
// here counts where Stripe says nothing.
func TestStripeIsAskedWhetherItIsCancelled(t *testing.T) { // PAY-AC36, PAY-R21
	t.Parallel()
	ctx := context.Background()
	for what, tc := range map[string]struct {
		does func(s *shop, r *running, one string)
		want error
	}{
		"cancelled at Stripe, and nobody told us": {func(s *shop, _ *running, one string) { s.must(s.client.CancelAtEnd(ctx, "", one)) }, nil},
		"ended at Stripe, and nobody told us":     {func(s *shop, _ *running, one string) { s.stripe.Does("DELETE", "subscriptions/"+one) }, nil},
		"paid":                                    {func(*shop, *running, string) {}, service.ErrPaidFor},
		"paid, with Stripe away":                  {func(s *shop, _ *running, _ string) { s.t.Cleanup(s.stripe.Breaks("* *", stripetest.Away)) }, service.ErrPaidFor},
		"cancelled, and taken back at Stripe": {func(s *shop, r *running, one string) {
			s.must(s.client.CancelAtEnd(ctx, "", one))
			s.hears(r)
			r.catchesUp()
			s.at(s.now().Add(time.Hour))
			s.must(s.client.KeepAsIs(ctx, "", one))
		}, service.ErrPaidFor},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			_, one := s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			s.at(s.now().Add(time.Hour))
			tc.does(s, r, one)
			s.unheard()
			err := r.deletes(0)
			r.settled()
			if !errors.Is(err, tc.want) || tc.want == nil && err != nil {
				t.Fatalf("PAY-AC36 %s: %v, want %v", what, err, tc.want)
			}
			if tc.want == nil {
				s.nothingOf(what, 0)
				s.is("PAY-AC37 "+what+": it is", s.ofThem(0), "canceled")
				return
			}
			if _, err := r.base.Organization(s.ids[0]); err != nil {
				t.Errorf("PAY-AC36 refused, and it isn't there: %v", err)
			}
			s.is("PAY-AC36 refused, it has", s.gets(0), onSmall)
			s.is("PAY-AC36 refused, it is", s.ofThem(0), "active")
		})
	}
}

// TestWhoeverPaidNothingIsNoCustomerOfStripe: nothing is asked there of an organization that has
// none, and one that is known there without having paid has nothing to be ended.
func TestWhoeverPaidNothingIsNoCustomerOfStripe(t *testing.T) { // PAY-AC5, PAY-R4, PAY-AC37
	t.Parallel()
	for _, known := range []bool{false, true} {
		t.Run(fmt.Sprint("known there ", known), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			if known {
				s.customerIs(0, s.stripe.Does("POST", "customers", "metadata[organization]", s.ids[0])["id"].(string))
			}
			asked := len(s.stripe.Asked())
			s.must(r.deletes(0))
			r.settled()
			s.nothingOf("where nothing was paid", 0)
			if n := len(s.stripe.Asked()) - asked; !known && n != 0 {
				t.Errorf("PAY-R4 of one that Stripe doesn't know it was asked %d times", n)
			}
			if n := s.asks("DELETE /v1/subscriptions"); n != 0 {
				t.Errorf("PAY-AC37 %d subscriptions were ended, and there was none", n)
			}
		})
	}
}

// TestAPaymentThatComesAfterTheDeletion: the page was open in another tab. The subscription is
// ended by its news, what was paid goes back, and whoever runs the service is told.
func TestAPaymentThatComesAfterTheDeletion(t *testing.T) { // PAY-AC37, design E23
	t.Parallel()
	s, r := opensAt(t, 2, march)
	s.must(r.deletes(0))
	r.settled()
	s.at(s.now().Add(time.Hour))
	customer, one := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.sleeps(r)
	s.is("design E23 the subscription is", s.ofThem(0), "canceled")
	s.is("PAY-AC37 there are", s.money(customer), "1 taken, 1 back")
	s.names("of a payment after the deletion", s.hasWritten("of a payment after the deletion", 1), one)
	s.nothingButNews("after that payment", 0)
}

// atWork is what may go on in an organization while it is deleted: begins starts it, and it goes
// no further until it is let go, once it has come so far.
var atWork = map[string]func(s *shop, r *running, holds func()) (begins func()){
	"the round": func(s *shop, r *running, holds func()) func() {
		s.answers(holdsAt("0@people", holds))
		return func() { s.sleeps(r) }
	},
	"what waited and has room now": func(s *shop, r *running, holds func()) func() {
		s.excepts(0, hosted.AllOn(20, 20, 99, theirDays))
		s.answers(holdsAt("0@people", holds))
		return func() { r.LookAtChanges(context.Background()) }
	},
	"an email to a waitlist": func(s *shop, r *running, holds func()) func() {
		s.fills(0, func(own *store.Store) error {
			for i := range 5 {
				if _, err := own.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("p", i+1), WaitlistID: "w0", Email: person(0, i+1), RawData: "{}"}, store.NoLimit()); err != nil {
					return err
				}
			}
			return nil
		})
		s.answers(holdsAt("News", holds))
		return func() {
			s.must(r.orgs.Use(context.Background(), s.ids[0], func(o *orgs.Org) error {
				return r.Queue(o.ID, func() error { _, err := o.Store.BroadcastToWaitlist(news(0), nil); return err })
			}))
			r.SendMail(context.Background())
		}
	},
	"a file with everything": func(s *shop, r *running, holds func()) func() {
		return func() { s.must(r.files.Ask(s.ids[0], s.ada)) }
	},
	"a visitor's message": func(s *shop, r *running, holds func()) func() {
		return func() {
			s.must(r.orgs.Use(context.Background(), s.ids[0], func(o *orgs.Org) error {
				holds()
				_, err := o.Store.TakeSubmission(message(0, "m9", s.now()), store.NoLimit())
				return err
			}))
		}
	},
}

// holdsAt holds the first notice with these words.
func holdsAt(words string, holds func()) func(line string) error {
	var once sync.Once
	return func(line string) error {
		if strings.Contains(line, words) {
			once.Do(holds)
		}
		return nil
	}
}

// TestWhateverIsAtWorkInItEnds and brings back no file and no row. The button waits for none of
// it, and everybody else has what is theirs.
func TestWhateverIsAtWorkInItEnds(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	for what, does := range atWork {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := cancelled(t, 2)
			came, goes := make(chan struct{}), make(chan struct{})
			holds := func() { close(came); <-goes }
			if what == "a file with everything" {
				s.exports = &hosted.ExportOptions{TakeOut: func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error {
					if _, err := fmt.Fprint(w, "half of ", id); err != nil {
						return err
					}
					holds()
					return aFile(ctx, w, m, id, own)
				}}
			}
			r := s.opens()
			var once sync.Once
			letGo := func() { once.Do(func() { close(goes) }) }
			t.Cleanup(letGo) // a test that fails leaves nothing waiting
			begins := does(s, r, holds)
			var all sync.WaitGroup
			all.Go(begins)
			support.Within(t, support.Hangs, came, what+" to be under way")

			deleted := pass(func() error { return r.deletes(0) })
			if err := support.Within(t, support.Hangs, deleted, "the button, with "+what+" under way"); err != nil {
				t.Fatalf("PAY-AC37 with %s under way: %v", what, err)
			}
			r.nobodyFinds("with "+what+" under way", 0)
			letGo()
			all.Wait()
			r.settled()
			s.nothingOf("after "+what, 0)
			s.answers(nil)
			s.sleeps(r)
			s.nothingOf("a night after "+what, 0)
			s.is("PAY-AC37 its subscription is", s.ofThem(0), "canceled")
			s.is("PAY-AC37 the other one's is", s.ofThem(1), "active")
			if where := s.where(1); !strings.Contains(where, "m1 in") || !strings.Contains(where, "m2") {
				t.Errorf("PAY-AC37 the other one holds %q", where)
			}
			if n := len(s.files("exports")); n != 1 {
				t.Errorf("PAY-AC37 there are %q, want the other one's file", s.files("exports"))
			}
		})
	}
}

// pass does something beside the test and gives its error.
func pass(do func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- do() }()
	return done
}

// TestALookAtStripeAsItIsDeleted has its answer only afterwards, and writes nothing of it.
func TestALookAtStripeAsItIsDeleted(t *testing.T) { // PAY-AC37, design E4, E18
	t.Parallel()
	s := cancelled(t, 2)
	r := s.opens()
	done, letGo := s.stripe.Holds("GET *")
	defer letGo()
	looked := pass(func() error { return r.Look(context.Background(), s.ids[0]) })
	support.Within(t, support.Hangs, done, "Stripe to have its answer")
	deleted := pass(func() error { return r.deletes(0) })
	letGo()
	_ = support.Within(t, support.Hangs, looked, "the look")
	s.must(support.Within(t, support.Hangs, deleted, "the button"))
	r.settled()
	s.nothingOf("after the look", 0)
	s.is("PAY-AC37 its subscription is", s.ofThem(0), "canceled")
}

// TestNobodyIsToldOfAPaymentWhileItIsDeleted: the deletion ends the subscription itself. News of
// that comes before the rest is done, or the night read Stripe's list just before, and looks at it
// when all is gone.
func TestNobodyIsToldOfAPaymentWhileItIsDeleted(t *testing.T) { // PAY-AC37, design E18, E23
	t.Parallel()
	gone := func(t *testing.T, s *shop, what string) {
		t.Helper()
		s.must(support.Until(what, func() (bool, string, error) {
			left := s.list(-1, "SELECT id FROM organizations")
			return !strings.Contains(left, s.ids[0]), left, nil
		}))
	}
	after := func(t *testing.T, s *shop, r *running) {
		t.Helper()
		r.settled()
		s.stripeTellsAll(r)
		r.catchesUp()
		s.sleeps(r)
		s.is("PAY-AC37 its subscription is", s.ofThem(0), "canceled")
		if n := s.asks("DELETE /v1/subscriptions"); n != 1 {
			t.Errorf("PAY-AC37 Stripe was asked to end it %d times, want once", n)
		}
		s.hasWritten("where the deletion ended it", 0)
		s.nothingButNews("then", 0)
	}
	t.Run("by the news of its end", func(t *testing.T) {
		t.Parallel()
		s := cancelled(t, 2)
		r := s.opens()
		ended, letGo := s.stripe.Holds("DELETE *")
		defer letGo()
		s.must(r.deletes(0))
		support.Within(t, support.Hangs, ended, "Stripe to have ended it")
		s.stripeTellsAll(r)
		r.LookAtStripe(context.Background())
		s.hasWritten("while it is being ended", 0)
		letGo()
		gone(t, s, "it to be gone")
		after(t, s, r)
	})
	t.Run("by a list from before", func(t *testing.T) {
		t.Parallel()
		s := cancelled(t, 2)
		r := s.opens()
		s.nightfall()
		read, letGo := s.stripe.Holds("GET /v1/subscriptions")
		defer letGo()
		night := pass(func() error { r.Round(context.Background()); return nil })
		support.Within(t, support.Hangs, read, "Stripe to have its list")
		s.must(r.deletes(0))
		gone(t, s, "it to be gone")
		letGo()
		s.must(support.Within(t, support.Hangs, night, "the night"))
		after(t, s, r)
	})
}

// TestItIsDeletedOnce, by many who press at once: one deletes it, and nobody else is told that
// there was one.
func TestItIsDeletedOnce(t *testing.T) { // PAY-AC36, PAY-AC37
	t.Parallel()
	s := cancelled(t, 2)
	r := s.opens()
	const many = 6
	var all sync.WaitGroup
	errs := make([]error, many)
	for n := range errs {
		all.Go(func() { errs[n] = r.deletes(0) })
	}
	all.Go(func() { r.Round(context.Background()) })
	all.Wait()
	r.settled()
	did := 0
	for _, err := range errs {
		if err == nil {
			did++
		} else if !errors.Is(err, service.ErrMayNot) {
			t.Errorf("PAY-AC36 one is told %v, want %v", err, service.ErrMayNot)
		}
	}
	if did != 1 {
		t.Errorf("PAY-AC36 %d deleted it, want one", did)
	}
	s.nothingOf("once many pressed", 0)
	if n := s.asks("DELETE /v1/subscriptions"); n != 1 {
		t.Errorf("PAY-AC37 Stripe was asked %d times to end it, want once", n)
	}
}

// TestWhatIsRefusedChangesNothing: another name, another person, another's organization.
func TestWhatIsRefusedChangesNothing(t *testing.T) { // PAY-AC36, ORG-R6
	t.Parallel()
	s := cancelled(t, 2)
	r := s.opens()
	for what, tc := range map[string]struct {
		id, typed, by string
		want          error
	}{
		"another name":           {s.ids[0], called(1), s.ada, service.ErrOtherName},
		"no name":                {s.ids[0], "", s.ada, service.ErrOtherName},
		"somebody else":          {s.ids[0], called(0), "nobody", service.ErrMayNot},
		"one that never was":     {"00000000-0000-4000-8000-000000000000", called(0), s.ada, service.ErrMayNot},
		"one that still is paid": {s.ids[1], called(1), s.ada, service.ErrPaidFor},
	} {
		if err := r.Delete(context.Background(), tc.id, tc.typed, tc.by); !errors.Is(err, tc.want) {
			t.Errorf("PAY-AC36 %s: %v, want %v", what, err, tc.want)
		}
	}
	r.settled()
	s.is("PAY-AC36 refused, it holds", s.where(0), "h1 held, m1 in, m2 waits, s1 in")
	s.is("PAY-AC36 refused, its subscription is", s.ofThem(0), "active")
	if n := len(s.files("exports")); n != 2 {
		t.Errorf("PAY-AC36 refused, there are %d files, want both", n)
	}
}

// TestAFileThatCanNotBeDeletedNow goes in a later night, and nobody finds the organization
// meanwhile. No other one waits for it.
func TestAFileThatCanNotBeDeletedNow(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root may delete everything")
	}
	for _, in := range []string{"orgs", "exports"} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			s := cancelled(t, 2)
			r := s.opens()
			where := filepath.Join(s.dir, in)
			s.must(os.Chmod(where, 0o500))
			t.Cleanup(func() { _ = os.Chmod(where, 0o700) })
			s.must(r.deletes(0))
			r.settled()
			r.nobodyFinds("with a file that stays", 0)
			all, err := r.base.BeingDeleted()
			if err != nil || len(all) != 1 || all[0].ID != s.ids[0] {
				t.Errorf("PAY-AC37 with a file of it still there, still to be done are %v, %v", all, err)
			}
			s.must(os.Chmod(where, 0o700))
			s.sleeps(r)
			s.nothingOf("in the next night", 0)
			s.is("PAY-AC37 its subscription is", s.ofThem(0), "canceled")
			s.is("PAY-AC37 the other one has", s.gets(1), onSmall)
		})
	}
}

// Somebody pays for an organization that its owner deleted here: the payment came afterwards. One
// that isn't there and that nobody deleted is in look_odd_test.go, and nothing of it is ended.

// TestWhoeverRunsTheServiceIsToldOfAPaymentForNobody, by its id at Stripe, so that what was paid
// before the deletion can be paid back. What was taken after it goes back by itself. It is told once,
// however often there is news of it or a night passes.
func TestWhoeverRunsTheServiceIsToldOfAPaymentForNobody(t *testing.T) { // PAY-AC30, design E23, E24
	t.Parallel()
	for _, news := range []bool{true, false} {
		t.Run(fmt.Sprint("with news ", news), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 3, march)
			customer, one := s.buys(0, "small")
			_, other := s.buys(1, "small")
			s.hears(r)
			r.catchesUp()
			s.isDeleted(0)
			s.at(s.now().Add(time.Hour))
			want := "1 taken, 0 back"
			if news {
				want = "2 taken, 1 back"
				s.changesTo(one, "big") // anything
				s.hears(r)
				r.catchesUp()
			} else {
				s.unheard()
				s.sleeps(r)
			}
			said := s.hasWritten("of what is paid for one that is gone", 1)
			s.names("of what is paid for one that is gone", said, one)
			for _, no := range []string{other, s.ids[1], called(1), "zz-ada"} {
				if strings.Contains(said, no) {
					t.Errorf("design E23 it names %q, which has nothing to do with it:\n%s", no, said)
				}
			}
			s.is("design E23 it is", s.status(one), "canceled")
			s.is("design E23 there are", s.money(customer), want)
			s.stripeTellsAll(r)
			r.catchesUp()
			s.sleeps(r)
			r.stops()
			r = s.opens()
			s.sleeps(r)
			s.hasWritten("nights later", 1)
			s.is("design E23 the other one has", s.gets(1), onSmall)
		})
	}
}

// TestItIsToldLaterWhereTheMailServerRefuses, also by the program that is started next.
func TestItIsToldLaterWhereTheMailServerRefuses(t *testing.T) { // design E23
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, one := s.buys(0, "small")
	s.buys(1, "small")
	s.hears(r)
	r.catchesUp()
	s.isDeleted(0)
	s.answers(func(string) error { return fmt.Errorf("zz the mail server is away") })
	s.sleeps(r)
	s.is("design E23 while the mail server refuses it is", s.status(one), "canceled")
	r.stops()
	s.answers(nil)
	r = s.opens()
	for range 2 {
		r.catchesUp()
		s.sleeps(r)
	}
	s.names("when the mail server is back", s.hasWritten("when the mail server is back", 1), one)
}

// TestKilledAsItEndsAPaymentForNobody: whoever runs the service hears of it, wherever that stops.
func TestKilledAsItEndsAPaymentForNobody(t *testing.T) { // design E23, PAY-AC32
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop {
		s, r := opensAt(t, 2, march)
		_, one := s.buys(0, "small")
		s.buys(1, "small")
		s.hears(r)
		r.catchesUp()
		s.isDeleted(0)
		s.changesTo(one, "big")
		s.hears(r)
		r.stops()
		return s
	}, func(r *running) { r.LookAtStripe(context.Background()) }, func(t *testing.T, s *shop) {
		s.t = t
		told := s.toldAfterAKill()
		r := s.opens()
		r.catchesUp()
		s.sleeps(r)
		s.sleeps(r)
		s.is("design E23 after the next start it is", s.ofThem(0), "canceled")
		s.is("design E23 the other one is", s.ofThem(1), "active")
		if n := len(s.written()); n != told {
			t.Errorf("design E23 whoever runs the service was told %d times, want %d:\n%s", n, told, strings.Join(s.written(), "\n---\n"))
		}
	})
}

// remembersOf is where the work behind keeps something of an organization in memory: the maps of its own
// whose key has its id, so that a new one is among them by itself.
func (r *running) remembersOf(id string) (all []string) {
	var look func(name string, v reflect.Value)
	look = func(name string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				look(strings.TrimPrefix(name+"."+v.Type().Field(i).Name, "."), v.Field(i))
			}
		case reflect.Map:
			for _, key := range v.MapKeys() {
				if key.Kind() == reflect.String && strings.Contains(key.String(), id) {
					all = append(all, name)
				}
			}
		}
	}
	look("", reflect.ValueOf(r.Background).Elem())
	slices.Sort(all)
	return slices.Compact(all)
}

// TestNothingIsRememberedOfADeletedOrganization: a program runs for months, and what it keeps of whom there
// is no more would stay until it starts anew. Of the one beside it nothing is forgotten.
func TestNothingIsRememberedOfADeletedOrganization(t *testing.T) { // PAY-AC37, ORG-AC30
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	for n := range 2 {
		r.arrives(n, "zz-word")
		r.must(r.Queue(f.ids[n], func() error { f.writes(n, 1); return nil }))
	}
	r.dues()
	for n := range 2 { // which the log says once, and keeps in mind
		f.comes(n, 0, night.Add(-day), "m1")
		f.sql(n, "DROP TABLE runs")
		f.excepts(n, plan.Change{Messages: number(99)})
	}
	r.dues()
	beside := r.remembersOf(f.ids[1])
	for _, name := range []string{"failed", "notes", "stepNotes"} {
		if !slices.Contains(r.remembersOf(f.ids[0]), name) || !slices.Contains(beside, name) {
			t.Fatalf("nothing of them is in %s, so this tests nothing: %q", name, beside)
		}
	}
	r.must(r.deletes(0))
	r.settled()
	r.nobodyFinds("once it is deleted", 0)
	if still := r.remembersOf(f.ids[0]); len(still) > 0 {
		t.Errorf("PAY-AC37 of a deleted organization something is kept in %q, want nothing", still)
	}
	if now := r.remembersOf(f.ids[1]); !slices.Equal(now, beside) {
		t.Errorf("ORG-AC30 of the one beside it something is kept in %q, was %q", now, beside)
	}
	r.dues() // a look that comes later brings nothing of it back
	if still := r.remembersOf(f.ids[0]); len(still) > 0 {
		t.Errorf("PAY-AC37 after the next look something of it is kept in %q, want nothing", still)
	}
}

// TestNoFailureAtStripeIsRememberedOfADeletedOrganization: news of it came, and Stripe did not say how it
// stands. That is kept, so that the others are asked first the next time, until it is deleted.
func TestNoFailureAtStripeIsRememberedOfADeletedOrganization(t *testing.T) { // PAY-AC37
	t.Parallel()
	s, r := opensAt(t, 2, march)
	for n := range 2 {
		s.buys(n, "small")
	}
	mended := s.stripe.Breaks("GET /v1/subscriptions*", stripetest.Fails)
	s.hears(r)
	r.catchesUp()
	for n := range 2 {
		if !slices.Contains(r.remembersOf(s.ids[n]), "till.failedAt") {
			t.Fatalf("it is not kept that asking about number %d failed, so this tests nothing: %q", n, r.remembersOf(s.ids[n]))
		}
	}
	beside := r.remembersOf(s.ids[1])
	mended()
	s.must(r.deletes(0))
	r.settled()
	r.nobodyFinds("once it is deleted", 0)
	if still := r.remembersOf(s.ids[0]); len(still) > 0 {
		t.Errorf("PAY-AC37 of a deleted organization something is kept in %q, want nothing", still)
	}
	if now := r.remembersOf(s.ids[1]); !slices.Equal(now, beside) {
		t.Errorf("PAY-AC37 of the one beside it something is kept in %q, was %q", now, beside)
	}
}
