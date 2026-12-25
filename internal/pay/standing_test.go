package pay_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// What a subscription gives, as Stripe says it stands (T21 of phase 3). What is expected comes
// from planning/specs/payments.md, the design's E9, E11, E22, E25, E33 and E34, and the epic's
// T21. Every id and price is made up.

func at(text string) time.Time {
	t, err := time.Parse(time.DateTime, text)
	if err != nil {
		panic(err)
	}
	return t
}

// subscription is one that is paid until the 1st of April 2027, with a plan and an extra.
func subscription(change ...func(s *pay.Subscription)) pay.Subscription {
	s := pay.Subscription{ID: "sub_1", Customer: "cus_1", Organization: "org-1", State: pay.Active, Word: "active",
		Prices: []pay.Price{monthly("big", 3300), monthly("mail", 700)}, PaidUntil: at("2027-04-01 10:00:00"),
		Card: pay.Card{Kind: "card", Brand: "visa", Last4: "4242"}}
	for _, do := range change {
		do(&s)
	}
	return s
}

// gives is what counts, and what begins when.
func gives(s pay.Standing) string {
	all := func(prices []pay.Price) string {
		var out []string
		for _, one := range prices {
			out = append(out, one.Product)
		}
		return strings.Join(out, " ")
	}
	if s.NextAt.IsZero() {
		return all(s.Prices)
	}
	return fmt.Sprintf("%s, from %s %s", all(s.Prices), s.NextAt.UTC().Format(time.DateTime), all(s.Next))
}

func TestWhatIsPaidIsWhatStands(t *testing.T) { // PAY-R7, PAY-R14, design §3
	t.Parallel()
	asked := time.Date(2027, 3, 20, 13, 0, 0, 5e6, time.FixedZone("", 3600))
	s := subscription()
	got := pay.Stands(s, asked)
	if !got.Asked.Equal(asked) {
		t.Errorf("design E4 it was asked at %v, want %v", got.Asked, asked)
	}
	got.Asked = time.Time{}
	if want := (pay.Standing{Subscription: "sub_1", Customer: "cus_1", State: pay.Active, Prices: s.Prices, PaidUntil: s.PaidUntil, Card: s.Card}); !reflect.DeepEqual(got, want) {
		t.Errorf("PAY-R7 it stands as\n%+v\nwant\n%+v", got, want)
	}
}

// TestOnlyWhatIsPaidCounts, by Stripe's word for it.
func TestOnlyWhatIsPaidCounts(t *testing.T) { // PAY-R7, PAY-R14, design E11, E25, E33
	t.Parallel()
	asked := at("2027-03-20 12:00:00")
	for what, tc := range map[string]struct {
		change func(s *pay.Subscription)
		state  pay.State
		gives  string
	}{
		"paid":                       {func(*pay.Subscription) {}, pay.Active, "big mail"},
		"an extra alone":             {func(s *pay.Subscription) { s.Prices = s.Prices[1:] }, pay.Active, "mail"},
		"the bank is still thinking": {func(s *pay.Subscription) { s.State = pay.NotBegun }, pay.NotBegun, ""},
		"ended, with its prices":     {func(s *pay.Subscription) { s.State, s.EndedAt = pay.Ended, asked.Add(-time.Hour) }, pay.Ended, ""},
		"a month that isn't paid":    {func(s *pay.Subscription) { s.State = pay.Late }, pay.Late, "big mail"},
		"a word that nobody knows":   {func(s *pay.Subscription) { s.State = pay.Unsure }, pay.Unsure, ""},
		"a change that the bank asks for": {func(s *pay.Subscription) {
			s.Waiting = &pay.Waiting{Prices: []pay.Price{monthly("huge", 9900)}, Page: "https://pay.example/1", Until: asked.Add(time.Hour)}
		}, pay.Active, "big mail"},
		// It is the 1st, and Stripe charges an hour later, or is late by days.
		"a month that is over and goes on": {func(s *pay.Subscription) { s.PaidUntil = at("2027-03-17 10:00:00") }, pay.Active, "big mail"},
		"nothing in it":                    {func(s *pay.Subscription) { s.Prices = nil }, pay.Active, ""},
	} {
		got := pay.Stands(subscription(tc.change), asked)
		if got.State != tc.state || gives(got) != tc.gives {
			t.Errorf("PAY-R7 with %s it stands as %v and gives %q, want %v and %q", what, got.State, gives(got), tc.state, tc.gives)
		}
	}
}

