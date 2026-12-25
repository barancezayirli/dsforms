package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What waits and what is noted, on the page of payment and invoices (T26 of phase 3): a bank that is to be
// answered, a choice for the 1st, and until when a cancelled plan is there. The driver is in
// hosted_billing_test.go and hosted_changing_test.go.

// ofTheBank is what a page says while the bank wants to know who pays.
var ofTheBank = regexp.MustCompile(`Your bank wants you to confirm the payment\. .*? UTC\.`)

// TestThePageOfPaymentSaysThatTheBankWaits: the same as the page of the plan, with the way there, and
// both look again by themselves, as whoever confirms may do it in another tab (e2e/billing.spec.ts). What
// was chosen before the bigger plan still shows, though Stripe's own copy has it no more.
func TestThePageOfPaymentSaysThatTheBankWaits(t *testing.T) { // PAY-AC13, PAY-AC25, PAY-R9, design E30, E33
	t.Parallel()
	for before, one := range map[string]struct {
		notes func(c *counter)
		says  string
		next  string // beside "Next payment"
	}{
		"nothing":        {func(*counter) {}, "Small plan and Email, $18.00 every month.", "April 1, 2027"},
		"cancelled":      {func(c *counter) { c.cancels(c.forYears(c.ada)) }, "Your plan ends on March 31.", "None"},
		"a smaller plan": {func(c *counter) { c.notes("mail") }, "Email from April 1, $7.00 every month.", "$7.00"},
		"an extra stops": {func(c *counter) { c.notes("small") }, "Small plan from April 1, $11.00 every month.", "$11.00"},
	} {
		t.Run(before, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small", "mail")
			one.notes(c)
			c.picks(stripetest.Asks)
			ada := c.forYears(c.ada)
			invoice := ada.post(c.offers(ada, "big").sends()).to
			if !strings.HasPrefix(invoice, "https://invoice.example/i/") {
				t.Fatalf("it leads to %q, so this tests no bank that waits", invoice)
			}
			c.settled()
			plan, page := plainly(mainOf(ada.at("/plan"))), c.bill(ada)
			said := ofTheBank.FindString(plan.words)
			if !strings.Contains(said, "until March 21, 11:00 UTC.") {
				t.Fatalf("design E33 the page of the plan says %q", said)
			}
			c.is("design E33 the page of payment says", ofTheBank.FindString(page.words), said)
			for where, a := range map[string]answer{"the plan": plan, "payment": page} {
				a.saysNone(t, "design E33 on the page of "+where, "few seconds")
				if n := a.again(); n < 1 || n > 10 {
					t.Errorf("design E33 the page of %s looks again after %d seconds, want every few while the bank waits", where, n)
				}
				if a.buttonOf("Confirm the payment") == nil {
					t.Errorf("design E33 from the page of %s there is no way to the bank: %q", where, buttonsOf(a))
				} else if to := ada.press(a, "Confirm the payment", nil).to; to != invoice {
					t.Errorf("design E33 from the page of %s it leads to %q, want %s", where, to, invoice)
				}
			}
			page.saysAll(t, "design E30 with "+before+" chosen before", one.says)
			if strings.Contains(page.body, ">Open<") { // that is of a month that is unpaid
				t.Errorf("design E33 the sum that the bank waits for stands as a debt: %.500s", page.words)
			}
			if got := page.said(t, "Next payment"); !strings.Contains(got, one.next) {
				t.Errorf("design E30 with %s chosen before, the next payment is %q, want %q in it", before, got, one.next)
			}
		})
	}
}

