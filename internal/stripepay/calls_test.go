package stripepay_test

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What each call does while Stripe answers (design §3 and §4).

func TestTheProductsAreOursAsTheyAreSetUp(t *testing.T) { // PAY-R16, design §2
	t.Parallel()
	s := opened(t)
	s.Sells("Something else on this account", 900, map[string]string{"color": "blue"})
	gone, _ := s.Sells("Old (made up)", 800, map[string]string{"formward": "plan", "emails": "0", "users": " 3 "})
	s.Does("POST", "products/"+gone, "active", "false")
	small := s.Does("GET", "prices/"+s.small)["product"].(string)
	old := s.Does("POST", "prices", "product", small, "currency", "usd", "unit_amount", "400", "recurring[interval]", "month")["id"].(string)
	s.Does("POST", "prices/"+old, "active", "false")
	yearly := s.Does("POST", "prices", "product", small, "currency", "eur", "unit_amount", "9000", "recurring[interval]", "month", "recurring[interval_count]", "12")["id"].(string)

	got, err := s.client.Catalogue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]pay.Product{}
	for _, one := range got {
		by[one.Name] = one
	}
	if len(got) != 4 || by["Something else on this account"].ID != "" {
		t.Errorf("there are %d products, want the 4 that are ours: %+v", len(got), got)
	}
	if one := by["Old (made up)"]; one.OnSale || one.ID != gone || one.Settings["users"] != " 3 " || one.Settings["emails"] != "0" {
		t.Errorf("what is sold no more is %+v, want it with its settings as they were written", one)
	}
	one := by["Small (made up)"]
	if !one.OnSale || one.ID != small || one.Settings["place"] != "1" {
		t.Errorf("a plan is %+v", one)
	}
	want := []pay.Price{
		{ID: s.small, Product: small, Sum: usd(1000), Every: "month", Count: 1, TaxIncluded: true, Monthly: true},
		{ID: yearly, Product: small, Sum: pay.Money{Amount: 9000, Currency: "eur"}, Every: "month", Count: 12},
	}
	if one.TaxCode != stripetest.Taxed || by["Old (made up)"].TaxCode != stripetest.Taxed {
		t.Errorf("Q7 the tax codes are %q and %q, want %q of both", one.TaxCode, by["Old (made up)"].TaxCode, stripetest.Taxed)
	}
	s.NeverTaxed(small)
	if got, err = s.client.Catalogue(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, now := range got {
		if now.ID == small && now.TaxCode != "" {
			t.Errorf("Q7 with no tax code it is read as %q", now.TaxCode)
		}
	}
	if len(one.Prices) != 2 || !slices.Contains(one.Prices, want[0]) || !slices.Contains(one.Prices, want[1]) {
		t.Errorf("its prices are %+v, want the two on sale, %+v", one.Prices, want)
	}
}

func TestAnOrganizationIsOneCustomer(t *testing.T) { // PAY-AC10, design E5
	t.Parallel()
	s := opened(t)
	first, err := s.client.Customer(t.Context(), "one", "org-1", "ada@example.com")
	if err != nil || first == "" {
		t.Fatalf("the customer is %q, %v", first, err)
	}
	if got := s.Does("GET", "customers/"+first); got["email"] != "ada@example.com" || got["metadata"].(map[string]any)["organization"] != "org-1" {
		t.Errorf("Stripe has %v", got)
	}
	s.Advance(s.Now().Add(48 * time.Hour))
	again, err := s.client.Customer(t.Context(), "another", "org-1", "ada@example.com")
	if err != nil || again != first {
		t.Errorf("two days later it is %q, %v, want %q", again, err, first)
	}
	other, err := s.client.Customer(t.Context(), "a third", "org-2", "ada@example.com")
	if err != nil || other == first || other == "" {
		t.Errorf("another organization with the same email is %q, %v", other, err)
	}
}

// TestTheFirstPaymentIsForTheDaysLeft and the next one is the whole sum on the 1st. The sums
// are those the real Stripe took (stripetest/testdata/days.json, over.json).
func TestTheFirstPaymentIsForTheDaysLeft(t *testing.T) { // PAY-AC13, PAY-D7, design E27
	t.Parallel()
	for _, one := range []struct {
		name      string
		at, turns time.Time
		today     int64
		next      int64
	}{
		{"on the 1st", day(time.February, 1, 12, 0), day(time.March, 1, 10, 0), 997, 1000},
		{"in the middle of February", day(time.February, 14, 12, 0), day(time.March, 1, 10, 0), 533, 1000},
		{"on the last day, less than Stripe takes", day(time.March, 31, 12, 0), day(time.April, 1, 10, 0), 0, 1031},
		{"on 20 January", day(time.January, 20, 12, 0), day(time.February, 1, 10, 0), 384, 1000},
		{"at 12:58:17, and it turns on the hour", day(time.January, 20, 12, 58).Add(17 * time.Second), day(time.February, 1, 10, 0), 383, 1000}, // 285 hours, 1 minute and 43 seconds of 744 hours; review 0
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.Advance(one.at)
			var err error
			if s.customer, err = s.client.Customer(t.Context(), aKey, "org-1", "ada@example.com"); err != nil {
				t.Fatal(err)
			}
			p := s.opens(t, s.small)
			if err := s.Pays(p.URL, stripetest.Good); err != nil {
				t.Fatal(err)
			}
			end, err := s.client.EndCheckout(t.Context(), p.ID)
			if err != nil || end.State != pay.PagePaid || end.Subscription == "" {
				t.Fatalf("the paid page is %+v, %v", end, err)
			}
			s.subscription = end.Subscription
			got := s.stands(t)
			if got.State != pay.Active || got.Organization != "org-1" || got.Customer != s.customer || !got.PaidUntil.Equal(one.turns) || !slices.Equal(ids(got.Prices), []string{s.small}) {
				t.Errorf("it stands as %+v, want it paid until %v", got, one.turns)
			}
			s.taken(t, one.today)
			s.Advance(one.turns.Add(2 * time.Hour))
			s.taken(t, one.next, one.today)
			if got := s.stands(t); got.State != pay.Active || !got.PaidUntil.Equal(one.turns.AddDate(0, 1, 0)) {
				t.Errorf("after the 1st it stands as %+v", got)
			}
		})
	}
}

// with is an answer with one thing in it said in another way.
func with(t *testing.T, a *http.Response, old, new string) *http.Response {
	t.Helper()
	body, err := io.ReadAll(a.Body)
	if err != nil {
		t.Error(err)
	}
	a.Body.Close()
	said := strings.ReplaceAll(string(body), old, new)
	a.Body, a.ContentLength = io.NopCloser(strings.NewReader(said)), int64(len(said))
	return a
}

// taken fails where the bank was asked for other sums than these, the last one first.
func (s *shop) taken(t *testing.T, want ...int64) {
	t.Helper()
	var got []int64
	for _, one := range s.all("invoices", "customer", s.customer) {
		if one["status"] != "void" {
			got = append(got, int64(one["amount_paid"].(float64)))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("taken was %v, want %v", got, want)
	}
}

func TestAPaymentPageDoesNotOutliveTheMonth(t *testing.T) { // PAY-AC13, design E26
	t.Parallel()
	turns := day(time.February, 1, 10, 0)
	for _, one := range []struct {
		name  string
		opens time.Time
		until time.Time
	}{
		{"a day where the 1st is far", day(time.January, 20, 12, 0), day(time.January, 21, 12, 0)},
		{"until the 1st where it is near", day(time.January, 31, 20, 0), turns},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.Advance(one.opens)
			s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
			p := s.opens(t, s.small)
			if !p.Until.Equal(one.until) {
				t.Errorf("it can be paid until %v, want %v", p.Until, one.until)
			}
			s.Advance(one.until.Add(2 * time.Hour))
			if err := s.Pays(p.URL, stripetest.Good); err == nil {
				t.Error("it was paid after that")
			}
			if end, err := s.client.EndCheckout(t.Context(), p.ID); err != nil || end.State != pay.PageEnded || end.Subscription != "" {
				t.Errorf("it is %+v, %v, want that it is over", end, err)
			}
		})
	}
	// Stripe takes no end in less than half an hour. What is paid after the 1st is for the
	// whole month that has begun, as over.json has it.
	t.Run("a quarter of an hour before the 1st", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.Advance(turns.Add(-15 * time.Minute))
		s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
		p := s.opens(t, s.small)
		if left := p.Until.Sub(s.Now()); left < 30*time.Minute || left > time.Hour {
			t.Errorf("it can be paid for %v, want half an hour and a little", left)
		}
		s.Advance(turns.Add(5 * time.Minute))
		if err := s.Pays(p.URL, stripetest.Good); err != nil {
			t.Fatal(err)
		}
		s.taken(t, 1000)
	})
}

func TestAPaymentPageIsForThisOrder(t *testing.T) { // PAY-AC10, design E5 and E29
	t.Parallel()
	s := opened(t)
	s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
	first, err := s.client.Checkout(t.Context(), "a key", s.order(s.small, s.extra))
	if err != nil {
		t.Fatal(err)
	}
	s.Advance(s.Now().Add(time.Minute))
	if again, err := s.client.Checkout(t.Context(), "a key", s.order(s.small, s.extra)); err != nil || again != first {
		t.Errorf("a second click opens %+v, %v, want %+v", again, err, first)
	}
	got := s.Does("GET", "checkout/sessions/"+first.ID)
	if got["success_url"] != "https://forms.example/paid" || got["cancel_url"] != "https://forms.example/left" || got["customer"] != s.customer {
		t.Errorf("it is for %v", got)
	}
	for range 2 { // ending it twice is one end
		if end, err := s.client.EndCheckout(t.Context(), first.ID); err != nil || end.State != pay.PageEnded {
			t.Errorf("ended it is %+v, %v", end, err)
		}
	}
	if err := s.Pays(first.URL, stripetest.Good); err == nil {
		t.Error("it was paid after it was ended")
	}
	s.taken(t)
}

