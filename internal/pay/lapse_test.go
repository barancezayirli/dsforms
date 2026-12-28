package pay_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// A payment that the bank has taken back, day by day (T27 of phase 3). What is expected comes from planning/specs/payments.md
// (PAY-R13, PAY-D10), the design's E11, E28, E30 and E32, and the epic's T27. The driver is in missing_test.go, months_test.go
// and standing_test.go.

const second = "2006-01-02 15:04:05"

// reads is how it stands: what is missing since when, and of each price whether it goes and what comes instead, as
// "big>small". Of a dispute it has the day on which that was paid.
func reads(s pay.Standing) string {
	state := map[pay.State]string{pay.Active: "paid", pay.Ended: "ended"}[s.State]
	if s.State == pay.Late {
		if state = "unpaid since " + s.Failed.UTC().Format(second); s.Disputed {
			state = "disputed since " + s.Failed.UTC().Format(second)
			var paid []string
			for _, one := range s.Prices {
				paid = append(paid, time.Unix(one.DisputedPaid, 0).UTC().Format("Jan 2"))
			}
			for _, day := range paid[:min(1, len(paid))] {
				state += ", paid " + day
			}
		}
	}
	var all []string
	for _, one := range s.Prices {
		says := one.Product
		if one.Lapses && one.ID == mail.ID {
			says += ">" // nothing takes the place of an extra, and nobody reads there what would
		} else if one.Lapses {
			says += ">" + one.For
		} else if one.For != "" {
			says += " for " + one.For // which nothing says of one that stays
		}
		all = append(all, says)
	}
	if state += ": " + strings.Join(all, " "); !s.NextAt.IsZero() {
		state += ", from " + s.NextAt.UTC().Format(second) + " " + called(s.Next)
	}
	return state
}

