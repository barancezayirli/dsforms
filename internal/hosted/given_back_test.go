package hosted_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Money that went back, as it stands at Stripe afterwards (the second look at T27 of phase 3): a
// change of the month is put back there, and a month counts by the day on which it went back. What
// is expected comes from planning/specs/payments.md (PAY-R13, PAY-AC29), the design's E28, and
// planning/research/phase-3-stripe.md, "A change that was given back". The driver is in
// look_test.go, till_test.go, failed_test.go and paid_back_test.go.

// heard is what the service does once Stripe has told all its news.
func (x ready) heard(r *running) { x.t.Helper(); x.hears(r); r.minute() }

// givesBack is all of the last payment of the customer, or of the one so many before it, and the
// service hears of it.
func (x ready) givesBack(before int) {
	x.t.Helper()
	x.paysBack(x.customer, before, 0)
	x.heard(x.r)
}

// itemsThere is what Stripe has the subscription for now, by the short names.
func (s *shop) itemsThere(subscription string) string {
	s.t.Helper()
	var all []string
	rows, _ := s.stripe.Does("GET", "subscriptions/"+subscription)["items"].(map[string]any)["data"].([]any)
	for _, one := range rows {
		id := one.(map[string]any)["price"].(map[string]any)["id"].(string)
		for short, price := range s.price {
			if price == id {
				id = short
			}
		}
		all = append(all, id)
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

// waitsThere is what waits at Stripe for the next invoice, by what stands on it.
func (s *shop) waitsThere(customer string) (all []string) {
	s.t.Helper()
	rows, _ := s.stripe.Does("GET", "invoiceitems", "customer", customer, "pending", "true", "limit", "100")["data"].([]any)
	for _, one := range rows {
		all = append(all, fmt.Sprint(one.(map[string]any)["description"]))
	}
	return all
}

// today is what these cost now, as Stripe says it.
func (x ready) today(products ...string) int64 {
	x.t.Helper()
	return x.previewOf(x.subscription, products...)
}

// TestOfTwoChangesTheOneThatIsPaidStands: Email on one day and the bigger plan on a later one, and
// one of the two is given back. They have what the other one makes, and never two plans.
func TestOfTwoChangesTheOneThatIsPaidStands(t *testing.T) { // PAY-AC29, PAY-R13, design E28, T27 H1
	t.Parallel()
	for name, tc := range map[string]struct {
		first, second []string
		back          int // 0 for the second, 1 for the first
		has, items    string
		cents         int
	}{
		"Email, then Big, and Big is given back":   {[]string{"small", "mail"}, []string{"big", "mail"}, 0, hadAll, "mail small", 1800},
		"Email, then Big, and Email is given back": {[]string{"small", "mail"}, []string{"big", "mail"}, 1, onBig, "big", 3300},
		"Big, then Email, and Email is given back": {[]string{"big"}, []string{"big", "mail"}, 0, onBig, "big", 3300},
		"Big, then Email, and Big is given back":   {[]string{"big"}, []string{"big", "mail"}, 1, hadAll, "mail small", 1800},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, march.Add(day), stripetest.Good, "small")
			x.changesTo(x.subscription, tc.first...)
			x.heard(x.r)
			x.at(march.Add(5 * day))
			x.changesTo(x.subscription, tc.second...)
			x.heard(x.r)
			x.givesBack(tc.back)
			x.is("design E28 it has", x.gets(0), tc.has)
			x.r.minute()
			x.is("design E28 at Stripe it is for", x.itemsThere(x.subscription), tc.items)
			x.leapsTo(x.r, april)
			x.is("design E28 in April it has", x.gets(0), tc.has)
			if got := x.sums(x.customer); got[len(got)-1] != tc.cents || len(got) != 4 {
				t.Errorf("design E28 taken were %v, want %d for April", got, tc.cents)
			}
		})
	}
}