// TestAPageThatIsOnlyReadStaysAsItIs: open and still payable, paid with what began on it, ended by
// us, run out by itself. A word that nobody knows is none of these.
func TestAPageThatIsOnlyReadStaysAsItIs(t *testing.T) { // PAY-AC9, PAY-R16, strict review of T22, 2
	t.Parallel()
	shops := map[string]func(t *testing.T, s *shop) (page string, want pay.PageEnd){
		"open": func(t *testing.T, s *shop) (string, pay.PageEnd) {
			return s.opens(t, s.small).ID, pay.PageEnd{State: pay.PageOpen}
		},
		"paid": func(t *testing.T, s *shop) (string, pay.PageEnd) {
			p := s.opens(t, s.small)
			if err := s.Pays(p.URL, stripetest.Good); err != nil {
				t.Fatal(err)
			}
			began := s.all("subscriptions", "customer", s.customer)
			return p.ID, pay.PageEnd{State: pay.PagePaid, Subscription: began[0]["id"].(string)}
		},
		"ended by us": func(t *testing.T, s *shop) (string, pay.PageEnd) {
			p := s.opens(t, s.small)
			if _, err := s.client.EndCheckout(t.Context(), p.ID); err != nil {
				t.Fatal(err)
			}
			return p.ID, pay.PageEnd{State: pay.PageEnded}
		},
		"run out": func(t *testing.T, s *shop) (string, pay.PageEnd) {
			p := s.opens(t, s.small)
			s.Advance(p.Until.Add(time.Minute))
			return p.ID, pay.PageEnd{State: pay.PageEnded}
		},
	}
	for what, makes := range shops {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
			page, want := makes(t, s)
			s.between.from(nil)
			for range 2 {
				if got, err := s.client.ReadCheckout(t.Context(), page); err != nil || got != want {
					t.Errorf("it is %+v, %v, want %+v", got, err, want)
				}
			}
			for _, r := range s.between.requests() {
				if r.Method != http.MethodGet {
					t.Errorf("to read it Stripe is asked to %s %s", r.Method, r.URL.Path)
				}
			}
			if is := s.Does("GET", "checkout/sessions/"+page)["status"]; (is == "open") != (what == "open") {
				t.Errorf("after it was read it is %v", is)
			}
		})
	}
	t.Run("a word that nobody knows", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
		page := s.opens(t, s.small).ID
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			a, err := s.between.to.RoundTrip(r)
			if err != nil {
				return a, err, true
			}
			return with(t, a, `"open"`, `"dreaming"`), nil, true
		})
		if got, err := s.client.ReadCheckout(t.Context(), page); err == nil || got != (pay.PageEnd{}) {
			t.Errorf("it is %+v, %v, want an error and nothing said", got, err)
		}
	})
}

// TestTheWordsOfStripeAreRead, and one we don't know is neither paid nor ended.
func TestTheWordsOfStripeAreRead(t *testing.T) { // PAY-R16
	t.Parallel()
	for word, want := range map[string]pay.State{
		"active": pay.Active, "past_due": pay.Late, "unpaid": pay.Late, "incomplete": pay.NotBegun, "canceled": pay.Ended, "incomplete_expired": pay.Ended,
		"trialing": pay.Unsure, "paused": pay.Unsure, "hibernating": pay.Unsure, "Active": pay.Unsure, "active ": pay.Unsure, "": pay.Unsure,
	} {
		t.Run(word, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
				a, err := s.between.to.RoundTrip(r)
				if err == nil {
					a = with(t, a, `"status":"active"`, `"status":"`+word+`"`)
				}
				return a, err, true
			})
			if got, err := s.client.Subscription(t.Context(), s.subscription); err != nil || got.State != want || got.Word != word {
				t.Errorf("%q is read as %d with the word %q, %v, want %d", word, got.State, got.Word, err, want)
			}
			got, err := s.subscriptions(t.Context(), s.customer)
			if err != nil || len(got) != 1 || got[0].State != want || got[0].Word != word {
				t.Errorf("in the list %q is %+v, %v, want %d", word, got, err, want)
			}
		})
	}
}

func TestASubscriptionSaysWhatIsPaidAndHow(t *testing.T) { // PAY-R16, design §3
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small, s.extra)
	got := s.stands(t)
	if got.ID != s.subscription || got.Customer != s.customer || got.Organization != "org-1" || got.State != pay.Active || !got.EndsAt.IsZero() || !got.EndedAt.IsZero() || got.Next != nil || got.Waiting != nil || got.Open != nil {
		t.Errorf("it is %+v", got)
	}
	if !slices.Equal(ids(got.Prices), sorted(s.small, s.extra)) || got.Prices[0].Product == "" || got.Prices[0].Sum.Currency != "usd" {
		t.Errorf("it is for %+v", got.Prices)
	}
	if got.Card != (pay.Card{Kind: "card", Brand: "visa", Last4: "4242"}) {
		t.Errorf("the card is %+v", got.Card)
	}
	if len(got.Payments) != 1 || got.Payments[0].Sum != usd(384+192) || got.Payments[0].Change || got.Payments[0].PaidBack.Amount != 0 || got.Payments[0].Disputed || !got.Payments[0].At.Equal(s.Now()) || !slices.Equal(ids(got.Payments[0].Prices), sorted(s.small, s.extra)) {
		t.Errorf("paid was %+v", got.Payments)
	}

	linked := opened(t)
	linked.bought(stripetest.ByLink, linked.small)
	if got := linked.stands(t); got.Card.Kind != "link" || got.Card.Brand != "" || got.Card.Last4 != "" {
		t.Errorf("with Link the card is %+v", got.Card)
	}

	for _, id := range []string{"sub_never_was", "../customers", "a/b?c"} {
		s.between.from(nil)
		if got, err := s.client.Subscription(t.Context(), id); !errors.Is(err, pay.ErrMissing) || got.ID != "" {
			t.Errorf("%q is %+v, %v, want that there is none", id, got, err)
		}
		for _, r := range s.between.requests() {
			if !strings.HasPrefix(r.URL.Path, "/v1/subscriptions/") {
				t.Errorf("%q asks %s", id, r.URL.Path)
			}
		}
	}
}

func TestTheListHasTheEndedOnesToo(t *testing.T) { // PAY-R16, design E24 and E25
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	ended := s.subscription
	s.Does("DELETE", "subscriptions/"+ended)
	other, one := s.Bought("org-2", stripetest.Good, s.big)
	foreign, _ := s.Bought("", stripetest.Good, s.big)
	got, err := s.subscriptions(t.Context(), "")
	if err != nil || len(got) != 2 {
		t.Fatalf("there are %+v, %v, want the two that are ours", got, err)
	}
	for _, sub := range got {
		switch {
		case sub.ID == ended && sub.State == pay.Ended && sub.EndedAt.Equal(s.Now()) && sub.Organization == "org-1":
		case sub.ID == one && sub.State == pay.Active && sub.EndedAt.IsZero() && sub.Organization == "org-2" && slices.Equal(ids(sub.Prices), []string{s.big}):
		default:
			t.Errorf("one is %+v", sub)
		}
	}
	for customer, want := range map[string]int{s.customer: 1, other: 1, foreign: 0} {
		if got, err := s.subscriptions(t.Context(), customer); err != nil || len(got) != want {
			t.Errorf("%s has %+v, %v, want %d", customer, got, err, want)
		}
	}
}

// TestAChangeCostsWhatThePageBeforeItSaid, also where it is paid a while later. The sums are
// those of month.json and days.json.
func TestAChangeCostsWhatThePageBeforeItSaid(t *testing.T) { // PAY-AC13, design E27
	t.Parallel()
	for _, one := range []struct {
		name        string
		at          time.Time
		to          func(s *shop) []string
		waits       time.Duration
		says, today int64 // what the page says, and what is taken today: the rest is with the next payment
		near        bool
		monthly     int64
	}{
		{"a bigger plan, paid an hour later", day(time.January, 22, 11, 0), func(s *shop) []string { return []string{s.big} }, time.Hour, 643, 643, false, 3000},
		{"an extra", day(time.January, 22, 12, 0), func(s *shop) []string { return []string{s.small, s.extra} }, 0, 160, 160, false, 1500},
		{"an extra that costs too little today", day(time.January, 31, 12, 0), func(s *shop) []string { return []string{s.small, s.extra} }, 0, 15, 0, true, 1500},
		{"an extra that costs little today, and is taken", day(time.January, 27, 12, 0), func(s *shop) []string { return []string{s.small, s.extra} }, 0, 79, 79, true, 1500}, // 118 of 744 hours
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			s.Advance(one.at)
			said, err := s.client.Preview(t.Context(), s.subscription, one.to(s))
			if err != nil || said != (pay.Preview{Today: usd(one.says), MaybeLater: one.near, Monthly: usd(one.monthly), At: one.at}) {
				t.Errorf("the page says %+v, %v, want %d, maybe later: %v, and %d a month", said, err, one.says, one.near, one.monthly)
			}
			s.taken(t, 384) // to look costs nothing
			s.Advance(s.Now().Add(one.waits))
			got, err := s.client.Change(t.Context(), aKey, s.subscription, one.to(s), one.at)
			if err != nil || got != (pay.Result{Outcome: pay.Done}) {
				t.Fatalf("it ends with %+v, %v", got, err)
			}
			s.taken(t, one.today, 384)
			if got := s.stands(t); !slices.Equal(ids(got.Prices), sorted(one.to(s)...)) || got.State != pay.Active || got.Waiting != nil {
				t.Errorf("it stands as %+v", got)
			}
			s.Advance(day(time.February, 1, 12, 0))
			s.taken(t, one.monthly+one.says-one.today, one.today, 384)
		})
	}
}

