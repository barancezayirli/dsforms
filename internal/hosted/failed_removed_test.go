package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// An organization is deleted (T29 of phase 3) while a payment of it is missing or has gone back
// (T27, H12). What is expected comes from PAY-R14, PAY-R21 and PAY-AC37: what is to be closed or
// given back at Stripe is done, or stays noted until it is, and nobody of it is asked for money or
// told of a payment any more. The drivers are in removing_test.go, failed_test.go and
// paid_back_test.go.

// toClose is how an open invoice is closed at Stripe, and toEnd how a subscription is ended.
const (
	toClose = "POST /v1/invoices/*/void"
	toEnd   = "DELETE /v1/subscriptions/*"
)

// cancels has the owner cancel, which goes before deleting.
func (x ready) cancels() ready {
	x.t.Helper()
	x.cancelsIt(x.subscription)
	x.heard(x.r)
	return x
}

// deletedWhile are the moments: each is cancelled, and what has just gone back isn't known here.
// With all, nobody keeps any money of it, and with last the last payment is owed.
var deletedWhile = map[string]struct {
	makes func(t *testing.T) ready
	open  int // the invoices that somebody could pay
	all   bool
	last  bool
}{
	"a payment is missing": {func(t *testing.T) ready { return owingUntil(firstTry.Add(2 * day))(t).cancels() }, 1, false, false},
	"it is disputed":       {func(t *testing.T) ready { return disputedIn(t, march.Add(day), stripetest.Good).cancels() }, 0, false, false},
	"it is disputed, and the next month is missing": {func(t *testing.T) ready {
		x := disputedIn(t, time.Date(2027, time.March, 25, 12, 0, 0, 0, time.UTC), stripetest.Refused)
		x.leapsTo(x.r, time.Date(2027, time.April, 2, 12, 0, 0, 0, time.UTC))
		return x.cancels()
	}, 1, false, false},
	"its month has just gone back": {func(t *testing.T) ready {
		x := paying(t, march.Add(day), stripetest.Good, "small", "mail").cancels()
		x.paysBack(x.customer, 0, 0)
		return x
	}, 0, true, false},
	"a change of it has just gone back": {func(t *testing.T) ready {
		x := paying(t, march.Add(day), stripetest.Good, "small")
		x.changesTo(x.subscription, "small", "mail")
		x.heard(x.r)
		x.cancels()
		x.paysBack(x.customer, 0, 0)
		return x
	}, 0, false, false},
	"its month has just gone back, and a change was paid": {changedAndBack, 0, true, false},
	"it is over, and April is owed": {func(t *testing.T) ready { // Stripe took no refund as the two weeks ended
		x := disputedOverTheFirst(t)
		mended := x.stripe.Breaks(backTo, stripetest.Away)
		x.r.minute()
		mended()
		x.is("PAY-D10 after two weeks it has", x.gets(0), onStart)
		x.is("the money is", x.money(x.customer), "2 taken, 0 back")
		return x
	}, 0, false, true},
}

// changedAndBack has a month that went back, and a change of it that was paid and is owed.
func changedAndBack(t *testing.T) ready {
	x := monthAndChanges(t)
	x.cancelsIt(x.subscription)
	return x
}

// keeps is how much is kept of what was taken, once all that is owed has gone back.
func (x ready) keeps(all, last bool) int {
	x.t.Helper()
	sums := x.sums(x.customer)
	switch {
	case all:
		return 0
	case last:
		return x.kept(x.customer) - sums[len(sums)-1]
	}
	return x.kept(x.customer)
}

// isGone fails unless nothing of it is left here, nobody can pay an invoice of it, and nobody is
// asked for money or told anything until after the next 1st. pages are what could be paid before.
func (x ready) isGone(r *running, what string, pages, told []string) {
	x.t.Helper()
	x.nothingButNews(what, 0)
	x.is("PAY-AC37 "+what+" at Stripe it is", x.status(x.subscription), "canceled")
	if open := x.invoices(x.customer, "open"); len(open) != 0 {
		x.t.Errorf("T27 H12 %s these can still be paid: %q", what, open)
	}
	had := x.cards(x.customer)
	for _, page := range pages {
		if x.stripe.Pays(page, stripetest.Good) == nil {
			x.t.Errorf("T27 H12 %s somebody paid for nothing", what)
		}
	}
	x.unheard()
	x.leapsTo(r, time.Date(x.now().Year(), x.now().Month()+1, 2, 12, 0, 0, 0, time.UTC))
	x.is("PAY-AC37 "+what+", after the next 1st, the cards that were asked are", x.cards(x.customer), had)
	x.toldOwners("T27 H12 "+what, told...)
}

