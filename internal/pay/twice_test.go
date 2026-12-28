package pay_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// of is a payment for some days. back is what was given back of it already.
func of(from, until time.Time, sum, back int64) pay.Payment {
	return pay.Payment{From: from, Until: until, At: from.Add(9 * 24 * time.Hour), Sum: pay.Money{Amount: sum, Currency: "usd"}, PaidBack: pay.Money{Amount: back, Currency: "usd"}}
}

// TestOnlyDaysThatWerePaidTwiceComeBack: days that another one paid for and keeps, and those after
// the end. The sums are counted by hand: April has 30 days, so a day of 3000 is 100.
func TestOnlyDaysThatWerePaidTwiceComeBack(t *testing.T) { // PAY-AC32, design E6, review S1, second review S2
	t.Parallel()
	april := func(day, hour int) time.Time { return time.Date(2027, time.April, day, hour, 0, 0, 0, time.UTC) }
	may := time.Date(2027, time.May, 1, 10, 0, 0, 0, time.UTC)
	disputed := func(p pay.Payment) pay.Payment { p.Disputed = true; return p }
	since := func(from time.Time) []pay.Payment { return []pay.Payment{of(from, may, 5000, 0)} }
	all := of(april(1, 10), may, 3000, 0)
	for what, tc := range map[string]struct {
		paid   pay.Payment
		ended  time.Time // zero is not yet
		others []pay.Payment
		back   int64
	}{
		"another one from its first day on":       {all, time.Time{}, since(april(1, 10)), 3000},
		"another one that began before it":        {of(april(12, 0), may, 1900, 0), time.Time{}, since(april(1, 10)), 1900},
		"three days before the end":               {all, time.Time{}, since(april(28, 10)), 300},
		"in the middle":                           {all, time.Time{}, since(april(16, 10)), 1500},
		"an hour after it":                        {all, time.Time{}, since(april(1, 11)), 2996}, // 2995.83
		"a second before the end":                 {all, time.Time{}, since(may.Add(-time.Second)), 1},
		"one that is paid from its end on":        {all, time.Time{}, []pay.Payment{of(may, may.AddDate(0, 1, 0), 3000, 0)}, 0},
		"one whose days were over before":         {all, time.Time{}, []pay.Payment{of(april(1, 10).AddDate(0, -1, 0), april(1, 10), 3000, 0)}, 0},
		"a change in the middle of a month":       {of(april(16, 10), may, 1500, 0), time.Time{}, since(april(28, 10)), 300},
		"a third of a cent":                       {of(april(1, 10), may, 100, 0), time.Time{}, since(april(21, 10)), 34},
		"no other one":                            {all, time.Time{}, nil, 0},
		"no other one, and ended on the 21st":     {all, april(21, 10), nil, 1000},
		"ended in the middle of a day":            {all, april(21, 22), nil, 950},
		"ended before its first day":              {all, april(1, 0), nil, 3000},
		"ended as its days were over":             {all, may, nil, 0},
		"ended later than that":                   {all, may.AddDate(0, 1, 0), nil, 0},
		"another one since the 10th, ended later": {all, april(28, 10), since(april(10, 10)), 2100},
		"ended before the other one began":        {all, april(10, 10), since(april(28, 10)), 2100},
		"the other one is disputed":               {all, april(21, 10), []pay.Payment{disputed(of(april(10, 10), may, 2100, 0))}, 1000},
		"the other one was paid back":             {all, april(21, 10), []pay.Payment{of(april(10, 10), may, 2100, 2100)}, 1000},
		"more than that came back of it":          {all, april(21, 10), []pay.Payment{of(april(10, 10), may, 2100, 2200)}, 1000},
		"a part of it was paid back":              {all, april(21, 10), []pay.Payment{of(april(10, 10), may, 2100, 1500)}, 1600}, // it keeps the 10th to the 16th
		"a part that is later than the end":       {all, april(21, 10), []pay.Payment{of(april(10, 10), may, 2100, 700)}, 2100},  // it keeps them up to the 24th
		"nothing was paid for the other one":      {all, april(21, 10), []pay.Payment{of(april(10, 10), may, 0, 0)}, 1000},
		"money came to the other one":             {all, april(21, 10), []pay.Payment{of(april(10, 10), may, -300, 0)}, 1000},
		"a month of the other one is missing":     {all, time.Time{}, []pay.Payment{of(april(1, 10).AddDate(0, -1, 0), april(1, 10), 900, 0), of(may, may.AddDate(0, 1, 0), 900, 0)}, 0},
		"two others, and days between them":       {all, time.Time{}, []pay.Payment{of(april(20, 10), april(25, 10), 1, 0), of(april(5, 10), april(10, 10), 1, 0)}, 1000},
		"two others for the same days":            {all, time.Time{}, []pay.Payment{of(april(5, 10), april(15, 10), 1000, 0), of(april(10, 10), april(20, 10), 1000, 0)}, 1500},
		"one of them inside the other":            {all, time.Time{}, []pay.Payment{of(april(5, 10), april(25, 10), 1000, 0), of(april(10, 10), april(12, 10), 1000, 0)}, 2000},
		"nothing was paid":                        {of(april(1, 10), may, 0, 0), april(16, 10), since(april(16, 10)), 0},
		"money came back to the customer":         {of(april(1, 10), may, -500, 0), april(16, 10), since(april(16, 10)), 0},
		"a large sum":                             {of(april(1, 10), may, 99_999_999_999, 0), time.Time{}, since(april(16, 10)), 50_000_000_000},
		"no days are known":                       {of(time.Time{}, time.Time{}, 3000, 0), april(16, 10), since(april(16, 10)), 0},
		"its days end before they begin":          {of(may, april(1, 10), 3000, 0), april(16, 10), since(april(16, 10)), 0},
		"no days of the other one are known":      {all, time.Time{}, []pay.Payment{of(time.Time{}, time.Time{}, 3000, 0)}, 0},
	} {
		// What came back already changes nothing of how much it is in all.
		for _, already := range []int64{0, 100, 3000} {
			p := tc.paid
			p.PaidBack.Amount = already
			if got := pay.GoesBack(p, tc.ended, tc.others); got != (pay.Money{Amount: tc.back, Currency: "usd"}) {
				t.Errorf("PAY-AC32 %s: of %d there are %+v to be back, want %d", what, p.Sum.Amount, got, tc.back)
			}
		}
	}
}