// TestToKeepWhatOneHasCostsNothingToday: asked for the same prices, Stripe answers with the
// invoice of the next month, or that there is none (same.json). Neither is for today.
func TestToKeepWhatOneHasCostsNothingToday(t *testing.T) { // PAY-AC13, design E27
	t.Parallel()
	alone := func(s *shop) []string { return []string{s.big} }
	both := func(s *shop) []string { return []string{s.big, s.extra} }
	turned := func(s *shop) []string { return []string{s.extra, s.big} }
	for _, one := range []struct {
		name    string
		has, to func(s *shop) []string
		before  func(t *testing.T, s *shop)
		monthly int64
	}{
		{"the plan alone", alone, alone, nil, 3000},
		{"the plan and the extra", both, both, nil, 3500},
		{"the extra named before the plan", both, turned, nil, 3500},
		{"with less noted for the 1st", both, turned, func(_ *testing.T, s *shop) { s.notes(s.small) }, 3500},
		{"with an end noted for the 1st", both, both, func(t *testing.T, s *shop) {
			if err := s.client.CancelAtEnd(t.Context(), aKey, s.subscription); err != nil {
				t.Fatal(err)
			}
		}, 3500},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, one.has(s)...)
			s.Advance(s.Now().Add(48 * time.Hour))
			if one.before != nil {
				one.before(t, s)
			}
			before := s.has()
			got, err := s.client.Preview(t.Context(), s.subscription, one.to(s))
			if want := (pay.Preview{Today: usd(0), Monthly: usd(one.monthly), At: s.Now()}); err != nil || got != want {
				t.Errorf("the page says %+v, %v, want %+v", got, err, want)
			}
			if after := s.has(); after != before {
				t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
			}
		})
	}

	t.Run("in another currency", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		product := s.Does("POST", "products", "name", "Plan (made up)", "tax_code", stripetest.Taxed, "metadata[formward]", "plan")["id"].(string)
		price := s.Does("POST", "prices", "product", product, "currency", "huf", "unit_amount", "900000", "recurring[interval]", "month", "tax_behavior", "inclusive")["id"].(string)
		s.bought(stripetest.Good, price)
		got, err := s.client.Preview(t.Context(), s.subscription, []string{price})
		if want := (pay.Preview{Today: pay.Money{Currency: "huf"}, Monthly: pay.Money{Amount: 900000, Currency: "huf"}, At: s.Now()}); err != nil || got != want {
			t.Errorf("the page says %+v, %v, want %+v", got, err, want)
		}
	})
}

// TestLessIsNeverTheNextMonthToday: a smaller plan has nothing to pay today, and an extra
// isn't taken away at once at all.
func TestLessIsNeverTheNextMonthToday(t *testing.T) { // PAY-AC13, design E27
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.big, s.extra)
	got, err := s.client.Preview(t.Context(), s.subscription, []string{s.small, s.extra})
	if want := (pay.Preview{Today: usd(0), Monthly: usd(1500), At: s.Now()}); err != nil || got != want {
		t.Errorf("for a smaller plan the page says %+v, %v, want %+v", got, err, want)
	}
	for _, left := range [][]string{{s.big}, {s.extra}, {s.small}} {
		if got, err := s.client.Preview(t.Context(), s.subscription, left); !errors.Is(err, pay.ErrChanged) || got != (pay.Preview{}) {
			t.Errorf("with one taken away the page says %+v, %v, want that things have changed", got, err)
		}
	}
}

func TestARefusedChangeLeavesNothing(t *testing.T) { // PAY-AC10, design E8
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.picks(stripetest.Refused)
	before := s.has()
	got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at)
	if err != nil || got != (pay.Result{Outcome: pay.Refused}) {
		t.Errorf("it ends with %+v, %v, want that the bank said no", got, err)
	}
	if after := s.has(); after != before {
		t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
	}
	// With another card it goes through, as another wish.
	s.picks(stripetest.Good)
	if got, err := s.client.Change(t.Context(), "another key", s.subscription, []string{s.big}, s.at); err != nil || got.Outcome != pay.Done {
		t.Errorf("with another card it ends with %+v, %v", got, err)
	}
}

func TestAChangeTheBankAsksAboutWaitsForTheCustomer(t *testing.T) { // PAY-AC10, design E33
	t.Parallel()
	for _, confirms := range []bool{true, false} {
		t.Run(map[bool]string{true: "confirmed", false: "left alone"}[confirms], func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Asks, s.small, s.extra)
			until := s.Now().Add(23 * time.Hour)
			got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big, s.extra}, s.at)
			if err != nil || got.Outcome != pay.ToConfirm || got.Page == "" || !got.Until.Equal(until) {
				t.Fatalf("it ends with %+v, %v, want a page to confirm it on until %v", got, err, until)
			}
			if again, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big, s.extra}, s.at); err != nil || again != got {
				t.Errorf("a second click ends with %+v, %v, want %+v", again, err, got)
			}
			is := s.stands(t)
			if !slices.Equal(ids(is.Prices), sorted(s.small, s.extra)) || is.State != pay.Active || is.Open != nil {
				t.Errorf("until then it stands as %+v", is)
			}
			// Stripe names only what changes; the extra that stays is among them here.
			if is.Waiting == nil || is.Waiting.Page != got.Page || !is.Waiting.Until.Equal(until) || !slices.Equal(ids(is.Waiting.Prices), sorted(s.big, s.extra)) {
				t.Errorf("what waits is %+v", is.Waiting)
			}
			s.taken(t, 0, 576)
			want := sorted(s.small, s.extra)
			if confirms {
				if err := s.Pays(got.Page, ""); err != nil {
					t.Fatal(err)
				}
				want = sorted(s.big, s.extra)
				s.taken(t, 769, 576) // 3000 less 1000, 286 of 744 hours
			} else {
				s.Advance(until.Add(time.Second))
				s.taken(t, 576)
			}
			if is := s.stands(t); !slices.Equal(ids(is.Prices), want) || is.Waiting != nil || is.Open != nil {
				t.Errorf("then it stands as %+v, want %q", is, want)
			}
		})
	}
}

func TestWhatIsNotedBeginsOnTheFirst(t *testing.T) { // PAY-AC10, design E9 and E34
	t.Parallel()
	turns := day(time.February, 1, 10, 0)
	type noted struct {
		next []string
		ends bool
	}
	for _, one := range []struct {
		name string
		does func(t *testing.T, s *shop) []error
		want func(s *shop) noted
	}{
		{"a smaller plan", func(t *testing.T, s *shop) []error {
			return []error{s.client.ChangeLater(t.Context(), "1", s.subscription, []string{s.small, s.extra})}
		}, func(s *shop) noted { return noted{next: []string{s.small, s.extra}} }},
		{"a smaller plan, and then also no extra", func(t *testing.T, s *shop) []error {
			return []error{s.client.ChangeLater(t.Context(), "1", s.subscription, []string{s.small, s.extra}), s.client.ChangeLater(t.Context(), "2", s.subscription, []string{s.small})}
		}, func(s *shop) noted { return noted{next: []string{s.small}} }},
		{"a smaller plan, and then the end", func(t *testing.T, s *shop) []error {
			return []error{s.client.ChangeLater(t.Context(), "1", s.subscription, []string{s.small}), s.client.CancelAtEnd(t.Context(), "2", s.subscription)}
		}, func(*shop) noted { return noted{ends: true} }},
		{"the end, and then a smaller plan", func(t *testing.T, s *shop) []error {
			return []error{s.client.CancelAtEnd(t.Context(), "1", s.subscription), s.client.ChangeLater(t.Context(), "2", s.subscription, []string{s.small})}
		}, func(s *shop) noted { return noted{next: []string{s.small}} }},
		{"a smaller plan, and then all as it is", func(t *testing.T, s *shop) []error {
			return []error{s.client.ChangeLater(t.Context(), "1", s.subscription, []string{s.small}), s.client.KeepAsIs(t.Context(), "2", s.subscription), s.client.KeepAsIs(t.Context(), "3", s.subscription)}
		}, func(*shop) noted { return noted{} }},
		{"the end, and then all as it is", func(t *testing.T, s *shop) []error {
			return []error{s.client.CancelAtEnd(t.Context(), "1", s.subscription), s.client.KeepAsIs(t.Context(), "2", s.subscription)}
		}, func(*shop) noted { return noted{} }},
		{"an end that Stripe hides behind a schedule, and then all as it is", func(t *testing.T, s *shop) []error {
			s.Does("POST", "subscriptions/"+s.subscription, "cancel_at_period_end", "true")
			s.Does("POST", "subscription_schedules", "from_subscription", s.subscription)
			if got := s.stands(t); !got.EndsAt.Equal(turns) {
				t.Errorf("it ends at %v, want %v", got.EndsAt, turns)
			}
			return []error{s.client.KeepAsIs(t.Context(), "1", s.subscription)}
		}, func(*shop) noted { return noted{} }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.big, s.extra)
			for n, err := range one.does(t, s) {
				if err != nil {
					t.Fatalf("step %d: %v", n+1, err)
				}
			}
			want := one.want(s)
			got := s.stands(t)
			if !slices.Equal(ids(got.Prices), sorted(s.big, s.extra)) || got.State != pay.Active {
				t.Errorf("until then it stands as %+v", got)
			}
			if !slices.Equal(ids(got.Next), sorted(want.next...)) || (want.next != nil) != got.NextAt.Equal(turns) {
				t.Errorf("noted is %+v for %v, want %q", got.Next, got.NextAt, want.next)
			}
			if got.EndsAt.Equal(turns) != want.ends || !want.ends && !got.EndsAt.IsZero() {
				t.Errorf("it ends at %v, want that it ends then: %v", got.EndsAt, want.ends)
			}
			s.taken(t, 1345) // of 3500: none of it is paid at once
			s.Advance(turns.Add(2 * time.Hour))
			got = s.stands(t)
			after, state := sorted(s.big, s.extra), pay.Active
			if want.next != nil {
				after = sorted(want.next...)
			}
			if want.ends {
				state = pay.Ended
			}
			if got.State != state || !want.ends && !slices.Equal(ids(got.Prices), after) || got.Next != nil {
				t.Errorf("after the 1st it stands as %+v, want %q", got, after)
			}
		})
	}
}