// TestAMonthCountsByTheDayItWentBack: in the last minutes of its days, and seen before Stripe turns
// the month, after it, and once the next month was charged. It is over all the same, and what was
// charged since goes back too. One that went back after its days ends nothing.
func TestAMonthCountsByTheDayItWentBack(t *testing.T) { // PAY-AC29, PAY-R13, T27 H3
	t.Parallel()
	for name, turn := range map[string]time.Time{"the first days": time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC), "a whole month": time.Date(2027, time.May, 1, 0, 0, 0, 0, time.UTC)} {
		for seen, tc := range map[string]struct {
			back, looks time.Duration // after midnight of the 1st
			ends        bool
			charged     int // how often the new month was
		}{
			"at once, before midnight":        {-10 * time.Minute, -10 * time.Minute, true, 0},
			"five minutes after midnight":     {-10 * time.Minute, 5 * time.Minute, true, 0},
			"before Stripe turns it":          {-10 * time.Minute, 9*time.Hour + 59*time.Minute, true, 0},
			"after Stripe turned it":          {-10 * time.Minute, 10*time.Hour + 30*time.Minute, true, 0},
			"on the 3rd":                      {-10 * time.Minute, 60 * time.Hour, true, 1},
			"back at five, seen on the 3rd":   {5 * time.Hour, 60 * time.Hour, true, 1},
			"back once its days are over":     {10*time.Hour + 30*time.Minute, 60 * time.Hour, false, 1},
			"back when the next one was paid": {30 * time.Hour, 60 * time.Hour, false, 1},
		} {
			t.Run(name+", "+seen, func(t *testing.T) {
				t.Parallel()
				x := paying(t, turn.Add(-time.Hour), stripetest.Good, "small", "mail")
				before := len(x.sums(x.customer))
				x.at(turn.Add(tc.back))
				which := 0
				if tc.back > 11*time.Hour {
					which = 1
				}
				x.paysBack(x.customer, which, 0)
				x.at(turn.Add(tc.looks))
				x.is("the money is", x.money(x.customer), fmt.Sprintf("%d taken, 1 back", before+tc.charged))
				x.heard(x.r)
				if !tc.ends {
					x.stillHas("PAY-AC29", x.subscription)
					x.is("PAY-AC29 the money is", x.money(x.customer), fmt.Sprintf("%d taken, 1 back", before+tc.charged))
					return
				}
				x.isOver(x.r, "PAY-AC29", x.customer, x.subscription)
				x.is("PAY-AC29 the money is", x.money(x.customer), fmt.Sprintf("%d taken, %d back", before+tc.charged, 1+tc.charged))
			})
		}
	}
	t.Run("stopped at each step", func(t *testing.T) {
		t.Parallel()
		atEachStop(t, func(t *testing.T) ready {
			x := paying(t, time.Date(2027, time.March, 31, 23, 50, 0, 0, time.UTC), stripetest.Good, "small", "mail")
			x.paysBack(x.customer, 0, 0)
			x.at(april)
			x.hears(x.r)
			return x
		}, func(t *testing.T, stopped string, r *running, x ready) {
			x.isOver(r, "PAY-AC29 "+stopped, x.customer, x.subscription)
			x.is("PAY-R14 "+stopped+" the money is", x.money(x.customer), "2 taken, 2 back")
		})
	})
}

// isPutBack fails unless Stripe has these as if there had been no change: for the next month, and
// for what the same change costs today.
func (x ready) isPutBack(what string, before, to []string, costs int64) {
	x.t.Helper()
	x.is(what+" at Stripe it is for", x.itemsThere(x.subscription), strings.Join(sortedOf(before), " "))
	if all := x.waitsThere(x.customer); len(all) != 0 {
		x.t.Errorf("%s these wait at Stripe for the next invoice: %q", what, all)
		return
	}
	if got := x.today(to...); got != costs {
		x.t.Errorf("%s the same change costs %d, want %d as before", what, got, costs)
	}
}

func sortedOf(all []string) []string { return slices.Sorted(slices.Values(all)) }

