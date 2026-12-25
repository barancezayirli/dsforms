package pay_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// What a subscription gives once money of it went back (T27 of phase 3): paid back by whoever
// runs the service, or taken back by the bank of the customer. What is expected comes from
// planning/specs/payments.md (PAY-R13, PAY-AC29, PAY-D10), the design's E11, E28 and E32, and
// the epic's T27. The driver is in standing_test.go. Every id and price is made up.

// paid is one payment, so many days into March.
func paid(day, cents int, prices ...pay.Price) pay.Payment {
	return pay.Payment{Invoice: fmt.Sprint("in_march_", day), At: time.Date(2027, 3, day, 11, 0, 0, 0, time.UTC), Prices: prices, Sum: usd(int64(cents)), PaidBack: usd(0)}
}

// changed is one for a change in the middle of the month.
func changed(day, cents int, prices ...pay.Price) pay.Payment {
	p := paid(day, cents, prices...)
	p.Change = true
	return p
}

func back(p pay.Payment, cents int64) pay.Payment { p.PaidBack.Amount = cents; return p }

func takenBack(p pay.Payment, since time.Time) pay.Payment {
	p.Disputed, p.DisputedAt = true, since
	return p
}

func usd(cents int64) pay.Money { return pay.Money{Amount: cents, Currency: "usd"} }

var (
	small, big, mail = monthly("small", 1100), monthly("big", 3300), monthly("mail", 700)
	bill             = monthly("bill", 900)
	february         = func() pay.Payment {
		p := paid(1, 1100, small)
		p.Invoice, p.At = "in_february", p.At.AddDate(0, -1, 0)
		return p
	}()
)

// having is a subscription until April 1 that has these prices and payments, the newest first.
func having(prices []pay.Price, payments ...pay.Payment) pay.Subscription {
	return subscription(func(s *pay.Subscription) { s.Prices, s.Payments = prices, payments })
}

// TestWhatIsPaidBackEnds: all of the running month, and it is over at once. A part of it, or an
// earlier month, and nothing changes.
func TestWhatIsPaidBackEnds(t *testing.T) { // PAY-AC29, PAY-R13
	t.Parallel()
	asked := at("2027-03-20 12:00:00")
	has := []pay.Price{small, mail}
	for what, tc := range map[string]struct {
		s     pay.Subscription
		gives string
	}{
		"nothing":                    {having(has, paid(1, 1800, has...)), "small mail"},
		"all but a cent":             {having(has, back(paid(1, 1800, has...), 1799)), "small mail"},
		"all of the month":           {having(has, back(paid(1, 1800, has...), 1800)), ""},
		"all, and the one before":    {having(has, back(paid(1, 1800, has...), 1800), back(february, 1100)), ""},
		"all of its first days":      {having(has, back(paid(19, 700, has...), 700)), ""},
		"all of the month before":    {having(has, paid(1, 1800, has...), back(february, 1100)), "small mail"},
		"more than was paid":         {having(has, back(paid(1, 1800, has...), 1801)), ""}, // by hand, for the trouble
		"nothing, of nothing":        {having(has, paid(1, 0, has...)), "small mail"},      // it waits on the balance
		"nothing, of nothing before": {having(has, changed(9, 0, has...), paid(1, 1100, small)), "small mail"},
	} {
		got := pay.Stands(tc.s, asked)
		if gives(got) != tc.gives {
			t.Errorf("PAY-AC29 with %s paid back it gives %q, want %q", what, gives(got), tc.gives)
		}
		if want := map[bool]pay.State{true: pay.Ended, false: pay.Active}[tc.gives == ""]; got.State != want || !got.Failed.IsZero() {
			t.Errorf("PAY-AC29 with %s paid back it stands as %v, missing since %v; want %v", what, got.State, got.Failed, want)
		}
	}

	// Whatever was noted for the 1st goes with it, and one that is over stays so.
	noted := having(has, back(paid(1, 1800, has...), 1800))
	noted.Next, noted.NextAt = []pay.Price{small}, noted.PaidUntil
	ends := having(has, back(paid(1, 1800, has...), 1800))
	ends.EndsAt = ends.PaidUntil
	over := having(has, paid(1, 1800, has...))
	over.State = pay.Ended
	for what, s := range map[string]pay.Subscription{"less noted": noted, "an end noted": ends, "an end": over} {
		if got := pay.Stands(s, asked); got.State != pay.Ended || gives(got) != "" {
			t.Errorf("PAY-AC29 with %s it stands as %v and gives %q, want nothing", what, got.State, gives(got))
		}
	}
	// The month turned, and the bank says no to the next one: the one before is an earlier month.
	late := having(has, back(paid(1, 1800, has...), 1800))
	late.State, late.PaidUntil = pay.Late, at("2027-05-01 10:00:00")
	late.Open = &pay.Invoice{ID: "in_april", At: at("2027-04-01 11:00:00"), Sum: usd(1800), State: pay.InvoiceOpen, Tries: 1}
	if got := pay.Stands(late, at("2027-04-02 12:00:00")); got.State != pay.Late || gives(got) != "small mail" {
		t.Errorf("PAY-AC29 with the month before an unpaid one paid back it stands as %v and gives %q, want it as unpaid", got.State, gives(got))
	}
}

