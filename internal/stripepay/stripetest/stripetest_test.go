package stripetest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// watched is a test that notes what would have failed it.
type watched struct {
	testing.TB
	said []string
	end  []func()
}

func (w *watched) Errorf(f string, a ...any) { w.said = append(w.said, fmt.Sprintf(f, a...)) }
func (w *watched) Cleanup(f func())          { w.end = append(w.end, f) }
func (w *watched) ends() {
	for _, f := range w.end {
		f()
	}
}

// try is one request by itself.
func try(ctx context.Context, s *Stripe, method, path, key string, form ...string) (int, string, error) {
	all := url.Values{}
	for n := 0; n+1 < len(form); n += 2 {
		all.Add(form[n], form[n+1])
	}
	r, err := http.NewRequestWithContext(ctx, method, "https://stripe.invalid"+path, strings.NewReader(all.Encode()))
	if err != nil {
		return 0, "", err
	}
	r.Header.Set("Authorization", "Bearer "+Key)
	r.Header.Set("Stripe-Version", "2026-12-16.endive")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	got, err := s.Transport().RoundTrip(r)
	if err != nil {
		return 0, "", err
	}
	defer got.Body.Close()
	body, err := io.ReadAll(got.Body)
	return got.StatusCode, string(body), err
}

func customers(s *Stripe) int {
	return len(s.Does("GET", "customers", "limit", "100")["data"].([]any))
}

func TestEachTroubleDoesWhatItSays(t *testing.T) { // PAY-AC10, PAY-E5, PAY-E7
	t.Parallel()
	for _, one := range []struct {
		name    string
		how     Trouble
		status  int // of the answer, 0 for none
		done    int // customers there are after the first try
		again   int // the status of a second try with the same key
		already bool
	}{
		{"away", Away, 0, 0, 200, false},
		{"the answer is lost", Lost, 0, 1, 200, true},
		{"it fails, and the key keeps the failure", Fails, 500, 0, 500, false},
		{"too many requests", Busy, 429, 0, 200, false},
		{"half of the answer", Garbled, 200, 1, 200, true},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Meets("POST /v1/customers", one.how)
			status, body, err := try(t.Context(), s, "POST", "/v1/customers", "a key", "email", "ada@example.com")
			if status != one.status || (status == 0) != (err != nil) || customers(s) != one.done {
				t.Errorf("it is %d %v with %d customers, want %d and %d", status, err, customers(s), one.status, one.done)
			}
			if one.how == Garbled && strings.HasSuffix(body, "}") {
				t.Errorf("the whole answer came: %s", body)
			}
			if status, _, _ = try(t.Context(), s, "POST", "/v1/customers", "a key", "email", "ada@example.com"); status != one.again {
				t.Errorf("once more it is %d, want %d", status, one.again)
			}
			if want := min(one.done+1, 1); one.again == 200 && customers(s) != want {
				t.Errorf("%d customers after the second try, want %d", customers(s), want)
			}
			if got := s.Asked(); len(got) != 2 || got[0].Status != one.status || got[1].Key != "a key" {
				t.Errorf("asked was %+v", got)
			}
		})
	}
}

func TestOneThatNeverAnswersEndsWithWhoeverAsked(t *testing.T) { // PAY-E7
	t.Parallel()
	s := New(t)
	s.Meets("* *", Never)
	ctx, cancel := context.WithCancelCause(t.Context())
	gone := errors.New("gave up")
	time.AfterFunc(20*time.Millisecond, func() { cancel(gone) })
	if _, _, err := try(ctx, s, "POST", "/v1/customers", ""); !errors.Is(err, gone) {
		t.Errorf("it ended with %v", err)
	}
	if customers(s) != 0 {
		t.Error("it was done")
	}
}

func TestAKeyIsKeptForADay(t *testing.T) { // PAY-AC10
	t.Parallel()
	s := New(t)
	for _, one := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {24*time.Hour - time.Second, 1}, {time.Second, 2}} {
		s.Advance(s.Now().Add(one.after))
		if status, _, err := try(t.Context(), s, "POST", "/v1/customers", "a key"); status != 200 || err != nil || customers(s) != one.want {
			t.Errorf("%v later it is %d %v with %d customers, want %d", one.after, status, err, customers(s), one.want)
		}
	}
}

func TestTwoAtOnceWithOneKeyAreDoneOnce(t *testing.T) { // PAY-AC10, as recorded in keys.json
	t.Parallel()
	s := New(t)
	done, letGo := s.Holds("POST /v1/customers")
	first := make(chan int, 1)
	go func() {
		status, _, _ := try(t.Context(), s, "POST", "/v1/customers", "a key")
		first <- status
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the first was not done in 5 seconds")
	}
	var want step
	for _, one := range recorded(t, "keys") {
		if one.Status == 409 {
			want = one
		}
	}
	code := want.Answer["error"].(map[string]any)["code"].(string)
	if status, body, err := try(t.Context(), s, "POST", "/v1/customers", "a key"); status != 409 || err != nil || !strings.Contains(body, code) {
		t.Errorf("the second is answered %d %v %s, want 409 with %q", status, err, body, code)
	}
	letGo()
	if got := <-first; got != 200 || customers(s) != 1 {
		t.Errorf("the first is answered %d, with %d customers", got, customers(s))
	}
}

func TestWhatWasNotTriedWithStripeFailsTheTest(t *testing.T) {
	t.Parallel()
	for _, one := range []struct{ name, method, path, form string }{
		{"an address", "GET", "/v1/tokens", ""},
		{"a name", "POST", "/v1/customers", "phone"},
		{"another way to pay a change", "POST", "/v1/subscriptions/SUB", "items[0][price]"},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			w := &watched{TB: t}
			s := New(w)
			_, small := s.Sells("A plan (made up)", 1000, nil)
			_, price := s.Sells("Another (made up)", 3000, nil)
			_, sub := s.Bought("an organization", Good, small)
			if len(w.said) != 0 {
				t.Fatalf("it said %q before", w.said)
			}
			_, _, err := try(t.Context(), s, one.method, strings.ReplaceAll(one.path, "SUB", sub), "", one.form, price)
			if err != nil || len(w.said) == 0 {
				t.Errorf("it is %v, and nothing was said", err)
			}
		})
	}
	w := &watched{TB: t}
	New(w).Meets("POST /v1/refunds", Lost)
	if w.ends(); len(w.said) != 1 || !strings.Contains(w.said[0], "POST /v1/refunds") {
		t.Errorf("a trouble that met nothing says %q", w.said)
	}
}

func pageFor(s *Stripe, price string) map[string]any {
	return pageOf(s, s.Does("POST", "customers", "email", "ada@example.com")["id"].(string), price)
}

func pageOf(s *Stripe, customer, price string) map[string]any {
	const anchor = "subscription_data[billing_cycle_anchor_config]"
	return s.Does("POST", "checkout/sessions", "mode", "subscription", "customer", customer, "line_items[0][price]", price, "line_items[0][quantity]", "1", "managed_payments[enabled]", "true",
		anchor+"[day_of_month]", "1", anchor+"[hour]", "10", "subscription_data[proration_behavior]", "create_prorations", "success_url", "https://forms.example/ok")
}

func TestAPaymentPageRunsOutAndIsPaidOnce(t *testing.T) { // PAY-E27
	t.Parallel()
	s := New(t)
	_, price := s.Sells("A plan (made up)", 1000, nil)
	page := pageFor(s, price)
	at, id := page["url"].(string), page["id"].(string)
	if err := s.Pays(at, Refused); !errors.Is(err, ErrRefused) {
		t.Errorf("a refused card is %v", err)
	}
	if got := s.Does("GET", "checkout/sessions/"+id); got["status"] != "open" || got["subscription"] != nil {
		t.Errorf("after a refusal it is %v", got)
	}
	s.Advance(s.Now().Add(24*time.Hour - time.Second))
	if got := s.Does("GET", "checkout/sessions/"+id)["status"]; got != "open" {
		t.Errorf("a second before a day is over it is %v", got)
	}
	s.Advance(s.Now().Add(time.Second))
	if got := s.Does("GET", "checkout/sessions/"+id); got["status"] != "expired" || got["url"] != nil {
		t.Errorf("after a day it is %v", got)
	}
	if err := s.Pays(at, Good); err == nil {
		t.Error("one that ran out was paid")
	}
	next := pageFor(s, price)["url"].(string)
	if err := s.Pays(next, ByLink); err != nil {
		t.Error(err)
	}
	if err := s.Pays(next, Good); err == nil {
		t.Error("one was paid twice")
	}
}