// TestAChangeThatIsPaidBackIsPutBackAtStripe, at once: it is for what it was before, the same
// change costs what it did, and the 1st takes the former sum. Nothing is charged for it.
func TestAChangeThatIsPaidBackIsPutBackAtStripe(t *testing.T) { // PAY-AC29, PAY-R8, PAY-R13, design E28, T27 H4
	t.Parallel()
	for name, tc := range map[string]struct {
		before, to []string
		has        string
		cents      int
	}{
		"a bigger plan":                 {[]string{"small"}, []string{"big"}, onSmall, 1100},
		"an extra":                      {[]string{"small"}, []string{"small", "mail"}, onSmall, 1100},
		"both at once":                  {[]string{"small"}, []string{"big", "mail"}, onSmall, 1100},
		"a bigger plan beside an extra": {[]string{"small", "mail"}, []string{"big", "mail"}, hadAll, 1800},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, march.Add(day), stripetest.Good, tc.before...)
			costs := x.today(tc.to...)
			x.changesTo(x.subscription, tc.to...)
			x.heard(x.r)
			// Somebody wrote a line by hand at Stripe, which is none of ours.
			x.stripe.Does("POST", "invoiceitems", "subscription", x.subscription, "amount", "500", "currency", "usd", "description", "zz by hand")
			x.givesBack(0)
			taken := x.sums(x.customer)
			if all := x.waitsThere(x.customer); !slices.Equal(all, []string{"zz by hand"}) {
				t.Errorf("T27 H4 these wait at Stripe for the next invoice: %q, want the one by hand alone", all)
			}
			byHand := x.stripe.Does("GET", "invoiceitems", "customer", x.customer, "pending", "true")["data"].([]any)
			for _, one := range byHand {
				if is := one.(map[string]any); is["description"] == "zz by hand" {
					x.stripe.Does("DELETE", "invoiceitems/"+is["id"].(string))
				}
			}
			x.is("design E28 it has", x.gets(0), tc.has)
			x.isPutBack("T27 H4", tc.before, tc.to, costs)
			// It is done once.
			since := len(x.stripe.Asked())
			x.r.minute()
			x.sleeps(x.r)
			if n := x.askedTo(since, http.MethodPost, "/v1/subscriptions/"+x.subscription); n != 0 {
				t.Errorf("T27 H4 it is put back %d times more", n)
			}
			// They may choose the same again, and pay what it costs from that day on.
			x.leapsTo(x.r, april)
			if got := x.sums(x.customer); !slices.Equal(got, append(slices.Clone(taken), tc.cents)) {
				t.Errorf("T27 H4 taken were %v, then %v, want %d for April", taken, got, tc.cents)
			}
			x.is("design E28 in April it has", x.gets(0), tc.has)
			x.changesTo(x.subscription, tc.to...)
			if got := x.sums(x.customer); got[len(got)-1] <= 100 {
				t.Errorf("T27 H4 chosen again in April it is paid with %v", got)
			}
		})
	}
}

// TestWhatWasNotedStaysTheWishItWas, without the change that went back.
func TestWhatWasNotedStaysTheWishItWas(t *testing.T) { // PAY-AC14, PAY-AC29, design E28, E30, T27 H4
	t.Parallel()
	for name, tc := range map[string]struct {
		before, to, notes []string // nil notes for an end
		now, then         string
		cents             []int
	}{
		"Email is to stop":        {[]string{"small", "mail"}, []string{"big", "mail"}, []string{"big"}, hadAll, onSmall, []int{1100}},
		"the former plan again":   {[]string{"small"}, []string{"big"}, []string{"small"}, onSmall, onSmall, []int{1100}},
		"the end of all":          {[]string{"small", "mail"}, []string{"big", "mail"}, nil, hadAll, onStart, nil},
		"the extra that was new":  {[]string{"small"}, []string{"small", "mail"}, []string{"small"}, onSmall, onSmall, []int{1100}},
		"the plan ends, not mail": {[]string{"small", "mail"}, []string{"big", "mail"}, []string{"mail"}, hadAll, "Start with 430 emails", []int{700}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, march.Add(day), stripetest.Good, tc.before...)
			x.changesTo(x.subscription, tc.to...)
			if tc.notes == nil {
				x.must(x.client.CancelAtEnd(t.Context(), "zz-notes", x.subscription))
			} else {
				x.must(x.client.ChangeLater(t.Context(), "zz-notes", x.subscription, x.priced(tc.notes...)))
			}
			x.heard(x.r)
			x.givesBack(0)
			x.is("design E28 it has", x.gets(0), tc.now)
			x.r.minute()
			x.is("T27 H4 at Stripe it is for", x.itemsThere(x.subscription), strings.Join(sortedOf(tc.before), " "))
			taken := x.sums(x.customer)
			x.leapsTo(x.r, april)
			x.is("PAY-AC14 in April it has", x.gets(0), tc.then)
			if got := x.sums(x.customer); !slices.Equal(got, append(slices.Clone(taken), tc.cents...)) {
				t.Errorf("PAY-AC14 taken were %v, then %v, want %v for April", taken, got, tc.cents)
			}
		})
	}
}