// TestADisputeDayByDay: until its two weeks are over all works, and it says what goes. Then a change alone goes, as if its
// dispute had been lost at that moment, and what was there before it and beside it stays. A month goes before a change.
func TestADisputeDayByDay(t *testing.T) { // PAY-R12, PAY-R13, PAY-D10, design E11, E28, E30, E32
	t.Parallel()
	type prices = []pay.Price
	const march12 = "disputed since 2027-03-12 09:00:00"
	month := paid(1, 1100, small)
	bigger := changed(9, 1500, prices{small}, big)
	since := func(p pay.Payment, when string) pay.Payment { return takenBack(p, at(when)) }
	open := since(bigger, "2027-03-12 09:00:00")
	won := func(when string) pay.Payment {
		p := bigger
		p.WonTaken, p.WonBack = at("2027-03-12 09:00:00"), at(when)
		return p
	}
	with := func(s pay.Subscription, do func(s *pay.Subscription)) pay.Subscription { do(&s); return s }
	for what, tc := range map[string]struct {
		s    pay.Subscription
		days map[string]string // when it is asked, and how it stands then
	}{
		"a bigger plan": {having(prices{big}, open, month), map[string]string{
			"2027-03-12 09:00:00": march12 + ", paid Mar 9: big>small",
			"2027-03-19 09:00:00": march12 + ", paid Mar 9: big>small", // the seventh day
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: big>small",
			"2027-03-26 09:00:00": "paid: small",
			"2027-03-31 23:59:59": "paid: small",
		}},
		"an extra": {having(prices{small, mail}, since(changed(9, 500, nil, mail), "2027-03-12 09:00:00"), month), map[string]string{
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: small mail>",
			"2027-03-26 09:00:00": "paid: small",
		}},
		"a bigger plan and an extra by one payment": {having(prices{big, mail}, since(changed(9, 2000, prices{small}, big, mail), "2027-03-12 09:00:00"), month), map[string]string{
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: big>small mail>",
			"2027-03-26 09:00:00": "paid: small",
		}},
		"an extra, with a bigger plan bought after it": {having(prices{big, mail}, changed(15, 900, prices{small}, big), since(changed(9, 500, nil, mail), "2027-03-12 09:00:00"), month), map[string]string{
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: big mail>",
			"2027-03-26 09:00:00": "paid: big",
		}},
		// Nothing goes by it, so nothing is missing that anybody would have to be told of.
		"a bigger plan that has given way to another": {having(prices{huge}, changed(15, 5000, prices{big}, huge), open, month), map[string]string{
			"2027-03-16 12:00:00": "paid: huge",
			"2027-03-26 09:00:00": "paid: huge",
		}},
		"the month alone": {having(prices{small, mail}, since(paid(1, 1800, small, mail), "2027-03-12 09:00:00")), map[string]string{
			"2027-03-12 09:00:00": march12 + ", paid Mar 1: small mail",
			"2027-03-26 08:59:59": march12 + ", paid Mar 1: small mail", // then its subscription is ended at Stripe
		}},
		"the month, and then a change of it": {having(prices{big}, open, since(month, "2027-03-05 09:00:00")), map[string]string{
			"2027-03-13 12:00:00": "disputed since 2027-03-05 09:00:00, paid Mar 1: big",
			"2027-03-19 08:59:59": "disputed since 2027-03-05 09:00:00, paid Mar 1: big",
		}},
		"a change, and then its month": {having(prices{big}, open, since(month, "2027-03-15 09:00:00")), map[string]string{
			"2027-03-16 12:00:00": "disputed since 2027-03-15 09:00:00, paid Mar 1: big",
			"2027-03-26 09:00:00": "disputed since 2027-03-15 09:00:00, paid Mar 1: big", // by the month's own two weeks
			"2027-03-29 08:59:59": "disputed since 2027-03-15 09:00:00, paid Mar 1: big",
		}},
		"a change, and its month a second before that goes": {having(prices{big}, open, since(month, "2027-03-26 08:59:59")), map[string]string{
			"2027-03-26 09:00:00": "disputed since 2027-03-26 08:59:59, paid Mar 1: big",
		}},
		"a change, and its month once that is gone": {having(prices{big}, open, since(month, "2027-03-26 09:00:00")), map[string]string{
			"2027-03-26 09:00:00": "disputed since 2027-03-26 09:00:00, paid Mar 1: small",
			"2027-03-31 12:00:00": "disputed since 2027-03-26 09:00:00, paid Mar 1: small",
		}},
		"two changes, one after the other": {having(prices{big, mail}, open, since(changed(3, 600, nil, mail), "2027-03-05 09:00:00"), month), map[string]string{
			"2027-03-13 12:00:00": "disputed since 2027-03-05 09:00:00, paid Mar 3: big mail>",
			"2027-03-19 08:59:59": "disputed since 2027-03-05 09:00:00, paid Mar 3: big mail>",
			"2027-03-19 09:00:00": march12 + ", paid Mar 9: big>small",
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: big>small",
			"2027-03-26 09:00:00": "paid: small",
		}},
		"won a second before its two weeks were over": {having(prices{big}, won("2027-03-26 08:59:59"), month), map[string]string{
			"2027-03-26 08:59:59": "paid: big", "2027-03-26 09:00:00": "paid: big", "2027-03-31 23:59:59": "paid: big",
		}},
		"won as they were over": {having(prices{big}, won("2027-03-26 09:00:00"), month), map[string]string{ // it brings nothing back
			"2027-03-26 09:00:00": "paid: small", "2027-03-31 23:59:59": "paid: small",
		}},
		// Bought and disputed on the last day of March: April was charged for it, and its two weeks end there.
		"a bigger plan of the last day of a month": {until(1, prices{big}, ofMonth(0, small), since(changed(31, 100, prices{small}, big), "2027-03-31 22:00:00"), ofMonth(1, big)), map[string]string{
			"2027-04-01 12:00:00": "disputed since 2027-03-31 22:00:00, paid Mar 31: big>small",
			"2027-04-14 21:59:59": "disputed since 2027-03-31 22:00:00, paid Mar 31: big>small",
			"2027-04-14 22:00:00": "paid: small",
		}},
		"a bigger plan, and the former one is noted for the 1st": {with(having(prices{big}, open, month), func(s *pay.Subscription) { s.Next, s.NextAt = prices{small}, s.PaidUntil }), map[string]string{
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: big>small, from 2027-04-01 00:00:00 small",
			"2027-03-26 09:00:00": "paid: small",
		}},
		"a bigger plan, and the end is noted": {with(having(prices{big}, open, month), func(s *pay.Subscription) { s.EndsAt = s.PaidUntil }), map[string]string{
			"2027-03-26 08:59:59": march12 + ", paid Mar 9: big>small, from 2027-04-01 00:00:00 ",
			"2027-03-26 09:00:00": "paid: small, from 2027-04-01 00:00:00 ",
			"2027-04-01 00:00:00": "ended: ",
		}},
		// The card said no to April. That is what has to be paid, by its own two weeks, and the change goes by its own all the same.
		"a bigger plan, and the next month isn't paid": {with(until(1, prices{big}, ofMonth(0, small), since(changed(28, 200, prices{small}, big), "2027-03-30 09:00:00")), func(s *pay.Subscription) {
			s.State, s.Open = pay.Late, &pay.Invoice{ID: "in_april", At: at("2027-04-01 10:00:00"), OpenSince: at("2027-04-01 11:00:00"), Sum: usd(3300), State: pay.InvoiceOpen}
		}), map[string]string{
			"2027-04-02 12:00:00": "unpaid since 2027-04-01 11:00:00: big",
			"2027-04-13 08:59:59": "unpaid since 2027-04-01 11:00:00: big",
			"2027-04-13 09:00:00": "unpaid since 2027-04-01 11:00:00: small",
		}},
	} {
		for asked, want := range tc.days {
			if got := reads(pay.StandsDue(tc.s, at(asked))); got != want {
				t.Errorf("design E32 %s, at %s it reads\n%s\nwant\n%s", what, asked, got, want)
			}
		}
	}
}

