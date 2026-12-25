package pay_test

import (
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the first payment is, before anybody is asked for it (T22 of phase 3). The sums are what
// the real Stripe asked for on its payment page, as recorded in internal/stripepay/stripetest/testdata.

// TestTheDaysLeftCostWhatStripeAsksFor, to the cent, on the days that were tried with it.
func TestTheDaysLeftCostWhatStripeAsksFor(t *testing.T) { // PAY-AC7, PAY-D7, PAY-R9
	t.Parallel()
	at := func(month time.Month, day, hour int) time.Time {
		return time.Date(2027, month, day, hour, 0, 0, 0, time.UTC)
	}
	for _, one := range []struct {
		recorded    string
		now         time.Time
		month, days int64
	}{
		{"month.json", at(1, 20, 12), 3000, 1153},
		{"month.json", at(1, 20, 12), 1000, 384},
		{"days.json", at(1, 30, 12), 1000, 66},
		{"days.json, on the 1st", at(2, 1, 12), 1000, 997},
		{"days.json, in the middle of February", at(2, 14, 12), 1000, 533},
		{"days.json, on the last day", at(3, 31, 12), 1000, 31},
		{"over.json", at(1, 31, 20), 1000, 21},
		{"small.json", at(1, 31, 8), 500, 19},
	} {
		want := pay.Money{Amount: one.days, Currency: "usd"}
		if got := pay.DaysLeft(pay.Money{Amount: one.month, Currency: "usd"}, one.now); got != want {
			t.Errorf("PAY-AC7 %s: the days left of %d on %v cost %+v, and Stripe asked for %+v", one.recorded, one.month, one.now, got, want)
		}
	}
}

// TestTheDaysLeftCostTheSameAsOnThePaymentPage, whatever the hour and the month, for a small and
// a great price.
func TestTheDaysLeftCostTheSameAsOnThePaymentPage(t *testing.T) { // PAY-AC7, PAY-R9
	t.Parallel()
	s := stripetest.New(t)
	prices := map[int64]string{}
	for _, cents := range []int64{1, 99, 1900, 99_999_999} {
		_, prices[cents] = s.Sells("One", int(cents), nil)
	}
	customer := s.Does("POST", "customers")["id"].(string)
	const more = "subscription_data"
	// Steps that come to another hour, minute and second each time, over two years with a leap day.
	for n, now := 0, s.Now(); n < 260; n, now = n+1, now.Add(71*time.Hour+13*time.Minute+7*time.Second) {
		s.Advance(now)
		for cents, price := range prices {
			page := s.Does("POST", "checkout/sessions", "mode", "subscription", "customer", customer, "managed_payments[enabled]", "true", more+"[proration_behavior]", "create_prorations",
				more+"[billing_cycle_anchor_config][day_of_month]", "1", more+"[billing_cycle_anchor_config][hour]", "10", more+"[billing_cycle_anchor_config][minute]", "0", more+"[billing_cycle_anchor_config][second]", "0",
				"line_items[0][price]", price, "line_items[0][quantity]", "1")
			if got := pay.DaysLeft(pay.Money{Amount: cents, Currency: "usd"}, now); float64(got.Amount) != page["amount_total"] || got.Currency != "usd" {
				t.Fatalf("PAY-AC7 at %v the days left of %d cost %+v, and the payment page asks for %v", now, cents, got, page["amount_total"])
			}
		}
	}
}

// TestTheDaysLeftCostTheNearestCent, at each minute of June, counted here in whole numbers. Where
// what is left is exactly half a cent, it is one of the two whole cents beside it: nobody can say
// which. The real Stripe was asked at twelve such moments on 2026-12-25 and went up at some and down
// at others, by no rule that was found: of 1100 a month 379.5 was 380 and 896.5 was 896, and of 3300
// 2040.5 was 2041, 126.5 was 126 and 3294.5 was 3294. Its own page shows the sum before anybody pays.
func TestTheDaysLeftCostTheNearestCent(t *testing.T) { // PAY-AC7, PAY-R9
	t.Parallel()
	const month = 30 * 24 * 60 // minutes from any moment of June to the same of July
	turn := time.Date(2027, time.July, 1, 10, 0, 0, 0, time.UTC)
	halves := 0
	for left := int64(10*60 + 1); left <= month; left++ { // from June 1 at 10:00 to the last minute of June 30
		now := turn.Add(-time.Duration(left) * time.Minute)
		for _, cents := range []int64{700, 1100, 3300} {
			under, rest := cents*left/month, cents*left%month
			least, most := under, under
			if 2*rest >= month {
				most++
			}
			if 2*rest > month {
				least++
			}
			if least != most {
				halves++
			}
			if stripetest.HalfACent(cents, now, turn) != (least != most) {
				t.Errorf("on %v what is left of %d is %d and %d/%d cents, and the test Stripe has it otherwise", now, cents, under, rest, month)
			}
			if got := pay.DaysLeft(pay.Money{Amount: cents, Currency: "usd"}, now); got.Amount < least || got.Amount > most {
				t.Fatalf("PAY-R9 on %v what is left of %d is %d and %d/%d cents, and the page says %d", now, cents, under, rest, month, got.Amount)
			}
		}
	}
	if halves == 0 {
		t.Fatal("this tests nothing of half a cent: no minute has one")
	}
}

// TestTheDaysLeftNeverCostMoreThanTheMonth, nor less than nothing, on either side of a turn.
func TestTheDaysLeftNeverCostMoreThanTheMonth(t *testing.T) { // PAY-AC7, PAY-R9
	t.Parallel()
	turn := time.Date(2027, 2, 1, 10, 0, 0, 0, time.UTC)
	month := pay.Money{Amount: 1900, Currency: "eur"}
	for what, one := range map[string]struct {
		now  time.Time
		want int64
	}{"at the turn": {turn, 1900}, "a second before": {turn.Add(-time.Second), 0}, "in another zone": {turn.In(time.FixedZone("", -10*60*60)), 1900}} {
		if got := pay.DaysLeft(month, one.now); got != (pay.Money{Amount: one.want, Currency: "eur"}) {
			t.Errorf("PAY-AC7 %s the days left cost %+v, want %d", what, got, one.want)
		}
	}
	if got := pay.DaysLeft(pay.Money{Currency: "usd"}, turn.Add(time.Hour)); got.Amount != 0 {
		t.Errorf("PAY-AC7 the days left of what costs nothing cost %+v", got)
	}
}

// TestTheNextPaymentIsOnThe1stForEverybody, from Honolulu to Auckland, in summer and in winter.
func TestTheNextPaymentIsOnThe1stForEverybody(t *testing.T) { // PAY-AC7, PAY-D7
	t.Parallel()
	day := func(year int, month time.Month, day, hour, minute int) time.Time {
		return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
	}
	for now, want := range map[time.Time]time.Time{
		day(2027, 1, 20, 12, 0):  day(2027, 2, 1, 10, 0),
		day(2027, 2, 1, 9, 59):   day(2027, 2, 1, 10, 0),
		day(2027, 2, 1, 10, 0):   day(2027, 3, 1, 10, 0),
		day(2027, 12, 31, 23, 0): day(2028, 1, 1, 10, 0),
		day(2028, 2, 29, 23, 59): day(2028, 3, 1, 10, 0),
		// It is the 1st of March there already, and not yet in UTC.
		day(2027, 2, 28, 23, 0).In(time.FixedZone("", 13*60*60)): day(2027, 3, 1, 10, 0),
	} {
		if got := pay.NextPayment(now); !got.Equal(want) {
			t.Errorf("PAY-D7 after %v a month is paid at %v, want %v", now, got, want)
		}
	}
	for month := range 24 {
		at := pay.NextPayment(day(2027, time.Month(month+1), 15, 0, 0))
		for _, city := range []string{"Pacific/Honolulu", "America/Los_Angeles", "America/New_York", "Europe/Istanbul", "Asia/Tokyo", "Pacific/Auckland"} {
			zone, err := time.LoadLocation(city)
			if err != nil {
				t.Fatal(err)
			}
			if there := at.In(zone); there.Day() != 1 {
				t.Errorf("PAY-AC7 the payment at %v is on %v in %s", at, there.Format("January 2"), city)
			}
		}
	}
}

func TestAPriceAsAPageShowsIt(t *testing.T) { // PAY-AC1, plan.choose.three
	t.Parallel()
	for sum, want := range map[pay.Money]string{
		{Amount: 0, Currency: "usd"}:         "$0",
		{Amount: 1900, Currency: "usd"}:      "$19.00",
		{Amount: 1905, Currency: "usd"}:      "$19.05",
		{Amount: 7, Currency: "usd"}:         "$0.07",
		{Amount: 123450, Currency: "usd"}:    "$1,234.50",
		{Amount: 99999999, Currency: "usd"}:  "$999,999.99",
		{Amount: 1250, Currency: "eur"}:      "€12.50",
		{Amount: 1250, Currency: "gbp"}:      "£12.50",
		{Amount: 1250, Currency: "chf"}:      "12.50 CHF",
		{Amount: 1250, Currency: "jpy"}:      "1250 JPY",
		{Amount: 1250, Currency: "<b>x</b>"}: "12.50 <B>X</B>",
	} {
		if got := sum.Shown(); got != want {
			t.Errorf("plan.choose.three %d %s is shown as %q, want %q", sum.Amount, sum.Currency, got, want)
		}
	}
}

// TestASmallSumMayComeWithTheNextPayment, as Stripe's own preview of a change says it.
func TestASmallSumMayComeWithTheNextPayment(t *testing.T) { // PAY-AC7, design E27
	t.Parallel()
	for sum, want := range map[pay.Money]bool{
		{Amount: 0, Currency: "usd"}:     false,
		{Amount: 1, Currency: "usd"}:     true,
		{Amount: 50, Currency: "usd"}:    true,
		{Amount: 99, Currency: "usd"}:    true,
		{Amount: 100, Currency: "usd"}:   false,
		{Amount: 599, Currency: "sek"}:   true,
		{Amount: 600, Currency: "sek"}:   false,
		{Amount: 90000, Currency: "xyz"}: true, // whose smallest sum nobody here knows
	} {
		if got := sum.MaybeLater(); got != want {
			t.Errorf("design E27 that %d %s may come later is %v, want %v", sum.Amount, sum.Currency, got, want)
		}
	}
}