// TestWhatIsNotedForThe1stIsOnThePageOfPayment, in its own words and with its own sum, and the question
// before a cancellation names the plan that isn't coming then.
func TestWhatIsNotedForThe1stIsOnThePageOfPayment(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R9, PAY-R11
	t.Parallel()
	for what, one := range map[string]struct {
		paid, then         []string
		now, says, sum     string
		dropped, neverSays string
	}{
		"nothing":                                 {[]string{"big", "mail"}, nil, "Big plan and Email, $40.00 every month.", "", "", "", "is dropped"},
		"a smaller plan":                          {[]string{"big"}, []string{"small"}, "Big plan, $33.00 every month.", "Small plan from April 1, $11.00 every month.", "$11.00", "The change to the Small plan is dropped.", "Your plan ends"},
		"a smaller plan, and the extra stays":     {[]string{"big", "mail"}, []string{"small", "mail"}, "Big plan and Email, $40.00 every month.", "Small plan and Email from April 1, $18.00 every month.", "$18.00", "The change to the Small plan is dropped.", "Your plan ends"},
		"the first plan, and the extra stays":     {[]string{"big", "mail"}, []string{"mail"}, "Big plan and Email, $40.00 every month.", "Email from April 1, $7.00 every month.", "$7.00", "The change to the Start plan is dropped.", "Your plan ends"},
		"an extra that stops, and the plan stays": {[]string{"big", "mail"}, []string{"big"}, "Big plan and Email, $40.00 every month.", "Big plan from April 1, $33.00 every month.", "$33.00", "", "The change to the"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, one.paid...)
			if one.then != nil {
				c.notes(one.then...)
			}
			ada := c.forYears(c.ada)
			page := c.bill(ada)
			page.saysAll(t, "PAY-R9", one.now, one.says)
			if at, then := strings.Index(page.words, one.now), strings.Index(page.words, one.says); one.says != "" && (then < at || then > strings.Index(page.words, "Next payment")) {
				t.Errorf("PAY-R9 what comes stands at %d, want it under what is, at %d, and above the rest", then, at)
			}
			next := page.said(t, "Next payment")
			if one.then == nil {
				c.is("PAY-R11 the next payment is", next, "April 1, 2027")
				page.saysNone(t, "PAY-R9 with nothing noted", " from April 1")
			} else if !strings.HasPrefix(next, "April 1, 2027") || !strings.Contains(next, one.sum) {
				t.Errorf("PAY-R11 the next payment is %q, want its day and %s", next, one.sum)
			}
			f := page.formTo("/admin" + cancelAt)
			if f == nil {
				t.Fatalf("PAY-AC25 there is nothing to cancel with: %q", buttonsOf(page))
			}
			asked := plainly(mainOf(ada.press(page, cancelPlan, nil)))
			for where, words := range map[string]string{"the box": f.attr("data-confirm"), "the page that asks": asked.words} {
				words = strings.NewReplacer("\u2068", "", "\u2069", "").Replace(words)
				if !strings.Contains(words, one.dropped) || strings.Contains(words, one.neverSays) {
					t.Errorf("PAY-AC25 %s says %q, want %q in it and not %q", where, words, one.dropped, one.neverSays)
				}
			}
			// Cancelled, nothing of it is coming any more.
			c.cancels(ada)
			c.saysTheSame("cancelled", ada).saysNone(t, "PAY-AC25 cancelled", " from April 1")
		})
	}
}

// TestTheDayThatIsNamedIsTheDayThatIsWritten: somebody at Stripe had a month begin later, so more is paid than
// this one. The page, the question and the cancellation go by the same day, also while Stripe can't
// be asked.
func TestTheDayThatIsNamedIsTheDayThatIsWritten(t *testing.T) { // PAY-AC25, PAY-R8, design E22
	t.Parallel()
	for last, until := range map[string]time.Time{"March 31": utc(time.April, 1, 10, 0), "May 31": utc(time.June, 1, 10, 0)} {
		t.Run(last, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small")
			is, err := c.main.Standing(c.acme)
			c.must(err)
			is.PaidUntil, is.Asked = until, c.now()
			c.must(c.main.Settle(c.acme, is))
			ada := c.forYears(c.ada)
			page := c.bill(ada)
			page.saysAll(t, "PAY-AC25 beside the button", "You keep the plan until "+last+".")
			plainly(mainOf(ada.press(page, cancelPlan, nil))).saysAll(t, "PAY-AC25 the question", "You keep the plan until "+last+".")
			mended := c.stripe.Breaks("* *", stripetest.Away)
			defer mended()
			c.lands(ada, toCancel(ada))
			change, err := c.main.PaidChange(c.acme)
			c.must(err)
			if change.Key == "" || !pay.MonthBegins(change.Turn).AddDate(0, 0, -1).Equal(pay.MonthBegins(until).AddDate(0, 0, -1)) {
				t.Errorf("PAY-AC25 written down is an end with %v, want the one that was named, %v", change.Turn, until)
			}
		})
	}
}
