package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// TestAYearHasTwelvePayments, each on a 1st (UTC) and of the whole sum, with February and the turn
// of the year in it. From the first moment of a 1st the whole count of the month is there again,
// and what was paid for has no gap, though Stripe takes the money later that day. Made for the
// whole of phase 3 (T31).
func TestAYearHasTwelvePayments(t *testing.T) { // PAY-D7, PAY-AC13, PAY-R14, design E22
	t.Parallel()
	inJourneys(t, time.Date(2027, time.June, 17, 12, 0, 0, 0, time.UTC), func(c *counter) {
		t := c.t
		c.pays(c.ofStripe("buying", c.goesOn(c.owner(), "small", "mail")))
		c.takesOver()
		const has = "Small with 470 emails" // 40 of the plan and 430 of the extra
		c.is("PAY-AC7 bought it has", c.has(c.acme), has)
		customer := fmt.Sprint(c.inStripe("GET", "subscriptions")["data"].([]any)[0].(map[string]any)["customer"])
		taken := func() (all []string) { // the oldest last, as Stripe lists them
			for _, one := range c.inStripe("GET", "charges", "customer", customer, "limit", "100")["data"].([]any) {
				if p := one.(map[string]any); p["paid"] == true {
					all = append(all, fmt.Sprintf("%v on %s", p["amount"], moment(p["created"]).Format("2006-01-02")))
				}
			}
			return all
		}
		first := len(taken())
		page := func(when string, uses int, next time.Time) {
			t.Helper()
			said := plainly(mainOf(c.owner().at("/plan")))
			said.saysAll(t, "PAY-D7 "+when, "is on the Small plan", "Next payment on "+next.Format("January 2, 2006"), fmt.Sprintf("Submissions this month %d of 1,700", uses))
		}
		var want []string
		for n := range 12 {
			turn := time.Date(2027, time.July+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
			when := turn.Format("January 2, 2006")
			c.itIs(turn.Add(-time.Second))
			c.in(c.acme, func(s *store.Store) {
				_, err := s.TakeSubmission(store.Submission{ID: "zz-year-" + when, FormID: "zz-acme-f", CreatedAt: c.now(), RawData: `{"message":"One"}`}, store.Allow(c.now(), 1700, 9, 9))
				c.must(err)
			})
			c.is("PAY-R14 a second before "+when+" it has", c.has(c.acme), has)
			for _, later := range []time.Duration{0, 3*time.Hour + 30*time.Minute, 10*time.Hour - time.Second, 10 * time.Hour, 11 * time.Hour, 27*time.Hour + 30*time.Minute} {
				c.itIs(turn.Add(later))
				if c.now().Hour() == 3 {
					c.behind.Round(t.Context())
				}
				c.takesOver()
				c.is(fmt.Sprintf("PAY-R14 %v into %s it has", later, when), c.has(c.acme), has)
				if later == 0 {
					page("as "+when+" begins", 0, turn)
				}
			}
			want = append([]string{"1800 on " + turn.Format("2006-01-02")}, want...)
			if all := taken(); strings.Join(all[:len(all)-first], ", ") != strings.Join(want, ", ") {
				t.Fatalf("PAY-D7 by the day after %s there were taken %q, want %q", when, all[:len(all)-first], want)
			}
			page("a day after "+when, 0, turn.AddDate(0, 1, 0))
		}
	})
}