// TestAfterAChangeHasBegunAllCanBeChosenAgain: Stripe keeps its note for a month more, and
// refuses an end while it is there.
func TestAfterAChangeHasBegunAllCanBeChosenAgain(t *testing.T) { // PAY-AC10, design E34
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.big)
	s.notes(s.small)
	s.Advance(day(time.February, 1, 12, 0))
	if got, err := s.client.Change(t.Context(), "1", s.subscription, []string{s.small, s.extra}, s.Now()); err != nil || got.Outcome != pay.Done {
		t.Errorf("an extra ends with %+v, %v", got, err)
	}
	if err := s.client.CancelAtEnd(t.Context(), "2", s.subscription); err != nil {
		t.Errorf("the end: %v", err)
	}
	if got := s.stands(t); !got.EndsAt.Equal(day(time.March, 1, 10, 0)) || !slices.Equal(ids(got.Prices), sorted(s.small, s.extra)) {
		t.Errorf("it stands as %+v", got)
	}
}

func TestAMonthThatIsNotPaid(t *testing.T) { // PAY-AC10, design E11 and E33
	t.Parallel()
	s := opened(t).owes(t, stripetest.Refused)
	got := s.stands(t)
	if got.State != pay.Late || got.Open == nil || got.Open.ID != s.invoice || got.Open.State != pay.InvoiceOpen || got.Open.Sum != usd(1000) || got.Open.Page == "" || got.Open.Tries != 1 || got.Open.NextTry.IsZero() || got.Waiting != nil {
		t.Errorf("it stands as %+v with %+v", got, got.Open)
	}
	for range 2 {
		if err := s.client.StopTries(t.Context(), aKey, s.invoice); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.stands(t); got.Open == nil || !got.Open.NextTry.IsZero() {
		t.Errorf("after it was told to stop, Stripe tries again: %+v", got.Open)
	}
	s.Advance(s.Now().AddDate(0, 0, 7))
	if got, err := s.client.PayAgain(t.Context(), "day 7", s.invoice); err != nil || got != (pay.Result{Outcome: pay.Refused}) {
		t.Errorf("our try ends with %+v, %v, want that the bank said no", got, err)
	}
	s.picks(stripetest.Good)
	for n, key := range []string{"day 8", "day 9"} { // the second finds it paid
		if got, err := s.client.PayAgain(t.Context(), key, s.invoice); err != nil || got != (pay.Result{Outcome: pay.Done}) {
			t.Errorf("try %d with another card ends with %+v, %v", n+1, got, err)
		}
	}
	s.taken(t, 1000, 384)
	if got := s.stands(t); got.State != pay.Active || got.Open != nil {
		t.Errorf("paid, it stands as %+v", got)
	}

	asks := opened(t).owes(t, stripetest.Asks)
	if got, err := asks.client.PayAgain(t.Context(), aKey, asks.invoice); err != nil || got.Outcome != pay.ToConfirm || got.Page == "" {
		t.Errorf("where the bank asks it ends with %+v, %v", got, err)
	} else if err := asks.Pays(got.Page, ""); err != nil {
		t.Error(err)
	}
	if got := asks.stands(t); got.State != pay.Active {
		t.Errorf("confirmed, it stands as %+v", got)
	}
}

func TestEndedAtOnceNothingIsOwed(t *testing.T) { // PAY-AC10, design E11 and E18
	t.Parallel()
	for _, one := range []struct {
		name  string
		begin func(t *testing.T, s *shop)
	}{
		{"a month is not paid", func(t *testing.T, s *shop) { s.owes(t, stripetest.Refused) }},
		{"a smaller plan is noted", func(_ *testing.T, s *shop) { s.bought(stripetest.Good, s.big); s.notes(s.small) }},
		{"it was to end on the 1st", func(_ *testing.T, s *shop) {
			s.bought(stripetest.Good, s.big)
			s.Does("POST", "subscriptions/"+s.subscription, "cancel_at_period_end", "true")
		}},
		{"it is ended already, with an open invoice", func(t *testing.T, s *shop) {
			s.owes(t, stripetest.Refused)
			s.Does("DELETE", "subscriptions/"+s.subscription)
		}},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			one.begin(t, s)
			for n, key := range []string{"1", "2"} {
				if err := s.client.EndNow(t.Context(), key, s.subscription); err != nil {
					t.Errorf("time %d: %v", n+1, err)
				}
			}
			if got := s.stands(t); got.State != pay.Ended || got.EndedAt.IsZero() || got.Open != nil {
				t.Errorf("it stands as %+v", got)
			}
			if open := s.all("invoices", "status", "open"); len(open) != 0 {
				t.Errorf("open is still %v", open)
			}
			s.Advance(s.Now().AddDate(0, 2, 0))
			if got, err := s.client.Invoices(t.Context(), s.customer); err != nil || len(got) == 0 || got[0].State == pay.InvoiceOpen {
				t.Errorf("two months later there is %+v, %v", got, err)
			}
		})
	}
}

func TestTheCardPageCanOnlyChangeTheCard(t *testing.T) { // PAY-R16, design §6
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	for range 3 {
		at, err := s.client.CardPage(t.Context(), s.customer, "https://forms.example/back")
		if err != nil || at == "" {
			t.Fatalf("it is at %q, %v", at, err)
		}
		s.Picks(at, stripetest.Disputed)
	}
	if got := s.stands(t).Card; got.Last4 != "0259" {
		t.Errorf("the plan is paid with %+v, want the card that was chosen there", got)
	}
	settings := s.all("billing_portal/configurations")
	if len(settings) != 1 {
		t.Errorf("there are %d settings of that page, want one for all", len(settings))
	}
	for _, one := range settings {
		for name, is := range one["features"].(map[string]any) {
			if on := is.(map[string]any)["enabled"] == true; on != (name == "payment_method_update") && name != "invoice_history" {
				t.Errorf("on that page %s is %v", name, on)
			}
		}
	}
}

func TestTheInvoicesAreListed(t *testing.T) { // PAY-R16
	t.Parallel()
	s := opened(t).owes(t, stripetest.Refused)
	got, err := s.client.Invoices(t.Context(), s.customer)
	if err != nil || len(got) != 2 {
		t.Fatalf("there are %+v, %v, want two", got, err)
	}
	for n, want := range []struct {
		sum   int64
		state pay.InvoiceState
		at    time.Time
	}{{1000, pay.InvoiceOpen, day(time.February, 1, 10, 0)}, {384, pay.InvoicePaid, day(time.January, 20, 12, 0)}} {
		if one := got[n]; one.Sum != usd(want.sum) || one.State != want.state || !one.At.Equal(want.at) || one.ID == "" || one.Number == "" || one.Page == "" || one.PDF == "" {
			t.Errorf("number %d is %+v, want %+v", n+1, one, want)
		}
	}
	other, _ := s.Bought("org-2", stripetest.Good, s.small)
	if got, err := s.client.Invoices(t.Context(), other); err != nil || len(got) != 1 {
		t.Errorf("another customer has %+v, %v, want its own alone", got, err)
	}
}

// TestAnInvoiceSaysHowMuchCameBack: by us, by whoever works at Stripe, in part, and on whichever
// of the payments. One that was never paid back says nothing of it.
func TestAnInvoiceSaysHowMuchCameBack(t *testing.T) { // PAY-AC23, PAY-R11
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	for _, on := range []time.Time{day(time.February, 1, 12, 0), day(time.March, 1, 12, 0), day(time.April, 1, 12, 0)} {
		s.Advance(on)
	}
	back := func() (all []int64) {
		t.Helper()
		got, err := s.client.Invoices(t.Context(), s.customer)
		if err != nil || len(got) != 4 {
			t.Fatalf("there are %+v, %v, want four", got, err)
		}
		for _, one := range got {
			if one.PaidBack.Currency != one.Sum.Currency || one.State != pay.InvoicePaid {
				t.Errorf("it is %+v, want paid, and in the same currency", one)
			}
			all = append(all, one.PaidBack.Amount)
		}
		return all
	}
	if got := back(); !slices.Equal(got, []int64{0, 0, 0, 0}) {
		t.Errorf("with nothing paid back it says %v", got)
	}
	of := func(n int) string {
		got, err := s.client.Invoices(t.Context(), s.customer)
		if err != nil || len(got) <= n {
			t.Fatalf("there are %+v, %v", got, err)
		}
		return got[n].ID
	}
	if _, err := s.client.PayBack(t.Context(), aKey, of(1)); err != nil {
		t.Fatal(err)
	}
	paid := s.all("invoice_payments", "invoice", of(2))[0]["payment"].(map[string]any)["payment_intent"].(string)
	s.Does("POST", "refunds", "payment_intent", paid, "amount", "250")
	if got := back(); !slices.Equal(got, []int64{0, 1000, 250, 0}) {
		t.Errorf("one month paid back whole and one in part, it says %v, want [0 1000 250 0]", got)
	}
	s.Does("POST", "refunds", "payment_intent", paid, "amount", "50")
	if got := back(); !slices.Equal(got, []int64{0, 1000, 300, 0}) {
		t.Errorf("a second part later, it says %v, want [0 1000 300 0]", got)
	}
}

