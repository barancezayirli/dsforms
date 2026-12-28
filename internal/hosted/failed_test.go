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

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A month that isn't paid (T27 of phase 3): who is told, when it is tried again, and what is left
// after two weeks. What is paid in the middle of that, and a program that stops on its way, are in
// failed_crossing_test.go, what is paid back in paid_back_test.go, and the words of the email in
// failed_mail_test.go. The driver is in look_test.go, till_test.go and background_test.go. What is
// expected comes from planning/specs/payments.md (PAY-R12, PAY-AC26 to PAY-AC28), the design's E11
// and E22, and the epic's T27. Every name, number and price is made up.

var (
	// firstTry is when Stripe tries to take the month here, and the bank says no.
	firstTry = time.Date(2027, time.February, 1, 11, 0, 0, 0, time.UTC)
	// twoWeeks later is the end, to the minute.
	twoWeeks = firstTry.Add(14 * day)
)

const (
	didNotGo = "Your payment did not go through"
	hadAll   = "Small with 470 emails"
)

// owing is a shop in which organization 0 had a month that this card didn't pay, a few minutes
// ago, and the program knows it.
func owing(t testing.TB, organizations int, with stripetest.Card) (s *shop, r *running, customer, subscription string) {
	t.Helper()
	s, r = opensAt(t, organizations, firstTry.AddDate(0, 0, -9))
	customer, subscription = s.owes(r, with)
	s.is("while a month is unpaid it has", s.gets(0), hadAll)
	return s, r, customer, subscription
}

// people has Ben own organization 0 beside Ada, Cleo be an admin and Dan a member.
func (s *shop) people() {
	s.t.Helper()
	for name, role := range map[string]service.Role{"zz-ben": service.Owner, "zz-cleo": service.Admin, "zz-dan": service.Member} {
		s.joins(0, name, role)
	}
}

// owes is what owing does in a shop that is open.
func (s *shop) owes(r *running, with stripetest.Card) (customer, subscription string) {
	s.t.Helper()
	customer, subscription = s.buys(0, "small", "mail")
	s.paysWith(customer, with)
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(5 * time.Minute))
	s.hears(r)
	r.minute()
	return customer, subscription
}

// minute is what the service does each minute, with all that it began.
func (r *running) minute() { r.t.Helper(); r.catchesUp(); r.looks() }

// goesOnTo goes on to a moment, with the round of each night on the way and a minute at each noon,
// and ends with a minute.
func (s *shop) goesOnTo(r *running, to time.Time) {
	s.t.Helper()
	for {
		noon := s.now().Truncate(day).Add(12 * time.Hour)
		atNight := noon.Add(-8*time.Hour - 30*time.Minute)
		switch {
		case s.now().Before(atNight) && atNight.Before(to):
			s.sleeps(r)
			continue
		case s.now().Before(noon) && noon.Before(to):
			s.at(noon)
			r.minute()
			continue
		case !s.now().Before(noon) && atNight.Add(day).Before(to):
			s.sleeps(r)
			continue
		}
		break
	}
	s.at(to)
	r.minute()
}

// leapsTo is goesOnTo with the last one of those nights alone, where the days between are not what
// is looked at.
func (s *shop) leapsTo(r *running, to time.Time) {
	s.t.Helper()
	if last := to.Add(-3*time.Hour - 30*time.Minute).Truncate(day); last.After(s.now()) {
		s.at(last)
		s.sleeps(r)
	}
	s.at(to)
	r.minute()
}

// cards are those of a customer that were asked for money, the oldest first, with "no" where
// the bank refused.
func (s *shop) cards(customer string) string {
	s.t.Helper()
	var all []string
	rows, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		is := one.(map[string]any)
		card, _ := is["payment_method_details"].(map[string]any)["card"].(map[string]any)
		says := fmt.Sprint(card["last4"])
		if is["paid"] != true {
			says += " no"
		}
		all = append(all, says)
	}
	return strings.Join(all, ", ")
}

