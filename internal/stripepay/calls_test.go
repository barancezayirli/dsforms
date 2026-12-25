package stripepay_test

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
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
		{ID: s.small, Product: small, Sum: usd(1000), Every: "month", Count: 1, TaxIncluded: true},
		{ID: yearly, Product: small, Sum: pay.Money{Amount: 9000, Currency: "eur"}, Every: "month", Count: 12},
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
			got, err := s.client.Subscriptions(t.Context(), s.customer)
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
	got, err := s.client.Subscriptions(t.Context(), "")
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
		if got, err := s.client.Subscriptions(t.Context(), customer); err != nil || len(got) != want {
			t.Errorf("%s has %+v, %v, want %d", customer, got, err, want)
		}
	}
}

// TestAChangeCostsWhatThePageBeforeItSaid, also where it is paid a while later. The sums are
// those of month.json and days.json.
func TestAChangeCostsWhatThePageBeforeItSaid(t *testing.T) { // PAY-AC13, design E27
	t.Parallel()
	for _, one := range []struct {
		name         string
		at           time.Time
		to           func(s *shop) []string
		waits        time.Duration
		today, later int64
		monthly      int64
	}{
		{"a bigger plan, paid an hour later", day(time.January, 22, 11, 0), func(s *shop) []string { return []string{s.big} }, time.Hour, 643, 0, 3000},
		{"an extra", day(time.January, 22, 12, 0), func(s *shop) []string { return []string{s.small, s.extra} }, 0, 160, 0, 1500},
		{"an extra that costs too little today", day(time.January, 31, 12, 0), func(s *shop) []string { return []string{s.small, s.extra} }, 0, 0, 15, 1500},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			s.Advance(one.at)
			said, err := s.client.Preview(t.Context(), s.subscription, one.to(s))
			if err != nil || said != (pay.Preview{Today: usd(one.today), Later: usd(one.later), Monthly: usd(one.monthly), At: one.at}) {
				t.Fatalf("the page says %+v, %v, want %d today, %d with the next payment and %d a month", said, err, one.today, one.later, one.monthly)
			}
			s.taken(t, 384) // to look costs nothing
			s.Advance(s.Now().Add(one.waits))
			got, err := s.client.Change(t.Context(), aKey, s.subscription, one.to(s), said.At)
			if err != nil || got != (pay.Result{Outcome: pay.Done}) {
				t.Fatalf("it ends with %+v, %v", got, err)
			}
			s.taken(t, one.today, 384)
			if got := s.stands(t); !slices.Equal(ids(got.Prices), sorted(one.to(s)...)) || got.State != pay.Active || got.Waiting != nil {
				t.Errorf("it stands as %+v", got)
			}
			s.Advance(day(time.February, 1, 12, 0))
			s.taken(t, one.monthly+one.later, one.today, 384)
		})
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
		if err := s.client.PayBack(t.Context(), key, last[0].Invoice); err != nil {
			t.Fatal(err)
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
	if err := part.client.PayBack(t.Context(), aKey, invoice); err != nil { // the rest
		t.Error(err)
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