// TestTheReceiptsGoElsewhere: of the same customer, who has the same card and invoices, and is
// found again by the organization.
func TestTheReceiptsGoElsewhere(t *testing.T) { // PAY-R11, design E17
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.Does("POST", "customers/"+s.customer, "email", "first@example.com")
	other, _ := s.Bought("org-2", stripetest.Good, s.small)
	theirs, err := s.client.Receipts(t.Context(), other)
	if err != nil {
		t.Fatal(err)
	}
	had := s.stands(t)
	goes := func(want string) {
		t.Helper()
		if got, err := s.client.Receipts(t.Context(), s.customer); err != nil || got != want {
			t.Errorf("the receipts go to %q, %v, want %q", got, err, want)
		}
	}
	goes("first@example.com")
	for range 2 {
		if err := s.client.SendReceipts(t.Context(), s.customer, "second@example.com"); err != nil {
			t.Fatal(err)
		}
		goes("second@example.com")
	}
	if got := s.stands(t); got.Card != had.Card || got.State != had.State || !slices.Equal(ids(got.Prices), ids(had.Prices)) {
		t.Errorf("then it stands as %+v, and before as %+v", got, had)
	}
	s.Advance(s.Now().Add(2 * time.Minute)) // Stripe's search is a minute behind
	if id, err := s.client.Customer(t.Context(), aKey, "org-1", "third@example.com"); err != nil || id != s.customer {
		t.Errorf("the organization is the customer %q, %v, want %q", id, err, s.customer)
	}
	goes("second@example.com")
	if got, err := s.client.Receipts(t.Context(), other); err != nil || got != theirs {
		t.Errorf("those of another one go to %q, %v, want %q", got, err, theirs)
	}
	s.Forgets(other)
	if _, err := s.client.Receipts(t.Context(), other); !errors.Is(err, pay.ErrMissing) {
		t.Errorf("of a customer that Stripe doesn't have it ends with %v, want that it is missing", err)
	}
}

// TestTheReceiptsOfNobody: a customer that was deleted has no address, though Stripe answers with one
// that is there; and what is no id, or no address, isn't asked.
func TestTheReceiptsOfNobody(t *testing.T) { // PAY-R11, PAY-R16, design E17
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	asked := len(s.Asked())
	for _, id := range []string{"", "cus_1/../cus_2", "cus_1?expand=x", "cus 1"} {
		if got, err := s.client.Receipts(t.Context(), id); err == nil || got != "" {
			t.Errorf("the receipts of %q go to %q, %v, want an error", id, got, err)
		}
		if err := s.client.SendReceipts(t.Context(), id, "second@example.com"); err == nil {
			t.Errorf("the receipts of %q can be sent elsewhere", id)
		}
	}
	if err := s.client.SendReceipts(t.Context(), s.customer, ""); err == nil {
		t.Error("the receipts can be sent to no address")
	}
	if n := len(s.Asked()) - asked; n != 0 {
		t.Errorf("Stripe is asked %d times, want none", n)
	}
	s.Deletes(s.customer)
	if got, err := s.client.Receipts(t.Context(), s.customer); !errors.Is(err, pay.ErrMissing) || got != "" {
		t.Errorf("the receipts of a customer that was deleted go to %q, %v, want that it is missing", got, err)
	}
}

func TestWhatWasPaidBackOrDisputedIsKnown(t *testing.T) { // PAY-AC10, design §3, E28 and E32
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.Advance(day(time.January, 22, 12, 0))
	if got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, day(time.January, 22, 11, 0)); err != nil || got.Outcome != pay.Done {
		t.Fatalf("the bigger plan ends with %+v, %v", got, err)
	}
	last := s.stands(t).Payments
	if len(last) != 2 || !last[0].Change || last[1].Change || last[0].Sum != usd(643) || !slices.Equal(ids(last[0].Prices), []string{s.big}) || !slices.Equal(ids(last[1].Prices), []string{s.small}) {
		t.Fatalf("paid was %+v, want the bigger plan and before it the small one", last)
	}
	for _, key := range []string{"1", "2"} { // twice gives it back once
		if got, err := s.client.PayBack(t.Context(), key, last[0].Invoice); err != nil || got != usd(643) {
			t.Errorf("paying back says %+v, %v, want all of the 643", got, err)
		}
	}
	got := s.stands(t)
	if got.State != pay.Active || got.Payments[0].PaidBack != usd(643) || got.Payments[1].PaidBack.Amount != 0 {
		t.Errorf("paid back, it stands as %+v", got)
	}

	part := opened(t)
	part.bought(stripetest.Good, part.small)
	invoice := part.stands(t).Payments[0].Invoice
	paid := part.all("invoice_payments", "invoice", invoice)[0]["payment"].(map[string]any)["payment_intent"].(string)
	part.Does("POST", "refunds", "payment_intent", paid, "amount", "100")
	if got := part.stands(t).Payments[0]; got.PaidBack != usd(100) || got.Sum != usd(384) {
		t.Errorf("paid back in part it is %+v", got)
	}
	if got, err := part.client.PayBack(t.Context(), aKey, invoice); err != nil || got != usd(384) { // the rest
		t.Errorf("paying back the rest says %+v, %v, want 384 in all", got, err)
	}
	if got := part.stands(t).Payments[0]; got.PaidBack != usd(384) {
		t.Errorf("then all of it, it is %+v", got)
	}

	disputed := opened(t)
	disputed.bought(stripetest.Disputed, disputed.small)
	if got := disputed.stands(t); got.State != pay.Active || len(got.Payments) != 1 || !got.Payments[0].Disputed || got.Payments[0].Sum != usd(384) {
		t.Errorf("disputed, it stands as %+v", got)
	}
}

// TestEveryRefusalOfTheBankIsARefusal, whatever its reason, also one that Stripe has a new word
// for. The words are those of stripetest/testdata/cards.json.
func TestEveryRefusalOfTheBankIsARefusal(t *testing.T) { // PAY-AC10, design E8, review I3
	t.Parallel()
	for name, card := range map[string]stripetest.Card{"declined": stripetest.Refused, "too little money": stripetest.Poor, "expired": stripetest.Expired, "failed on its way": stripetest.Broken, "a wrong code": stripetest.WrongCVC, "a word we don't know": stripetest.Strange} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			s.picks(card)
			owes := opened(t).owes(t, card)
			for _, one := range []struct {
				name string
				s    *shop
				do   func() (pay.Result, error)
			}{
				{"a change", s, func() (pay.Result, error) {
					return s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at)
				}},
				{"an open invoice", owes, func() (pay.Result, error) { return owes.client.PayAgain(t.Context(), aKey, owes.invoice) }},
			} {
				before := one.s.has()
				for n := range 2 {
					if got, err := one.do(); err != nil || got != (pay.Result{Outcome: pay.Refused}) {
						t.Errorf("%s, time %d, ends with %+v, %v, want that the bank said no", one.name, n+1, got, err)
					}
				}
				if after := one.s.has(); after != before {
					t.Errorf("%s: Stripe has\n%s\nwant what it had:\n%s", one.name, after, before)
				}
			}
		})
	}
	t.Run("402 that isn't of the card", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			return answers(402, "application/json", refusal("invalid_request_error", "")), nil, r.Method == http.MethodPost
		})
		if got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at); err == nil || got != (pay.Result{}) {
			t.Errorf("it ends with %+v, %v, want an error", got, err)
		}
	})
}

// TestOnlyWhatIsPaidCanBeChanged: "done" for a subscription that has ended would give an
// organization a plan that nobody pays.
func TestOnlyWhatIsPaidCanBeChanged(t *testing.T) { // PAY-AC10, design E30, review I4
	t.Parallel()
	for _, one := range []struct {
		name string
		is   func(t *testing.T, s *shop)
	}{
		{"it has ended", func(_ *testing.T, s *shop) {
			s.bought(stripetest.Good, s.small)
			s.Does("DELETE", "subscriptions/"+s.subscription)
		}},
		{"a month is not paid", func(t *testing.T, s *shop) { s.owes(t, stripetest.Refused); s.picks(stripetest.Good) }},
		{"it has not begun", said("incomplete")},
		{"it never began", said("incomplete_expired")},
		{"a word we don't know", said("hibernating")},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			one.is(t, s)
			before := s.has()
			for what, prices := range map[string][]string{"the prices it has": {s.small}, "a bigger plan": {s.big}, "an extra": {s.small, s.extra}} {
				got, err := s.client.Change(t.Context(), what, s.subscription, prices, s.Now())
				if !errors.Is(err, pay.ErrNotActive) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
					t.Errorf("%s: it ends with %+v, %v, want that it can't be changed", what, got, err)
				}
			}
			if after := s.has(); after != before {
				t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
			}
			for _, r := range s.between.requests() {
				if r.Method != http.MethodGet {
					t.Errorf("%s %s was asked", r.Method, r.URL.Path)
				}
			}
		})
	}
}

// said is a subscription of which Stripe says this word.
func said(word string) func(t *testing.T, s *shop) {
	return func(t *testing.T, s *shop) {
		s.bought(stripetest.Good, s.small)
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			a, err := s.between.to.RoundTrip(r)
			if err == nil {
				a = with(t, a, `"status":"active"`, `"status":"`+word+`"`)
			}
			return a, err, true
		})
	}
}

// TestAChangeThatNoLongerFitsIsLookedAtAgain: the page it was chosen on is out of date.
func TestAChangeThatNoLongerFitsIsLookedAtAgain(t *testing.T) { // PAY-AC10, design E27, review M7
	t.Parallel()
	for _, one := range []struct {
		name string
		then func(s *shop) // after the page was shown, for the middle plan
	}{
		{"an extra was bought since", func(s *shop) {
			s.Does("POST", "subscriptions/"+s.subscription, "items[0][price]", s.extra, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
		}},
		{"a bigger plan was bought since", func(s *shop) {
			row := s.Does("GET", "subscriptions/"+s.subscription)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)
			s.Does("POST", "subscriptions/"+s.subscription, "items[0][id]", row["id"].(string), "items[0][price]", s.big, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
		}},
		{"a new month has begun since", func(s *shop) { s.Advance(day(time.February, 1, 12, 0)) }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			_, s.middle = s.Sells("Middle (made up)", 2000, map[string]string{"formward": "plan", "place": "3"})
			said, err := s.client.Preview(t.Context(), s.subscription, []string{s.middle})
			if err != nil {
				t.Fatal(err)
			}
			s.Advance(s.Now().Add(time.Hour))
			one.then(s)
			before := s.has()
			got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.middle}, said.At)
			if !errors.Is(err, pay.ErrChanged) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
				t.Errorf("it ends with %+v, %v, want that things have changed", got, err)
			}
			if after := s.has(); after != before {
				t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
			}
		})
	}
}