// TestTwoDisputesThatEndOnOneDay: both go on that day, so both are named with it, and each goes at its own hour.
func TestTwoDisputesThatEndOnOneDay(t *testing.T) { // PAY-D10, design E32
	t.Parallel()
	bigger := takenBack(changed(9, 1500, []pay.Price{small}, big), at("2027-03-12 23:59:59"))
	extra := takenBack(changed(3, 600, nil, mail), at("2027-03-12 00:00:00"))
	s := having([]pay.Price{big, mail}, bigger, extra, paid(1, 1100, small))
	goes := func(asked string) (names string, day string) {
		got := pay.StandsDue(s, at(asked))
		for _, one := range got.Prices {
			if names += one.Product; one.Lapses {
				names += " goes, "
			} else {
				names += " stays, "
			}
		}
		return fmt.Sprint(got.State == pay.Late, " ", names), pay.EndsUnpaid(got.Failed).UTC().Format(time.DateOnly)
	}
	for asked, want := range map[string]string{
		"2027-03-13 12:00:00": "true big goes, mail goes, ",
		"2027-03-25 23:59:59": "true big goes, mail goes, ",
		"2027-03-26 00:00:00": "true big goes, ",
		"2027-03-26 23:59:58": "true big goes, ",
	} {
		if got, day := goes(asked); got != want || day != "2027-03-26" {
			t.Errorf("design E32 at %s late is %q, by %s; want %q, by 2027-03-26", asked, got, day, want)
		}
	}
	if got := reads(pay.StandsDue(s, at("2027-03-26 23:59:59"))); got != "paid: small" {
		t.Errorf("design E32 once both are gone it reads %q, want small alone", got)
	}
}

// TestWhetherAMonthIsDisputed: a month that the bank has, until it is decided. A change never makes one.
func TestWhetherAMonthIsDisputed(t *testing.T) { // PAY-D10, design E32
	t.Parallel()
	has, since := []pay.Price{small}, at("2027-03-12 09:00:00")
	month, bigger := paid(1, 1100, small), changed(9, 1500, []pay.Price{small}, big)
	for what, tc := range map[string]struct {
		s  pay.Subscription
		is bool
	}{
		"nothing is":           {having(has, bigger, month), false},
		"a change is":          {having(has, takenBack(bigger, since), month), false},
		"the month is":         {having(has, bigger, takenBack(month, since)), true},
		"the month before is":  {having(has, month, takenBack(february, since)), true},
		"both are":             {having(has, takenBack(bigger, since), takenBack(month, since)), true},
		"it was lost":          {having(has, takenBack(back(month, 1100), since)), false},
		"nothing is paid here": {having(nil), false},
	} {
		if got := pay.MonthDisputed(tc.s); got != tc.is {
			t.Errorf("PAY-D10 %s: a month is disputed is %v, want %v", what, got, tc.is)
		}
	}
}
