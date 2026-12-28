package stripetest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// What somebody does by hand at Stripe, as the real one answered on 2026-12-27: an end for a later
// month, a month that is given up, a customer that is deleted, a discount.

// theFirst is the turn of that month at Stripe.
func theFirst(m time.Month) time.Time { return time.Date(2027, m, 1, 10, 0, 0, 0, time.UTC) }

func ofIt(s *Stripe, what, sub string) []any {
	all, _ := s.Does("GET", what, "subscription", sub)["data"].([]any)
	return all
}

func TestAnEndForALaterMonth(t *testing.T) { // PAY-AC14, phase 3 M1
	t.Parallel()
	end := func(m time.Month) string { return fmt.Sprint(theFirst(m).Unix()) }
	for _, one := range []struct {
		name  string
		then  []string
		month time.Month // in which it ends
		atEnd bool
	}{
		{"by itself", nil, time.June, false},
		{"then the end of the month", []string{"cancel_at_period_end", "true"}, time.April, true},
		{"then that moment", []string{"cancel_at", end(time.April)}, time.April, false},
		{"then the first that is possible", []string{"cancel_at", "min_period_end"}, time.April, false},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, price := s.Sells("Harbour", 1100, nil)
			_, sub := s.Bought("org-a", Good, price)
			is := s.Does("POST", "subscriptions/"+sub, "cancel_at", end(time.June), "proration_behavior", "none")
			if one.then != nil {
				is = s.Does("POST", "subscriptions/"+sub, one.then...)
			}
			if is["status"] != "active" || is["cancel_at"] != float64(theFirst(one.month).Unix()) || is["cancel_at_period_end"] != one.atEnd {
				t.Errorf("it is %v, ends at %v, at the end of the month: %v", is["status"], is["cancel_at"], is["cancel_at_period_end"])
			}
			s.Advance(theFirst(one.month).Add(-time.Second))
			if is := s.Does("GET", "subscriptions/"+sub); is["status"] != "active" {
				t.Errorf("a second before it is %v", is["status"])
			}
			s.Advance(theFirst(one.month).Add(2 * time.Hour))
			if is := s.Does("GET", "subscriptions/"+sub); is["status"] != "canceled" || is["ended_at"] != float64(theFirst(one.month).Unix()) {
				t.Errorf("after it it is %v, ended at %v", is["status"], is["ended_at"])
			}
			if n, want := len(ofIt(s, "invoices", sub)), int(one.month-time.March); n != want {
				t.Errorf("%d months were asked for, want %d", n, want)
			}
		})
	}
}

// TestAnEndForALaterMonthIsTakenBack, by itself and with the end of the month put over it: it goes on.
func TestAnEndForALaterMonthIsTakenBack(t *testing.T) { // PAY-AC14, phase 3 M1
	t.Parallel()
	for name, over := range map[string]bool{"by itself": false, "with the end of the month over it": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, price := s.Sells("Harbour", 1100, nil)
			_, sub := s.Bought("org-a", Good, price)
			s.Does("POST", "subscriptions/"+sub, "cancel_at", fmt.Sprint(theFirst(time.May).Unix()))
			if over {
				s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "true")
			}
			is := s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "false")
			if is["status"] != "active" || is["cancel_at"] != nil || is["cancel_at_period_end"] != false {
				t.Errorf("it is %v, ends at %v, at the end of the month: %v, want no end", is["status"], is["cancel_at"], is["cancel_at_period_end"])
			}
			s.Advance(theFirst(time.June).Add(2 * time.Hour))
			if is := s.Does("GET", "subscriptions/"+sub); is["status"] != "active" || len(ofIt(s, "invoices", sub)) != 4 {
				t.Errorf("in June it is %v with %d invoices, want active with 4", is["status"], len(ofIt(s, "invoices", sub)))
			}
		})
	}
}