// TestALateMonthSaysSinceWhen: two weeks are counted from there.
func TestALateMonthSaysSinceWhen(t *testing.T) { // PAY-R14, design E11
	t.Parallel()
	since, asked := at("2027-03-01 11:00:00"), at("2027-03-03 12:00:00")
	late := func(s *pay.Subscription) {
		s.State, s.Open = pay.Late, &pay.Invoice{ID: "in_1", At: since, Sum: pay.Money{Amount: 4000, Currency: "usd"}, State: pay.InvoiceOpen}
	}
	if got := pay.Stands(subscription(late), asked).Failed; !got.Equal(since) {
		t.Errorf("design E11 a payment is missing since %v, want %v", got, since)
	}
	// Stripe says that it is late, and names no invoice.
	got := pay.Stands(subscription(late, func(s *pay.Subscription) { s.Open = nil }), asked).Failed
	if got.IsZero() || got.After(asked) {
		t.Errorf("design E11 without an invoice a payment is missing since %v, want a moment until now", got)
	}
	if got := pay.Stands(subscription(late, func(s *pay.Subscription) { s.State = pay.Active }), asked).Failed; !got.IsZero() {
		t.Errorf("design E11 with all paid one is missing since %v", got)
	}
}

// TestWhatIsNotedBeginsWithTheDay: Stripe turns a month at 10:00 UTC, and here it turns with
// the counts. Asked in the ten hours between it still says what was, and what is noted counts.
func TestWhatIsNotedBeginsWithTheDay(t *testing.T) { // PAY-R14, design E9, E22
	t.Parallel()
	for what, first := range map[string]string{"an April": "2027-04-01", "a March": "2027-03-01", "a March after the 29th": "2028-03-01", "a year": "2028-01-01"} {
		turn, theirs := at(first+" 00:00:00"), at(first+" 10:00:00")
		less := func(s *pay.Subscription) {
			s.PaidUntil, s.Next, s.NextAt = theirs, []pay.Price{monthly("small", 1100)}, theirs
		}
		ends := func(s *pay.Subscription) { s.PaidUntil, s.EndsAt = theirs, theirs }
		for asked, want := range map[time.Time][2]string{
			turn.AddDate(0, 0, -10):   {"big mail, from " + first + " 00:00:00 small", "big mail, from " + first + " 00:00:00 "},
			turn.Add(-time.Second):    {"big mail, from " + first + " 00:00:00 small", "big mail, from " + first + " 00:00:00 "},
			turn:                      {"small", ""},
			theirs.Add(-time.Second):  {"small", ""},
			theirs.Add(2 * time.Hour): {"small", ""}, // Stripe is slow to turn
		} {
			if got := gives(pay.Stands(subscription(less), asked)); got != want[0] {
				t.Errorf("design E22 with less noted for %s, asked at %v, it gives %q, want %q", what, asked, got, want[0])
			}
			got := pay.Stands(subscription(ends), asked)
			if gives(got) != want[1] || (got.State == pay.Ended) != !asked.Before(turn) {
				t.Errorf("design E22 with an end noted for %s, asked at %v, it stands as %v and gives %q, want %q", what, asked, got.State, gives(got), want[1])
			}
		}
	}
}

// TestAnEndOnAnotherDayKeepsItsTime: somebody has set it in Stripe itself.
func TestAnEndOnAnotherDayKeepsItsTime(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	end := at("2027-03-17 14:00:00")
	ends := func(s *pay.Subscription) { s.EndsAt = end }
	for asked, want := range map[time.Time]string{end.Add(-time.Second): "big mail, from 2027-03-17 14:00:00 ", end: ""} {
		if got := gives(pay.Stands(subscription(ends), asked)); got != want {
			t.Errorf("design E25 asked at %v it gives %q, want %q", asked, got, want)
		}
	}
	// Stripe lets something smaller be noted over an end, and ends it all the same.
	both := func(s *pay.Subscription) {
		s.EndsAt, s.Next, s.NextAt = s.PaidUntil, []pay.Price{monthly("small", 1100)}, s.PaidUntil
	}
	if got, want := gives(pay.Stands(subscription(both), at("2027-03-20 12:00:00"))), "big mail, from 2027-04-01 00:00:00 "; got != want {
		t.Errorf("design E34 with less and an end noted it gives %q, want %q", got, want)
	}
	// One that has ended has nothing to come.
	over := func(s *pay.Subscription) { s.State = pay.Ended; both(s) }
	if got := gives(pay.Stands(subscription(over), at("2027-03-20 12:00:00"))); got != "" {
		t.Errorf("design E25 once it has ended it gives %q, want nothing", got)
	}
}