// clock gives the client a clock of its own, beside Stripe's.
func (s *shop) clock(t *testing.T, now time.Time) {
	t.Helper()
	s.client = asking(t, stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: given, Direct: s.between, Now: func() time.Time { return now }})
}

// TestNoChangeIsCountedFromAMomentAhead: with a moment shortly before the 1st the days left
// would cost nearly nothing, and the bigger plan holds at once.
func TestNoChangeIsCountedFromAMomentAhead(t *testing.T) { // PAY-AC13, PAY-AC10, design E27
	t.Parallel()
	turns := day(time.February, 1, 10, 0)
	noon := day(time.January, 22, 12, 0)
	for _, one := range []struct {
		name        string
		stripe, our time.Time // what the clocks say
		at          time.Time
	}{
		{"a minute and a second ahead", noon, noon, noon.Add(time.Minute + time.Second)},
		{"a nanosecond more than a minute ahead", noon, noon, noon.Add(time.Minute + 1)},
		{"a day ahead", noon, noon, noon.Add(24 * time.Hour)},
		{"a second before the 1st", noon, noon, turns.Add(-time.Second)},
		{"at the turn", noon, noon, turns},
		{"in the next month", noon, noon, turns.Add(24 * time.Hour)},
		{"years ahead", noon, noon, noon.AddDate(100, 0, 0)},
		{"ahead of us, and not of Stripe", noon, noon.Add(-time.Hour), noon},
		{"at the turn, half a minute before it", turns.Add(-30 * time.Second), turns.Add(-30 * time.Second), turns},
		{"at the turn, which our clock is at and Stripe's isn't", turns.Add(-time.Second), turns, turns},
		{"after the turn, which our clock is past and Stripe's isn't", turns.Add(-time.Second), turns.Add(5 * time.Minute), turns.Add(2 * time.Minute)},
		// As it was before.
		{"the zero moment", noon, noon, time.Time{}},
		{"more than an hour ago", noon, noon, noon.Add(-61 * time.Minute)},
		{"a year ago", noon, noon, noon.AddDate(-1, 0, 0)},
	} {
		for what, to := range map[string]func(s *shop) []string{
			"a bigger plan":            func(s *shop) []string { return []string{s.big, s.extra} },
			"what is there, as it was": func(s *shop) []string { return []string{s.small, s.extra} }, // it would take back what is noted
		} {
			t.Run(one.name+", for "+what, func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				s.bought(stripetest.Good, s.small, s.extra)
				s.Advance(one.stripe)
				s.notes(s.small)
				s.clock(t, one.our)
				before := s.has()
				s.between.from(nil)
				got, err := s.client.Change(t.Context(), aKey, s.subscription, to(s), one.at)
				if !errors.Is(err, pay.ErrChanged) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
					t.Errorf("it ends with %+v, %v, want that things have changed", got, err)
				}
				for _, r := range s.between.requests() {
					if r.Method != http.MethodGet {
						t.Errorf("it asks %s %s", r.Method, r.URL.Path)
					}
				}
				if after := s.has(); after != before {
					t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
				}
			})
		}
	}
}

// TestAMomentThatIsHardlyAheadIsNow: the page took it from a clock that isn't quite ours.
func TestAMomentThatIsHardlyAheadIsNow(t *testing.T) { // PAY-AC13, design E27
	t.Parallel()
	for _, ahead := range []time.Duration{0, time.Nanosecond, time.Second, time.Minute} {
		t.Run(ahead.String(), func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			s.Advance(day(time.January, 22, 11, 0))
			change := func() (pay.Result, error) {
				return s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, day(time.January, 22, 11, 0).Add(ahead))
			}
			s.picks(stripetest.Refused)
			for range 2 { // the second is counted from another moment
				if got, err := change(); err != nil || got != (pay.Result{Outcome: pay.Refused}) {
					t.Fatalf("with a card that is refused it ends with %+v, %v", got, err)
				}
				s.Advance(s.Now().Add(time.Second))
			}
			s.picks(stripetest.Good)
			now := s.Now()
			if got, err := s.client.Change(t.Context(), "with another card", s.subscription, []string{s.big}, now.Add(ahead)); err != nil || got != (pay.Result{Outcome: pay.Done}) {
				t.Fatalf("it ends with %+v, %v", got, err)
			}
			s.taken(t, 643, 384) // as days.json and month.json have it from 11:00 on
			if last := s.countedFrom(t); last[len(last)-1] != now.Unix() {
				t.Errorf("it is counted from %d, want now, %d", last[len(last)-1], now.Unix())
			}
			s.Advance(now.Add(2 * time.Second))
			if got, err := s.client.Change(t.Context(), "with another card", s.subscription, []string{s.big}, now.Add(ahead)); err != nil || got != (pay.Result{Outcome: pay.Done}) {
				t.Errorf("sent again it ends with %+v, %v", got, err)
			}
			s.taken(t, 643, 384)
		})
	}

	// The turn itself belongs to the month that begins with it.
	t.Run("at the turn, once Stripe is there", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		s.Advance(day(time.February, 1, 10, 0))
		if got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.Now()); err != nil || got != (pay.Result{Outcome: pay.Done}) {
			t.Errorf("it ends with %+v, %v", got, err)
		}
	})
}

// TestAMomentThatIsHardlyAheadHidesNothing: a bigger plan is chosen seconds after the first
// change, whose moment is still ahead then, and the first comes once more.
func TestAMomentThatIsHardlyAheadHidesNothing(t *testing.T) { // PAY-AC10, design E34
	t.Parallel()
	for _, again := range []time.Duration{20 * time.Second, 70 * time.Second, 2 * time.Hour} {
		t.Run("sent again after "+again.String(), func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			_, s.middle = s.Sells("Middle (made up)", 2000, map[string]string{"formward": "plan", "place": "3"})
			s.Advance(day(time.January, 22, 11, 0))
			began := s.Now()
			first := func() (pay.Result, error) {
				return s.client.Change(t.Context(), aKey, s.subscription, []string{s.middle}, began.Add(time.Minute))
			}
			if got, err := first(); err != nil || got.Outcome != pay.Done {
				t.Fatalf("it ends with %+v, %v", got, err)
			}
			s.Advance(began.Add(10 * time.Second))
			if got, err := s.client.Change(t.Context(), "the next choice", s.subscription, []string{s.big}, s.Now()); err != nil || got.Outcome != pay.Done {
				t.Fatalf("the next one ends with %+v, %v", got, err)
			}
			s.Advance(began.Add(again))
			before := s.has()
			if got, err := first(); err != nil || got != (pay.Result{Outcome: pay.Done}) {
				t.Errorf("sent again it ends with %+v, %v, want that it was done", got, err)
			}
			if after := s.has(); after != before {
				t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
			}
		})
	}
}

// countedFrom is each moment that a change was to be counted from, as Stripe was asked.
func (s *shop) countedFrom(t *testing.T) (out []int64) {
	t.Helper()
	for _, one := range s.Asked() {
		if one.Method == http.MethodPost && one.Path == "/v1/subscriptions/"+s.subscription && one.Form.Has("items[0][price]") {
			at, err := strconv.ParseInt(one.Form.Get("proration_date"), 10, 64)
			if err != nil {
				t.Errorf("a change is counted from %q", one.Form.Get("proration_date"))
			}
			out = append(out, at)
		}
	}
	return out
}

// TestStripeIsNeverAskedToCountFromLaterThanNow, whatever moment a change comes with, also
// where the bank asks and it is sent a second time in another way.
func TestStripeIsNeverAskedToCountFromLaterThanNow(t *testing.T) { // PAY-AC13, design E27 and E33
	t.Parallel()
	seed := rand.Uint64()
	picks := rand.New(rand.NewPCG(seed, 0))
	now := day(time.January, 25, 12, 0)
	moments := []time.Duration{0, 1, time.Second - 1, time.Second, 59 * time.Second, time.Minute, time.Minute + 1, 2 * time.Minute, -time.Second, -time.Hour, 166 * time.Hour}
	for range 40 {
		moments = append(moments, time.Duration(picks.Int64N(int64(4*time.Minute)))-2*time.Minute)
	}
	asked := map[stripetest.Card]int{}
	for _, card := range []stripetest.Card{stripetest.Good, stripetest.Asks} {
		for _, off := range moments {
			s := opened(t)
			s.bought(card, s.small)
			s.Advance(now)
			_, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, now.Add(off))
			if err != nil && !errors.Is(err, pay.ErrChanged) {
				t.Errorf("%v from now, with the card %s, it ends with %v (seed %d)", off, card, err, seed)
			}
			for _, at := range s.countedFrom(t) {
				asked[card]++
				if at > now.Unix() {
					t.Errorf("%v from now, with the card %s, it is counted from %d seconds after now (seed %d)", off, card, at-now.Unix(), seed)
				}
			}
		}
	}
	if asked[stripetest.Good] < 5 || asked[stripetest.Asks] < 10 {
		t.Errorf("Stripe was asked %v times, so this saw nothing", asked)
	}
}

func TestAClosedInvoiceIsNothingToPay(t *testing.T) { // PAY-AC10, design E11, review M7
	t.Parallel()
	s := opened(t).owes(t, stripetest.Refused)
	s.picks(stripetest.Good)
	if err := s.client.EndNow(t.Context(), aKey, s.subscription); err != nil {
		t.Fatal(err)
	}
	if got, err := s.client.PayAgain(t.Context(), aKey, s.invoice); !errors.Is(err, pay.ErrNothingToPay) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
		t.Errorf("it ends with %+v, %v, want that there is nothing to pay", got, err)
	}
	s.taken(t, 384)
}