// TestDeletedWhileAPaymentIsMissing or has just gone back: its bill is closed, what is owed is
// given back once, and the rest stays as it was.
func TestDeletedWhileAPaymentIsMissing(t *testing.T) { // PAY-AC37, PAY-R21, PAY-R14, T27 H12
	t.Parallel()
	for name, tc := range deletedWhile {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := tc.makes(t)
			pages, told, kept := x.invoices(x.customer, "open"), x.toOwners(), x.keeps(tc.all, tc.last)
			if len(pages) != tc.open {
				t.Fatalf("%d invoices can be paid before, want %d", len(pages), tc.open)
			}
			x.must(x.r.deletes(0))
			x.r.settled()
			x.isGone(x.r, "deleted while "+name, pages, told)
			x.is("PAY-R14 kept is", fmt.Sprint(x.kept(x.customer)), fmt.Sprint(kept))
			x.hasWritten("where all went well", 0)
		})
	}
}

// TestKilledWhileItIsDeletedWithAPaymentMissing: at each step. The program that is started next
// closes its bill and gives back what is owed, with the rest.
func TestKilledWhileItIsDeletedWithAPaymentMissing(t *testing.T) { // PAY-AC37, PAY-AC32, PAY-R14, T27 H12
	t.Parallel()
	for _, name := range []string{"a payment is missing", "its month has just gone back, and a change was paid", "a change of it has just gone back", "it is over, and April is owed"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			type was struct {
				ready
				pages, told []string
				kept        int
			}
			var all sync.Map
			killedAnywhere(t, func(t *testing.T) *shop {
				tc := deletedWhile[name]
				x := tc.makes(t)
				w := was{x, x.invoices(x.customer, "open"), x.toOwners(), x.keeps(tc.all, tc.last)}
				x.r.stops()
				all.Store(x.shop, w)
				return x.shop
			}, func(r *running) {
				_ = r.deletes(0)
				r.settled()
				r.LookAtStripe(context.Background())
			}, func(t *testing.T, s *shop, _ bool) {
				s.t = t
				of, _ := all.Load(s)
				x := of.(was)
				r := s.opens()
				if _, err := r.base.Organization(s.ids[0]); err == nil {
					s.must(r.deletes(0)) // pressed again
					r.settled()
				} else if !errors.Is(err, service.ErrNotFound) {
					t.Fatal(err)
				}
				s.sleeps(r)
				r.minute()
				s.sleeps(r)
				x.isGone(r, "after the stop", x.pages, x.told)
				s.is("PAY-R14 kept is", fmt.Sprint(s.kept(x.customer)), fmt.Sprint(x.kept))
				s.hasWritten("after a stop", 0)
			})
		})
	}
}

// TestWhatIsOwedOutlivesTheOrganization: Stripe doesn't take a step on the day on which it is
// deleted. The step is done once Stripe is back, and only once, through a start of the program.
func TestWhatIsOwedOutlivesTheOrganization(t *testing.T) { // PAY-AC37, PAY-R14, PAY-R16, T27 H12
	t.Parallel()
	for name, tc := range map[string]struct {
		breaks string
		makes  func(t *testing.T) ready
		ends   bool // the plan ends for want of the payment before it is deleted, which needs no cancelling
		kept   int  // of the payments, how many of the oldest stay paid
	}{
		"a bill to close":                      {toClose, deletedWhile["a payment is missing"].makes, false, 1},
		"a plan to end, which has a bill":      {toEnd, deletedWhile["a payment is missing"].makes, false, 1},
		"a change of a month that went back":   {backTo, changedAndBack, false, 0},
		"what was paid while one was disputed": {backTo, disputedOverTheFirst, true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := tc.makes(t)
			mended := x.stripe.Breaks(tc.breaks, stripetest.Away)
			if tc.ends {
				x.r.minute()
				x.is("PAY-D10 after two weeks it has", x.gets(0), onStart)
			}
			pages, told := x.invoices(x.customer, "open"), x.toOwners()
			x.must(x.r.deletes(0))
			x.r.settled()
			x.r.nobodyFinds("with Stripe away", 0)
			x.sleeps(x.r)
			x.r.stops()
			r := x.opens()
			x.sleeps(r)
			r.nobodyFinds("a day later", 0)
			mended()
			for range 2 {
				r.minute()
				x.sleeps(r)
			}
			x.isGone(r, "with Stripe back", pages, told)
			want := 0
			for _, one := range x.sums(x.customer)[:tc.kept] {
				want += one
			}
			x.is("PAY-R14 with Stripe back kept is", fmt.Sprint(x.kept(x.customer)), fmt.Sprint(want))
			x.hasWritten("once all of it is done", 0)
		})
	}
}

