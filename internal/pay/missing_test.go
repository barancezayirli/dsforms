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

// paid is one payment, so many days into March, for the days until the 1st.
func paid(day, cents int, prices ...pay.Price) pay.Payment {
	at := time.Date(2027, 3, day, 11, 0, 0, 0, time.UTC)
	return pay.Payment{Invoice: fmt.Sprint("in_march_", day), At: at, From: at, Until: time.Date(2027, 4, 1, 10, 0, 0, 0, time.UTC), Prices: prices, Sum: usd(int64(cents)), PaidBack: usd(0)}
}

// changed is one for a change in the middle of the month, in the form that Stripe gives it: what
// it brought, and what it took the place of. What stayed isn't named.
func changed(day, cents int, left []pay.Price, brought ...pay.Price) pay.Payment {
	p := paid(day, cents, brought...)
	p.Change, p.Left = true, left
	return p
}

// back is a payment of which so much was given back on March 19, or on the day it was paid.
func back(p pay.Payment, cents int64) pay.Payment {
	if p.PaidBack.Amount = cents; cents >= p.Sum.Amount {
		p.WentBack = time.Date(2027, 3, 19, 12, 0, 0, 0, time.UTC)
	}
	return p
}

func takenBack(p pay.Payment, since time.Time) pay.Payment {
	p.Disputed, p.DisputedAt = true, since
	return p
}

// undone is a change that came late, as it is once what it did to the balance was taken back.
func undone(p pay.Payment) pay.Payment {
	p.Undone, p.WentBack = true, at("2027-03-09 12:00:00")
	return p
}

func usd(cents int64) pay.Money { return pay.Money{Amount: cents, Currency: "usd"} }