// TestWhatIsNotedOverAnEndForALaterMonth: the schedule goes up to that end and would end it. With our phases,
// released after them, there is no end any more.
func TestWhatIsNotedOverAnEndForALaterMonth(t *testing.T) { // PAY-R8, phase 3 M1
	t.Parallel()
	s := New(t)
	s.Advance(theFirst(time.March))
	_, big := s.Sells("Lake", 3300, nil)
	_, small := s.Sells("Harbour", 1100, nil)
	_, sub := s.Bought("org-a", Good, big)
	unix := func(m time.Month) float64 { return float64(theFirst(m).Unix()) }
	s.Does("POST", "subscriptions/"+sub, "cancel_at", fmt.Sprint(theFirst(time.May).Unix()))
	k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
	phases, _ := k["phases"].([]any)
	if len(phases) != 1 || phases[0].(map[string]any)["end_date"] != unix(time.May) || k["end_behavior"] != "cancel" {
		t.Fatalf("it is made with %q and %v, want cancel and one phase until May 1", k["end_behavior"], phases)
	}
	from := fmt.Sprintf("%.0f", phases[0].(map[string]any)["start_date"])
	k = s.Does("POST", "subscription_schedules/"+k["id"].(string), "end_behavior", "release",
		"phases[0][start_date]", from, "phases[0][end_date]", fmt.Sprint(theFirst(time.April).Unix()), "phases[0][proration_behavior]", "none", "phases[0][items][0][price]", big, "phases[0][items][0][quantity]", "1",
		"phases[1][proration_behavior]", "none", "phases[1][duration][interval]", "month", "phases[1][duration][interval_count]", "1", "phases[1][items][0][price]", small, "phases[1][items][0][quantity]", "1")
	if is := s.Does("GET", "subscriptions/"+sub); k["end_behavior"] != "release" || is["cancel_at"] != nil || is["cancel_at_period_end"] != false {
		t.Errorf("with the phases it is %q and the subscription ends at %v", k["end_behavior"], is["cancel_at"])
	}
	s.Advance(theFirst(time.June).Add(2 * time.Hour))
	var sums []any
	for _, i := range ofIt(s, "invoices", sub) {
		sums = append(sums, i.(map[string]any)["amount_paid"])
	}
	if is := s.Does("GET", "subscriptions/"+sub); is["status"] != "active" || fmt.Sprint(sums) != "[1100 1100 1100 3300]" {
		t.Errorf("in June it is %v and %v were paid, want active and three months of the smaller one", is["status"], sums)
	}
}

func TestWhatWasNotTriedFailsTheTest(t *testing.T) { // phase 3 M1
	t.Parallel()
	early, june := fmt.Sprint(theFirst(time.March).AddDate(0, 0, 9).Unix()), fmt.Sprint(theFirst(time.June).Unix())
	for _, one := range []struct {
		name, says string
		does       func(s *Stripe, sub string)
	}{
		{"an end within the month", "for the end of the month or later", func(s *Stripe, sub string) { s.Does("POST", "subscriptions/"+sub, "cancel_at", early) }},
		{"an end with a change", "by itself", func(s *Stripe, sub string) {
			s.Does("POST", "subscriptions/"+sub, "cancel_at", june, "cancel_at_period_end", "true")
		}},
		{"a discount on more than two lines", "one or two lines", func(s *Stripe, _ string) {
			_, plan := s.Sells("Lake", 1200, nil)
			_, more := s.Sells("Mail", 700, nil)
			_, third := s.Sells("Seats", 300, nil)
			_, all := s.Bought("org-b", Good, plan, more, third)
			s.Discounts(all, 400)
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
		}},
		{"a schedule over a later end that is let go", "to release a schedule", func(s *Stripe, sub string) {
			s.Does("POST", "subscriptions/"+sub, "cancel_at", june)
			s.Does("POST", "subscription_schedules/"+s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)+"/release")
		}},
		{"a month that turns under it", "a turn under a schedule", func(s *Stripe, sub string) {
			s.Does("POST", "subscriptions/"+sub, "cancel_at", june)
			s.Does("POST", "subscription_schedules", "from_subscription", sub)
			s.Advance(theFirst(time.April))
		}},
		{"a tax code", "the tax code", func(s *Stripe, _ string) { s.Does("POST", "products", "name", "Lake", "tax_code", "txcd_madeup") }},
		{"a subscription with what has no tax code", "that has the tax code", func(s *Stripe, sub string) {
			product, price := s.Sells("Lake", 1200, nil)
			s.NeverTaxed(product)
			s.Does("POST", "invoices/create_preview", "subscription", sub, "subscription_details[items][0][price]", price)
		}},
		{"an end within a later month", "a short one", func(s *Stripe, sub string) {
			s.Does("POST", "subscriptions/"+sub, "cancel_at", fmt.Sprint(theFirst(time.April).AddDate(0, 0, 9).Unix()))
			s.Advance(theFirst(time.April))
		}},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			w := &watched{TB: t}
			s := New(w)
			s.Advance(theFirst(time.March))
			_, price := s.Sells("Harbour", 1100, nil)
			_, sub := s.Bought("org-a", Good, price)
			if one.does(s, sub); !strings.Contains(fmt.Sprint(w.said), one.says) {
				t.Errorf("it says %q, want something of %q", w.said, one.says)
			}
		})
	}
}

