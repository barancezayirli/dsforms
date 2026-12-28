package pay_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// The walk over the months (T27 of phase 3, I1 to I4 and J4): what each month should have been for, once
// some of the money went back, and how much of it was asked for beyond that. What is expected comes from
// planning/specs/payments.md (PAY-R12, PAY-R13, PAY-AC14, PAY-AC29), and the design's E28, E30 and E32.
// The driver is in missing_test.go. Every price here is of a whole month, so that sums can be read off.

// ofMonth is a month's own payment, so many months after March. Its days begin and end at ten of the 1st.
func ofMonth(later int, prices ...pay.Price) pay.Payment {
	from := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	p := pay.Payment{Invoice: fmt.Sprint("in_month_", later), From: from.AddDate(0, later, 0), Until: from.AddDate(0, later+1, 0), Prices: prices, PaidBack: usd(0)}
	p.At, p.Sum = p.From.Add(time.Hour), usd(costs(prices))
	p.Charged = p.Sum.Amount
	return p
}

// inMonth is a change of March as one of a later month.
func inMonth(later int, p pay.Payment) pay.Payment {
	p.Invoice, p.At, p.From, p.Until = fmt.Sprint(p.Invoice, "_", later), p.At.AddDate(0, later, 0), p.From.AddDate(0, later, 0), p.Until.AddDate(0, later, 0)
	if !p.WentBack.IsZero() {
		p.WentBack = p.WentBack.AddDate(0, later, 0)
	}
	return p
}

func costs(prices []pay.Price) (cents int64) {
	for _, one := range prices {
		cents += one.Sum.Amount
	}
	return cents
}