func TestItsSearchIsAMinuteBehind(t *testing.T) { // as recorded in month.json
	t.Parallel()
	s := New(t)
	s.Does("POST", "customers", "metadata[organization]", "an organization")
	for _, one := range []struct {
		after time.Duration
		want  int
	}{{59 * time.Second, 0}, {time.Second, 1}} {
		s.Advance(s.Now().Add(one.after))
		if got := s.Does("GET", "customers/search", "query", "metadata['organization']:'an organization'")["data"].([]any); len(got) != one.want {
			t.Errorf("it finds %d, want %d", len(got), one.want)
		}
	}
}

func TestTheSmallestSumIsUpToTheAccount(t *testing.T) { // PAY-E27
	t.Parallel()
	for _, one := range []struct{ smallest, cents, taken int64 }{{50, 60, 60}, {70, 60, 0}, {70, 70, 70}} {
		s := New(t)
		s.Takes(one.smallest)
		s.Advance(time.Date(2027, 2, 1, 10, 0, 0, 0, time.UTC)) // the whole month is still to come
		_, plan := s.Sells("Harbour", 1000, nil)
		_, extra := s.Sells("Emails", int(one.cents), nil)
		_, sub := s.Bought("org-a", Good, plan)
		s.Does("POST", "subscriptions/"+sub, "items[0][price]", extra, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
		newest := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
		if newest["amount_due"] != float64(one.taken) || newest["total"] != float64(one.cents) {
			t.Errorf("of %d, with %d as the smallest: %v is taken, want %d", one.cents, one.smallest, newest["amount_due"], one.taken)
		}
	}
}

// TestACreditThatIsLeftOverIsTakenOffTheNextMonth: a month that costs less than what comes back on its
// invoice takes nothing, and leaves the rest.
func TestACreditThatIsLeftOverIsTakenOffTheNextMonth(t *testing.T) { // PAY-R13, T27 I1
	t.Parallel()
	s := New(t)
	_, plan := s.Sells("Harbour", 1000, nil)
	customer, sub := s.Bought("org-a", Good, plan)
	s.Does("POST", "invoiceitems", "subscription", sub, "amount", "-1014", "currency", "usd", "description", "zz back")
	for n, want := range []float64{0, 986, 1000} {
		s.Advance(time.Date(s.Now().Year(), s.Now().Month()+1, 1, 12, 0, 0, 0, time.UTC))
		newest := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
		if newest["amount_due"] != want || newest["status"] != "paid" {
			t.Errorf("month %d after it takes %v and is %v, want %v; the customer has %v", n+1, newest["amount_due"], newest["status"], want, s.Does("GET", "customers/"+customer)["balance"])
		}
	}
}

// TestWhatIsPutOnTheBalanceComesOffTheNextMonths. So the real Stripe did on 2026-12-25, where a month of
// 700 after 300 was put there was 400. An invoice takes no more of it than it is itself, and the rest
// stays for the one after.
func TestWhatIsPutOnTheBalanceComesOffTheNextMonths(t *testing.T) { // PAY-R13, T27 I1
	t.Parallel()
	for _, one := range []struct {
		put  string
		due  []float64 // of each month after it
		left []float64 // on the balance after that month
	}{
		{"-300", []float64{400, 700}, []float64{0, 0}},
		{"-700", []float64{0, 700}, []float64{0, 0}},
		{"-1600", []float64{0, 0, 500, 700}, []float64{-900, -200, 0, 0}},
	} {
		s := New(t)
		_, plan := s.Sells("Harbour", 700, nil)
		customer, sub := s.Bought("org-a", Good, plan)
		where := "customers/" + customer + "/balance_transactions"
		cents, _ := strconv.ParseFloat(one.put, 64)
		for range 2 { // the same again with its key does nothing more
			status, _, err := try(t.Context(), s, "POST", "/v1/"+where, "a key", "amount", one.put, "currency", "usd", "description", "Paid too much",
				"metadata[formward]", "beyond", "metadata[invoice]", "in_1")
			if err != nil || status != 200 {
				t.Fatalf("%s: %d %v", one.put, status, err)
			}
		}
		all := s.Does("GET", where)["data"].([]any)
		if len(all) != 1 {
			t.Fatalf("%s: it is there %d times, want once", one.put, len(all))
		}
		put := all[0].(map[string]any)
		if marks := put["metadata"].(map[string]any); put["type"] != "adjustment" || put["amount"] != cents || put["ending_balance"] != cents || marks["formward"] != "beyond" || marks["invoice"] != "in_1" {
			t.Errorf("%s: it reads as %v", one.put, put)
		}
		had := cents
		for n, due := range one.due {
			s.Advance(time.Date(s.Now().Year(), s.Now().Month()+1, 1, 12, 0, 0, 0, time.UTC))
			month := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
			if month["total"] != 700.0 || month["starting_balance"] != had || month["amount_due"] != due || month["amount_paid"] != due || month["ending_balance"] != one.left[n] || month["status"] != "paid" {
				t.Errorf("%s: month %d is %v of 700, takes %v and paid %v, from %v to %v on the balance; want %v, from %v to %v", one.put, n+1, month["status"], month["amount_due"], month["amount_paid"],
					month["starting_balance"], month["ending_balance"], due, had, one.left[n])
			}
			had = one.left[n]
			if is := s.Does("GET", "customers/"+customer)["balance"]; is != had {
				t.Errorf("%s: after month %d the customer has %v, want %v", one.put, n+1, is, had)
			}
		}
	}
}

// TestAnInvoiceThatIsVoidedGivesBackWhatItTookOffTheBalance: a change that the bank wants confirmed and
// that nobody confirms leaves the balance as it was. Tried on 2026-12-25.
func TestAnInvoiceThatIsVoidedGivesBackWhatItTookOffTheBalance(t *testing.T) { // PAY-AC13, PAY-R13, T27 I1
	t.Parallel()
	s := New(t)
	_, small := s.Sells("Harbour", 1000, nil)
	_, big := s.Sells("Quay", 3000, nil)
	customer, sub := s.Bought("org-a", Asks, small)
	s.Does("POST", "customers/"+customer+"/balance_transactions", "amount", "-300", "currency", "usd")
	if is := changesTo(s, sub, big); is["pending_update"] == nil {
		t.Fatalf("the change doesn't wait for the bank, so this tests nothing: %v", is)
	}
	bill := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
	if bill["starting_balance"] != -300.0 || bill["amount_due"] != bill["total"].(float64)-300 {
		t.Errorf("of %v %v is due, from %v on the balance, want 300 less", bill["total"], bill["amount_due"], bill["starting_balance"])
	}
	s.Does("POST", "invoices/"+bill["id"].(string)+"/void")
	if has := s.Does("GET", "customers/"+customer)["balance"]; has != -300.0 {
		t.Errorf("the balance is %v once it is voided, want -300", has)
	}
}

// TestACopyGoesOnByItself: it has all that was there and does the same from then on, and what is done
// with one of the two is nothing to the other.
func TestACopyGoesOnByItself(t *testing.T) { // PAY-R13, T27 I1
	t.Parallel()
	s := New(t)
	_, small := s.Sells("Harbour", 1000, nil)
	_, big := s.Sells("Quay", 3000, nil)
	customer, sub := s.Bought("org-a", Good, small)
	changesTo(s, sub, big)
	s.Does("POST", "customers/"+customer+"/balance_transactions", "amount", "-300", "currency", "usd")
	if status, _, err := try(t.Context(), s, "POST", "/v1/invoiceitems", "a key", "subscription", sub, "amount", "-100", "currency", "usd"); err != nil || status != 200 {
		t.Fatal(status, err)
	}
	told, turns := len(s.News()), time.Date(s.Now().Year(), s.Now().Month()+1, 1, 12, 0, 0, 0, time.UTC)
	c := s.Copied(t)

	s.Does("DELETE", "subscriptions/"+sub)
	s.Does("POST", "customers/"+customer, "name", "Another name", "balance", "0")
	s.Advance(turns)
	if len(c.News()) != told || !c.Now().Before(turns) {
		t.Errorf("the copy has %d pieces of news and it is %v there, want %d and the day it was", len(c.News()), c.Now(), told)
	}
	// The key is known there, so nothing is done a second time.
	if status, _, err := try(t.Context(), c, "POST", "/v1/invoiceitems", "a key", "subscription", sub, "amount", "-100", "currency", "usd"); err != nil || status != 200 {
		t.Fatal(status, err)
	}
	c.Advance(turns)
	month := c.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
	if month["billing_reason"] != "subscription_cycle" || month["total"] != 2900.0 || month["amount_paid"] != 2600.0 {
		t.Errorf("the new month of the copy is a %v of %v, of which %v was paid, want 2900 and 2600", month["billing_reason"], month["total"], month["amount_paid"])
	}
	if is := c.Does("GET", "subscriptions/"+sub); is["status"] != "active" || is["latest_invoice"] != month["id"] {
		t.Errorf("the plan of the copy is %v with %v, want active with %v", is["status"], is["latest_invoice"], month["id"])
	}
	for of, one := range map[string]*Stripe{"the first": s, "the copy": c} {
		if name := one.Does("GET", "customers/"+customer)["name"]; (name == "Another name") != (one == s) {
			t.Errorf("the customer of %s is called %v", of, name)
		}
	}
}

// TestADraftKeepsItsLinesWhenAPlanIsPutBack, as the real Stripe did on 2026-12-25: a former plan is put
// back between ten and eleven of the 1st, and the month is charged as it was drawn up. The next one is
// of the former plan.
func TestADraftKeepsItsLinesWhenAPlanIsPutBack(t *testing.T) { // PAY-R13, T27 I1
	t.Parallel()
	s := New(t)
	_, small := s.Sells("Harbour", 1000, nil)
	_, big := s.Sells("Quay", 3000, nil)
	customer, sub := s.Bought("org-a", Good, big)
	turn := time.Date(s.Now().Year(), s.Now().Month()+1, 1, 10, 0, 0, 0, time.UTC)
	s.Advance(turn.Add(20 * time.Minute))
	row := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	s.Does("POST", "subscriptions/"+sub, "items[0][id]", row, "items[0][price]", small, "proration_behavior", "create_prorations", "proration_date", fmt.Sprint(turn.Unix()))
	waits := s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any)
	if len(waits) != 2 {
		t.Errorf("%d lines wait, want two", len(waits))
	}
	for _, one := range waits {
		s.Does("DELETE", "invoiceitems/"+one.(map[string]any)["id"].(string))
	}
	newest := func() map[string]any {
		return s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
	}
	if is := newest(); is["status"] != "draft" || is["total"] != 3000.0 {
		t.Errorf("the invoice is %v of %v, want the draft of 3000", is["status"], is["total"])
	}
	s.Advance(turn.Add(2 * time.Hour))
	if is := newest(); is["status"] != "paid" || is["amount_paid"] != 3000.0 {
		t.Errorf("the invoice is %v, and %v is paid, want 3000", is["status"], is["amount_paid"])
	}
	s.Advance(turn.AddDate(0, 1, 0).Add(2 * time.Hour))
	if is := newest(); is["amount_paid"] != 1000.0 {
		t.Errorf("the next month is paid with %v, want 1000", is["amount_paid"])
	}
}