// invoices are the pages at Stripe of those of a customer that are "open", or "void", or "paid".
func (s *shop) invoices(customer, status string) (pages []string) {
	s.t.Helper()
	rows, _ := s.stripe.Does("GET", "invoices", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["status"] == status {
			pages = append(pages, is["hosted_invoice_url"].(string))
		}
	}
	return pages
}

// isOver fails unless organization 0 is on the first plan, its subscription is ended at Stripe,
// nothing is open there, and nothing is charged from now on.
func (s *shop) isOver(r *running, what, customer, subscription string) {
	s.t.Helper()
	s.is(what+" it has", s.gets(0), onStart)
	s.is(what+" at Stripe it is", s.status(subscription), "canceled")
	if open := s.invoices(customer, "open"); len(open) != 0 {
		s.t.Errorf("%s these can still be paid: %q", what, open)
	}
	had := s.cards(customer)
	next := time.Date(s.now().Year(), s.now().Month()+1, 2, 12, 0, 0, 0, time.UTC)
	s.leapsTo(r, next)
	s.is(what+", after the next 1st, the cards that were charged are", s.cards(customer), had)
	s.is(what+", after the next 1st, it has", s.gets(0), onStart)
	if is := s.standing(0); !is.Failed.IsZero() || is.Disputed {
		s.t.Errorf("%s a payment is said to be missing since %v", what, is.Failed)
	}
}

// stillHas fails unless organization 0 pays and has all it had, with nothing missing.
func (s *shop) stillHas(what, subscription string) {
	s.t.Helper()
	s.is(what+" it has", s.gets(0), hadAll)
	s.is(what+" at Stripe it is", s.status(subscription), "active")
	if is := s.standing(0); is.State != pay.Active || !is.Failed.IsZero() || is.Disputed {
		s.t.Errorf("%s it stands as %v, missing since %v, want paid", what, is.State, is.Failed)
	}
}

// TestEachOwnerIsToldOnceOfAFailedMonth: at once, whoever tells it and however often, also when it
// fails again on the seventh day. The next month that fails is one more. Nobody else hears of it.
func TestEachOwnerIsToldOnceOfAFailedMonth(t *testing.T) { // PAY-AC26, PAY-R12, design §2
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	s.people()
	customer, _ := s.owes(r, stripetest.Poor)
	told := toEach(didNotGo, "zz-ada", "zz-ben")
	s.toldOwners("PAY-AC26 a few minutes after the payment failed", told...)
	for range 10 {
		s.tellsAgain(r, s.stripe.News()...)
		r.minute()
	}
	s.toldOwners("PAY-AC26 told of it ten times", told...)
	s.goesOnTo(r, firstTry.Add(8*day))
	if n := strings.Count(s.cards(customer), "no"); n != 2 {
		t.Errorf("design E11 after eight days the bank said no %d times, want twice", n)
	}
	s.toldOwners("PAY-AC26 when it failed again", told...)

	// It is paid on the page of its invoice, which leaves the plan its card, and March fails.
	s.must(s.stripe.Pays(s.invoices(customer, "open")[0], stripetest.Good))
	s.hears(r)
	r.minute()
	s.leapsTo(r, time.Date(2027, time.March, 1, 12, 0, 0, 0, time.UTC))
	s.hears(r)
	r.minute()
	s.toldOwners("PAY-AC26 when the next month failed", append(told, told...)...)
	s.leapsTo(r, s.now().Add(3*day))
	s.toldOwners("PAY-AC26 three days later", append(told, told...)...)
}