// TestAMonthThatIsGivenUp: whoever works in Stripe voids the month that is missing, or marks it as
// uncollectible. The subscription is active at once, and goes on so.
func TestAMonthThatIsGivenUp(t *testing.T) { // PAY-R12, design E9, phase 3 M4
	t.Parallel()
	for _, one := range []struct{ how, status string }{{"void", "void"}, {"mark_uncollectible", "uncollectible"}} {
		t.Run(one.how, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, price := s.Sells("Harbour", 1100, nil)
			customer, sub := s.Bought("org-a", Good, price)
			setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
			picks := func(card Card) {
				s.Picks(s.Does("POST", "billing_portal/sessions", "customer", customer, "configuration", setting)["url"].(string), card)
			}
			picks(Refused)
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			late := s.Does("GET", "subscriptions/"+sub)
			if late["status"] != "past_due" {
				t.Fatalf("a month that is refused has it %v", late["status"])
			}
			told := len(s.News())
			i := s.Does("POST", "invoices/"+late["latest_invoice"].(string)+"/"+one.how)
			if i["status"] != one.status || i["amount_paid"] != 0.0 {
				t.Errorf("the invoice is %v with %v paid", i["status"], i["amount_paid"])
			}
			stays := func(when string) {
				t.Helper()
				is := s.Does("GET", "subscriptions/"+sub)
				month := func(of map[string]any) any {
					return of["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["current_period_end"]
				}
				if all := ofIt(s, "invoices", sub); is["status"] != "active" || month(is) != month(late) || len(all) != 2 || all[0].(map[string]any)["status"] != one.status {
					t.Errorf("%s it is %v until %v, want active until %v, with the invoices %v", when, is["status"], month(is), month(late), all)
				}
			}
			stays("at once")
			if news := s.News()[told:]; len(news) != 2 || news[1].Kind != "customer.subscription.updated" {
				t.Errorf("the news of it is %v", news)
			}
			s.Advance(s.Now().AddDate(0, 0, 15))
			stays("15 days later")
			picks(Good)
			s.Advance(theFirst(time.May).Add(2 * time.Hour))
			if month := ofIt(s, "invoices", sub)[0].(map[string]any); month["status"] != "paid" || month["amount_paid"] != 1100.0 {
				t.Errorf("the next month is %v with %v paid", month["status"], month["amount_paid"])
			}
		})
	}
	t.Run("one that has ended stays ended", func(t *testing.T) {
		t.Parallel()
		s := New(t)
		s.Advance(theFirst(time.March))
		_, price := s.Sells("Harbour", 1100, nil)
		customer, sub := s.Bought("org-a", Good, price)
		s.Detaches(customer)
		s.Advance(theFirst(time.April).Add(2 * time.Hour))
		s.Does("DELETE", "subscriptions/"+sub)
		s.Does("POST", "invoices/"+s.Does("GET", "subscriptions/"+sub)["latest_invoice"].(string)+"/void")
		if is := s.Does("GET", "subscriptions/"+sub); is["status"] != "canceled" {
			t.Errorf("it is %v once its month is voided", is["status"])
		}
	})
}