// TestADraftThatIsLeftTookNothingOffTheBalance, as the real Stripe did on 2026-12-25: the month is made,
// and the plan ends before it is charged. What the customer has stays on the balance, for good. A month
// that is charged takes it then, and not when it is made.
func TestADraftThatIsLeftTookNothingOffTheBalance(t *testing.T) { // PAY-R13, T27 I1
	t.Parallel()
	for _, ended := range []bool{true, false} {
		s := New(t)
		_, small := s.Sells("Harbour", 1800, nil)
		customer, sub := s.Bought("org-a", Good, small)
		s.Does("POST", "customers/"+customer+"/balance_transactions", "amount", "-900", "currency", "usd")
		turn := time.Date(s.Now().Year(), s.Now().Month()+1, 1, 10, 0, 0, 0, time.UTC)
		is := func(when, status string, auto bool, balance float64, moves int) {
			t.Helper()
			i := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
			if i["status"] != status || i["total"] != 1800.0 || i["amount_due"] != 900.0 || i["auto_advance"] != auto {
				t.Errorf("ended %v, %s it is %v, %v of %v is due and it goes on by itself: %v; want %s, 900 of 1800, %v", ended, when, i["status"], i["amount_due"], i["total"], i["auto_advance"], status, auto)
			}
			if has := s.Does("GET", "customers/"+customer)["balance"]; has != balance {
				t.Errorf("ended %v, %s the balance is %v, want %v", ended, when, has, balance)
			}
			if all := s.Does("GET", "customers/"+customer+"/balance_transactions")["data"].([]any); len(all) != moves {
				t.Errorf("ended %v, %s the balance has moved %d times, want %d", ended, when, len(all), moves)
			}
		}
		s.Advance(turn.Add(20 * time.Minute))
		is("before it is charged", "draft", true, -900, 1)
		if !ended {
			s.Advance(turn.Add(2 * time.Hour))
			is("once it is charged", "paid", false, 0, 2)
			continue
		}
		s.Does("DELETE", "subscriptions/"+sub)
		s.Advance(turn.Add(3 * time.Hour))
		is("three hours later", "draft", false, -900, 1)
		s.Advance(turn.AddDate(0, 0, 8))
		is("a week later", "draft", false, -900, 1)
	}
}

func TestItAnswersOverHTTP(t *testing.T) { // design §5
	t.Parallel()
	s := New(t).Serve()
	s.Meets("POST /v1/customers", Lost)
	for n, one := range []struct {
		key  string
		want int
	}{{Key, 0}, {Key, 200}, {"another", 401}} {
		r, err := http.NewRequest("POST", s.URL+"/v1/customers", strings.NewReader("email=ada%40example.com"))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+one.key)
		r.Header.Set("Stripe-Version", "2026-12-16.endive")
		got, err := http.DefaultClient.Do(r)
		if (err != nil) != (one.want == 0) {
			t.Fatalf("request %d ends with %v", n, err)
		}
		if err == nil {
			got.Body.Close()
			if got.StatusCode != one.want || got.Header.Get("Request-Id") == "" {
				t.Errorf("request %d is answered %d, want %d", n, got.StatusCode, one.want)
			}
		}
	}
	if customers(s) != 2 {
		t.Errorf("%d customers, want both that were done", customers(s))
	}
}

// What would name the account whose answers these are, or open it.
var secret = regexp.MustCompile(`(?i)(?:sk|rk|pk)_(?:test|live)_\w{8,}|whsec_\w{8,}|acct_\w+|client_secret|_secret_|https?://[\w.]*stripe\.com/\S*(?:secret|key|acct|/c/|/i/|/p/|req_)|https?://(?:checkout|invoice|billing|dashboard|pay|files)\.stripe\.com|\bcur_|\b(?:\d{1,3}\.){3}\d{1,3}\b`)

var idLike = regexp.MustCompile(`\b[a-z]+(?:_[a-z]+)*_[A-Za-z0-9]{8,}\b`)
var mail = regexp.MustCompile(`[\w.+-]+@[\w.-]+`)