// TestAFailedPaymentIsToldOfWithNoEmailLeft: with all emails of the month used, and with a plan that has
// none. Each owner has it once, and it is not counted.
func TestAFailedPaymentIsToldOfWithNoEmailLeft(t *testing.T) { // PAY-AC22, PAY-AC26, PAY-R17
	t.Parallel()
	for title, card := range map[string]stripetest.Card{didNotGo: stripetest.Refused, "Confirm your payment": stripetest.Asks, "Your payment is disputed": stripetest.Disputed} {
		for product, used := range map[string]int{"small": 40, "none": 0} {
			t.Run(fmt.Sprintf("%s, with %d of %d used", title, used, used), func(t *testing.T) {
				t.Parallel()
				s := newShop(t, 1)
				s.sells("none", "None", 900, "formward=plan place=4 forms=13 users=12 submissions=170 held_days=19 emails=0 agents=yes")
				s.at(firstTry.AddDate(0, 0, -9))
				r := s.opens()
				r.catchesUp()
				s.people()
				customer, _ := s.buys(0, product)
				s.paysWith(customer, card)
				s.hears(r)
				r.minute()
				s.at(firstTry.Add(-30 * time.Minute)) // in the month that is counted
				s.usedUp(0, used)
				s.by(func(m *service.Main) error {
					if _, ok, err := m.TakeEmail(s.ids[0]); err != nil || ok {
						return errors.Join(err, fmt.Errorf("one more email may go: %v, so this tests nothing", ok))
					}
					return nil
				})
				s.at(firstTry.Add(5 * time.Minute))
				s.hears(r)
				r.minute()
				s.goesOnTo(r, firstTry.Add(day))
				told := slices.DeleteFunc(s.toOwners(), func(line string) bool { return !strings.HasSuffix(line, title) })
				if want := toEach(title, "zz-ada", "zz-ben"); !slices.Equal(slices.Sorted(slices.Values(told)), slices.Sorted(slices.Values(want))) {
					t.Errorf("PAY-AC22 the owners were told %q, want %q; all there is: %q", told, want, s.all())
				}
				s.countsEmails("PAY-AC22 after the emails about the payment", 0, used)
			})
		}
	}
}

// TestTheEmailsAreOfTheOwnersOfThatDay: whoever became one since reads it on the pages, and has
// no email, as with a limit. Whoever was made one again has had it.
func TestTheEmailsAreOfTheOwnersOfThatDay(t *testing.T) { // PAY-AC26, design §2
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	s.people()
	s.owes(r, stripetest.Refused)
	s.becomes(0, "zz-cleo", service.Owner)
	s.becomes(0, "zz-ben", service.Member)
	s.goesOnTo(r, firstTry.Add(2*day))
	s.becomes(0, "zz-ben", service.Owner)
	s.goesOnTo(r, firstTry.Add(9*day))
	s.toldOwners("PAY-AC26 with others who own it now", toEach(didNotGo, "zz-ada", "zz-ben")...)
}

// TestAnEmailThatIsNotTrueAnyMoreStaysHere: the mail server refuses Ben's until it was paid, or
// the plan has ended, or he owns it no more. Where all is as it was he has it as soon as it goes.
func TestAnEmailThatIsNotTrueAnyMoreStaysHere(t *testing.T) { // PAY-AC26, PAY-R12
	t.Parallel()
	for what, tc := range map[string]struct {
		do    func(s *shop, r *running, customer string)
		comes bool
	}{
		"nothing new": {func(s *shop, r *running, _ string) { s.goesOnTo(r, firstTry.Add(6*time.Hour)) }, true},
		"it was paid": {func(s *shop, r *running, customer string) {
			s.must(s.stripe.Pays(s.invoices(customer, "open")[0], stripetest.Good))
			s.hears(r)
		}, false},
		"it was paid, and nobody told us": {func(s *shop, r *running, customer string) {
			s.must(s.stripe.Pays(s.invoices(customer, "open")[0], stripetest.Good))
			s.unheard()
		}, false},
		"he is an admin now": {func(s *shop, _ *running, _ string) { s.becomes(0, "zz-ben", service.Admin) }, false},
		"it was ended at Stripe": {func(s *shop, r *running, _ string) {
			s.stripe.Does("DELETE", "subscriptions/"+s.standing(0).Subscription)
			s.hears(r)
		}, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			s.people()
			x := s.refusing("zz-ben", errors.New("451 later"))
			customer, _ := s.owes(r, stripetest.Refused)
			s.toldOwners("PAY-AC26 while Ben's is refused", toEach(didNotGo, "zz-ada")...)
			if x.of("zz-ben") == 0 {
				t.Fatal("PAY-AC26 nobody tried to write to Ben, so this tests nothing")
			}
			tc.do(s, r, customer)
			x.refuse("")
			r.minute()
			s.sleeps(r)
			s.sleeps(r)
			want := []string{"zz-ada"}
			if tc.comes {
				want = append(want, "zz-ben")
			}
			s.toldOwners("PAY-AC26 when "+what, toEach(didNotGo, want...)...)
		})
	}

	// And when the two weeks are over, with a server that refuses all along.
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	s.refusing("zz-", fmt.Errorf("send mail: %w", context.Canceled)) // so that no try is counted
	s.owes(r, stripetest.Refused)
	s.goesOnTo(r, twoWeeks.Add(time.Minute))
	s.answers(nil)
	s.goesOnTo(r, twoWeeks.Add(2*day))
	s.toldOwners("PAY-AC26 with the two weeks over")
}