func called(prices []pay.Price) string {
	var all []string
	for _, one := range prices {
		all = append(all, one.Product)
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

// until is a subscription of so many months after March, with its payments, the oldest first.
func until(later int, has []pay.Price, payments ...pay.Payment) pay.Subscription {
	slices.Reverse(payments)
	s := having(has, payments...)
	s.PaidUntil = time.Date(2027, time.Month(4+later), 1, 10, 0, 0, 0, time.UTC)
	return s
}

// TestEachMonthIsWhatTheOneBeforeItReallyEndedWith, whoever looks when: a change that went back before its
// month was over is out of that month and of each one after it.
func TestEachMonthIsWhatTheOneBeforeItReallyEndedWith(t *testing.T) { // PAY-R12, PAY-R13, PAY-AC29, design E28, E32, T27 I1, I2, J4
	t.Parallel()
	type prices = []pay.Price
	bigger := back(changed(9, 1500, prices{small}, big), 1500)
	late := bigger
	late.WentBack = at("2027-04-01 10:30:00")
	inTheNight := bigger
	inTheNight.WentBack = at("2027-04-01 05:00:00")
	extra := back(changed(15, 400, nil, mail), 400)
	stays := changed(15, 400, nil, mail)
	for what, tc := range map[string]struct {
		s      pay.Subscription
		should []string // of March and the months after it
		beyond []int64  // what goes back of each
		now    string   // what there should be now
	}{
		"nothing went back": {until(1, prices{big}, ofMonth(0, small), changed(9, 1500, prices{small}, big), ofMonth(1, big)),
			[]string{"small", "big"}, []int64{0, 0}, "big"},
		"a bigger plan": {until(1, prices{big}, ofMonth(0, small), bigger, ofMonth(1, big)),
			[]string{"small", "small"}, []int64{0, 2200}, "small"},
		"a bigger plan, in the night of the 1st": {until(1, prices{big}, ofMonth(0, small), inTheNight, ofMonth(1, big)),
			[]string{"small", "small"}, []int64{0, 2200}, "small"},
		"a bigger plan, once its month was over": {until(1, prices{big}, ofMonth(0, small), late, ofMonth(1, big)),
			[]string{"small", "big"}, []int64{0, 0}, "big"},
		"an extra": {until(1, prices{small, mail}, ofMonth(0, small), extra, ofMonth(1, small, mail)),
			[]string{"small", "small"}, []int64{0, 700}, "small"},
		"a bigger plan, and an extra stays": {until(1, prices{big, mail}, ofMonth(0, small), bigger, stays, ofMonth(1, big, mail)),
			[]string{"small", "mail small"}, []int64{0, 2200}, "mail small"},
		"an extra, and a bigger plan stays": {until(1, prices{big, mail}, ofMonth(0, small), changed(9, 1500, prices{small}, big), extra, ofMonth(1, big, mail)),
			[]string{"small", "big"}, []int64{0, 700}, "big"},
		"both": {until(1, prices{big, mail}, ofMonth(0, small), bigger, extra, ofMonth(1, big, mail)),
			[]string{"small", "small"}, []int64{0, 2900}, "small"},
		// What was noted for the 1st is seen by what April was charged for.
		"a bigger plan, and Email was to stop": {until(1, prices{big}, ofMonth(0, small, mail), bigger, ofMonth(1, big)),
			[]string{"mail small", "small"}, []int64{0, 2200}, "small"},
		"an extra, and a smaller plan was noted": {until(1, prices{small, mail}, ofMonth(0, big), extra, ofMonth(1, small, mail)),
			[]string{"big", "small"}, []int64{0, 700}, "small"},
		"a bigger plan, and the former was noted anyway": {until(1, prices{small}, ofMonth(0, small), bigger, ofMonth(1, small)),
			[]string{"small", "small"}, []int64{0, 0}, "small"},
		// Nobody looked for two turns.
		"a bigger plan, two months ago": {until(2, prices{big}, ofMonth(0, small), bigger, ofMonth(1, big), ofMonth(2, big)),
			[]string{"small", "small", "small"}, []int64{0, 2200, 2200}, "small"},
		"a bigger plan, and one that was bought in April": {until(2, prices{huge}, ofMonth(0, small), bigger, ofMonth(1, big), inMonth(1, changed(9, 5000, prices{big}, huge)), ofMonth(2, huge)),
			[]string{"small", "small", "huge"}, []int64{0, 2200, 0}, "huge"},
		"a bigger plan in March and an extra in April": {until(2, prices{big, mail}, ofMonth(0, small), bigger, ofMonth(1, big), inMonth(1, extra), ofMonth(2, big, mail)),
			[]string{"small", "small", "small"}, []int64{0, 2200, 2900}, "small"},
		// Nobody knows what was between, so a month that isn't there says nothing of the one after it.
		"a month is missing between": {until(2, prices{big}, ofMonth(0, small), bigger, ofMonth(2, big)),
			[]string{"small", "big"}, []int64{0, 0}, "big"},
		"all of March, and April was charged all the same": {until(1, prices{small}, back(ofMonth(0, small), 1100), ofMonth(1, small)),
			[]string{"", ""}, []int64{0, 1100}, ""},
		"an extra, and the plan was to stop": {until(1, prices{mail}, ofMonth(0, small), extra, ofMonth(1, mail)),
			[]string{"small", ""}, []int64{0, 700}, ""},
		// Its two weeks were over in April, and the bank had decided nothing.
		"a bigger plan, by a dispute": {until(1, prices{big}, ofMonth(0, small), takenBack(changed(31, 100, prices{small}, big), at("2027-03-31 22:00:00")), ofMonth(1, big)),
			[]string{"small", "small"}, []int64{0, 2200}, "small"},
		// April has begun and isn't paid: what goes back of it is known once it is.
		"a bigger plan, and April isn't charged yet": {until(1, prices{big}, ofMonth(0, small), bigger),
			[]string{"small"}, []int64{0}, "small"},
		"a bigger plan, in the running month": {until(0, prices{big}, ofMonth(0, small), bigger),
			[]string{"small"}, []int64{0}, "small"},
	} {
		asked := tc.s.PaidUntil.AddDate(0, 0, -5)
		var should []string
		var beyond []int64
		for _, m := range pay.Months(tc.s, asked) {
			inAll, still := pay.Beyond(m.Payment, m.Should)
			if inAll.Currency != "usd" || still != (inAll.Amount > 0) {
				t.Errorf("PAY-R13 with %s %v goes back of %s, and some is still to go: %v", what, inAll, m.Invoice, still)
			}
			should, beyond = append(should, called(m.Should)), append(beyond, inAll.Amount)
		}
		if !slices.Equal(should, tc.should) || !slices.Equal(beyond, tc.beyond) {
			t.Errorf("PAY-R13 with %s the months should have been for %q with %d back, want %q with %d", what, should, beyond, tc.should, tc.beyond)
		}
		if got := called(pay.Due(tc.s, asked)); got != tc.now {
			t.Errorf("design E28 with %s there should be %q now, want %q", what, got, tc.now)
		}
		// So it is written down. Where nothing is left it has ended, whatever Stripe still has.
		state := pay.Active
		if tc.now == "" {
			state = pay.Ended
		}
		if got := pay.StandsDue(tc.s, asked); called(got.Prices) != tc.now || got.State != state || got.GoneBack != (state == pay.Ended) {
			t.Errorf("PAY-R13 with %s it stands as %v with %q, by money that went back: %v; want %v with %q", what, got.State, called(got.Prices), got.GoneBack, state, tc.now)
		}
	}
	// Of whoever has no month that is known it is what Stripe has.
	if got := called(pay.Due(until(0, prices{big}), at("2027-03-20 12:00:00"))); got != "big" {
		t.Errorf("design E28 with no payment there should be %q, want what Stripe has", got)
	}
}

// TestSinceWhenAMonthIsOfTheWrongThing: since the month that runs now began, and never since an earlier one. Where that one is
// of the right thing, since never.
func TestSinceWhenAMonthIsOfTheWrongThing(t *testing.T) { // PAY-R13, PAY-R14, design E28, E32, T27 I1, I2
	t.Parallel()
	type prices = []pay.Price
	bigger := back(changed(9, 1500, prices{small}, big), 1500)
	over, night := bigger, bigger
	over.WentBack, night.WentBack = at("2027-04-01 10:00:00"), at("2027-04-01 09:59:59") // Stripe's month ends at ten
	const never, april, may = "0001-01-01 00:00:00", "2027-04-01 10:00:00", "2027-05-01 10:00:00"
	for what, tc := range map[string]struct {
		s     pay.Subscription
		since string
	}{
		"nothing went back":                         {until(1, prices{big}, ofMonth(0, small), changed(9, 1500, prices{small}, big), ofMonth(1, big)), never},
		"a change of the month that runs":           {until(0, prices{big}, ofMonth(0, small), bigger), never},
		"a change of the month before":              {until(1, prices{big}, ofMonth(0, small), bigger, ofMonth(1, big)), april},
		"in the last second of its month":           {until(1, prices{big}, ofMonth(0, small), night, ofMonth(1, big)), april},
		"as its month was over":                     {until(1, prices{big}, ofMonth(0, small), over, ofMonth(1, big)), never},
		"two months ago":                            {until(2, prices{big}, ofMonth(0, small), bigger, ofMonth(1, big), ofMonth(2, big)), may},
		"two months ago, and May was billed right":  {until(2, prices{small}, ofMonth(0, small), bigger, ofMonth(1, big), ofMonth(2, small)), never},
		"all of the month before":                   {until(1, prices{small}, back(ofMonth(0, small), 1100), ofMonth(1, small)), april},
		"a change that went over to another before": {until(1, prices{small}, ofMonth(0, small), bigger, ofMonth(1, small)), never},
		"no payment is known":                       {until(1, prices{big}), never},
	} {
		if got := pay.DueSince(tc.s, tc.s.PaidUntil.AddDate(0, 0, -5)).UTC().Format(time.DateTime); got != tc.since {
			t.Errorf("design E28 %s: the month is of the wrong thing since %s, want %s", what, got, tc.since)
		}
	}
}

// TestAChangeThatACreditPaidGoesBackWhole: its card's part went back, and what a credit paid of it is
// still to go. Of one that the card paid alone nothing is left to do.
func TestAChangeThatACreditPaidGoesBackWhole(t *testing.T) { // PAY-R13, PAY-AC29, design E28, T27 I1
	t.Parallel()
	asked := at("2027-03-20 12:00:00")
	p := back(changed(9, 1100, []pay.Price{small}, big), 1100)
	if got := pay.Months(until(0, []pay.Price{big}, ofMonth(0, small), p), asked); len(got) != 1 {
		t.Errorf("a change that the card paid alone is still among %d", len(got))
	}
	p.ByCredit = 400
	all := pay.Months(until(0, []pay.Price{big}, ofMonth(0, small), p), asked)
	if len(all) != 2 || all[1].Invoice != p.Invoice || len(all[1].Should) != 0 {
		t.Fatalf("PAY-R13 with 400 by a credit there are %+v, want March and the change, which should be nothing", all)
	}
	for toBalance, still := range map[int64]bool{0: true, 399: true, 400: false} {
		one := all[1].Payment
		one.ToBalance = toBalance
		if got, is := pay.Beyond(one, nil); got != usd(1500) || is != still {
			t.Errorf("PAY-R13 with %d on the balance %v is to be back in all, and some still to go: %v, want 1500 and %v", toBalance, got, is, still)
		}
	}
}

// TestWhatACreditPaidOfADisputedChange goes back onto the balance once all of the card's part went back: the
// bank has it for good, or somebody gave it back by hand, also after a dispute that was won too late for the
// change. A part by hand gives nothing of it back, with a dispute or without.
func TestWhatACreditPaidOfADisputedChange(t *testing.T) { // PAY-R13, PAY-D10, design E28, E32, O5, P1
	t.Parallel()
	const card, credit = 1100, 400
	since, asked := at("2027-03-03 12:00:00"), at("2027-03-25 12:00:00")
	won := func(late bool) func(pay.Payment) pay.Payment {
		return func(p pay.Payment) pay.Payment {
			if p.WonTaken, p.WonBack = since, at("2027-03-17 11:59:00"); late {
				p.WonBack = at("2027-03-17 12:00:00")
			}
			return p
		}
	}
	for what, tc := range map[string]struct {
		of   func(pay.Payment) pay.Payment
		gone bool // the two weeks ran out, so that the change is gone whatever went back
	}{
		"never disputed": {func(p pay.Payment) pay.Payment { return p }, false},
		"won in time":    {won(false), false},
		"won too late":   {won(true), true},
	} {
		for _, byHand := range []int64{0, 1, card - 1, card} {
			for _, byCredit := range []int64{0, credit} {
				for _, toBalance := range []int64{0, byCredit - 1, byCredit} {
					if toBalance < 0 {
						continue
					}
					p := tc.of(back(changed(3, card, []pay.Price{small}, big), byHand))
					p.ByCredit, p.ToBalance = byCredit, toBalance
					s := until(0, []pay.Price{big}, ofMonth(0, small), p)
					name := fmt.Sprintf("%s, %d by hand, %d of %d on the balance", what, byHand, toBalance, byCredit)
					var inAll int64
					var still bool
					for _, m := range pay.Months(s, asked) {
						got, is := pay.Beyond(m.Payment, m.Should)
						if m.Invoice == p.Invoice {
							inAll, still = got.Amount, is
						} else if got.Amount != 0 || is {
							t.Errorf("PAY-R13 %s: %v of March itself goes back", name, got)
						}
					}
					want, more := int64(0), false
					if byHand == card && byCredit > 0 {
						want, more = card+credit, toBalance < byCredit
					}
					if inAll != want || still != more {
						t.Errorf("P1 %s: %d of the change is to be back in all, and some still to go: %v, want %d and %v", name, inAll, still, want, more)
					}
					has := "big"
					if tc.gone || byHand == card {
						has = "small"
					}
					if got := called(pay.Due(s, asked)); got != has {
						t.Errorf("O5 %s: there should be %q, want %q", name, got, has)
					}
				}
			}
		}
	}
}

// TestWhatACreditPaidOfAChangeOfTheMonthBefore, all of whose card's part is given back by hand on April 13: it
// goes back where the change went by a dispute that was won too late. Without one the change has had its month
// and stays, and nothing more goes back.
func TestWhatACreditPaidOfAChangeOfTheMonthBefore(t *testing.T) { // PAY-R13, PAY-D10, design E28, E32, P1
	t.Parallel()
	const card, credit = 260, 30
	byHand := func(toBalance int64) pay.Payment {
		p := back(changed(28, card, []pay.Price{small}, big), card)
		p.WentBack, p.ByCredit, p.ToBalance = at("2027-04-13 12:00:00"), credit, toBalance
		return p
	}
	for _, toBalance := range []int64{0, credit - 1, credit} {
		for _, disputed := range []bool{true, false} {
			p, has, ofChange, ofApril := byHand(toBalance), "big", int64(0), int64(0)
			if disputed {
				p.WonTaken, p.WonBack = at("2027-03-28 12:00:00"), at("2027-04-12 12:00:00")
				has, ofChange, ofApril = "small", card+credit, 2200
			}
			s := until(1, []pay.Price{big}, ofMonth(0, small), p, ofMonth(1, big))
			name := fmt.Sprintf("disputed %v, with %d on the balance", disputed, toBalance)
			for _, asked := range []time.Time{at("2027-04-13 13:00:00"), at("2027-04-25 12:00:00")} {
				inAll, still := map[string]int64{}, map[string]bool{}
				for _, m := range pay.Months(s, asked) {
					got, is := pay.Beyond(m.Payment, m.Should)
					inAll[m.Invoice], still[m.Invoice] = got.Amount, is
				}
				april := ofMonth(1).Invoice
				if inAll[p.Invoice] != ofChange || still[p.Invoice] != (toBalance < ofChange-card) {
					t.Errorf("P1 %s: %d of the change is to be back in all, and some still to go: %v, want %d", name, inAll[p.Invoice], still[p.Invoice], ofChange)
				}
				if inAll[april] != ofApril || inAll[ofMonth(0).Invoice] != 0 {
					t.Errorf("P1 %s: %d goes back of April and %d of March, want %d and 0", name, inAll[april], inAll[ofMonth(0).Invoice], ofApril)
				}
				if got := called(pay.Due(s, asked)); got != has {
					t.Errorf("P1 %s: there should be %q, want %q", name, got, has)
				}
			}
		}
	}
}

// lapsed is a change whose dispute nobody had decided within its two weeks.
func lapsed(p pay.Payment) pay.Payment { p.Lapsed = true; return p }

// TestWhatIsBeyondIsAShareOfWhatWasAskedFor, with the tax on top of it, to the cent. What went back
// already counts, by whichever way, and of money that is the bank's or that went back anyway nothing goes.
func TestWhatIsBeyondIsAShareOfWhatWasAskedFor(t *testing.T) { // PAY-R13, PAY-R16, design E28, E32, T27 I1, I4
	t.Parallel()
	month := func(change ...func(p *pay.Payment)) pay.Payment {
		p := ofMonth(1, big, mail)
		for _, do := range change {
			do(&p)
		}
		return p
	}
	since := at("2027-04-10 12:00:00")
	for what, tc := range map[string]struct {
		p      pay.Payment
		should []pay.Price
		inAll  int64
		still  bool
	}{
		"as it should be":         {month(), []pay.Price{big, mail}, 0, false},
		"it should cost more":     {month(), []pay.Price{huge}, 0, false},
		"too dear":                {month(), []pay.Price{small, mail}, 2200, true},
		"it should be nothing":    {month(), nil, 4000, true},
		"with tax on top":         {month(func(p *pay.Payment) { p.Charged = 4235 }), []pay.Price{small, mail}, 2329, true},  // 55% of 42.35 is 23.2925
		"with other tax on top":   {month(func(p *pay.Payment) { p.Charged = 4390 }), []pay.Price{small, mail}, 2415, true},  // of 43.90 it is 24.145
		"what it asked, unknown":  {month(func(p *pay.Payment) { p.Charged = 0 }), []pay.Price{small, mail}, 2200, true},     // then by its prices
		"a credit paid a part":    {month(func(p *pay.Payment) { p.Sum = usd(1000) }), []pay.Price{small, mail}, 2200, true}, // whoever paid it
		"a part went back":        {month(func(p *pay.Payment) { p.PaidBack, p.Ours = usd(2199), 2199 }), []pay.Price{small, mail}, 2200, true},
		"all of it went back":     {month(func(p *pay.Payment) { p.PaidBack, p.Ours = usd(2200), 2200 }), []pay.Price{small, mail}, 2200, false},
		"a part to the balance":   {month(func(p *pay.Payment) { p.PaidBack, p.Ours, p.ToBalance = usd(1000), 1000, 1200 }), []pay.Price{small, mail}, 2200, false},
		"it is disputed":          {takenBack(month(), since), []pay.Price{small, mail}, 0, false},
		"it was given back whole": {month(func(p *pay.Payment) { p.PaidBack, p.WentBack = p.Sum, since }), []pay.Price{small, mail}, 0, false},
		"it came late, undone":    {undone(changed(9, 1500, []pay.Price{huge}, big)), nil, 0, false},  // the balance has it back already
		"its two weeks were over": {lapsed(changed(9, 1500, []pay.Price{small}, big)), nil, 0, false}, // decided later, that gives nobody anything
		"over, and lost since":    {lapsed(back(changed(9, 1500, []pay.Price{small}, big), 1500)), nil, 1500, false},
		"it isn't charged":        {month(func(p *pay.Payment) { p.Invoice = "" }), []pay.Price{small, mail}, 0, false},
	} {
		if got, still := pay.Beyond(tc.p, tc.should); got != usd(tc.inAll) || still != tc.still {
			t.Errorf("PAY-R13 %s: %v is to be back in all, and some still to go: %v, want %d and %v", what, got, still, tc.inAll, tc.still)
		}
	}
}

// TestAWishIsWhatItWasWithoutWhatWentBack: what was chosen for the 1st beside a change that went back.
func TestAWishIsWhatItWasWithoutWhatWentBack(t *testing.T) { // PAY-R13, PAY-AC14, design E28, E30, T27 J1
	t.Parallel()
	type prices = []pay.Price
	bigger, extra := changed(9, 1500, prices{small}, big), changed(15, 400, nil, mail)
	for what, tc := range map[string]struct {
		wish, has, want prices
		is              string // "nothing" where none is noted, "the end" for it
	}{
		"nothing was chosen":                       {nil, prices{big}, prices{small}, "nothing"},
		"the end stays":                            {prices{}, prices{big}, prices{small}, "the end"},
		"Email was to stop, and Big goes":          {prices{big}, prices{big, mail}, prices{small, mail}, "small"},
		"a smaller plan, and Email goes":           {prices{small, mail}, prices{big, mail}, prices{big}, "small"},
		"what goes was to stop anyway":             {prices{big}, prices{big, mail}, prices{big}, "nothing"},
		"the former plan was chosen, and Big goes": {prices{small}, prices{big}, prices{small}, "nothing"},
		"a smaller plan, and nothing of it goes":   {prices{small}, prices{big, mail}, prices{big}, "small"},
		"Email alone was to stay, and Email goes":  {prices{mail}, prices{small, mail}, prices{small}, "the end"},
	} {
		got := pay.WishWithout(tc.wish, tc.has, tc.want, []pay.Payment{extra, bigger})
		is := called(got)
		if got == nil {
			is = "nothing"
		} else if len(got) == 0 {
			is = "the end"
		}
		if is != tc.is {
			t.Errorf("design E28 %s: noted is %q, want %q", what, is, tc.is)
		}
	}
}

// TestTheTwoWeeksOfAMissingPayment: it is tried again on the seventh day, and ends on the fourteenth.
func TestTheTwoWeeksOfAMissingPayment(t *testing.T) { // PAY-R12, PAY-AC27, design E11
	t.Parallel()
	since := at("2027-02-22 11:00:00") // over a month that has 28 days
	if got, want := pay.TriesAgain(since), at("2027-03-01 11:00:00"); !got.Equal(want) {
		t.Errorf("design E11 it is tried again at %v, want %v", got, want)
	}
	if got, want := pay.EndsUnpaid(since), at("2027-03-08 11:00:00"); !got.Equal(want) {
		t.Errorf("design E11 it ends at %v, want %v", got, want)
	}
}