// names is what is wrong with a recorded answer.
func names(body string) (out []string) {
	out = secret.FindAllString(body, -1)
	for _, id := range idLike.FindAllString(body, -1) {
		if own := id[strings.LastIndex(id, "_")+1:]; own != strings.ToLower(own) && !anID.MatchString(id) && !strings.Contains(id, "_madeup") {
			out = append(out, id)
		}
	}
	for _, one := range mail.FindAllString(body, -1) {
		if !strings.HasSuffix(one, "@example.com") {
			out = append(out, one)
		}
	}
	return out
}

func TestTheRecordedAnswersNameNoAccountAndNoSecret(t *testing.T) { // PAY-R15
	t.Parallel()
	all, err := os.ReadDir("testdata")
	if err != nil || len(all) < 10 {
		t.Fatalf("%d files: %v", len(all), err)
	}
	for _, one := range all {
		body, err := os.ReadFile("testdata/" + one.Name())
		if err != nil {
			t.Fatal(err)
		}
		if got := names(string(body)); len(got) != 0 {
			t.Errorf("%s holds %d words that belong to somebody: replace them as testdata's others are", one.Name(), len(got))
		}
	}
	for _, bad := range []string{
		"sk_" + "test_0123456789abcdef", "rk_" + "live_0123456789abcdef", "whsec_" + "0123456789abcdef", "acct_" + "1AbCdEfGh", "sub_1Q2w3E4r5T6y7U8i", "si_AbCdEfGhIjKlMn",
		"cs_test_a1B2c3D4e5F6g7H8", "pi_1AbCdEfGhIjKl_" + "secret_AbCd", "https://checkout.stripe.com/c/pay/x", "https://dashboard.stripe.com/x", "somebody@mail.example", "203.0.113.7",
	} {
		if len(names(`{"a":"`+bad+`"}`)) == 0 {
			t.Errorf("%q would not be found", bad)
		}
	}
	for _, good := range []string{"sub_1MadeUp00000000000000001", "https://stripe.com/docs/api/idempotent_requests", "ada@example.com", "subscription_payment_intent_requires_action"} {
		if got := names(`{"a":"` + good + `"}`); len(got) != 0 {
			t.Errorf("%q is taken for %q", good, got)
		}
	}
}

func TestWhatItForgetsIsNotThereAnyMore(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	s := New(t)
	_, price := s.Sells("Made up", 1100, nil)
	gone, subscription := s.Bought("org-1", Good, price)
	kept, other := s.Bought("org-2", Good, price)
	s.Forgets(gone, subscription)
	for where, there := range map[string]bool{"customers/" + gone: false, "subscriptions/" + subscription: false, "customers/" + kept: true, "subscriptions/" + other: true} {
		if got := s.Does("GET", where); (got["error"] == nil) != there {
			t.Errorf("%s is there is %v, want %v", where, !there, there)
		}
	}
	for _, list := range []string{"customers", "subscriptions"} {
		if got, _ := s.Does("GET", list)["data"].([]any); len(got) != 1 {
			t.Errorf("of two %s and one forgotten the list has %d", list, len(got))
		}
	}
}

// TestAListOfACustomerThatNeverWas is refused as a wrong field, and that of one who was deleted
// is empty: so the real Stripe answered on 2026-12-25. One subscription that never was is missing.
func TestAListOfACustomerThatNeverWas(t *testing.T) { // PAY-AC30, review I5
	t.Parallel()
	s := New(t)
	_, price := s.Sells("Made up", 1100, nil)
	deleted, was := s.Bought("org-1", Good, price)
	kept, _ := s.Bought("org-2", Good, price)
	s.Deletes(deleted)
	for _, list := range []string{"subscriptions", "invoices"} {
		no, _ := s.Does("GET", list, "customer", "cus_never_was")["error"].(map[string]any)
		if no["code"] != "resource_missing" || no["param"] != "customer" || no["type"] != "invalid_request_error" {
			t.Errorf("the %s of a customer that never was are refused with %v", list, no)
		}
		for customer, want := range map[string]int{deleted: 0, kept: 1} {
			got := s.Does("GET", list, "customer", customer)
			if all, _ := got["data"].([]any); got["error"] != nil || len(all) != want {
				t.Errorf("the %s of a customer, deleted %v, are %v, want %d", list, customer == deleted, got, want)
			}
		}
	}
	if is := s.Does("GET", "subscriptions/"+was)["status"]; is != "canceled" {
		t.Errorf("what a deleted customer paid for is %v", is)
	}
	if no, _ := s.Does("GET", "subscriptions/sub_never_was")["error"].(map[string]any); no["code"] != "resource_missing" || no["param"] != nil {
		t.Errorf("one subscription that never was is refused with %v", no)
	}
}

// changesTo asks for another price in the place of the one that is paid, which waits where the bank
// wants to be asked.
func changesTo(s *Stripe, sub, price string) map[string]any {
	row := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	return s.Does("POST", "subscriptions/"+sub, "items[0][id]", row, "items[0][price]", price, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete")
}

func priceOfIt(is map[string]any) string {
	return is["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["price"].(map[string]any)["id"].(string)
}

// TestAChangeThatWaitsIsGoneAtTheTurn: it can be paid for 23 hours, and never beyond the month. Its
// bill is void then, and the month goes on at the old price. So the real Stripe did on 2026-12-25.
func TestAChangeThatWaitsIsGoneAtTheTurn(t *testing.T) { // PAY-AC13, design E33
	t.Parallel()
	turn := time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC)
	for _, one := range []struct{ asked, ends time.Time }{
		{turn.Add(-48 * time.Hour), turn.Add(-25 * time.Hour)},
		{turn.Add(-23 * time.Hour), turn},
		{turn.Add(-12 * time.Hour), turn},
		{turn.Add(-time.Hour), turn},
	} {
		t.Run(one.asked.Format("January 2 15:04"), func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC))
			_, small := s.Sells("Small", 1100, nil)
			_, big := s.Sells("Big", 990000, nil)
			_, sub := s.Bought("org-a", Asks, small)
			s.Advance(one.asked)
			is := changesTo(s, sub, big)
			waits, _ := is["pending_update"].(map[string]any)
			if waits == nil || int64(waits["expires_at"].(float64)) != one.ends.Unix() {
				t.Fatalf("it waits so: %v, want until %v", waits, one.ends)
			}
			newest := func(status string) map[string]any {
				all := s.Does("GET", "invoices", "subscription", sub, "status", status)["data"].([]any)
				if len(all) == 0 {
					return nil
				}
				return all[0].(map[string]any)
			}
			bill := newest("open")
			s.Advance(one.ends.Add(-time.Second))
			if s.Does("GET", "subscriptions/"+sub)["pending_update"] == nil {
				t.Error("a second before it is gone")
			}
			s.Advance(one.ends)
			is = s.Does("GET", "subscriptions/"+sub)
			if is["pending_update"] != nil || priceOfIt(is) != small {
				t.Errorf("then it waits so: %v, at the price %v, want the old one", is["pending_update"], priceOfIt(is))
			}
			if got := newest("void"); got == nil || got["id"] != bill["id"] {
				t.Errorf("then its bill is not void: %v", got)
			}
			if err := s.Pays(bill["hosted_invoice_url"].(string), Good); err == nil {
				t.Error("it was paid late")
			}
			s.Advance(turn.Add(2 * time.Hour))
			if got := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any); got["billing_reason"] != "subscription_cycle" || got["total"] != 1100.0 {
				t.Errorf("the new month is a %v of %v, want one at the old price", got["billing_reason"], got["total"])
			}
		})
	}
}