// TestWhatIsStillToSayOfAMonthIsNotSaidOfTheNext: no email about February went out before it was
// paid, and March fails too. Ada has one email, of March.
func TestWhatIsStillToSayOfAMonthIsNotSaidOfTheNext(t *testing.T) { // PAY-AC26, PAY-R12
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	s.refusing("zz-", fmt.Errorf("send mail: %w", context.Canceled)) // so that no try is counted
	customer, _ := s.owes(r, stripetest.Refused)
	s.goesOnTo(r, firstTry.Add(5*day))
	s.must(s.stripe.Pays(s.invoices(customer, "open")[0], stripetest.Good))
	s.hears(r)
	s.answers(nil)
	s.at(time.Date(2027, time.March, 1, 11, 5, 0, 0, time.UTC)) // the service wasn't there all the while
	r.minute()
	s.sleeps(r)
	s.toldOwners("PAY-AC26 with March refused", toEach(didNotGo, "zz-ada")...)
	if len(s.letters) > 0 && !strings.Contains(s.letters[len(s.letters)-1].Intro, "March 15") {
		t.Errorf("PAY-AC26 the email is %q, want it of March", s.letters[len(s.letters)-1].Intro)
	}
}

// TestAllWorksForFourteenWholeDays, to the minute, whatever the bank says and however it is paid.
// Then it is the first plan without extras. What is there stays, and nothing more is charged.
func TestAllWorksForFourteenWholeDays(t *testing.T) { // PAY-AC27, PAY-R12, design E11
	t.Parallel()
	for name, card := range map[string]stripetest.Card{"refused": stripetest.Refused, "run out": stripetest.Expired, "the bank asks": stripetest.Asks} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, customer, subscription := owing(t, 1, card)
			s.comes(0, 9, s.now(), "m1", "m2")
			for _, at := range []time.Time{firstTry.Add(day), firstTry.Add(7 * day), twoWeeks.Add(-13 * time.Hour), twoWeeks.Add(-time.Minute)} {
				s.goesOnTo(r, at)
				s.is("PAY-AC27 on "+at.Format("January 2 15:04")+" it has", s.gets(0), hadAll)
				if got := s.status(subscription); got != "past_due" {
					t.Fatalf("PAY-AC27 on %v it is %s at Stripe", at, got)
				}
			}
			s.at(twoWeeks.Add(time.Second)) // that second or a minute later
			r.minute()
			s.at(twoWeeks.Add(time.Minute))
			r.minute()
			s.isOver(r, "PAY-AC27 after 14 whole days", customer, subscription)
			s.is("PAY-AC27 in the inbox are", s.where(0), "m1 in, m2 in")
			if got := s.money(customer); got != "1 taken, 0 back" {
				t.Errorf("PAY-AC27 of the money there is %s, want the first days alone", got)
			}
		})
	}
}