// TestPayingBackSaysWhatCameBack. Of a disputed payment the bank decides: nothing is given back
// while that is open or once it is lost, and all once it is won.
func TestPayingBackSaysWhatCameBack(t *testing.T) { // PAY-AC10, design §3 and E32, review M4
	t.Parallel()
	for _, one := range []struct {
		name string
		card stripetest.Card
		bank string // what became of its dispute
		back int64
	}{{"all of it", stripetest.Good, "", 384}, {"all of it, on its way for days", stripetest.Slow, "", 384}, {"disputed", stripetest.Disputed, "", 0},
		{"a dispute that is looked at", stripetest.Disputed, "under_review", 0}, {"a dispute that was lost", stripetest.Disputed, "lost", 0},
		{"a dispute that was won", stripetest.Disputed, "won", 384}, {"a warning that was closed", stripetest.Disputed, "warning_closed", 384}} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(one.card, s.small)
			if one.bank != "" {
				s.Decides(s.customer, one.bank)
			}
			invoice := s.stands(t).Payments[0].Invoice
			for _, key := range []string{"1", "1", "2"} { // and once more, a day later
				if got, err := s.client.PayBack(t.Context(), key, invoice); err != nil || got != usd(one.back) {
					t.Errorf("it says %+v, %v, want %d", got, err, one.back)
				}
				s.Advance(s.Now().Add(13 * time.Hour))
			}
			back, open := one.back, one.card == stripetest.Disputed && one.back == 0
			if one.bank == "lost" { // the bank gave all of it back
				back, open = 384, false
			}
			if got := s.stands(t).Payments[0]; got.PaidBack != usd(back) || got.Disputed != open {
				t.Errorf("then the payment is %+v", got)
			}
		})
	}
	for _, word := range []string{"failed", "canceled", "hibernating", ""} {
		t.Run("Stripe says "+word, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			invoice := s.stands(t).Payments[0].Invoice
			s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
				if r.Method != http.MethodPost {
					return nil, nil, false
				}
				a, err := s.between.to.RoundTrip(r)
				if err == nil {
					a = with(t, a, `"status":"succeeded"`, `"status":"`+word+`"`)
				}
				return a, err, true
			})
			if got, err := s.client.PayBack(t.Context(), aKey, invoice); err == nil || got != (pay.Money{}) {
				t.Errorf("it says %+v, %v, want an error", got, err)
			}
		})
	}
}

// TestAnOldPaymentThatIsDisputedIsSeen, however many were made since, and a look at an old
// customer costs no more than at a new one.
func TestAnOldPaymentThatIsDisputedIsSeen(t *testing.T) { // PAY-AC10, design §3 and E32, review I7
	t.Parallel()
	for _, months := range []int{1, 40, 130} { // Stripe lists a hundred at a time
		for _, what := range []string{"disputed", "paid back", "neither"} {
			t.Run(fmt.Sprint(what, ", ", months, " months ago"), func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				card := stripetest.Good
				if what == "disputed" {
					card = stripetest.Disputed
				}
				s.bought(card, s.small)
				first := s.all("invoices")[0]["id"]
				s.picks(stripetest.Good)
				s.Advance(s.Now().AddDate(0, months, 0))
				if what == "paid back" {
					paid := s.all("invoice_payments", "invoice", first.(string))[0]["payment"].(map[string]any)["payment_intent"].(string)
					s.Does("POST", "refunds", "payment_intent", paid)
				}
				s.between.from(nil)
				got := s.stands(t).Payments
				if n := len(s.between.requests()); what == "neither" && n > 6 && months <= 100 {
					t.Errorf("it took %d requests, want 6 at most", n)
				}
				if len(got) == 0 || got[0].Sum != usd(1000) || !slices.IsSortedFunc(got, func(a, b pay.Payment) int { return b.At.Compare(a.At) }) {
					t.Fatalf("the payments are %+v, want the newest first", got)
				}
				seen := 0
				for _, one := range got {
					if one.Invoice == first {
						seen++
						if one.Sum != usd(384) || one.Disputed != (what == "disputed") || (one.PaidBack == usd(384)) != (what == "paid back") || !slices.Equal(ids(one.Prices), []string{s.small}) || !one.At.Equal(day(time.January, 20, 12, 0)) {
							t.Errorf("the first payment is %+v", one)
						}
					} else if one.Disputed || one.PaidBack.Amount != 0 {
						t.Errorf("another payment is %+v", one)
					}
				}
				if seen > 1 || seen == 0 && what != "neither" {
					t.Errorf("among %d payments the first one is there %d times", len(got), seen)
				}
			})
		}
	}
	t.Run("of a subscription that the customer had before", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.bought(stripetest.Disputed, s.small)
		s.Does("DELETE", "subscriptions/"+s.subscription)
		s.Advance(s.Now().Add(time.Hour))
		p := s.opens(t, s.big)
		if err := s.Pays(p.URL, stripetest.Good); err != nil {
			t.Fatal(err)
		}
		s.subscription = s.Does("GET", "checkout/sessions/"+p.ID)["subscription"].(string)
		if got := s.stands(t).Payments; len(got) != 1 || got[0].Disputed || !slices.Equal(ids(got[0].Prices), []string{s.big}) {
			t.Errorf("the new one was paid with %+v, want its own payment alone", got)
		}
	})
}

// TestADisputeThatWasWonIsNoLostMoney, nor is a warning that was closed: the money is there. Of any
// other dispute it is not, or not known yet. The charge says "disputed" in each case.
func TestADisputeThatWasWonIsNoLostMoney(t *testing.T) { // PAY-AC10, design §3 and E32, third review M3
	t.Parallel()
	for status, lost := range map[string]bool{"won": false, "warning_closed": false, "lost": true, "needs_response": true, "under_review": true} {
		open, back := lost, usd(0)
		if status == "lost" { // for good, as if all of it was paid back (PAY-D10)
			open, back = false, usd(384)
		}
		for _, months := range []int{0, 40} { // among the last payments, and before them
			t.Run(fmt.Sprintf("%s, %d months ago", status, months), func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				s.bought(stripetest.Disputed, s.small)
				first := s.all("invoices")[0]["id"]
				s.Decides(s.customer, status)
				s.picks(stripetest.Good)
				s.Advance(s.Now().AddDate(0, months, 1))
				seen := 0
				for _, one := range s.stands(t).Payments {
					if one.Invoice != first {
						if one.Disputed {
							t.Errorf("another payment is %+v", one)
						}
						continue
					}
					seen++
					if one.Disputed != open || one.PaidBack != back || one.Sum != usd(384) {
						t.Errorf("with a dispute that is %s the payment is %+v, want its money lost %v", status, one, lost)
					}
				}
				if seen > 1 || seen == 0 && (months == 0 || lost) {
					t.Errorf("the payment is there %d times", seen)
				}
			})
		}
	}
}

// TestAPriceSaysWhetherItIsOneSumAMonth. What Stripe answers for each is prices.json.
func TestAPriceSaysWhetherItIsOneSumAMonth(t *testing.T) { // PAY-R16, design §2, review M5
	t.Parallel()
	s := opened(t)
	product := s.Does("GET", "prices/"+s.small)["product"].(string)
	want := map[string]bool{s.small: true}
	for _, one := range []struct {
		monthly bool
		form    []string
	}{
		{true, []string{"unit_amount", "700", "recurring[interval]", "month"}},
		{true, []string{"unit_amount_decimal", "700", "recurring[interval]", "month"}},
		{false, []string{"unit_amount_decimal", "700.5", "recurring[interval]", "month"}},
		{false, []string{"unit_amount_decimal", "0.5", "recurring[interval]", "month"}},
		{false, []string{"billing_scheme", "tiered", "tiers_mode", "graduated", "tiers[0][up_to]", "10", "tiers[0][unit_amount]", "100", "tiers[1][up_to]", "inf", "tiers[1][unit_amount]", "50", "recurring[interval]", "month"}},
		{false, []string{"unit_amount", "700", "transform_quantity[divide_by]", "10", "transform_quantity[round]", "up", "recurring[interval]", "month"}},
		{false, []string{"unit_amount", "700", "recurring[interval]", "month", "recurring[usage_type]", "metered", "recurring[meter]", "a meter"}},
		{false, []string{"unit_amount", "700", "recurring[interval]", "year"}},
		{false, []string{"unit_amount", "700", "recurring[interval]", "month", "recurring[interval_count]", "3"}},
		{false, []string{"unit_amount", "700"}},
	} {
		id := s.Does("POST", "prices", append([]string{"product", product, "currency", "usd"}, one.form...)...)["id"].(string)
		want[id] = one.monthly
	}
	got, err := s.client.Catalogue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, one := range got {
		for _, p := range one.Prices {
			if one.ID != product {
				continue
			}
			seen++
			if p.Monthly != want[p.ID] {
				t.Errorf("%+v says that it is one sum a month: %v, want %v", p, p.Monthly, want[p.ID])
			}
		}
	}
	if seen != len(want) {
		t.Errorf("%d prices are there, want %d", seen, len(want))
	}
	s.bought(stripetest.Good, s.small)
	if is := s.stands(t); !is.Prices[0].Monthly || !is.Payments[0].Prices[0].Monthly {
		t.Errorf("what was bought is %+v, paid with %+v", is.Prices, is.Payments)
	}
}