// TestAPlanAddedInTheLastMinuteCostsNothing beside an extra: its invoice is paid with nothing, no card
// is tried, and the new month has both prices whole. So the real Stripe did on 2026-12-25.
func TestAPlanAddedInTheLastMinuteCostsNothing(t *testing.T) { // PAY-AC16, PAY-R9, design E27
	t.Parallel()
	s := New(t)
	s.Advance(time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC))
	_, email := s.Sells("Email", 700, nil)
	_, plan := s.Sells("Small", 1100, nil)
	customer, sub := s.Bought("org-a", Good, email)
	s.Advance(time.Date(2027, time.April, 1, 9, 59, 0, 0, time.UTC))
	row := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	asks := []string{"items[0][id]", row, "items[0][price]", email, "items[1][price]", plan, "proration_behavior", "always_invoice"}
	preview := []string{"subscription", sub}
	for n := 0; n < len(asks); n += 2 {
		name, rest, _ := strings.Cut(asks[n], "[")
		if name = "subscription_details[" + name + "]"; rest != "" {
			name += "[" + rest
		}
		preview = append(preview, name, asks[n+1])
	}
	would := s.Does("POST", "invoices/create_preview", preview...)
	lines, _ := would["lines"].(map[string]any)["data"].([]any)
	if would["amount_due"] != 0.0 || would["total"] != 0.0 || len(lines) != 1 || lines[0].(map[string]any)["amount"] != 0.0 {
		t.Errorf("the preview is due %v, with %d lines: %v, want 0 with one line of 0", would["amount_due"], len(lines), would["lines"])
	}
	tried := func() int { all, _ := s.Does("GET", "charges", "customer", customer)["data"].([]any); return len(all) }
	before := tried()
	is := s.Does("POST", "subscriptions/"+sub, append(asks, "payment_behavior", "error_if_incomplete")...)
	if is["status"] != "active" || is["pending_update"] != nil || len(is["items"].(map[string]any)["data"].([]any)) != 2 {
		t.Fatalf("the change is answered %v", is)
	}
	newest := func() map[string]any {
		return s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
	}
	if bill := newest(); bill["billing_reason"] != "subscription_update" || bill["status"] != "paid" || bill["total"] != 0.0 || bill["amount_paid"] != 0.0 || bill["attempt_count"] != 0.0 {
		t.Errorf("its bill is a %v, %v, %v of %v, tried %v times", bill["billing_reason"], bill["status"], bill["amount_paid"], bill["total"], bill["attempt_count"])
	}
	if n := tried(); n != before {
		t.Errorf("the card was tried %d times for nothing", n-before)
	}
	s.Advance(time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC))
	if bill := newest(); bill["billing_reason"] != "subscription_cycle" || bill["status"] != "draft" || bill["total"] != 1800.0 {
		t.Errorf("at the turn there is a %v, %v, of %v, want the draft of both prices", bill["billing_reason"], bill["status"], bill["total"])
	}
	s.Advance(time.Date(2027, time.April, 1, 11, 1, 0, 0, time.UTC))
	if bill := newest(); bill["status"] != "paid" || bill["amount_paid"] != 1800.0 {
		t.Errorf("an hour later it is %v, with %v paid", bill["status"], bill["amount_paid"])
	}
}

// TestMoreInTheLastSecondsCostsNothing: it is there at once, with an invoice of 0 that is paid, and the
// new month is billed whole. So the real Stripe did on 2026-12-25, ten seconds before the turn. Less, and
// a change that may wait for the bank, were not tried then.
func TestMoreInTheLastSecondsCostsNothing(t *testing.T) { // PAY-E27, PAY-AC13, PAY-AC16
	t.Parallel()
	turn := time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC)
	for _, one := range []struct {
		name, how string
		from, to  int  // what the plan costs, and what comes
		beside    bool // it comes beside the plan, not in its place
		lines     int
		month     float64
		tried     bool
	}{
		{"email beside a plan", "error_if_incomplete", 1100, 700, true, 1, 1800, true},
		{"a bigger plan", "error_if_incomplete", 1100, 3900, false, 2, 3900, true},
		{"a smaller plan", "error_if_incomplete", 3900, 1100, false, 0, 0, false},
		{"one that may wait", "pending_if_incomplete", 1100, 3900, false, 0, 0, false},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			w := &watched{TB: t}
			s := New(w)
			s.Advance(time.Date(2027, time.March, 1, 10, 0, 0, 0, time.UTC))
			_, had := s.Sells("Harbour", one.from, nil)
			_, price := s.Sells("More", one.to, nil)
			_, sub := s.Bought("org-a", Good, had)
			s.Advance(turn.Add(-10 * time.Second))
			items := []string{"[items][0][price]", price}
			if !one.beside {
				row := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
				items = append(items, "[items][0][id]", row)
			}
			look := []string{"subscription", sub, "subscription_details[proration_behavior]", "always_invoice"}
			change := []string{"proration_behavior", "always_invoice", "payment_behavior", one.how}
			for n := 0; n < len(items); n += 2 {
				look = append(look, "subscription_details"+items[n], items[n+1])
				change = append(change, strings.Replace(items[n], "[items]", "items", 1), items[n+1])
			}
			zeros := func(what string, i map[string]any) {
				t.Helper()
				lines := i["lines"].(map[string]any)["data"].([]any)
				if len(lines) != one.lines || i["total"] != 0.0 || i["amount_due"] != 0.0 {
					t.Errorf("%s is of %v, %v due, with %d lines; want 0 with %d", what, i["total"], i["amount_due"], len(lines), one.lines)
				}
				for _, line := range lines {
					if line.(map[string]any)["amount"] != 0.0 {
						t.Errorf("%s has a line of %v", what, line.(map[string]any)["amount"])
					}
				}
			}
			if one.tried {
				zeros("the preview", s.Does("POST", "invoices/create_preview", look...))
			}
			is := s.Does("POST", "subscriptions/"+sub, change...)
			if said := len(w.said) == 0; said != one.tried {
				t.Fatalf("it says %q; it was tried: %v", w.said, one.tried)
			}
			if !one.tried {
				return
			}
			if n := len(is["items"].(map[string]any)["data"].([]any)); is["status"] != "active" || is["pending_update"] != nil || n != map[bool]int{true: 2, false: 1}[one.beside] {
				t.Errorf("then it is %v with %d prices, and waits so: %v", is["status"], n, is["pending_update"])
			}
			newest := func() map[string]any {
				return s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
			}
			bill := newest()
			if bill["billing_reason"] != "subscription_update" || bill["status"] != "paid" {
				t.Errorf("its invoice is a %v and %v", bill["billing_reason"], bill["status"])
			}
			zeros("its invoice", bill)
			s.Advance(turn.Add(90 * time.Minute))
			if month := newest(); month["billing_reason"] != "subscription_cycle" || month["status"] != "paid" || month["total"] != one.month {
				t.Errorf("the new month is a %v of %v and %v, want %v", month["billing_reason"], month["total"], month["status"], one.month)
			}
		})
	}
}

// TestTooLittleIsAskedOfNoBank: the change is there at once, its bill is paid with nothing, and the
// sum waits on the balance. So the real Stripe did on 2026-12-25.
func TestTooLittleIsAskedOfNoBank(t *testing.T) { // PAY-E27, design E33
	t.Parallel()
	for _, card := range []Card{Asks, Good} {
		s := New(t)
		s.Advance(time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC))
		_, small := s.Sells("Small", 1100, nil)
		_, more := s.Sells("More", 1149, nil)
		customer, sub := s.Bought("org-a", card, small)
		s.Advance(time.Date(2027, time.March, 28, 12, 0, 0, 0, time.UTC))
		is := changesTo(s, sub, more)
		if is["pending_update"] != nil || priceOfIt(is) != more {
			t.Errorf("with %s it waits so: %v, at %v, want it done", card, is["pending_update"], priceOfIt(is))
		}
		bill := s.Does("GET", "invoices", "subscription", sub)["data"].([]any)[0].(map[string]any)
		if bill["status"] != "paid" || bill["amount_paid"] != 0.0 || bill["total"] == 0.0 {
			t.Errorf("with %s its bill is %v, with %v of %v", card, bill["status"], bill["amount_paid"], bill["total"])
		}
		if owes := s.Does("GET", "customers/"+customer)["balance"]; owes != bill["total"] {
			t.Errorf("with %s the balance is %v, want %v", card, owes, bill["total"])
		}
	}
}

