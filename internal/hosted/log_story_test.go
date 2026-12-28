package hosted_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// idsOfStripe are those of a payer, a subscription and what was asked and paid. What is sold has ids too, which say
// nothing of anybody.
var idsOfStripe = regexp.MustCompile(`\b(cus|sub|in|pi|ch|pm|cs|si|re|du|cbtxn|sub_sched)_[0-9A-Za-z_]{6,}`)

// TestTheLogOfAWholeStoryHasNoIdOfStripe: what is bought, bought twice, refused, disputed, ended and deleted, each with
// a Stripe that is away, answers nonsense or refuses. The log says of which organization it is, and of nobody
// else's money whose that is: whoever runs the service has the id by email.
func TestTheLogOfAWholeStoryHasNoIdOfStripe(t *testing.T) { // PAY-R15, PAY-R16, phase 3 M5
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	s, r := opensAt(t, 3, march)
	troubled := func(match string, how stripetest.Trouble, does func()) { // which fails where nothing asks it
		t.Helper()
		mended := s.stripe.Breaks(match, how)
		does()
		mended()
		s.at(s.now().Add(time.Minute))
	}
	all := []stripetest.Trouble{stripetest.Away, stripetest.Garbled, stripetest.Fails, stripetest.Busy, stripetest.Refuses, stripetest.Forbids}
	turn := func() { s.stripeTellsAll(r); r.minute() }
	night := func() { s.stripeTellsAll(r); s.sleeps(r) }
	said := ownprocess.Logged(func() {
		var customers, subscriptions []string
		for n := range 3 {
			customer, subscription := s.buys(n, "small", "mail")
			customers, subscriptions = append(customers, customer), append(subscriptions, subscription)
		}
		for _, how := range all {
			troubled("GET *", how, turn)
		}
		turn()

		second, _ := s.buys(0, "big")
		troubled("DELETE *", stripetest.Away, turn)
		troubled("DELETE *", stripetest.Forbids, turn)
		troubled(backTo, stripetest.Away, turn)
		night()
		s.is("PAY-R14 of the second one there are", s.money(second), "1 taken, 1 back")

		// One is deleted, and goes on at Stripe, where April is taken of it. Somebody pays for it after that on a
		// page that was open still, twice.
		s.cancelsIt(subscriptions[1])
		turn()
		troubled("DELETE *", stripetest.Away, func() { s.must(r.deletes(1)); r.settled() })
		s.stripe.Does("POST", "subscriptions/"+subscriptions[1], "cancel_at_period_end", "false")
		s.paysWith(customers[0], stripetest.Refused)
		s.paysWith(customers[2], stripetest.Disputed)
		s.at(noonOfApril)
		turn()
		night()
		s.isGone(1)
		s.buysAgain(1, customers[1], "small")
		troubled("DELETE *", stripetest.Away, night)
		for _, how := range all {
			troubled("GET /v1/subscriptions/*", how, night)
		}
		troubled("DELETE *", stripetest.Forbids, night)
		night()

		s.stripe.Decides(customers[2], "lost")
		troubled("DELETE *", stripetest.Fails, turn)
		s.goesOnTo(r, noonOfApril.AddDate(0, 0, 13))
		s.stripe.Breaks(toClose, stripetest.Refuses)
		s.goesOnTo(r, noonOfApril.AddDate(0, 0, 16))
	})
	if lines := strings.Count(said, "\n"); lines < 20 || !strings.Contains(said, s.ids[0]) {
		t.Fatalf("the log has %d lines, so this tests nothing: %s", lines, said)
	}
	for line := range strings.Lines(said) {
		if ids := idsOfStripe.FindAllString(line, -1); len(ids) != 0 {
			t.Errorf("PAY-R16 the log has %q in it: %s", ids, line)
		}
	}
	if !strings.Contains(strings.Join(s.written(), "\n"), "Its id at Stripe: sub_") {
		t.Error("design E23 no email has the id of what was paid for nobody, or this tests nothing")
	}
}