// TestStoppedWhileAChangeIsPutBack: at each request that it takes, before it arrives and once it
// has. In between Stripe would let them have the same change for nothing. The next start goes on.
func TestStoppedWhileAChangeIsPutBack(t *testing.T) { // PAY-AC29, PAY-AC32, T27 H4
	t.Parallel()
	makes := func(t *testing.T) ready {
		x := paying(t, march.Add(day), stripetest.Good, "small", "mail")
		x.changesTo(x.subscription, "big", "mail")
		x.must(x.client.ChangeLater(t.Context(), "zz-notes", x.subscription, x.priced("big")))
		x.hears(x.r)
		x.r.minute()
		x.paysBack(x.customer, 0, 0)
		x.hears(x.r)
		return x
	}
	atEachStop(t, makes, func(t *testing.T, stopped string, r *running, x ready) {
		// The same purchase of somebody else, which never changed.
		_, sub := x.stripe.Bought("zz-other", stripetest.Good, x.priced("small", "mail")...)
		costs := x.previewOf(sub, "big", "mail")
		if costs <= 0 {
			t.Fatalf("the change of another one costs %d", costs)
		}
		x.is("design E28 "+stopped+" it has", x.gets(0), hadAll)
		x.is("T27 H4 "+stopped+" at Stripe it is for", x.itemsThere(x.subscription), "mail small")
		if all := x.waitsThere(x.customer); len(all) != 0 {
			t.Errorf("T27 H4 %s these wait at Stripe for the next invoice: %q", stopped, all)
		}
		if got := x.today("big", "mail"); got < costs-2 || got > costs+2 { // bought on another day, so by a cent or two
			t.Errorf("T27 H4 %s the same change costs %d, want %d", stopped, got, costs)
		}
		taken := x.sums(x.customer)
		x.leapsTo(r, april)
		x.is("PAY-AC14 "+stopped+" in April it has", x.gets(0), onSmall)
		if got := x.sums(x.customer); !slices.Equal(got, append(slices.Clone(taken), 1100)) {
			t.Errorf("PAY-AC14 %s taken were %v, then %v, want 1100 for April", stopped, taken, got)
		}
	})
}

func (x ready) previewOf(subscription string, products ...string) int64 {
	x.t.Helper()
	is, err := x.client.Preview(x.t.Context(), subscription, x.priced(products...))
	x.must(err)
	return is.Today.Amount
}

// TestAFormerPriceThatIsOffSaleIsNotedForThe1st, since Stripe takes it only there: they have the
// former plan at once, it is asked once, nobody is written to, and April takes the former sum.
func TestAFormerPriceThatIsOffSaleIsNotedForThe1st(t *testing.T) { // PAY-AC4, PAY-AC29, design E28, T27 H5
	t.Parallel()
	for name, withdraws := range map[string]func(s *shop){
		"its price": func(s *shop) { s.changesPrice("small", 1400)(); s.sets("small", "place=2") },
		"the plan":  func(s *shop) { s.changes("small", "active", "false") },
	} {
		for noted, tc := range map[string]struct {
			before, to, notes []string
			now               string
			cents             int
		}{
			"nothing":           {[]string{"small"}, []string{"big"}, nil, onSmall, 1100},
			"that Email is out": {[]string{"small", "mail"}, []string{"big", "mail"}, []string{"big"}, hadAll, 1100},
		} {
			t.Run(name+", noted is "+noted, func(t *testing.T) {
				t.Parallel()
				x := paying(t, march.Add(day), stripetest.Good, tc.before...)
				x.changesTo(x.subscription, tc.to...)
				if tc.notes != nil {
					x.must(x.client.ChangeLater(t.Context(), "zz-notes", x.subscription, x.priced(tc.notes...)))
				}
				withdraws(x.shop)
				x.heard(x.r)
				told := x.toOwners()
				written := len(x.written())
				x.givesBack(0)
				x.is("T27 H5 it has", x.gets(0), tc.now)
				x.r.minute()
				since := len(x.stripe.Asked())
				for range 3 {
					x.at(x.now().Add(time.Minute))
					x.r.minute()
				}
				x.sleeps(x.r)
				if n := x.askedTo(since, http.MethodPost, "/v1/subscriptions/"+x.subscription); n != 0 {
					t.Errorf("T27 H5 Stripe is asked %d times more for what it refuses", n)
				}
				if is := x.standing(0); is.State != pay.Active {
					t.Errorf("T27 H5 it stands as %v, want paid", is.State)
				}
				taken := x.sums(x.customer)
				x.leapsTo(x.r, april)
				x.is("T27 H5 in April it has", x.gets(0), onSmall)
				if got := x.sums(x.customer); !slices.Equal(got, append(slices.Clone(taken), tc.cents)) {
					t.Errorf("T27 H5 taken were %v, then %v, want %d for April", taken, got, tc.cents)
				}
				if got := x.toOwners(); !slices.Equal(got, told) {
					t.Errorf("T27 H5 the owners were told %q", got)
				}
				x.hasWritten("T27 H5 whoever runs the service", written)
			})
		}
	}
}