// TestAPriceThatIsNotSoldAnyMoreCanBeNoted, whether it was archived before or after that. So the
// real Stripe did on 2026-12-25.
func TestAPriceThatIsNotSoldAnyMoreCanBeNoted(t *testing.T) { // PAY-AC4, PAY-AC14
	t.Parallel()
	for _, before := range []bool{true, false} {
		s := New(t)
		s.Advance(time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC))
		_, big := s.Sells("Big", 3300, nil)
		_, small := s.Sells("Small", 1100, nil)
		_, sub := s.Bought("org-a", Good, big)
		archives := func() { s.Does("POST", "prices/"+small, "active", "false") }
		if before {
			archives()
		}
		k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
		this := k["phases"].([]any)[0].(map[string]any)
		of := func(name string) string { return fmt.Sprintf("%.0f", this[name]) }
		got := s.Does("POST", "subscription_schedules/"+k["id"].(string),
			"phases[0][start_date]", of("start_date"), "phases[0][end_date]", of("end_date"), "phases[0][proration_behavior]", "none", "phases[0][items][0][price]", big, "phases[0][items][0][quantity]", "1",
			"phases[1][proration_behavior]", "none", "phases[1][duration][interval]", "month", "phases[1][duration][interval_count]", "1", "phases[1][items][0][price]", small, "phases[1][items][0][quantity]", "1",
			"end_behavior", "release")
		if got["error"] != nil {
			t.Fatalf("archived before %v: it is refused: %v", before, got["error"])
		}
		if !before {
			archives()
		}
		s.Advance(time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC))
		if is := priceOfIt(s.Does("GET", "subscriptions/"+sub)); is != small {
			t.Errorf("archived before %v: in the new month it is paid at %v, want the one that was noted", before, is)
		}
	}
}

// TestTheNewsOfASchedule: making or releasing one is news of the subscription, with the schedule that it
// had before, and a change of its phases is news of the schedule alone. So the real Stripe did on
// 2026-12-27.
func TestTheNewsOfASchedule(t *testing.T) { // PAY-R15, PAY-AC14
	t.Parallel()
	s := New(t)
	s.Advance(time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC))
	_, big := s.Sells("Big", 3300, nil)
	_, small := s.Sells("Small", 1100, nil)
	_, sub := s.Bought("org-a", Good, big)
	told := len(s.News())
	// tells is the news since the last time: one, of this kind and about this one.
	tells := func(what, kind, about string) (schedule any, before map[string]any) {
		t.Helper()
		all := s.News()[told:]
		told += len(all)
		if len(all) != 1 || all[0].Kind != kind {
			t.Fatalf("%s: the news is %+v, want %s alone", what, all, kind)
		}
		var e struct {
			Data struct {
				Object map[string]any
				Before map[string]any `json:"previous_attributes"`
			}
		}
		if err := json.Unmarshal(all[0].Body, &e); err != nil {
			t.Fatal(err)
		}
		if e.Data.Object["id"] != about {
			t.Errorf("%s: the news is about %v, want %s", what, e.Data.Object["id"], about)
		}
		return e.Data.Object["schedule"], e.Data.Before
	}
	k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
	id := k["id"].(string)
	if is, before := tells("made", "customer.subscription.updated", sub); is != id || !reflect.DeepEqual(before, map[string]any{"schedule": nil}) {
		t.Errorf("made: the subscription has the schedule %v and had %v, want %s and none", is, before, id)
	}
	this := k["phases"].([]any)[0].(map[string]any)
	s.Does("POST", "subscription_schedules/"+id,
		"phases[0][start_date]", fmt.Sprintf("%.0f", this["start_date"]), "phases[0][end_date]", fmt.Sprintf("%.0f", this["end_date"]), "phases[0][proration_behavior]", "none", "phases[0][items][0][price]", big, "phases[0][items][0][quantity]", "1",
		"phases[1][proration_behavior]", "none", "phases[1][duration][interval]", "month", "phases[1][duration][interval_count]", "1", "phases[1][items][0][price]", small, "phases[1][items][0][quantity]", "1",
		"end_behavior", "release")
	tells("its phases changed", "subscription_schedule.updated", id)
	s.Does("POST", "subscription_schedules/"+id+"/release")
	if is, before := tells("released", "customer.subscription.updated", sub); is != nil || !reflect.DeepEqual(before, map[string]any{"schedule": id}) {
		t.Errorf("released: the subscription has the schedule %v and had %v, want none and %s", is, before, id)
	}
}