// TestItIsTriedAgainOnTheSeventhDay, once, on the day that the page and the email name. Stripe's
// own tries are switched off, also where that didn't work at first, and news isn't needed.
func TestItIsTriedAgainOnTheSeventhDay(t *testing.T) { // PAY-AC26, PAY-R12, design E11
	t.Parallel()
	seventh := time.Date(2027, time.February, 8, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		trouble string
		news    bool
	}{"with news": {"", true}, "without news": {"", false}, "when Stripe's tries go on at first": {"POST /v1/invoices/*", true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
			mended := func() {}
			if tc.trouble != "" {
				mended = s.stripe.Breaks(tc.trouble, stripetest.Fails)
			}
			customer, _ := s.owes(r, stripetest.Refused)
			s.goesOnTo(r, firstTry.Add(day)) // Stripe tries by itself after 46 hours
			mended()
			hears := func() {
				if tc.news && len(s.stripe.News()) > s.told {
					s.hears(r)
				}
				r.minute()
			}
			s.goesOnTo(r, seventh.Add(-time.Second))
			hears()
			s.is("design E11 until February 8 the cards were", s.cards(customer), "4242, 0341 no")
			s.goesOnTo(r, seventh.Add(11*time.Hour+time.Minute))
			hears()
			s.is("design E11 on February 8 the cards were", s.cards(customer), "4242, 0341 no, 0341 no")
			s.goesOnTo(r, twoWeeks.Add(day))
			hears()
			s.is("design E11 in the end the cards were", s.cards(customer), "4242, 0341 no, 0341 no")
			s.is("PAY-AC27 in the end it has", s.gets(0), onStart)
		})
	}
}

// TestTheTryThatWorksLeavesAllAsItWas: another card is found on the seventh day. It pays, and each
// month after it.
func TestTheTryThatWorksLeavesAllAsItWas(t *testing.T) { // PAY-AC28, PAY-R12
	t.Parallel()
	s, r, customer, subscription := owing(t, 1, stripetest.Refused)
	s.goesOnTo(r, firstTry.Add(7*day-time.Minute))
	s.paysWith(customer, stripetest.Slow) // a good one, with other digits
	s.goesOnTo(r, firstTry.Add(7*day+2*time.Minute))
	s.stillHas("PAY-AC28 after the seventh day", subscription)
	s.is("PAY-AC28 the cards were", s.cards(customer), "4242, 0341 no, 7726")
	s.goesOnTo(r, twoWeeks.Add(2*day))
	s.stillHas("PAY-AC28 with the two weeks over", subscription)
	s.leapsTo(r, time.Date(2027, time.March, 1, 12, 0, 0, 0, time.UTC))
	s.stillHas("PAY-AC28 in March", subscription)
	s.is("PAY-AC28 in March the cards were", s.cards(customer), "4242, 0341 no, 7726, 7726")
	s.toldOwners("PAY-AC28 all the while", toEach(didNotGo, "zz-ada")...)
}

// TestNothingIsTakenWithoutAskingStripe: it is away when the 14 days end, or a part of it is. All
// goes on until it was asked. If it was paid meanwhile, that is so, and nothing ends.
func TestNothingIsTakenWithoutAskingStripe(t *testing.T) { // PAY-AC27, PAY-R16, design E22
	t.Parallel()
	for name, tc := range map[string]struct {
		match string
		how   stripetest.Trouble
	}{
		"away": {"* *", stripetest.Away}, "in trouble": {"* *", stripetest.Fails},
		"silent about how it stands": {"GET /v1/subscriptions/*", stripetest.Fails},
		"unable to end it":           {"DELETE /v1/subscriptions/*", stripetest.Fails},
	} {
		for _, paid := range []bool{false, true} {
			if paid && strings.HasPrefix(tc.match, "DELETE") {
				continue // whoever has paid isn't ended
			}
			t.Run(fmt.Sprintf("%s, paid %v", name, paid), func(t *testing.T) {
				t.Parallel()
				s, r, customer, subscription := owing(t, 1, stripetest.Refused)
				s.leapsTo(r, twoWeeks.Add(-20*time.Hour))
				mended := s.stripe.Breaks(tc.match, tc.how)
				if paid {
					s.must(s.stripe.Pays(s.invoices(customer, "open")[0], stripetest.Good))
				}
				s.goesOnTo(r, twoWeeks.Add(3*day))
				s.is("PAY-AC27 while Stripe is "+name+" it has", s.gets(0), hadAll)
				mended()
				s.goesOnTo(r, twoWeeks.Add(4*day))
				if paid {
					s.stillHas("PAY-AC27 paid while Stripe was "+name, subscription)
					s.is("PAY-R14 the money is", s.money(customer), "2 taken, 0 back")
				} else {
					s.isOver(r, "PAY-AC27 after Stripe was "+name, customer, subscription)
				}
			})
		}
	}
}