// TestNoDayIsChargedTwiceAndNoUsedDayComesBack: any payments of up to five others, held against a
// count of the hours one by one. A number repeats its case.
func TestNoDayIsChargedTwiceAndNoUsedDayComesBack(t *testing.T) { // PAY-AC32, design E6, second review S2
	t.Parallel()
	begin := time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC)
	at := func(hour int) time.Time { return begin.Add(time.Duration(hour) * time.Hour) }
	for number := range uint64(5000) {
		chance := rand.New(rand.NewPCG(number, 6))
		hours := 1 + chance.IntN(743)
		cents := int64(1 + chance.IntN(9999))
		covered := make([]bool, hours)
		cover := func(from, until int) {
			for h := max(from, 0); h < min(until, hours); h++ {
				covered[h] = true
			}
		}
		said, ended := fmt.Sprintf("%d for %d hours", cents, hours), time.Time{}
		if chance.IntN(2) == 0 {
			h := chance.IntN(900) - 50
			ended = at(h)
			cover(h, hours)
			said += fmt.Sprintf(", ended at %d", h)
		}
		var others []pay.Payment
		for range chance.IntN(6) {
			from, long, each := chance.IntN(900)-100, 1+chance.IntN(743), int64(chance.IntN(5))
			back := 0
			if chance.IntN(3) == 0 {
				back = chance.IntN(long + 1)
			}
			one := of(at(from), at(from+long), each*int64(long), each*int64(back))
			one.Disputed = chance.IntN(4) == 0
			if each > 0 && !one.Disputed {
				cover(from, from+long-back)
			}
			others = append(others, one)
			said += fmt.Sprintf(", one for %d to %d at %d an hour, %d hours back, disputed %v", from, from+long, each, back, one.Disputed)
		}
		twice := int64(0)
		for _, is := range covered {
			if is {
				twice++
			}
		}
		want := (cents*twice + int64(hours) - 1) / int64(hours)
		if got := pay.GoesBack(of(begin, at(hours), cents, 0), ended, others); got.Amount != want {
			t.Fatalf("PAY-AC32 number %d: of %s: %d of the hours are to go back, so %d, and it says %d", number, said, twice, want, got.Amount)
		}
	}
}

// TestSeveralThatEndOneAfterTheOther: of subscriptions that began one after the other within a
// month, and that are all ended but the last, each hour stays paid once from the first payment on.
func TestSeveralThatEndOneAfterTheOther(t *testing.T) { // PAY-AC32, design E6, second review S2
	t.Parallel()
	const month = 720
	begin := time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC)
	for number := range uint64(2000) {
		chance := rand.New(rand.NewPCG(number, 7))
		var from []int
		var all []pay.Payment
		for at, n := 0, 2+chance.IntN(4); n > 0; n-- {
			from = append(from, at)
			all = append(all, of(begin.Add(time.Duration(at)*time.Hour), begin.Add(month*time.Hour), int64(month-at), 0)) // a cent an hour
			at += chance.IntN((month - at) / 2)
		}
		ended := begin.Add(time.Duration(from[len(from)-1]+chance.IntN(month-from[len(from)-1])) * time.Hour)
		order := chance.Perm(len(all) - 1)
		for _, n := range order {
			var others []pay.Payment
			for m, one := range all {
				if m != n {
					others = append(others, one)
				}
			}
			all[n].PaidBack = pay.GoesBack(all[n], ended, others)
		}
		kept := int64(0)
		for _, one := range all {
			kept += one.Sum.Amount - one.PaidBack.Amount
		}
		if kept != month {
			t.Fatalf("PAY-AC32 number %d: they began at the hours %v and were ended in the order %v at %v: of %d hours at a cent there stay %d paid", number, from, order, ended, month, kept)
		}
	}
}