// TestTheKeyOfADeletedCustomerGivesItBack: only a key of its own makes a new one.
func TestTheKeyOfADeletedCustomerGivesItBack(t *testing.T) { // PAY-AC37, phase 3 M2
	t.Parallel()
	s := New(t)
	_, price := s.Sells("Harbour", 1100, nil)
	setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
	makes := func(key string) (id, body string) {
		t.Helper()
		status, body, err := try(t.Context(), s, "POST", "/v1/customers", key, "email", "ada@example.com")
		if status != 200 || err != nil {
			t.Fatalf("a customer is answered %d %v", status, err)
		}
		_, rest, _ := strings.Cut(body, `"cus_`)
		id, _, _ = strings.Cut(rest, `"`)
		return "cus_" + id, body
	}
	first, _ := makes("a key")
	s.Deletes(first)
	if again, body := makes("a key"); again != first || strings.Contains(body, "deleted") {
		t.Errorf("the same key gives %s, want %s without a word that it was deleted: %s", again, first, body)
	}
	if other, _ := makes("another key"); other == first {
		t.Error("a new key gives the deleted one")
	}
	for _, no := range []map[string]any{
		pageOf(s, first, price),
		s.Does("POST", "billing_portal/sessions", "customer", first, "configuration", setting),
	} {
		if why, _ := no["error"].(map[string]any); why["code"] != "resource_missing" || why["param"] != "customer" {
			t.Errorf("a page for the deleted one: %v", no)
		}
	}
}

// TestWhatHasNoTaxCodeIsNotSold, nor what has one that isn't right for Managed Payments. The key of such a request is
// used up: once the product is mended, that key gets the same refusal for a day, and a new one the page.
func TestWhatHasNoTaxCodeIsNotSold(t *testing.T) { // PAY-R9, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for what, one := range map[string]struct {
		breaks func(s *Stripe, product string)
		says   string
	}{
		"none":                {func(s *Stripe, product string) { s.NeverTaxed(product) }, "the product tax code is missing"},
		"services in general": {func(s *Stripe, product string) { s.Does("POST", "products/"+product, "tax_code", Untaxed) }, "ineligible for Managed Payments"},
		"goods in general":    {func(s *Stripe, product string) { s.Does("POST", "products/"+product, "tax_code", "txcd_99999999") }, "ineligible for Managed Payments"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			_, price := s.Sells("Harbour", 1100, nil)
			product, more := s.Sells("Mail", 700, nil)
			one.breaks(s, product)
			customer, _ := s.Does("POST", "customers", "email", "ada@example.com")["id"].(string)
			page := func(key string) (int, string, bool) {
				t.Helper()
				form := []string{"mode", "subscription", "customer", customer, "managed_payments[enabled]", "true", "line_items[0][price]", price, "line_items[1][price]", more,
					"subscription_data[billing_cycle_anchor_config][day_of_month]", "1", "subscription_data[billing_cycle_anchor_config][hour]", "10", "subscription_data[proration_behavior]", "create_prorations"}
				status, body, err := try(t.Context(), s, "POST", "/v1/checkout/sessions", key, form...)
				if err != nil {
					t.Fatal(err)
				}
				return status, body, strings.Contains(body, `"code"`) || strings.Contains(body, `"param"`)
			}
			refused := func(when, key string) {
				t.Helper()
				if status, body, named := page(key); status != 400 || !strings.Contains(body, one.says) || !strings.Contains(body, `"invalid_request_error"`) || named {
					t.Errorf("%s it is answered %d, want 400 without a code or a field: %s", when, status, body)
				}
			}
			refused("at first", "a key")
			s.Does("POST", "products/"+product, "tax_code", Taxed)
			refused("mended, by the same key", "a key")
			if status, body, _ := page("another key"); status != 200 {
				t.Errorf("mended, by a new key it is answered %d: %s", status, body)
			}
			s.Advance(s.Now().Add(24*time.Hour - time.Second))
			refused("almost a day later, by the same key", "a key")
			s.Advance(s.Now().Add(time.Second))
			if status, body, _ := page("a key"); status != 200 {
				t.Errorf("a day later it is answered %d: %s", status, body)
			}
		})
	}
}