// TestAChangeThatIsPaidBackIsUndone, and nothing else: what it brought is gone, what it took the
// place of is there again, and what was bought before and after it stays.
func TestAChangeThatIsPaidBackIsUndone(t *testing.T) { // PAY-AC29, PAY-R13, design E28
	t.Parallel()
	month := paid(1, 1100, small)
	type prices = []pay.Price
	for what, tc := range map[string]struct {
		has      prices
		payments []pay.Payment
		gives    []string
	}{
		"a bigger plan": {prices{big}, []pay.Payment{back(changed(9, 1500, big), 1500), month}, []string{"small"}},
		"a part of it":  {prices{big}, []pay.Payment{back(changed(9, 1500, big), 1499), month}, []string{"big"}},
		"an extra":      {prices{small, mail}, []pay.Payment{back(changed(9, 500, small, mail), 500), month}, []string{"small"}},
		"an extra, with another one after it": {prices{small, mail, bill},
			[]pay.Payment{changed(15, 400, small, mail, bill), back(changed(9, 500, small, mail), 500), month}, []string{"bill", "small"}},
		"the later of two":   {prices{big, mail}, []pay.Payment{back(changed(15, 900, big, mail), 900), changed(9, 500, small, mail), month}, []string{"mail", "small"}},
		"the earlier of two": {prices{big, mail}, []pay.Payment{changed(15, 400, big, mail), back(changed(9, 1500, big), 1500), month}, []string{"mail", "small"}},
		"both":               {prices{big, mail}, []pay.Payment{back(changed(15, 400, big, mail), 400), back(changed(9, 1500, big), 1500), month}, []string{"small"}},
		"one of the month before": {prices{big},
			[]pay.Payment{paid(1, 3300, big), func() pay.Payment { p := back(changed(9, 1500, big), 1500); p.At = p.At.AddDate(0, -1, 0); return p }(), february}, []string{"big"}},
		"one that somebody undid at Stripe": {prices{small}, []pay.Payment{back(changed(9, 1500, big), 1500), month}, []string{"small"}},
		"one that was bought once more":     {prices{big}, []pay.Payment{changed(15, 900, big), back(changed(9, 1500, big), 1500), month}, []string{"big"}},
	} {
		got := pay.Stands(having(tc.has, tc.payments...), at("2027-03-20 12:00:00"))
		var products []string
		for _, one := range got.Prices {
			products = append(products, one.Product)
		}
		slices.Sort(products)
		if !slices.Equal(products, tc.gives) || got.State != pay.Active {
			t.Errorf("design E28 with %s paid back it stands as %v and gives %q, want %q", what, got.State, products, tc.gives)
		}
	}

	s := having(prices{big}, back(changed(9, 1500, big), 1500), month)
	for what, tc := range map[string]struct {
		change func(s *pay.Subscription)
		gives  string
	}{
		"the same noted for the 1st": {func(s *pay.Subscription) { s.Next, s.NextAt = prices{small}, s.PaidUntil }, "small"}, // nothing changes then
		"less noted":                 {func(s *pay.Subscription) { s.Next, s.NextAt = prices{mail}, s.PaidUntil }, "small, from 2027-04-01 00:00:00 mail"},
		"an end noted":               {func(s *pay.Subscription) { s.EndsAt = s.PaidUntil }, "small, from 2027-04-01 00:00:00 "},
	} {
		one := s
		tc.change(&one)
		if got := gives(pay.Stands(one, at("2027-03-20 12:00:00"))); got != tc.gives {
			t.Errorf("design E28 with a change paid back and %s it gives %q, want %q", what, got, tc.gives)
		}
	}
}