var (
	small, big, mail = monthly("small", 1100), monthly("big", 3300), monthly("mail", 700)
	bill, huge       = monthly("bill", 900), monthly("huge", 9900)
	february         = func() pay.Payment {
		p := paid(1, 1100, small)
		p.Invoice, p.At, p.From, p.Until = "in_february", p.At.AddDate(0, -1, 0), p.From.AddDate(0, -1, 0), p.Until.AddDate(0, -1, 0)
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
		"nothing, of nothing before": {having(has, changed(9, 0, nil, mail), paid(1, 1100, small)), "small mail"},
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
	before := back(paid(1, 1800, has...), 1800)
	before.WentBack = at("2027-04-01 12:00:00")
	late := having(has, before)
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
		"a bigger plan": {prices{big}, []pay.Payment{back(changed(9, 1500, prices{small}, big), 1500), month}, []string{"small"}},
		"a part of it":  {prices{big}, []pay.Payment{back(changed(9, 1500, prices{small}, big), 1499), month}, []string{"big"}},
		"an extra":      {prices{small, mail}, []pay.Payment{back(changed(9, 500, nil, mail), 500), month}, []string{"small"}},
		"both at once":  {prices{big, mail}, []pay.Payment{back(changed(9, 2000, prices{small}, big, mail), 2000), month}, []string{"small"}},
		"a bigger plan in the place of a plan and an extra": {prices{big},
			[]pay.Payment{back(changed(9, 1200, prices{small, mail}, big), 1200), paid(1, 1800, small, mail)}, []string{"mail", "small"}},
		"one of the month before":                      {prices{big}, []pay.Payment{paid(1, 3300, big), inFebruary(back(changed(9, 1500, prices{small}, big), 1500)), february}, []string{"big"}},
		"one that is undone at Stripe":                 {prices{small}, []pay.Payment{back(changed(9, 1500, prices{small}, big), 1500), month}, []string{"small"}},
		"one that is undone at Stripe, before another": {prices{small, mail}, []pay.Payment{changed(15, 400, nil, mail), back(changed(9, 1500, prices{small}, big), 1500), month}, []string{"mail", "small"}},
		"one that came late and was undone": {prices{huge}, []pay.Payment{
			undone(changed(9, 0, prices{huge}, big)), changed(9, 5000, prices{small}, huge), month}, []string{"huge"}},
		"one that was bought once more": {prices{big}, []pay.Payment{changed(15, 900, prices{small}, big), back(changed(9, 1500, prices{small}, big), 1500), month}, []string{"big"}},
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

	s := having(prices{big}, back(changed(9, 1500, prices{small}, big), 1500), month)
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

func inFebruary(p pay.Payment) pay.Payment {
	p.At, p.From, p.Until = p.At.AddDate(0, -1, 0), p.From.AddDate(0, -1, 0), p.Until.AddDate(0, -1, 0)
	if !p.WentBack.IsZero() {
		p.WentBack = p.WentBack.AddDate(0, -1, 0)
	}
	return p
}

// TestWhateverIsPaidBackThePaidOnesMakeWhatThereIs: up to three changes in one month, in every
// order, and any of them paid back. A plan takes the place of the plan, an extra is one more, and
// what was paid back in full is as if it had never been: they never have two plans, and never none.
func TestWhateverIsPaidBackThePaidOnesMakeWhatThereIs(t *testing.T) { // PAY-AC29, PAY-R13, design E28, T27 H1
	t.Parallel()
	plans := []pay.Price{small, big, huge}
	isPlan := func(p pay.Price) int {
		return slices.IndexFunc(plans, func(one pay.Price) bool { return one.ID == p.ID })
	}
	var orders [][]pay.Price
	var add func(so []pay.Price)
	add = func(so []pay.Price) {
		if len(so) > 0 {
			orders = append(orders, so)
		}
		if len(so) == 3 {
			return
		}
		for _, next := range []pay.Price{big, huge, mail, bill} {
			there := slices.ContainsFunc(so, func(p pay.Price) bool { return p.ID == next.ID })
			if !there && !(next.ID == big.ID && slices.ContainsFunc(so, func(p pay.Price) bool { return p.ID == huge.ID })) { // less waits for the 1st
				add(append(slices.Clone(so), next))
			}
		}
	}
	add(nil)
	names := func(all []pay.Price) string {
		var out []string
		for _, one := range all {
			out = append(out, one.Product)
		}
		slices.Sort(out)
		return fmt.Sprint(out)
	}
	seen := 0
	for _, order := range orders {
		for which := range 1 << len(order) {
			payments, what := []pay.Payment{paid(1, 1100, small)}, []string{"small"}
			stripes, counts := []pay.Price{small}, []pay.Price{small} // what Stripe has, and what the paid ones make
			for n, brought := range order {
				replaces := func(has []pay.Price) (left, now []pay.Price) {
					for _, one := range has {
						if isPlan(brought) >= 0 && isPlan(one) >= 0 {
							left = append(left, one)
						} else {
							now = append(now, one)
						}
					}
					return left, append(now, brought)
				}
				var left []pay.Price
				left, stripes = replaces(stripes)
				p := changed(3+4*n, 500, left, brought)
				says := brought.Product
				if which&(1<<n) != 0 {
					p, says = back(p, 500), says+" paid back"
				} else {
					_, counts = replaces(counts)
				}
				payments, what = append([]pay.Payment{p}, payments...), append(what, says)
			}
			seen++
			got := pay.Stands(having(stripes, payments...), at("2027-03-20 12:00:00"))
			if names(got.Prices) != names(counts) || got.State != pay.Active {
				t.Errorf("design E28 %q: it stands as %v and gives %s, want %s", what, got.State, names(got.Prices), names(counts))
			}
		}
	}
	if seen < 150 {
		t.Errorf("only %d ways were looked at", seen)
	}
}

// TestAMonthIsPaidBackByTheDayItWentBack, and not by the day somebody looks: before its days were
// over the plan ends, though the next month was charged meanwhile. After them it ends nothing.
func TestAMonthIsPaidBackByTheDayItWentBack(t *testing.T) { // PAY-AC29, PAY-R13, T27 H3
	t.Parallel()
	has := []pay.Price{small, mail}
	march := paid(1, 1800, has...)
	april := paid(1, 1800, has...)
	april.Invoice, april.At, april.From, april.Until = "in_april", at("2027-04-01 11:00:00"), at("2027-04-01 10:00:00"), at("2027-05-01 10:00:00")
	for back, ends := range map[string]bool{
		"2027-03-05 12:00:00": true, "2027-03-31 23:50:00": true,
		"2027-04-01 05:00:00": true, // Stripe's month runs until ten
		"2027-04-01 10:00:00": false, "2027-04-01 10:30:00": false, "2027-04-03 12:00:00": false,
	} {
		for _, asked := range []string{"2027-04-01 00:05:00", "2027-04-01 09:59:00", "2027-04-01 10:30:00", "2027-04-01 12:00:00", "2027-04-03 13:00:00"} {
			if at(asked).Before(at(back)) {
				continue
			}
			month := march
			month.PaidBack, month.WentBack = month.Sum, at(back)
			s := having(has, month)
			if !at(asked).Before(at("2027-04-01 10:00:00")) {
				s.PaidUntil = april.Until
			}
			if !at(asked).Before(april.At) {
				s.Payments = []pay.Payment{april, month}
			}
			want := map[bool]pay.State{true: pay.Ended, false: pay.Active}[ends]
			if got := pay.Stands(s, at(asked)); got.State != want || (gives(got) == "") != ends {
				t.Errorf("PAY-AC29 March paid back at %s and seen at %s: it stands as %v and gives %q, want %v", back, asked, got.State, gives(got), want)
			}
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

// TestWhatIsStillBought: a change that was paid is, also while the bank has its money, and a part that somebody gave back
// changes nothing. One of which all went back or that was undone is as if it had never been bought.
func TestWhatIsStillBought(t *testing.T) { // PAY-R13, PAY-AC29, design E28, E32
	t.Parallel()
	bigger := changed(9, 1500, []pay.Price{small}, big)
	for what, tc := range map[string]struct {
		p    pay.Payment
		gone bool
	}{
		"paid":                          {bigger, false},
		"a cent is back":                {back(bigger, 1), false},
		"all but a cent is back":        {back(bigger, 1499), false},
		"all is back":                   {back(bigger, 1500), true},
		"it is disputed":                {takenBack(bigger, at("2027-03-12 09:00:00")), false},
		"it came late, and was undone":  {undone(changed(9, 0, []pay.Price{huge}, big)), true},
		"it cost nothing that was paid": {changed(9, 0, nil, mail), false},
	} {
		if got := pay.Gone(tc.p); got != tc.gone {
			t.Errorf("PAY-AC29 %s: that it is no longer bought is %v, want %v", what, got, tc.gone)
		}
	}
}