// TestWhatStripeRefusesOfADeletedOneIsLeftToWhoeverRunsIt, once and by its id at Stripe. It holds
// up nothing else, and nothing of the organization stays for it.
func TestWhatStripeRefusesOfADeletedOneIsLeftToWhoeverRunsIt(t *testing.T) { // PAY-R14, PAY-AC37, PAY-AC3, T27 H12
	t.Parallel()
	for name, tc := range map[string]struct {
		breaks string
		makes  func(t *testing.T) ready
	}{
		"to close a bill": {toClose, deletedWhile["a payment is missing"].makes},
		"to give back":    {backTo, changedAndBack},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := tc.makes(t)
			x.stripe.Breaks(tc.breaks, stripetest.Refuses)
			told := x.toOwners()
			x.must(x.r.deletes(0))
			x.r.settled()
			for range 3 {
				x.sleeps(x.r)
				x.r.minute()
			}
			last := x.hasWritten("refused "+name, 1)
			if !strings.Contains(last, x.subscription) && !strings.Contains(last, x.ids[0]) { // Stripe has both
				t.Errorf("PAY-R14 refused %s it doesn't say of whom:\n%s", name, last)
			}
			x.is("PAY-AC37 refused "+name+" at Stripe it is", x.status(x.subscription), "canceled")
			x.nothingButNews("refused "+name, 0)
			x.toldOwners("T27 H12 refused "+name, append(told, "owner "+runner+" Something is to be done by hand at Stripe")...)
		})
	}
}

// TestTheTwoWeeksEndWithTheOrganization: while its deletion waits for Stripe no card of it is
// tried, not another one and not on the seventh day, and nobody has the email that is still owed.
func TestTheTwoWeeksEndWithTheOrganization(t *testing.T) { // PAY-AC37, PAY-R21, PAY-R12, T27 H12
	t.Parallel()
	_, s, r := opensBetween(t, firstTry.AddDate(0, 0, -9))
	s.people()
	mail := s.refusing("zz-", fmt.Errorf("send mail: %w", context.Canceled)) // which is no failure of an address
	customer, subscription := s.owes(r, stripetest.Refused)
	x := ready{nil, s, r, customer, subscription}
	x.cancels()
	mail.mu.Lock()
	tries := len(mail.tries)
	mail.mu.Unlock()
	if tries == 0 {
		t.Fatal("no email was under way, so this tests nothing")
	}
	told, pages := s.toOwners(), s.invoices(customer, "open")

	away := s.stripe.Breaks("* *", stripetest.Away)
	s.must(r.deletes(0))
	r.settled()
	mended := s.stripe.Breaks(toEnd, stripetest.Away)
	away()
	s.answers(nil)
	s.paysWith(customer, stripetest.Good)
	s.unheard()
	since := len(s.stripe.Asked())
	had := s.cards(customer)
	s.goesOnTo(r, twoWeeks.Add(2*day))
	r.nobodyFinds("two weeks later", 0)
	if n := s.askedTo(since, http.MethodPost, "/pay"); n != 0 {
		t.Errorf("T27 H12 of one that is deleted a card was tried %d times", n)
	}
	s.is("T27 H12 the cards that were asked are", s.cards(customer), had)
	s.toldOwners("T27 H12 while the deletion waits", told...)
	mended()
	s.sleeps(r)
	x.isGone(r, "with Stripe back", pages, told)
	s.hasWritten("about it", 0)
}

// TestDeletedWhileACardIsAboutToBeTried: before each request of the minute that tries another
// card. From then on none is tried. A try that has begun can't be called back.
func TestDeletedWhileACardIsAboutToBeTried(t *testing.T) { // PAY-AC37, PAY-R21, T27 H12
	t.Parallel()
	makes := func(t *testing.T) ready {
		x := owingUntil(firstTry.Add(2 * day))(t).cancels()
		x.paysWith(x.customer, stripetest.Good)
		x.hears(x.r) // so that the minute looks
		return x
	}
	atEachRequest(t, makes, func(t *testing.T, n int, x ready) {
		pages, told := x.invoices(x.customer, "open"), x.toOwners()
		var no error
		x.from(func(is int) (bool, bool) {
			if is == n {
				no = x.r.base.DeleteOrganization(x.ids[0], called(0), x.ada)
			}
			return false, false
		})
		x.r.minute()
		came := slices.Clone(x.came)
		x.from(nil)
		x.must(no)
		tried := slices.IndexFunc(came, func(one string) bool { return strings.HasSuffix(one, "/pay") }) + 1
		if tried > n+1 { // a try begins with reading the bill
			t.Errorf("T27 H12 deleted before request %d, %s, a card was tried with request %d", n, came[n-1], tried)
		}
		if n > len(came) {
			x.must(x.r.base.DeleteOrganization(x.ids[0], called(0), x.ada))
		}
		x.sleeps(x.r)
		x.isGone(x.r, fmt.Sprint("deleted before request ", n), pages, told)
	})
}