// TestACardThatIsTakenAway: the subscription goes on naming it for a moment, and then no more. What is
// to be paid without one is refused in these words, and the month counts a try and fails. So the real Stripe answered on 2026-12-25.
func TestACardThatIsTakenAway(t *testing.T) { // PAY-R12, design E11
	t.Parallel()
	s := New(t)
	_, price := s.Sells("Made up", 1100, nil)
	_, dearer := s.Sells("Made up too", 3300, nil)
	customer, subscription := s.Bought("org-1", Good, price)
	kinds := func(from int) (all []string) {
		for _, one := range s.News()[from:] {
			all = append(all, one.Kind)
		}
		return all
	}
	told := len(s.News())
	s.Detaches(customer)
	if got := kinds(told); len(got) != 0 {
		t.Errorf("in that moment it tells %q", got)
	}
	is := s.Does("GET", "subscriptions/"+subscription, "expand[]", "default_payment_method")
	card, _ := is["default_payment_method"].(map[string]any)
	if digits, _ := card["card"].(map[string]any); card["customer"] != nil || digits["last4"] != "4242" {
		t.Errorf("the subscription names the card %v, want it with its digits and no customer", card)
	}
	refused := func(what, code, param string, got map[string]any) {
		t.Helper()
		no, _ := got["error"].(map[string]any)
		is, _ := no["param"].(string)
		if had, _ := no["code"].(string); no["type"] != "invalid_request_error" || had != code || is != param {
			t.Errorf("%s is refused with %v, want the code %q of the field %q", what, no, code, param)
		}
	}
	item := is["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	upgrade := func() map[string]any {
		return s.Does("POST", "subscriptions/"+subscription, "items[0][id]", item, "items[0][price]", dearer,
			"proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
	}
	refused("a dearer price in that moment", "resource_missing", "", upgrade())
	s.Removes(customer)
	if got, want := kinds(told), []string{"payment_method.detached", "customer.subscription.updated"}; !slices.Equal(got, want) {
		t.Errorf("after it Stripe tells %q, want %q", got, want)
	}
	if named := s.Does("GET", "subscriptions/"+subscription)["default_payment_method"]; named != nil {
		t.Errorf("after it the subscription names the card %v", named)
	}
	refused("a dearer price", "resource_missing", "", upgrade())

	told = len(s.News())
	s.Advance(time.Date(s.Now().Year(), s.Now().Month()+1, 1, 12, 0, 0, 0, time.UTC)) // before it is tried again
	open := func() map[string]any {
		all, _ := s.Does("GET", "invoices", "customer", customer, "status", "open")["data"].([]any)
		if len(all) != 1 {
			t.Fatalf("%d invoices are open, want the month", len(all))
		}
		return all[0].(map[string]any)
	}
	if got := kinds(told); !slices.Contains(got, "invoice.payment_failed") {
		t.Errorf("of the month Stripe tells %q", got)
	}
	if n, status := open()["attempt_count"], s.Does("GET", "subscriptions/"+subscription)["status"]; n != 1.0 || status != "past_due" {
		t.Errorf("the month was tried %v times and the subscription is %v", n, status)
	}
	refused("to pay with the card that was taken away", "", "payment_method", s.Does("POST", "invoices/"+open()["id"].(string)+"/pay", "payment_method", card["id"].(string)))
	for range 2 {
		refused("to pay the month", "missing", "card", s.Does("POST", "invoices/"+open()["id"].(string)+"/pay"))
		if n := open()["attempt_count"]; n != 1.0 {
			t.Errorf("after it %v tries are counted, want 1", n)
		}
	}
	month := "invoices/" + open()["id"].(string)
	if got := s.Does("POST", month+"/void"); got["status"] != "void" {
		t.Errorf("closed, the month is %v", got)
	}
	refused("to close it twice", "", "", s.Does("POST", month+"/void"))
	refused("to pay what is closed", "", "", s.Does("POST", month+"/pay"))
}

// TestPaymentPagesOfACustomerThatIsNotThere are refused, the list as a new one, and for one that
// was deleted as for one that never was: so the real Stripe answered on 2026-12-25.
func TestPaymentPagesOfACustomerThatIsNotThere(t *testing.T) { // PAY-AC37, PAY-AC30
	t.Parallel()
	s := New(t)
	_, price := s.Sells("Made up", 1100, nil)
	deleted, _ := s.Bought("org-1", Good, price)
	kept, _ := s.Bought("org-2", Good, price)
	s.Deletes(deleted)
	for what, tt := range map[string]struct {
		got   map[string]any
		param string
	}{
		"the pages of one that never was":      {s.Does("GET", "checkout/sessions", "customer", "cus_never_was"), "customer"},
		"the pages of one that was deleted":    {s.Does("GET", "checkout/sessions", "customer", deleted), "customer"},
		"the open ones of one that never was":  {s.Does("GET", "checkout/sessions", "customer", "cus_never_was", "status", "open"), "customer"},
		"the open ones of one that is deleted": {s.Does("GET", "checkout/sessions", "customer", deleted, "status", "open"), "customer"},
		"a page for one that never was":        {pageOf(s, "cus_never_was", price), "customer"},
		"a page for one that was deleted":      {pageOf(s, deleted, price), "customer"},
		"a page for a price that never was":    {pageOf(s, kept, "price_never_was"), "line_items[0][price]"},
	} {
		no, _ := tt.got["error"].(map[string]any)
		if no["code"] != "resource_missing" || no["param"] != tt.param || no["type"] != "invalid_request_error" {
			t.Errorf("%s: refused with %v, want resource_missing for %s", what, no, tt.param)
		}
	}
	if all, _ := s.Does("GET", "checkout/sessions", "customer", kept)["data"].([]any); len(all) != 1 {
		t.Errorf("the pages of a customer that is there are %v, want the one they paid on", all)
	}
}

// TestADisputeThatWasWonLeavesItsMark: the dispute says "won", and the charge says "disputed" for
// good, as Stripe answered (planning/research/phase-3-stripe.md, the last line).
func TestADisputeThatWasWonLeavesItsMark(t *testing.T) { // PAY-R16, design E32, third review M3
	t.Parallel()
	for how, wins := range map[string]func(s *Stripe, customer, dispute string){
		"with evidence": func(s *Stripe, _, dispute string) {
			s.Does("POST", "disputes/"+dispute, "evidence[uncategorized_text]", "winning_evidence")
		},
		"as the bank decides": func(s *Stripe, customer, _ string) { s.Decides(customer, "won") },
	} {
		s := New(t)
		_, plan := s.Sells("Harbour", 1000, nil)
		customer, _ := s.Bought("org-a", Disputed, plan)
		one := func(where string, form ...string) map[string]any {
			t.Helper()
			all, _ := s.Does("GET", where, form...)["data"].([]any)
			if len(all) != 1 {
				t.Fatalf("%s: of %s there are %d, want one", how, where, len(all))
			}
			return all[0].(map[string]any)
		}
		charge := one("charges", "customer", customer)
		if is := one("disputes", "charge", charge["id"].(string)); is["status"] != "needs_response" {
			t.Errorf("%s: at first the dispute is %v", how, is["status"])
		}
		wins(s, customer, one("disputes", "charge", charge["id"].(string))["id"].(string))
		if is := one("disputes", "payment_intent", charge["payment_intent"].(string)); is["status"] != "won" {
			t.Errorf("%s: the dispute is %v, want won", how, is["status"])
		}
		if is := one("charges", "customer", customer); is["disputed"] != true || is["amount_refunded"] != charge["amount_refunded"] {
			t.Errorf("%s: won, the charge says disputed %v and %v given back", how, is["disputed"], is["amount_refunded"])
		}
	}
}

// TestAPaymentIsDisputedAndDecidedLater, of two the one that is named: a dispute has one movement of the
// money, and once it is won a second one, of the moment at which it was won, with the first as it was. So
// the real Stripe answered on 2026-12-27 (planning/research/phase-3-stripe.md).
func TestAPaymentIsDisputedAndDecidedLater(t *testing.T) { // PAY-D10, design E32, T27 O1
	t.Parallel()
	for status, back := range map[string]bool{"won": true, "lost": false, "under_review": false} {
		s := New(t)
		_, small := s.Sells("Harbour", 1000, nil)
		customer, _ := s.Bought("org-a", Good, small)
		s.Bought("org-b", Disputed, small)
		of := func() (all []map[string]any) {
			rows, _ := s.Does("GET", "charges", "customer", customer)["data"].([]any)
			charge := rows[0].(map[string]any)["id"].(string)
			rows, _ = s.Does("GET", "disputes", "charge", charge)["data"].([]any)
			for _, one := range rows {
				all = append(all, one.(map[string]any))
			}
			return all
		}
		moved := func(d map[string]any) (all []string) {
			rows, _ := d["balance_transactions"].([]any)
			for _, one := range rows {
				is := one.(map[string]any)
				all = append(all, fmt.Sprint(is["amount"], " ", is["type"], " ", is["reporting_category"], " ", int64(is["created"].(float64))))
			}
			return all
		}
		rows, _ := s.Does("GET", "charges", "customer", customer)["data"].([]any)
		charge := rows[0].(map[string]any)["id"].(string)
		if got := of(); len(got) != 0 {
			t.Fatalf("before it is disputed there are %v", got)
		}
		opened := s.Now().Add(26 * time.Hour).Truncate(time.Second)
		won := opened.Add(50 * time.Hour)
		s.Advance(opened)
		s.Disputes(charge)
		sum := int64(math.Round(rows[0].(map[string]any)["amount"].(float64) * 0.96)) // as of one that is disputed at once
		want := []string{fmt.Sprint(-sum, " adjustment dispute ", opened.Unix())}
		if got := of(); len(got) != 1 || got[0]["status"] != "needs_response" || !slices.Equal(moved(got[0]), want) || got[0]["created"] != float64(opened.Unix()) {
			t.Fatalf("disputed later there is %v, want one that moved %q", got, want)
		}
		s.Advance(won)
		s.DecidesOf(charge, status)
		if back {
			want = append(want, fmt.Sprint(sum, " adjustment dispute_reversal ", won.Unix()))
		}
		got := of()[0]
		if got["status"] != status || !slices.Equal(moved(got), want) || got["created"] != float64(opened.Unix()) {
			t.Errorf("%s: it is %v and moved %q, want %q, and the day that it was opened", status, got["status"], moved(got), want)
		}
	}
}

// TestAPaymentIsPaidBackOnceItsDisputeIsWon: a part and then all that was left, as Stripe did it
// (planning/research/phase-3-stripe.md, the last line). While it is open, and once it is lost, a
// part is refused.
func TestAPaymentIsPaidBackOnceItsDisputeIsWon(t *testing.T) { // PAY-R16, design E32
	t.Parallel()
	for status, won := range map[string]bool{"won": true, "warning_closed": true, "warning_needs_response": true, "warning_under_review": true, "lost": false, "needs_response": false, "under_review": false} {
		s := New(t)
		_, plan := s.Sells("Harbour", 1000, nil)
		customer, _ := s.Bought("org-a", Disputed, plan)
		charge := func() map[string]any {
			all, _ := s.Does("GET", "charges", "customer", customer)["data"].([]any)
			return all[0].(map[string]any)
		}
		was := charge()
		if status != "needs_response" {
			s.Decides(customer, status)
		}
		part := s.Does("POST", "refunds", "payment_intent", was["payment_intent"].(string), "amount", "50")
		if !won {
			if no, _ := part["error"].(map[string]any); no["code"] != "charge_disputed" || charge()["amount_refunded"] != was["amount_refunded"] {
				t.Errorf("%s: a part is answered %v, and %v is given back", status, part, charge()["amount_refunded"])
			}
			continue
		}
		rest := s.Does("POST", "refunds", "payment_intent", was["payment_intent"].(string))
		if is := charge(); part["amount"] != 50.0 || rest["amount"] != was["amount"].(float64)-50 || is["refunded"] != true || is["disputed"] != true {
			t.Errorf("%s: a part gives %v and the rest %v of %v, and the charge is refunded %v", status, part["amount"], rest["amount"], was["amount"], is["refunded"])
		}
	}
}

// TestWhatIsPutBack: after a change that was given back Stripe goes on counting it as paid. Put back
// with "none" the same change costs nothing. With "create_prorations" two lines wait for the next
// invoice, with which it costs nothing either, and once they are deleted it costs what it did. So
// the real Stripe answered on 2026-12-25 (planning/research/phase-3-stripe.md).
func TestWhatIsPutBack(t *testing.T) { // PAY-AC29, T27 H4
	t.Parallel()
	for how, want := range map[string]struct{ lines int }{"none": {0}, "create_prorations": {2}} {
		s := New(t)
		s.Advance(time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC))
		_, small := s.Sells("Small", 1100, nil)
		_, big := s.Sells("Big", 3300, nil)
		customer, sub := s.Bought("org-a", Good, small)
		item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
		costs := func() float64 {
			return s.Does("POST", "invoices/create_preview", "subscription", sub, "subscription_details[items][0][id]", item, "subscription_details[items][0][price]", big, "subscription_details[proration_behavior]", "always_invoice")["amount_due"].(float64)
		}
		waits := func() (ids []string) {
			for _, one := range s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any) {
				ids = append(ids, one.(map[string]any)["id"].(string))
			}
			return ids
		}
		before := costs()
		s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", big, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
		s.Does("POST", "refunds", "payment_intent", s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)["payment_intent"].(string))
		s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", small, "proration_behavior", how)
		if is := priceOfIt(s.Does("GET", "subscriptions/"+sub)); is != small {
			t.Errorf("put back with %s it is for %v", how, is)
		}
		if got := costs(); got != 0 {
			t.Errorf("put back with %s the same change costs %v, want nothing", how, got)
		}
		lines := waits()
		if len(lines) != want.lines {
			t.Errorf("put back with %s %d lines wait, want %d", how, len(lines), want.lines)
		}
		for _, one := range lines {
			if got := s.Does("DELETE", "invoiceitems/"+one); got["deleted"] != true {
				t.Errorf("a line that waits is not deleted: %v", got)
			}
			if got, _ := s.Does("DELETE", "invoiceitems/"+one)["error"].(map[string]any); got["code"] != "resource_missing" {
				t.Errorf("deleted twice it is %v", got)
			}
		}
		if got := costs(); how != "none" && got != before {
			t.Errorf("with its lines deleted the same change costs %v, want %v", got, before)
		}
		s.Advance(time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC))
		if got := s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)["amount"]; got != 1100.0 {
			t.Errorf("put back with %s the 1st takes %v, want 1100", how, got)
		}
	}
}