// TestTheTwoWeeksBeginAtTheFirstTry of Stripe: the invoice of a month is an hour older.
func TestTheTwoWeeksBeginAtTheFirstTry(t *testing.T) { // PAY-AC27, PAY-R12, design E11
	t.Parallel()
	s := having([]pay.Price{small}, february)
	s.State, s.PaidUntil = pay.Late, at("2027-04-01 10:00:00")
	s.Open = &pay.Invoice{ID: "in_open", At: at("2027-03-01 10:00:00"), OpenSince: at("2027-03-01 11:00:00"), Sum: usd(1100), State: pay.InvoiceOpen, Tries: 3}
	if got := pay.Stands(s, at("2027-03-09 12:00:00")).Failed; !got.Equal(s.Open.OpenSince) {
		t.Errorf("design E11 a payment is missing since %v, want since the first try at %v", got, s.Open.OpenSince)
	}
}

// TestADisputeIsAPaymentThatIsMissing, since the bank took it back and until it is decided. What
// was paid goes on until the two weeks are over.
func TestADisputeIsAPaymentThatIsMissing(t *testing.T) { // PAY-R13, PAY-D10, design E32
	t.Parallel()
	has := []pay.Price{small, mail}
	since, before := at("2027-03-12 09:00:00"), at("2027-03-05 09:00:00")
	month := paid(1, 1800, has...)
	unpaid := func(s pay.Subscription) pay.Subscription {
		s.State, s.Open = pay.Late, &pay.Invoice{ID: "in_open", At: at("2027-03-01 11:00:00"), Sum: usd(1800), State: pay.InvoiceOpen, Tries: 1}
		return s
	}
	for what, tc := range map[string]struct {
		s        pay.Subscription
		state    pay.State
		since    time.Time
		disputed bool
	}{
		"the running month":                 {having(has, takenBack(month, since)), pay.Late, since, true},
		"the one before":                    {having(has, month, takenBack(february, since)), pay.Late, since, true},
		"two of them":                       {having(has, takenBack(month, since), takenBack(february, before)), pay.Late, before, true},
		"one of which a part was paid back": {having(has, takenBack(back(month, 100), since)), pay.Late, since, true},
		"one before a month that is unpaid": {unpaid(having(has, takenBack(february, since))), pay.Late, at("2027-03-01 11:00:00"), false},
		"one that was won":                  {having(has, month), pay.Active, time.Time{}, false},
		"one that was lost":                 {having(has, back(month, 1800)), pay.Ended, time.Time{}, false},
		"one of what was paid back before":  {having(has, takenBack(back(month, 1800), since)), pay.Ended, time.Time{}, false},
	} {
		got := pay.Stands(tc.s, at("2027-03-13 12:00:00"))
		if got.State != tc.state || !got.Failed.Equal(tc.since) || got.Disputed != tc.disputed {
			t.Errorf("design E32 with a dispute of %s it stands as %v, missing since %v, disputed: %v; want %v, %v, %v", what, got.State, got.Failed, got.Disputed, tc.state, tc.since, tc.disputed)
		}
		if want := map[bool]string{true: "", false: "small mail"}[tc.state == pay.Ended]; gives(got) != want {
			t.Errorf("design E32 with a dispute of %s it gives %q, want %q", what, gives(got), want)
		}
	}
}