func TestADiscountIsTakenOffEachMonth(t *testing.T) { // phase 3 M8
	t.Parallel()
	s := New(t)
	s.Advance(theFirst(time.March))
	_, price := s.Sells("Harbour", 1100, nil)
	_, sub := s.Bought("org-a", Good, price)
	s.Discounts(sub, 550)
	s.Advance(theFirst(time.May).Add(2 * time.Hour))
	all := ofIt(s, "invoices", sub)
	if len(all) != 3 {
		t.Fatalf("there are %d invoices, want 3", len(all))
	}
	for n, off := range []float64{550, 550, 0} { // the newest first
		i := all[n].(map[string]any)
		first := i["lines"].(map[string]any)["data"].([]any)[0].(map[string]any)
		line := first["amount"]
		said := func(rows any) (cents float64) {
			all, _ := rows.([]any)
			for _, row := range all {
				cents += row.(map[string]any)["amount"].(float64)
			}
			return cents
		}
		says := said(i["total_discount_amounts"])
		if of := said(first["discount_amounts"]); of != off || i["starting_balance"] != 0.0 || i["ending_balance"] != 0.0 {
			t.Errorf("invoice %d has a line that says %v was taken off, want %v, and a balance of %v before and %v after, want none", n, of, off, i["starting_balance"], i["ending_balance"])
		}
		if line != 1100.0 || i["subtotal"] != 1100.0 || i["total"] != 1100-off || i["amount_paid"] != 1100-off || says != off {
			t.Errorf("invoice %d has a line of %v, %v before and %v after the discount, %v paid, and says %v was taken off", n, line, i["subtotal"], i["total"], i["amount_paid"], says)
		}
	}
}

// TestADiscountOnTwoLinesIsShared in proportion to them, rounded, with the right sum.
func TestADiscountOnTwoLinesIsShared(t *testing.T) { // phase 3 M8
	t.Parallel()
	for _, one := range []struct {
		off    int64
		shares string
	}{{900, "1100:550 700:350"}, {1000, "1100:611 700:389"}} {
		t.Run(fmt.Sprint(one.off), func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, plan := s.Sells("Harbour", 1100, nil)
			_, mail := s.Sells("Mail", 700, nil)
			_, sub := s.Bought("org-a", Good, plan, mail)
			s.Discounts(sub, one.off)
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			i := ofIt(s, "invoices", sub)[0].(map[string]any)
			var shares []string
			for _, row := range i["lines"].(map[string]any)["data"].([]any) {
				line := row.(map[string]any)
				shares = append(shares, fmt.Sprintf("%v:%v", line["amount"], line["discount_amounts"].([]any)[0].(map[string]any)["amount"]))
			}
			all := i["total_discount_amounts"].([]any)[0].(map[string]any)["amount"]
			if left := float64(1800 - one.off); i["subtotal"] != 1800.0 || i["total"] != left || i["amount_paid"] != left || all != float64(one.off) {
				t.Errorf("of %v it asks for %v and has %v, with %v taken off, want %v", i["subtotal"], i["total"], i["amount_paid"], all, left)
			}
			if got := strings.Join(shares, " "); got != one.shares {
				t.Errorf("the lines and their shares are %q, want %q", got, one.shares)
			}
		})
	}
}

// TestARequestThatLandsLate: whoever asked gives up, and Stripe does it all the same. Meanwhile the same key is
// in use, and after it the answer is the one it would have had.
func TestARequestThatLandsLate(t *testing.T) { // PAY-AC10, phase 3 M7, as recorded in keys.json
	t.Parallel()
	s := New(t)
	lands := s.Late("POST /v1/customers", "email")
	ctx, cancel := context.WithCancel(t.Context())
	gone := make(chan error, 1)
	go func() {
		_, _, err := try(ctx, s, "POST", "/v1/customers", "a key", "email", "ada@example.com")
		gone <- err
	}()
	for end := time.Now().Add(10 * time.Second); len(s.Asked()) == 0; {
		if time.Now().After(end) {
			t.Fatal("the request never came")
		}
		time.Sleep(time.Millisecond)
	}
	if status, _, err := try(t.Context(), s, "POST", "/v1/customers", "a key", "email", "ada@example.com"); status != 409 || err != nil {
		t.Errorf("the same key meanwhile is answered %d %v, want 409", status, err)
	}
	cancel()
	if err := <-gone; !errors.Is(err, context.Canceled) {
		t.Errorf("whoever gave up has %v", err)
	}
	if n := customers(s); n != 0 {
		t.Errorf("before it lands there are %d customers", n)
	}
	lands()
	if n := customers(s); n != 1 {
		t.Errorf("once it has landed there are %d customers, want 1", n)
	}
	if status, _, err := try(t.Context(), s, "POST", "/v1/customers", "a key", "email", "ada@example.com"); status != 200 || err != nil || customers(s) != 1 {
		t.Errorf("asked again it is %d %v with %d customers, want the one", status, err, customers(s))
	}
}