// TestAnUpdateTakesNoPriceThatIsOffSale, nor one of a product that is, though it was there before,
// and a preview says no sum for it. Only of a price it says which field is wrong.
// So the real Stripe answered on 2026-12-25.
func TestAnUpdateTakesNoPriceThatIsOffSale(t *testing.T) { // PAY-AC4, T27 H5
	t.Parallel()
	for _, which := range []string{"price", "product"} {
		s := New(t)
		product, small := s.Sells("Small", 1100, nil)
		_, big := s.Sells("Big", 3300, nil)
		_, sub := s.Bought("org-a", Good, small)
		item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
		s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", big, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
		if which == "price" {
			s.Does("POST", "prices/"+small, "active", "false")
		} else {
			s.Does("POST", "products/"+product, "active", "false")
		}
		for field, got := range map[string]map[string]any{
			"items[0][price]": s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", small, "proration_behavior", "create_prorations"),
			"subscription_details[items][0][price]": s.Does("POST", "invoices/create_preview", "subscription", sub, "subscription_details[items][0][id]", item,
				"subscription_details[items][0][price]", small, "subscription_details[proration_behavior]", "always_invoice"),
		} {
			no, _ := got["error"].(map[string]any)
			if says, _ := no["message"].(string); !strings.HasPrefix(says, "The price specified is inactive.") || no["type"] != "invalid_request_error" {
				t.Errorf("with its %s off sale it is answered %v", which, no)
			}
			if param, _ := no["param"].(string); (param == field) != (which == "price") || which == "product" && param != "" {
				t.Errorf("with its %s off sale it names the field %q, and it was in %q", which, param, field)
			}
		}
	}
}

// TestAnUnpaidMonthTakesWhatIsNoted: an end that is taken back, and a smaller plan that is released, as Stripe did it
// (planning/research/phase-3-stripe.md, the last line). It stays past_due, and what is owed stays as it was.
func TestAnUnpaidMonthTakesWhatIsNoted(t *testing.T) { // PAY-R12, design E9 and E11
	t.Parallel()
	s := New(t)
	_, big := s.Sells("Harbour", 2000, nil)
	_, small := s.Sells("Quay", 1000, nil)
	customer, subscription := s.Bought("org-a", Good, big)
	setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
	s.Picks(s.Does("POST", "billing_portal/sessions", "customer", customer, "configuration", setting)["url"].(string), Refused)
	s.Advance(time.Date(s.Now().Year(), s.Now().Month()+1, 1, 12, 0, 0, 0, time.UTC))
	sub := func() map[string]any { return s.Does("GET", "subscriptions/"+subscription) }
	owed := func() string {
		all, _ := s.Does("GET", "invoices", "customer", customer, "status", "open")["data"].([]any)
		if len(all) != 1 {
			t.Fatalf("there are %d open invoices, want the month's", len(all))
		}
		one := all[0].(map[string]any)
		return fmt.Sprint(one["id"], one["amount_due"], one["attempt_count"])
	}
	was := owed()
	stays := func(what string, ends, noted bool) {
		t.Helper()
		if is := sub(); is["status"] != "past_due" || (is["cancel_at"] != nil) != ends || (is["schedule"] != nil) != noted || owed() != was {
			t.Errorf("%s it is %v, ends at %v, has the schedule %v, and owed is %s, before %s", what, is["status"], is["cancel_at"], is["schedule"], owed(), was)
		}
	}
	stays("at first", false, false)
	s.Does("POST", "subscriptions/"+subscription, "cancel_at_period_end", "true")
	stays("cancelled", true, false)
	s.Does("POST", "subscriptions/"+subscription, "cancel_at_period_end", "false")
	stays("taken back", false, false)
	k := s.Does("POST", "subscription_schedules", "from_subscription", subscription)
	first := k["phases"].([]any)[0].(map[string]any)
	s.Does("POST", "subscription_schedules/"+k["id"].(string), "end_behavior", "release",
		"phases[0][items][0][price]", big, "phases[0][items][0][quantity]", "1", "phases[0][start_date]", fmt.Sprintf("%.0f", first["start_date"]), "phases[0][end_date]", fmt.Sprintf("%.0f", first["end_date"]),
		"phases[1][items][0][price]", small, "phases[1][items][0][quantity]", "1", "phases[1][duration][interval]", "month", "phases[1][proration_behavior]", "none")
	stays("with a smaller plan noted", false, true)
	s.Does("POST", "subscription_schedules/"+k["id"].(string)+"/release")
	stays("released", false, false)
}