// TestAFailureThatNobodyToldIsFoundAtNight, with the days counted from when it was. A program that
// was away for longer than the two weeks writes to nobody what isn't so any more.
func TestAFailureThatNobodyToldIsFoundAtNight(t *testing.T) { // PAY-AC26, PAY-AC30, design E11, E24
	t.Parallel()
	s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
	customer, subscription := s.buys(0, "small", "mail")
	s.paysWith(customer, stripetest.Refused)
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(-2 * day))
	r.stops()

	night := firstTry.Add(3 * day)
	late := &shop{folder: s.copied(t), stripe: s.stripe, client: s.client, product: s.product, price: s.price}
	for _, found := range []struct {
		s  *shop
		at time.Time
	}{{s, night}, {late, firstTry.Add(20 * day)}} {
		found.s.at(found.at)
		found.s.unheard()
		r := found.s.opens()
		found.s.sleeps(r)
		r.minute()
		if found.s == s {
			s.toldOwners("PAY-AC26 found in the night", toEach(didNotGo, "zz-ada")...)
			s.is("PAY-AC27 found in the night it has", s.gets(0), hadAll)
			if is := s.standing(0); !is.Failed.Equal(firstTry) {
				t.Errorf("design E11 a payment is missing since %v, want %v", is.Failed, firstTry)
			}
			r.stops()
			continue
		}
		late.toldOwners("PAY-AC26 found after 20 days")
		late.isOver(r, "PAY-AC27 found after 20 days", customer, subscription)
	}
}

// TestAPlanThatWasCancelledAndIsNotPaid ends with its two weeks, not with its month: nobody has
// for long what they don't pay for.
func TestAPlanThatWasCancelledAndIsNotPaid(t *testing.T) { // PAY-AC27, PAY-R14, design E30
	t.Parallel()
	s, r, customer, subscription := owing(t, 1, stripetest.Refused)
	s.must(s.client.CancelAtEnd(t.Context(), "zz-end", subscription))
	s.hears(r)
	r.minute()
	s.leapsTo(r, twoWeeks.Add(-time.Minute))
	s.is("PAY-AC27 before the two weeks are over it has", s.gets(0), hadAll)
	s.leapsTo(r, twoWeeks.Add(time.Minute))
	s.isOver(r, "PAY-AC27 cancelled and not paid", customer, subscription)
}

// TestAMailServerThatHangsHoldsUpNoPayment: while an email about a failed payment is on its way
// for ever, another organization has what it just paid for.
func TestAMailServerThatHangsHoldsUpNoPayment(t *testing.T) { // PAY-AC26, PAY-R7
	t.Parallel()
	s, r := opensAt(t, 2, firstTry.AddDate(0, 0, -9))
	came, letGo := make(chan struct{}), make(chan struct{})
	var once, open sync.Once
	opens := func() { open.Do(func() { close(letGo) }) }
	t.Cleanup(opens)
	s.answers(func(line string) error {
		if strings.HasSuffix(line, didNotGo) {
			once.Do(func() { close(came) })
			<-letGo
		}
		return nil
	})
	customer, _ := s.buys(0, "small", "mail")
	s.paysWith(customer, stripetest.Refused)
	s.hears(r)
	r.minute()
	s.at(firstTry.Add(5 * time.Minute))
	s.hears(r)
	r.LookAtStripe(context.Background())
	support.Within(t, support.Hangs, came, "the email about the failed payment to be under way")
	s.buys(1, "big")
	s.hears(r)
	done := make(chan struct{})
	go func() { defer close(done); r.LookAtStripe(context.Background()) }()
	support.Within(t, support.Hangs, done, "the look at the other organization to end")
	s.is("PAY-R7 while the mail server hangs the other one has", s.gets(1), onBig)
	opens()
	r.settled()
	s.toldOwners("PAY-AC26 when it goes on", toEach(didNotGo, "zz-ada")...)
}