// TestASumNearTheSmallestMayComeLater: where Stripe's limit is depends on a bank account that
// we don't see, so the page says so below twice the sum of the table.
func TestASumNearTheSmallestMayComeLater(t *testing.T) { // design E27, review M1
	t.Parallel()
	for _, one := range []struct {
		currency string
		sum      int64
		maybe    bool
		limit    int64 // the real one of the account
		taken    int64
	}{
		{"usd", 99, true, 50, 99}, {"usd", 100, false, 50, 100}, {"usd", 60, true, 70, 0}, {"usd", 40, true, 30, 40}, {"usd", 1, true, 50, 0},
		{"gbp", 59, true, 30, 59}, {"gbp", 60, false, 30, 60}, {"huf", 34999, true, 17500, 34999}, {"huf", 35000, false, 17500, 35000},
	} {
		t.Run(fmt.Sprint(one.sum, " ", one.currency, ", taken from ", one.limit), func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.Takes(one.limit)
			s.Advance(day(time.February, 1, 10, 0)) // the whole month is still to come
			price := func(what string, sum int64) string {
				product := s.Does("POST", "products", "name", what+" (made up)", "tax_code", stripetest.Taxed, "metadata[formward]", what)["id"].(string)
				return s.Does("POST", "prices", "product", product, "currency", one.currency, "unit_amount", fmt.Sprint(sum), "recurring[interval]", "month", "tax_behavior", "inclusive")["id"].(string)
			}
			plan, extra := price("plan", 90000), price("extra", one.sum)
			s.bought(stripetest.Good, plan)
			in := func(sum int64) pay.Money { return pay.Money{Amount: sum, Currency: one.currency} }
			got, err := s.client.Preview(t.Context(), s.subscription, []string{plan, extra})
			if err != nil || got != (pay.Preview{Today: in(one.sum), MaybeLater: one.maybe, Monthly: in(90000 + one.sum), At: s.Now()}) {
				t.Errorf("the page says %+v, %v, want %d and maybe later: %v", got, err, one.sum, one.maybe)
			}
			if got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{plan, extra}, s.Now()); err != nil || got.Outcome != pay.Done {
				t.Errorf("it ends with %+v, %v", got, err)
			}
			s.taken(t, one.taken, 90000)
		})
	}
}

// TestACustomerThatNeverWasHasNothingThere: a customer that is kept from another account isn't
// "Stripe is away". One that was deleted has nothing, and that is no error.
func TestACustomerThatNeverWasHasNothingThere(t *testing.T) { // PAY-AC30, PAY-R16, review I5
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	deleted, _ := s.Bought("org-2", stripetest.Good, s.big)
	s.Deletes(deleted)
	for what, one := range map[string]func(customer string) (int, error){
		"subscriptions": func(customer string) (int, error) {
			got, next, err := s.client.Subscriptions(t.Context(), customer, "")
			if next != "" {
				t.Errorf("after %q there is more", customer)
			}
			return len(got), err
		},
		"invoices": func(customer string) (int, error) {
			got, err := s.client.Invoices(t.Context(), customer)
			return len(got), err
		},
	} {
		if n, err := one("cus_never_was"); !errors.Is(err, pay.ErrMissing) || errors.Is(err, pay.ErrAway) || n != 0 {
			t.Errorf("the %s of a customer that never was are %d, %v, want that there is no such thing", what, n, err)
		}
		if n, err := one(deleted); err != nil || n != 0 {
			t.Errorf("the %s of a customer that was deleted are %d, %v, want none", what, n, err)
		}
	}
	// What is missing beside the customer is no word about them.
	if _, _, err := s.client.Subscriptions(t.Context(), "", "sub_never_was"); !errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing) {
		t.Errorf("the list after one that never was ends with %v, want that Stripe is away", err)
	}
}

// TestOnlyWhatNamesNoOrganizationIsUnnamed: of one customer, the other side of what a list of theirs
// has. For no customer nobody is asked, one that isn't there has none, and the whole list has them
// for whoever says that they are wanted.
func TestOnlyWhatNamesNoOrganizationIsUnnamed(t *testing.T) { // PAY-R2
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	named := s.subscription
	foreign, byHand := s.Bought("", stripetest.Good, s.big)
	for customer, want := range map[string][]string{foreign: {byHand}, "": nil, "cus_never_was": nil} {
		got, err := s.client.Unnamed(t.Context(), customer)
		var ids []string
		for _, one := range got {
			ids = append(ids, one.ID)
		}
		if err != nil || !slices.Equal(ids, want) || slices.Contains(ids, named) {
			t.Errorf("the unnamed ones of %q are %v, %v, want %v", customer, ids, err, want)
		}
	}
	var nameless []pay.Subscription
	all, err := s.subscriptions(pay.WithNameless(t.Context(), &nameless), "")
	if err != nil || len(all) != 1 || all[0].ID != named || len(nameless) != 1 || nameless[0].ID != byHand {
		t.Errorf("the whole list has %+v and beside it %+v, %v, want the one that names somebody and the other", all, nameless, err)
	}
}

// TestASubscriptionSaysWhenItBegan: Stripe's own start of it, by itself and in the list, and not
// that of a month or a change.
func TestASubscriptionSaysWhenItBegan(t *testing.T) { // PAY-AC32, design E6, review M3
	t.Parallel()
	s := opened(t)
	began := s.Now()
	s.bought(stripetest.Good, s.small)
	for _, later := range []time.Duration{0, 24 * time.Hour, 70 * 24 * time.Hour} {
		s.Advance(began.Add(later))
		if later == 24*time.Hour {
			if _, err := s.client.Change(t.Context(), "1", s.subscription, []string{s.big}, s.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if got := s.stands(t).Began; !got.Equal(began) {
			t.Errorf("after %v it began at %v, want %v", later, got, began)
		}
		if all, err := s.subscriptions(t.Context(), s.customer); err != nil || len(all) != 1 || !all[0].Began.Equal(began) {
			t.Errorf("after %v the list says %+v, %v, want one that began at %v", later, all, err, began)
		}
	}
}

// TestAPaymentSaysWhichDaysItWasFor, and not only when it was paid: a month can be paid late.
func TestAPaymentSaysWhichDaysItWasFor(t *testing.T) { // PAY-AC32, design E6 and E11, review S1
	t.Parallel()
	s := opened(t)
	began := s.Now()
	s.bought(stripetest.Good, s.small)
	s.Advance(began.Add(24 * time.Hour))
	if _, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.Now()); err != nil {
		t.Fatal(err)
	}
	first := day(time.February, 1, 10, 0)
	is := func(when string, got pay.Payment, from, until time.Time) {
		t.Helper()
		if !got.From.Equal(from) || !got.Until.Equal(until) {
			t.Errorf("%s is for %v to %v, want %v to %v", when, got.From, got.Until, from, until)
		}
	}
	all := s.stands(t).Payments
	if len(all) != 2 {
		t.Fatalf("paid was %+v", all)
	}
	is("the first payment", all[1], began, first)
	is("the bigger plan", all[0], began.Add(24*time.Hour), first)

	s.picks(stripetest.Refused)
	s.Advance(first.Add(9 * 24 * time.Hour))
	s.picks(stripetest.Good)
	owed := s.stands(t).Open
	if owed == nil {
		t.Fatal("nothing is to be paid, so this tests nothing")
	}
	if _, err := s.client.PayAgain(t.Context(), aKey, owed.ID); err != nil {
		t.Fatal(err)
	}
	late := s.stands(t).Payments[0]
	is("a month that was paid nine days late", late, first, day(time.March, 1, 10, 0))
	if late.At.Before(first.Add(8 * 24 * time.Hour)) {
		t.Errorf("it was paid at %v, want nine days after the 1st", late.At)
	}
}

// TestAPartIsPaidBackOnce, however often it is asked for and whatever came back before.
func TestAPartIsPaidBackOnce(t *testing.T) { // PAY-AC32, PAY-AC10, design E6, review S1
	t.Parallel()
	for _, tc := range []struct {
		name        string
		card        stripetest.Card
		before      string // given back by hand
		inAll, want int64
	}{
		{"a part", stripetest.Good, "", 100, 100}, {"a part, on its way for days", stripetest.Slow, "", 100, 100}, {"all of it", stripetest.Good, "", 384, 384},
		{"more than was paid", stripetest.Good, "", 9999, 384}, {"nothing", stripetest.Good, "", 0, 0}, {"less than nothing", stripetest.Good, "", -5, 0},
		{"some came back before", stripetest.Good, "40", 100, 100}, {"more came back before", stripetest.Good, "150", 100, 150},
		{"disputed", stripetest.Disputed, "", 100, 0}, {"disputed, under_review", stripetest.Disputed, "", 100, 0}, {"disputed, lost", stripetest.Disputed, "", 100, 0},
		{"disputed, won", stripetest.Disputed, "", 100, 100}, {"disputed, won, all of it", stripetest.Disputed, "", 384, 384}, {"disputed, warning_closed", stripetest.Disputed, "", 100, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(tc.card, s.small)
			if said := strings.Split(tc.name, ", "); said[0] == "disputed" && len(said) > 1 {
				s.Decides(s.customer, said[1])
			}
			invoice := s.stands(t).Payments[0].Invoice
			if tc.before != "" {
				paid := s.all("invoice_payments", "invoice", invoice)[0]["payment"].(map[string]any)["payment_intent"].(string)
				s.Does("POST", "refunds", "payment_intent", paid, "amount", tc.before)
			}
			for _, key := range []string{"1", "1", "2"} { // and once more, a day later
				if got, err := s.client.PayBackPart(t.Context(), key, invoice, usd(tc.inAll)); err != nil || got != usd(tc.want) {
					t.Errorf("it says %+v, %v, want %d", got, err, tc.want)
				}
				s.Advance(s.Now().Add(13 * time.Hour))
			}
			want := tc.want
			if strings.HasSuffix(tc.name, "lost") {
				want = 384 // the bank gave it back
			}
			if got := s.stands(t).Payments[0].PaidBack; got != usd(want) {
				t.Errorf("then %+v came back, want %d", got, want)
			}
		})
	}
	t.Run("another currency", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		invoice := s.stands(t).Payments[0].Invoice
		if got, err := s.client.PayBackPart(t.Context(), aKey, invoice, pay.Money{Amount: 100, Currency: "eur"}); err == nil || got != (pay.Money{}) {
			t.Errorf("it says %+v, %v, want an error", got, err)
		}
		if got := s.stands(t).Payments[0].PaidBack.Amount; got != 0 {
			t.Errorf("then %d came back", got)
		}
	})
}
