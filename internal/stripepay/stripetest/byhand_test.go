package stripetest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
		{"a page for what has another tax code since", "to pay on a page", func(s *Stripe, _ string) {
			product, price := s.Sells("Lake", 1200, nil)
			page := pageFor(s, price)["url"].(string)
			s.Does("POST", "products/"+product, "tax_code", Untaxed)
			if err := s.Pays(page, Good); err != nil {
				panic(err)
			}
		}},
		{"what was sold and never had a tax code", "was sold", func(s *Stripe, sub string) {
			of := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)
			s.NeverTaxed(of["price"].(map[string]any)["product"].(string))
		}},
		{"what costs nothing and has no tax code, beside what is paid", "without a right tax code", func(s *Stripe, sub string) {
			_, price := s.Sells("Lake", 0, nil)
			_ = s.Does("POST", "subscriptions/"+sub, "items[0][price]", price, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete")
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
			picks := func(card Card) { s.picks(customer, card) }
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

// TestASubscriptionDoesNotGetWhatIsNotSold: it refuses a bigger plan, an extra and a note for the 1st, each with nothing
// done, though its preview had a sum. The key of such a request is used up here too.
func TestASubscriptionDoesNotGetWhatIsNotSold(t *testing.T) { // PAY-AC13, PAY-R8, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	const none, wrong = "the product tax code is missing", "this product tax code is ineligible for Managed Payments"
	for what, one := range map[string]struct {
		breaks func(s *Stripe, product string)
		says   string // to a change, and to a schedule it is always the second
	}{
		"none":                {func(s *Stripe, product string) { s.NeverTaxed(product) }, none},
		"services in general": {func(s *Stripe, product string) { s.Does("POST", "products/"+product, "tax_code", Untaxed) }, wrong},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Harbour", 1100, nil)
			product, price := s.Sells("Lake", 3300, nil)
			_, sub := s.Bought("org-a", Good, has)
			one.breaks(s, product)
			item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
			if got := s.Does("POST", "invoices/create_preview", "subscription", sub, "subscription_details[proration_behavior]", "always_invoice", "subscription_details[items][0][id]", item, "subscription_details[items][0][price]", price); got["total"] != 2200.0 {
				t.Errorf("its preview is %v, want 2200", got["total"])
			}
			refused := func(when, says, key, where string, form ...string) {
				t.Helper()
				status, body, err := try(t.Context(), s, "POST", "/v1/"+where, key, form...)
				if err != nil {
					t.Fatal(err)
				}
				if status != 400 || !strings.Contains(body, says) || !strings.Contains(body, `"invalid_request_error"`) || strings.Contains(body, `"code"`) || strings.Contains(body, `"param"`) {
					t.Errorf("%s it is answered %d, want 400 %q without a code or a field: %s", when, status, says, body)
				}
			}
			is := func(when string, price string, invoices int) {
				t.Helper()
				rows := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)
				if got := rows[0].(map[string]any)["price"].(map[string]any)["id"]; len(rows) != 1 || got != price || len(ofIt(s, "invoices", sub)) != invoices {
					t.Errorf("%s it has %d rows, the first of %v, and %d invoices, want one of %s and %d", when, len(rows), got, len(ofIt(s, "invoices", sub)), price, invoices)
				}
			}
			bigger := []string{"items[0][id]", item, "items[0][price]", price, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete"}
			refused("a bigger plan:", "Invalid subscription_items[0]: "+one.says, "bigger", "subscriptions/"+sub, bigger...)
			refused("an extra:", "Invalid subscription_items[0]: "+one.says, "extra", "subscriptions/"+sub, "items[0][price]", price, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
			is("refused,", has, 1)

			k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
			refused("a note for the 1st:", "Invalid phases[1].items[0]: "+wrong, "note", "subscription_schedules/"+k["id"].(string), phasesTo(k, price)...)
			if now := s.Does("GET", "subscription_schedules/"+k["id"].(string)); fmt.Sprint(now) != fmt.Sprint(k) {
				t.Errorf("refused, the schedule is %v, want it as it was made: %v", now, k)
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			is("over the turn", has, 2)

			s.Does("POST", "subscription_schedules/"+k["id"].(string)+"/release") // or it comes back on the next 1st
			s.Does("POST", "products/"+product, "tax_code", Taxed)
			late := append(bigger[:4:4], "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete")
			s.Does("POST", "products/"+product, "tax_code", Untaxed)
			refused("in April:", "Invalid subscription_items[0]: "+wrong, "april", "subscriptions/"+sub, late...)
			s.Does("POST", "products/"+product, "tax_code", Taxed)
			refused("mended, by the same key:", "Invalid subscription_items[0]: "+wrong, "april", "subscriptions/"+sub, late...)
			if status, body, err := try(t.Context(), s, "POST", "/v1/subscriptions/"+sub, "another", late...); err != nil || status != 200 {
				t.Errorf("mended, by a new key it is answered %d, %v: %s", status, err, body)
			}
			is("mended", price, 3)
		})
	}
}

// thisMonth is the phase of ours for the month that runs, as it is, with nothing after it.
func thisMonth(schedule map[string]any) []string {
	first := schedule["phases"].([]any)[0].(map[string]any)
	at := func(name string) string { return fmt.Sprintf("%.0f", first[name]) }
	form := []string{"end_behavior", "release", "phases[0][start_date]", at("start_date"), "phases[0][end_date]", at("end_date"), "phases[0][proration_behavior]", "none"}
	for n, one := range first["items"].([]any) {
		of := fmt.Sprintf("phases[0][items][%d]", n)
		form = append(form, of+"[price]", one.(map[string]any)["price"].(string), of+"[quantity]", "1")
	}
	return form
}

// phasesTo are those of ours for a schedule: this month as it is, and one with this price.
func phasesTo(schedule map[string]any, price string) []string {
	return append(thisMonth(schedule),
		"phases[1][proration_behavior]", "none", "phases[1][duration][interval]", "month", "phases[1][duration][interval_count]", "1", "phases[1][items][0][price]", price, "phases[1][items][0][quantity]", "1")
}

// noting makes a schedule where there is none, and asks for the phases of ours to this price.
func (s *Stripe) noting(sub, key, price string) (status int, body string) {
	s.t.Helper()
	id, _ := s.Does("GET", "subscriptions/"+sub)["schedule"].(string)
	if id == "" {
		id = s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)
	}
	status, body, err := try(context.Background(), s, "POST", "/v1/subscription_schedules/"+id, key, phasesTo(s.Does("GET", "subscription_schedules/"+id), price)...)
	if err != nil {
		s.t.Fatal(err)
	}
	return status, body
}

// TestANotedEndOutlivesARefusedSchedule that is made over it, and is gone only once our phases are taken.
func TestANotedEndOutlivesARefusedSchedule(t *testing.T) { // PAY-AC14, design E30, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	made := func(t *testing.T) (s *Stripe, product, price, sub string) {
		s = New(t)
		s.Advance(theFirst(time.March))
		_, has := s.Sells("Lake", 3300, nil)
		product, price = s.Sells("Harbour", 1100, nil)
		_, sub = s.Bought("org-a", Good, has)
		s.NeverTaxed(product)
		s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "true")
		if status, body := s.noting(sub, "a key", price); status != 400 {
			t.Fatalf("it is answered %d, want 400: %s", status, body)
		}
		return s, product, price, sub
	}
	t.Run("nobody asks again", func(t *testing.T) {
		t.Parallel()
		s, _, _, sub := made(t)
		is := s.Does("GET", "subscriptions/"+sub)
		k := s.Does("GET", "subscription_schedules/"+is["schedule"].(string))
		if is["cancel_at"] != float64(theFirst(time.April).Unix()) || is["cancel_at_period_end"] != false || k["status"] != "active" || k["end_behavior"] != "cancel" || len(k["phases"].([]any)) != 1 {
			t.Errorf("it ends at %v (%v), with a schedule %v, %v, of %v, want the end as it was and one phase up to it", is["cancel_at"], is["cancel_at_period_end"], k["status"], k["end_behavior"], k["phases"])
		}
		told := len(s.News())
		s.Advance(theFirst(time.April).Add(2 * time.Hour))
		if now := s.Does("GET", "subscriptions/"+sub); now["status"] != "canceled" || len(ofIt(s, "invoices", sub)) != 1 {
			t.Errorf("in April it is %v with %d invoices, want it ended with one", now["status"], len(ofIt(s, "invoices", sub)))
		}
		if now := s.Does("GET", "subscription_schedules/"+k["id"].(string)); now["status"] != "completed" {
			t.Errorf("in April the schedule is %v, want completed", now["status"])
		}
		has := kindsOf(s.News()[told:])
		for _, kind := range []string{"subscription_schedule.updated", "subscription_schedule.completed", "customer.subscription.deleted", "subscription_schedule.canceled"} {
			if !slices.Contains(has, kind) {
				t.Errorf("in April the news are %v, want %s among them", has, kind)
			}
		}
	})
	t.Run("the schedule is let go", func(t *testing.T) {
		t.Parallel()
		s, _, _, sub := made(t)
		k := s.Does("POST", "subscription_schedules/"+s.Does("GET", "subscriptions/"+sub)["schedule"].(string)+"/release")
		if is := s.Does("GET", "subscriptions/"+sub); k["status"] != "released" || is["schedule"] != nil || is["cancel_at"] != float64(theFirst(time.April).Unix()) || is["cancel_at_period_end"] != false {
			t.Errorf("the schedule is %v, and it ends at %v (%v), want it released and the end as it was", k["status"], is["cancel_at"], is["cancel_at_period_end"])
		}
		s.Advance(theFirst(time.April).Add(2 * time.Hour))
		if now := s.Does("GET", "subscriptions/"+sub); now["status"] != "canceled" || len(ofIt(s, "invoices", sub)) != 1 {
			t.Errorf("in April it is %v with %d invoices, want it ended with one", now["status"], len(ofIt(s, "invoices", sub)))
		}
	})
	t.Run("the product is mended", func(t *testing.T) {
		t.Parallel()
		s, product, price, sub := made(t)
		s.Does("POST", "products/"+product, "tax_code", Taxed)
		if status, _ := s.noting(sub, "a key", price); status != 400 {
			t.Errorf("by the same key it is answered %d, want the refusal again", status)
		}
		if status, body := s.noting(sub, "another", price); status != 200 {
			t.Errorf("by a new key it is answered %d: %s", status, body)
		}
		if is := s.Does("GET", "subscriptions/"+sub); is["cancel_at"] != nil || is["cancel_at_period_end"] != false {
			t.Errorf("with our phases it ends at %v (%v), want no end", is["cancel_at"], is["cancel_at_period_end"])
		}
		s.Advance(theFirst(time.April).Add(2 * time.Hour))
		if now := s.Does("GET", "subscriptions/"+sub); now["status"] != "active" || len(ofIt(s, "invoices", sub)) != 2 {
			t.Errorf("in April it is %v with %d invoices, want active with two", now["status"], len(ofIt(s, "invoices", sub)))
		}
	})
}

// TestANoteIsReplacedInOneStep, by the phases of the schedule that has it: a smaller plan by the end, the end by nothing,
// the end by a smaller plan and back, and a smaller plan or a stopped extra by nothing, which another note
// takes the place of.
func TestANoteIsReplacedInOneStep(t *testing.T) { // PAY-AC14, design E30, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	const smaller, end, nothing = "a smaller plan", "the end", "nothing"
	for name, one := range map[string]struct {
		steps    []string
		letGo    bool // the schedule, after them
		status   string
		paid     string // of the invoices, the newest first
		schedule string // in April
		extra    bool   // it pays for one too, and noted is that this one stops, in the place of a smaller plan
	}{
		"a smaller plan by the end":               {[]string{smaller, end}, false, "canceled", "[1100]", "completed", false},
		"the end by nothing":                      {[]string{end, nothing}, false, "active", "[1100 1100]", "released", false},
		"the end by a smaller plan and back":      {[]string{end, smaller, end}, false, "canceled", "[1100]", "completed", false},
		"the end by a smaller plan, back, let go": {[]string{end, smaller, end}, true, "canceled", "[1100]", "released", false},
		"a smaller plan by nothing":               {[]string{smaller, nothing}, false, "active", "[1100 1100]", "released", false},
		"a stopped extra by nothing":              {[]string{smaller, nothing}, false, "active", "[1600 1600]", "released", true},
		"nothing by a smaller plan":               {[]string{smaller, nothing, smaller}, false, "active", "[700 1100]", "active", false},
		"nothing by the end":                      {[]string{smaller, nothing, end}, false, "canceled", "[1100]", "completed", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Lake", 1100, nil)
			_, small := s.Sells("Harbour", 700, nil)
			prices, then := []string{has}, small
			if one.extra {
				_, more := s.Sells("Mail", 500, nil)
				prices, then = append(prices, more), has
			}
			_, sub := s.Bought("org-a", Good, prices...)
			if one.steps[0] == end {
				s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "true")
			}
			id := s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)
			for _, step := range one.steps {
				k := s.Does("GET", "subscription_schedules/"+id)
				form := thisMonth(k)
				switch step {
				case smaller:
					form = phasesTo(k, then)
				case end:
					form[1] = "cancel"
				}
				s.Does("POST", "subscription_schedules/"+id, form...)
				var want any
				if step == end {
					want = float64(theFirst(time.April).Unix())
				}
				if is := s.Does("GET", "subscriptions/"+sub); is["cancel_at"] != want || is["cancel_at_period_end"] != false {
					t.Errorf("with %s it ends at %v (%v), want %v (false)", step, is["cancel_at"], is["cancel_at_period_end"], want)
				}
			}
			if one.letGo {
				s.Does("POST", "subscription_schedules/"+id+"/release")
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			var paid []any
			for _, i := range ofIt(s, "invoices", sub) {
				paid = append(paid, i.(map[string]any)["amount_paid"])
			}
			if is, k := s.Does("GET", "subscriptions/"+sub), s.Does("GET", "subscription_schedules/"+id); is["status"] != one.status || fmt.Sprint(paid) != one.paid || k["status"] != one.schedule {
				t.Errorf("in April it is %v with %v paid and the schedule %v, want %s, %s and %s", is["status"], paid, k["status"], one.status, one.paid, one.schedule)
			}
		})
	}
}

// TestANoteIsReplacedWhileAMonthIsUnpaid, in one step too: the month stays unpaid with its invoice, and once that is paid
// the next 1st has what was noted last.
func TestANoteIsReplacedWhileAMonthIsUnpaid(t *testing.T) { // PAY-AC14, PAY-R12, design E30, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for name, one := range map[string]struct {
		extra    bool // it pays for one too, and noted is that this one stops, in the place of a smaller plan
		was, by  string
		status   string
		paid     string // of the invoices in May, the newest first
		schedule string
	}{
		"a smaller plan by nothing":  {false, "less", "release", "active", "[1100 1100 1100]", "released"},
		"a stopped extra by nothing": {true, "less", "release", "active", "[1600 1600 1600]", "released"},
		"a smaller plan by the end":  {false, "less", "cancel", "canceled", "[1100 1100]", "completed"},
		"a stopped extra by the end": {true, "less", "cancel", "canceled", "[1600 1600]", "completed"},
		"the end by nothing":         {false, "end", "release", "active", "[1100 1100 1100]", "released"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Lake", 1100, nil)
			_, small := s.Sells("Harbour", 700, nil)
			prices, then := []string{has}, small
			if one.extra {
				_, more := s.Sells("Mail", 500, nil)
				prices, then = append(prices, more), has
			}
			customer, sub := s.Bought("org-a", Good, prices...)
			picks := func(card Card) { s.picks(customer, card) }
			picks(Refused)
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			open := func() any {
				i := ofIt(s, "invoices", sub)[0].(map[string]any)
				return fmt.Sprint(i["id"], i["status"], i["amount_due"], i["attempt_count"])
			}
			is, was := s.Does("GET", "subscriptions/"+sub), open()
			if is["status"] != "past_due" {
				t.Fatalf("a month that is refused has it %v", is["status"])
			}
			if one.was == "end" {
				s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "true")
			}
			k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
			id := k["id"].(string)
			if one.was == "less" {
				k = s.Does("POST", "subscription_schedules/"+id, phasesTo(k, then)...)
			}
			form := thisMonth(k)
			form[1] = one.by
			s.Does("POST", "subscription_schedules/"+id, form...)
			var ends any
			if one.by == "cancel" {
				ends = float64(theFirst(time.May).Unix())
			}
			k, is = s.Does("GET", "subscription_schedules/"+id), s.Does("GET", "subscriptions/"+sub)
			if n := len(k["phases"].([]any)); n != 1 || is["status"] != "past_due" || is["cancel_at"] != ends || open() != was {
				t.Errorf("it has %d phases, is %v, ends at %v and owes %v, want 1, past_due, %v and %v", n, is["status"], is["cancel_at"], open(), ends, was)
			}
			if err := s.Pays(ofIt(s, "invoices", sub)[0].(map[string]any)["hosted_invoice_url"].(string), Good); err != nil {
				t.Fatal(err)
			}
			if is := s.Does("GET", "subscriptions/"+sub); is["status"] != "active" {
				t.Errorf("paid after all it is %v", is["status"])
			}
			picks(Good)
			s.Advance(theFirst(time.May).Add(2 * time.Hour))
			var paid []any
			for _, i := range ofIt(s, "invoices", sub) {
				paid = append(paid, i.(map[string]any)["amount_paid"])
			}
			if is, k := s.Does("GET", "subscriptions/"+sub), s.Does("GET", "subscription_schedules/"+id); is["status"] != one.status || fmt.Sprint(paid) != one.paid || k["status"] != one.schedule {
				t.Errorf("in May it is %v with %v paid and the schedule %v, want %s, %s and %s", is["status"], paid, k["status"], one.status, one.paid, one.schedule)
			}
		})
	}
}

func kindsOf(news []News) (all []string) {
	for _, one := range news {
		all = append(all, one.Kind)
	}
	return all
}

// TestWhatIsChosenOverAScheduleOfThisMonthAlone, with nothing after it: an extra and a bigger plan begin at once and stay
// on the 1st, and an end on the subscription is refused.
func TestWhatIsChosenOverAScheduleOfThisMonthAlone(t *testing.T) { // PAY-AC13, PAY-AC14, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for name, one := range map[string]struct {
		asks   func(item, bigger, extra string) []string
		status int
		paid   string // of the invoices, the newest first
	}{
		"an extra": {func(_, _, extra string) []string { return []string{"items[0][price]", extra} }, 200, "[1600 500 1100]"},
		"a bigger plan": {func(item, bigger, _ string) []string {
			return []string{"items[0][id]", item, "items[0][price]", bigger}
		}, 200, "[3900 2800 1100]"},
		"the end": {nil, 400, "[1100 1100]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Lake", 1100, nil)
			_, bigger := s.Sells("Harbour", 3900, nil)
			_, extra := s.Sells("Mail", 500, nil)
			_, sub := s.Bought("org-a", Good, has)
			id := s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)
			s.Does("POST", "subscription_schedules/"+id, thisMonth(s.Does("GET", "subscription_schedules/"+id))...)
			form := []string{"cancel_at_period_end", "true"}
			if one.asks != nil {
				form = append(one.asks(s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string), bigger, extra),
					"proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete")
			}
			status, body, err := try(t.Context(), s, "POST", "/v1/subscriptions/"+sub, "next", form...)
			if err != nil || status != one.status || status == 400 && !strings.Contains(body, "is managed by the subscription schedule") {
				t.Errorf("it is answered %d, %v, want %d: %s", status, err, one.status, body)
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			var paid []any
			for _, i := range ofIt(s, "invoices", sub) {
				paid = append(paid, i.(map[string]any)["amount_paid"])
			}
			if is, k := s.Does("GET", "subscriptions/"+sub), s.Does("GET", "subscription_schedules/"+id); is["status"] != "active" || fmt.Sprint(paid) != one.paid || k["status"] != "released" {
				t.Errorf("in April it is %v with %v paid and the schedule %v, want active, %s and released", is["status"], paid, k["status"], one.paid)
			}
		})
	}
}

// TestAPriceUnderAScheduleOfThisMonthAlone: a bigger plan that is bought over it is in its phase. A smaller one is noted
// then with that price for the month that runs, or with the former one, which takes the bigger one away at once. And the
// bigger one is put back.
func TestAPriceUnderAScheduleOfThisMonthAlone(t *testing.T) { // PAY-AC13, PAY-AC14, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	const kept, former, back = "the bigger price", "the former price", "put back"
	for sent, one := range map[string]struct {
		holds    string // in March
		totals   string // of the invoices in April, the newest first
		schedule string
	}{
		kept:   {"bigger", "[700 2800 1100]", "active"},
		former: {"has", "[-2100 2800 1100]", "active"},
		back:   {"has", "[1100 2800 1100]", "released"},
	} {
		t.Run(sent, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			price := map[string]string{}
			for name, cents := range map[string]int{"has": 1100, "bigger": 3900, "smaller": 700} {
				_, price[name] = s.Sells("Lake "+name, cents, nil)
			}
			customer, sub := s.Bought("org-a", Good, price["has"])
			id := s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)
			s.Does("POST", "subscription_schedules/"+id, thisMonth(s.Does("GET", "subscription_schedules/"+id))...)
			of := func(o map[string]any) any {
				return o["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["price"].(map[string]any)["id"]
			}
			phase := func() any {
				return s.Does("GET", "subscription_schedules/"+id)["phases"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)["price"]
			}
			item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
			s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price["bigger"], "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete")
			if got := phase(); got != price["bigger"] {
				t.Errorf("once it is bought the phase has %v, want the bigger price %s", got, price["bigger"])
			}
			if sent == back {
				s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price["has"], "proration_behavior", "create_prorations", "proration_date", fmt.Sprint(theFirst(time.March).Unix()))
				var left []any
				for _, one := range s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any) {
					line := one.(map[string]any)
					left = append(left, line["amount"])
					s.Does("DELETE", "invoiceitems/"+line["id"].(string))
				}
				if got := fmt.Sprint(left); got != "[-3900 1100]" && got != "[1100 -3900]" {
					t.Errorf("put back, there wait %s, want -3900 and 1100", got)
				}
				if got := phase(); got != price["has"] {
					t.Errorf("put back, the phase has %v, want the former price %s", got, price["has"])
				}
			} else {
				form := phasesTo(s.Does("GET", "subscription_schedules/"+id), price["smaller"])
				if sent == former {
					form[slices.Index(form, "phases[0][items][0][price]")+1] = price["has"]
				}
				s.Does("POST", "subscription_schedules/"+id, form...)
			}
			if got := of(s.Does("GET", "subscriptions/"+sub)); got != price[one.holds] {
				t.Errorf("in March it is for %v, want %s", got, price[one.holds])
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			var totals []any
			for _, i := range ofIt(s, "invoices", sub) {
				totals = append(totals, i.(map[string]any)["total"])
			}
			if is, k := s.Does("GET", "subscriptions/"+sub), s.Does("GET", "subscription_schedules/"+id); is["status"] != "active" || fmt.Sprint(totals) != one.totals || k["status"] != one.schedule {
				t.Errorf("in April it is %v with invoices of %v and the schedule %v, want active, %s and %s", is["status"], totals, k["status"], one.totals, one.schedule)
			}
		})
	}
}

// TestAChangeIsPutBackOverTwoPhases: only that of the month that runs goes with it, so the other one says what the 1st takes.
func TestAChangeIsPutBackOverTwoPhases(t *testing.T) { // PAY-AC29, design E28, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for then, want := range map[string]string{"big": "[3900 3900]", "small": "[1100 3900]"} {
		t.Run(then+" from the 1st on", func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			price := map[string]string{}
			_, price["big"] = s.Sells("Lake", 3900, nil)
			_, price["small"] = s.Sells("Harbour", 1100, nil)
			customer, sub := s.Bought("org-a", Good, price["big"])
			k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
			id := k["id"].(string)
			s.Does("POST", "subscription_schedules/"+id, phasesTo(k, price[then])...)
			item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
			s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price["small"], "proration_behavior", "create_prorations", "proration_date", fmt.Sprint(theFirst(time.March).Unix()))
			for _, one := range s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any) {
				s.Does("DELETE", "invoiceitems/"+one.(map[string]any)["id"].(string))
			}
			var phases []any
			for _, one := range s.Does("GET", "subscription_schedules/"+id)["phases"].([]any) {
				phases = append(phases, one.(map[string]any)["items"].([]any)[0].(map[string]any)["price"])
			}
			if got := fmt.Sprint(phases); got != fmt.Sprint([]string{price["small"], price[then]}) {
				t.Errorf("put back, the phases have %s, want %s and then %s", got, price["small"], price[then])
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			var paid []any
			for _, i := range ofIt(s, "invoices", sub) {
				paid = append(paid, i.(map[string]any)["amount_paid"])
			}
			if fmt.Sprint(paid) != want {
				t.Errorf("in April paid are %v, want %s", paid, want)
			}
		})
	}
}

// TestSomethingBiggerIsBoughtOverANote: it begins at once and the note stays, also where the bank has to be asked first or
// says no, and nobody pays. Once it is paid the note can go by itself, in one step.
func TestSomethingBiggerIsBoughtOverANote(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, design E30, E33, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	const plan, extra = "a bigger plan", "an extra"
	notes := map[string]struct {
		phases string // of the schedule, "" for none
		ends   bool
		status string // in April, with the note
		april  []any  // and what the 1st takes with it
	}{
		"an end":                     {"", true, "canceled", nil},
		"an end that a schedule has": {"[[has]]", true, "canceled", nil},
		"a smaller plan":             {"[[has] [small]]", false, "active", []any{700.0}},
	}
	type asked struct {
		card  Card
		paid  bool // it is paid at once
		clear bool // and then the note goes
		later bool // it waits, and is paid then
	}
	for note, noted := range notes {
		for what, bought := range map[string]struct {
			cents float64 // of the 1st, once the note is gone
			today float64
			holds string
		}{plan: {3900, 2800, "[big]"}, extra: {1600, 500, "[has more]"}} {
			for how, one := range map[string]asked{
				"paid, and the note goes":                    {Good, true, true, false},
				"paid, and the note stays":                   {Good, true, false, false},
				"the bank asks":                              {Asks, false, false, false},
				"the bank says no":                           {Refused, false, false, false},
				"confirmed later, and the note goes":         {Asks, false, true, true},
				"confirmed later, and the note stays":        {Asks, false, false, true},
				"refused and paid later, and the note goes":  {Refused, false, true, true},
				"refused and paid later, and the note stays": {Refused, false, false, true},
			} {
				t.Run(what+" over "+note+", "+how, func(t *testing.T) {
					t.Parallel()
					s := New(t)
					s.Advance(theFirst(time.March))
					price, named := map[string]string{}, map[string]string{}
					for name, cents := range map[string]int{"has": 1100, "big": 3900, "small": 700, "more": 500} {
						_, id := s.Sells("Lake "+name, cents, nil)
						price[name], named[id] = id, name
					}
					customer, sub := s.Bought("org-a", Good, price["has"])
					if noted.ends {
						s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "true")
					}
					id := ""
					if noted.phases != "" {
						k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
						id = k["id"].(string)
						if noted.ends {
							form := thisMonth(k)
							form[1] = "cancel"
							s.Does("POST", "subscription_schedules/"+id, form...)
						} else {
							s.Does("POST", "subscription_schedules/"+id, phasesTo(k, price["small"])...)
						}
					}
					// is says what is paid for, what is noted, and whether something waits for the bank.
					is := func(when, holds string, waits, ends bool, phases string) {
						t.Helper()
						now := s.Does("GET", "subscriptions/"+sub)
						names := func(all []any) (out []string) {
							for _, one := range all {
								id := one.(map[string]any)["price"]
								if of, is := id.(map[string]any); is {
									id = of["id"]
								}
								out = append(out, named[id.(string)])
							}
							return out
						}
						if got := fmt.Sprint(names(now["items"].(map[string]any)["data"].([]any))); got != holds || (now["pending_update"] != nil) != waits {
							t.Errorf("%s it is for %s, and %v waits, want %s and that something does %v", when, got, now["pending_update"], holds, waits)
						}
						if got := now["cancel_at"] == float64(theFirst(time.April).Unix()); got != ends {
							t.Errorf("%s it ends at %v, want that with the month: %v", when, now["cancel_at"], ends)
						}
						if id == "" {
							return
						}
						var all [][]string
						for _, one := range s.Does("GET", "subscription_schedules/"+id)["phases"].([]any) {
							all = append(all, names(one.(map[string]any)["items"].([]any)))
						}
						if got := fmt.Sprint(all); got != phases {
							t.Errorf("%s the schedule has %s, want %s", when, got, phases)
						}
					}
					is("at first", "[has]", false, noted.ends, noted.phases)
					picks := func(card Card) { s.picks(customer, card) }
					picks(one.card)
					form := []string{"items[0][price]", price["more"], "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete"}
					if what == plan {
						item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
						form = append(form, "items[0][id]", item)
						form[1] = price["big"]
					}
					s.Does("POST", "subscriptions/"+sub, form...)

					if !one.paid {
						is("while it waits", "[has]", true, noted.ends, noted.phases)
						open := s.Does("GET", "invoices", "subscription", sub, "status", "open")["data"].([]any)
						if len(open) != 1 || open[0].(map[string]any)["total"] != bought.today {
							t.Fatalf("open are %v, want one of %v", open, bought.today)
						}
						if i := open[0].(map[string]any); one.later {
							if err := s.Pays(i["hosted_invoice_url"].(string), Good); err != nil {
								t.Fatal(err)
							}
						} else {
							s.Does("POST", "invoices/"+i["id"].(string)+"/void")
							is("once that is void", "[has]", false, noted.ends, noted.phases)
						}
						picks(Good)
					}
					want := []any{1100.0}
					if one.paid || one.later {
						over := noted.phases // the month that runs is as it was there, where it is paid later
						if one.paid {
							over = strings.Replace(over, "[has]", bought.holds, 1)
						}
						is("once it is bought", bought.holds, false, noted.ends, over)
						want = append([]any{bought.today}, want...)
						if one.clear {
							if id == "" {
								s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "false")
							} else {
								form := thisMonth(s.Does("GET", "subscription_schedules/"+id))
								if one.later {
									if what == plan {
										form[slices.Index(form, "phases[0][items][0][price]")+1] = price["big"]
									} else {
										form = append(form, "phases[0][items][1][price]", price["more"], "phases[0][items][1][quantity]", "1")
									}
								}
								s.Does("POST", "subscription_schedules/"+id, form...)
								over = "[" + bought.holds + "]"
							}
							is("with the note gone", bought.holds, false, false, over)
						}
					}
					status, april := noted.status, noted.april
					if one.clear {
						status, april = "active", []any{bought.cents}
					}
					want = slices.Concat(april, want)
					s.Advance(theFirst(time.April).Add(2 * time.Hour))
					var paid []any
					for _, one := range ofIt(s, "invoices", sub) {
						if i := one.(map[string]any); i["status"] == "paid" {
							paid = append(paid, i["amount_paid"])
						}
					}
					if now := s.Does("GET", "subscriptions/"+sub); now["status"] != status || fmt.Sprint(paid) != fmt.Sprint(want) {
						t.Errorf("in April it is %v with %v paid, want %s with %v", now["status"], paid, status, want)
					}
				})
			}
		}
	}
}

// TestTheSameIsBoughtTwice, by two requests with two keys. A plan is taken twice and paid once, since the item has that price
// by then. An extra is refused the second time, in the way in which what isn't sold is: with neither code nor param.
func TestTheSameIsBoughtTwice(t *testing.T) { // PAY-AC13, PAY-AC16, PAY-R14, design E4, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for what, one := range map[string]struct {
		today, april float64
		refused      bool
	}{"a bigger plan": {2800, 3900, false}, "an extra": {500, 1600, true}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Lake", 1100, nil)
			_, big := s.Sells("Lake big", 3900, nil)
			_, more := s.Sells("Lake more", 500, nil)
			_, sub := s.Bought("org-a", Good, has)
			form := []string{"items[0][price]", more, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete",
				"proration_date", fmt.Sprint(theFirst(time.March).Unix())}
			if !one.refused {
				form[1] = big
				form = append(form, "items[0][id]", s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string))
			}
			first := s.Does("POST", "subscriptions/"+sub, form...)
			if first["error"] != nil {
				t.Fatalf("the first is refused: %v", first["error"])
			}
			switch said, _ := s.Does("POST", "subscriptions/"+sub, form...)["error"].(map[string]any); {
			case !one.refused && said != nil:
				t.Errorf("the second is refused: %v", said)
			case one.refused:
				words := fmt.Sprint(said["message"])
				if said["type"] != "invalid_request_error" || said["code"] != nil || said["param"] != nil ||
					!strings.Contains(words, "can't be added to this Subscription because an existing Subscription Item") || !strings.Contains(words, "is already using that Price") {
					t.Errorf("the second is answered %v, want a refusal with neither code nor param that says why", said)
				}
			}
			paid := func() (all []any) {
				for _, one := range ofIt(s, "invoices", sub) {
					all = append(all, one.(map[string]any)["amount_paid"])
				}
				return all
			}
			if got, want := fmt.Sprint(paid()), fmt.Sprint([]any{one.today, 1100.0}); got != want {
				t.Errorf("paid are %v, want %v", got, want)
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			if got, want := fmt.Sprint(paid()), fmt.Sprint([]any{one.april, one.today, 1100.0}); got != want {
				t.Errorf("in April paid are %v, want %v", got, want)
			}
		})
	}
}

// TestWhatIsWrittenOnASchedule changes with its phases or its end, in one step. A refusal leaves the former words with the
// former phases, and a purchase leaves them as they are: its own words are on its invoice and on the subscription.
func TestWhatIsWrittenOnASchedule(t *testing.T) { // PAY-AC13, PAY-AC14, design E30, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	s := New(t)
	s.Advance(theFirst(time.March))
	_, has := s.Sells("Lake", 1100, nil)
	_, big := s.Sells("Lake big", 3900, nil)
	_, small := s.Sells("Lake small", 700, nil)
	_, sub := s.Bought("org-a", Good, has)
	id := s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)
	const mark = "metadata[mark]"
	is := func(when, words, ends string, phases int) {
		t.Helper()
		k := s.Does("GET", "subscription_schedules/"+id)
		if got := fmt.Sprint(k["metadata"]); got != fmt.Sprint(map[string]any{"mark": words}) || k["end_behavior"] != ends || len(k["phases"].([]any)) != phases {
			t.Errorf("%s the schedule has %s, %v and %d phases, want the mark %q, %q and %d", when, got, k["end_behavior"], len(k["phases"].([]any)), words, ends, phases)
		}
	}
	change := func(more ...string) map[string]any {
		return s.Does("POST", "subscription_schedules/"+id, append(phasesTo(s.Does("GET", "subscription_schedules/"+id), small), more...)...)
	}
	change(mark, "one")
	is("noted", "one", "release", 2)
	form := thisMonth(s.Does("GET", "subscription_schedules/"+id))
	form[1] = "cancel"
	s.Does("POST", "subscription_schedules/"+id, append(form, mark, "two")...)
	is("with the end in its place", "two", "cancel", 1)
	change(mark, "three")
	is("noted again", "three", "release", 2)

	refused := phasesTo(s.Does("GET", "subscription_schedules/"+id), "price_that_is_not_there")
	if no, _ := s.Does("POST", "subscription_schedules/"+id, append(refused, mark, "four")...)["error"].(map[string]any); no["code"] != "resource_missing" {
		t.Fatalf("a price that isn't there is answered %v, want resource_missing", no)
	}
	is("refused", "three", "release", 2)

	item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", big, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete", mark, "five")
	is("bought over it", "three", "release", 2)
	if got := s.Does("GET", "subscriptions/"+sub)["metadata"].(map[string]any)["mark"]; got != "five" {
		t.Errorf("the subscription has the mark %v, want that of the purchase", got)
	}
	last := ofIt(s, "invoices", sub)[0].(map[string]any)
	if got := last["parent"].(map[string]any)["subscription_details"].(map[string]any)["metadata"].(map[string]any)["mark"]; got != "five" {
		t.Errorf("the invoice has the mark %v, want that of the purchase", got)
	}
}

// TestAnOlderRequestLandsAfterANewerPurchase: something bigger was asked for, and something bigger still was bought before
// Stripe took that request. It takes it all the same, and what the newer one cost is on the customer's balance, from which
// a change back is paid without a card.
func TestAnOlderRequestLandsAfterANewerPurchase(t *testing.T) { // PAY-AC13, PAY-R8, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for back, one := range map[string]struct {
		byToday            bool
		costs, left, april float64
	}{"by today": {true, 64380, -38, 98962}, "by the day of the older one": {false, 64423, 5, 99005}} {
		t.Run(back, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			begins := theFirst(time.March)
			s.Advance(begins)
			_, small := s.Sells("Lake", 1100, nil)
			_, big := s.Sells("Lake big", 3900, nil)
			_, huge := s.Sells("Lake huge", 99000, nil)
			customer, sub := s.Bought("org-a", Good, small)
			item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
			older := begins.Add(10 * 24 * time.Hour)
			buys := func(price string, from time.Time) {
				t.Helper()
				if said := s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price, "proration_behavior", "always_invoice",
					"payment_behavior", "error_if_incomplete", "proration_date", fmt.Sprint(from.Unix())); said["error"] != nil {
					t.Fatalf("it is refused: %v", said["error"])
				}
			}
			is := func(when string, total, paid, had, left float64) {
				t.Helper()
				i := ofIt(s, "invoices", sub)[0].(map[string]any)
				got := []any{i["total"], i["amount_paid"], i["starting_balance"], i["status"], s.Does("GET", "customers/"+customer)["balance"]}
				if want := []any{total, paid, had, "paid", left}; fmt.Sprint(got) != fmt.Sprint(want) {
					t.Errorf("%s its sum, what is paid, the balance before it, how it is and the balance are %v, want %v", when, got, want)
				}
				if loose := s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any); len(loose) > 0 {
					t.Errorf("%s these lines wait: %v", when, loose)
				}
			}
			s.Advance(older.Add(2 * time.Minute))
			buys(huge, older.Add(2*time.Minute))
			is("the newer one:", 66315, 66315, 0, 0)
			buys(big, older)
			is("the older one:", -64418, 0, 0, -64418)
			s.Advance(older.Add(20 * time.Minute))
			from := older
			if one.byToday {
				from = older.Add(20 * time.Minute)
			}
			buys(huge, from)
			is("back again:", one.costs, 0, -64418, one.left)
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			is("in April:", 99000, one.april, one.left, 0)
		})
	}
}

// TestTheLinesOfAnOlderRequest: the first is for the price from before both, over the time between the two, also where that is
// 0 cents. The next begins with the newer purchase and names its invoice. When the older one lands makes no difference.
func TestTheLinesOfAnOlderRequest(t *testing.T) { // PAY-AC13, PAY-R8, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for _, lands := range []time.Duration{10 * time.Minute, 30 * time.Minute, 3 * time.Hour} {
		s := New(t)
		begins := theFirst(time.March)
		s.Advance(begins)
		_, small := s.Sells("Lake", 1100, nil)
		_, big := s.Sells("Lake big", 3900, nil)
		_, huge := s.Sells("Lake huge", 99000, nil)
		_, sub := s.Bought("org-a", Good, small)
		item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
		older := begins.Add(864000 * time.Second)
		buys := func(price string, from time.Time) map[string]any {
			t.Helper()
			if said := s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price, "proration_behavior", "always_invoice",
				"payment_behavior", "error_if_incomplete", "proration_date", fmt.Sprint(from.Unix())); said["error"] != nil {
				t.Fatalf("it is refused: %v", said["error"])
			}
			return ofIt(s, "invoices", sub)[0].(map[string]any)
		}
		s.Advance(older.Add(2 * time.Minute))
		newer := buys(huge, older.Add(2*time.Minute))["id"]
		s.Advance(older.Add(lands))
		i := buys(big, older)
		var got []string
		for _, one := range i["lines"].(map[string]any)["data"].([]any) {
			line := one.(map[string]any)
			over, of := line["period"].(map[string]any), line["pricing"].(map[string]any)["price_details"].(map[string]any)["price"]
			at := func(when string) float64 { return over[when].(float64) - float64(begins.Unix()) }
			got = append(got, fmt.Sprintf("%v for %s, %.0f to %.0f", line["amount"], map[any]string{small: "1100", big: "3900", huge: "99000"}[of], at("start"), at("end")))
			if of == huge {
				if credits := line["parent"].(map[string]any)["subscription_item_details"].(map[string]any)["proration_details"].(map[string]any)["credited_items"].(map[string]any)["invoice"]; credits != newer {
					t.Errorf("landed after %v, the line for 99000 credits the invoice %v, want %v", lands, credits, newer)
				}
			}
		}
		if want := []string{"0 for 1100, 864000 to 864120", "-67060 for 99000, 864120 to 2678400", "2642 for 3900, 864000 to 2678400"}; !slices.Equal(got, want) {
			t.Errorf("landed after %v, its lines are %q, want %q", lands, got, want)
		}
		if i["total"] != -64418.0 {
			t.Errorf("landed after %v, it is over %v, want -64418", lands, i["total"])
		}
	}
}

// TestAnOlderRequestIsUndoneAsAWhole: the newer price is put back from the first day of the month without its lines, and what
// the older one left on the balance is taken from there. Then nothing is owed either way, and the newer one can be paid back
// like any other.
func TestAnOlderRequestIsUndoneAsAWhole(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-R8, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for _, paidBack := range []bool{false, true} {
		s := New(t)
		begins := theFirst(time.March)
		s.Advance(begins)
		_, small := s.Sells("Lake", 1100, nil)
		_, big := s.Sells("Lake big", 3900, nil)
		_, huge := s.Sells("Lake huge", 99000, nil)
		customer, sub := s.Bought("org-a", Good, small)
		item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
		older := begins.Add(10 * 24 * time.Hour)
		updated := older.Add(5 * time.Minute)
		buys := func(price string, from time.Time) {
			t.Helper()
			if said := s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price, "proration_behavior", "always_invoice",
				"payment_behavior", "error_if_incomplete", "proration_date", fmt.Sprint(from.Unix())); said["error"] != nil {
				t.Fatalf("it is refused: %v", said["error"])
			}
		}
		// Each line with the seconds of the month that it is for. All of them are dated at the update.
		putsBack := func(price string, want ...string) {
			t.Helper()
			s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price, "proration_behavior", "create_prorations", "proration_date", fmt.Sprint(begins.Unix()))
			var loose []string
			for _, row := range s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any) {
				one := row.(map[string]any)
				over := one["period"].(map[string]any)
				at := func(when string) float64 { return over[when].(float64) - float64(begins.Unix()) }
				loose = append(loose, fmt.Sprintf("%v, %.0f to %.0f", one["amount"], at("start"), at("end")))
				if one["date"] != float64(updated.Unix()) {
					t.Errorf("the line %v is dated %v, want %d", one["amount"], one["date"], updated.Unix())
				}
				s.Does("DELETE", "invoiceitems/"+one["id"].(string))
			}
			slices.Sort(loose)
			if !slices.Equal(loose, want) {
				t.Errorf("these lines wait: %v, want %v", loose, want)
			}
		}
		has := func(when string, want float64) {
			t.Helper()
			if got := s.Does("GET", "customers/"+customer)["balance"]; got != want {
				t.Errorf("%s the balance is %v, want %v", when, got, want)
			}
		}
		s.Advance(older.Add(2 * time.Minute))
		buys(huge, older.Add(2*time.Minute))
		charge := s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)
		if charge["amount"] != 66315.0 {
			t.Fatalf("the newer one costs %v, want 66315", charge["amount"])
		}
		buys(big, older)
		has("after the older one", -64418)
		s.Advance(updated)
		putsBack(huge, "-2642, 864000 to 2678400", "-355, 0 to 864000", "99000, 0 to 2678400")
		has("with the price put back", -64418)
		s.Does("POST", "customers/"+customer+"/balance_transactions", "amount", "64418", "currency", "usd")
		has("with the credit taken", 0)
		april := 99000.0
		if paidBack {
			s.Does("POST", "refunds", "payment_intent", charge["payment_intent"].(string))
			putsBack(small, "-99000, 0 to 2678400", "1100, 0 to 2678400")
			has("paid back", 0)
			april = 1100
		}
		s.Advance(theFirst(time.April).Add(2 * time.Hour))
		if got := s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)["amount"]; got != april {
			t.Errorf("April takes %v, want %v", got, april)
		}
		has("in April", 0)
	}
}

// TestADearerOlderRequestLandsAfterACheaperPurchase: the card is charged for it. Given back whole, and with the former price
// put back from the first day of the month, three lines are left, one of them for the price before both. Without them
// nothing is owed either way.
func TestADearerOlderRequestLandsAfterACheaperPurchase(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-R8, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	s := New(t)
	begins := theFirst(time.March)
	s.Advance(begins)
	_, small := s.Sells("Lake", 1100, nil)
	_, big := s.Sells("Lake big", 3900, nil)
	_, huge := s.Sells("Lake huge", 99000, nil)
	customer, sub := s.Bought("org-a", Good, small)
	item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	older := begins.Add(10 * 24 * time.Hour)
	newest := func() map[string]any {
		return s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)
	}
	buys := func(price string, from time.Time, costs float64) {
		t.Helper()
		said := s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", price, "proration_behavior", "always_invoice",
			"payment_behavior", "error_if_incomplete", "proration_date", fmt.Sprint(from.Unix()))
		if got := newest()["amount"]; said["error"] != nil || got != costs {
			t.Fatalf("the card is charged %v, %v, want %v", got, said["error"], costs)
		}
	}
	s.Advance(older.Add(2 * time.Minute))
	buys(big, older.Add(2*time.Minute), 1897)
	s.Advance(older.Add(5 * time.Minute))
	buys(huge, older, 64423)
	s.Does("POST", "refunds", "payment_intent", newest()["payment_intent"].(string))
	s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", big, "proration_behavior", "create_prorations", "proration_date", fmt.Sprint(begins.Unix()))
	var loose []float64
	for _, one := range s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"].([]any) {
		loose = append(loose, one.(map[string]any)["amount"].(float64))
		s.Does("DELETE", "invoiceitems/"+one.(map[string]any)["id"].(string))
	}
	slices.Sort(loose)
	if want := []float64{-67065, -355, 3900}; !slices.Equal(loose, want) {
		t.Errorf("these lines wait: %v, want %v", loose, want)
	}
	if has := s.Does("GET", "customers/"+customer)["balance"]; has != 0.0 {
		t.Errorf("on the balance is %v, want nothing", has)
	}
	s.Advance(theFirst(time.April).Add(2 * time.Hour))
	if got := newest()["amount"]; got != 3900.0 {
		t.Errorf("April takes %v, want 3900", got)
	}
}

// picks has this customer pay with another card from now on, on the page of Stripe for it.
func (s *Stripe) picks(customer string, card Card) {
	s.t.Helper()
	setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
	s.Picks(s.Does("POST", "billing_portal/sessions", "customer", customer, "configuration", setting)["url"].(string), card)
}

// TestARefusedPurchaseLeavesWhatIsNoted, with the words on it: where the card is refused, and where the bank wants to be
// asked. Nothing waits after it, nothing is billed, and the subscription has none of the words of the purchase.
func TestARefusedPurchaseLeavesWhatIsNoted(t *testing.T) { // PAY-AC13, PAY-AC14, design E3, E30, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	const mark = "metadata[mark]"
	for note, notes := range map[string]func(s *Stripe, sub, small string){
		"a smaller plan": func(s *Stripe, sub, small string) {
			k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
			s.Does("POST", "subscription_schedules/"+k["id"].(string), append(phasesTo(k, small), mark, "noted")...)
		},
		"an end by a schedule": func(s *Stripe, sub, _ string) {
			k := s.Does("POST", "subscription_schedules", "from_subscription", sub)
			form := thisMonth(k)
			form[1] = "cancel"
			s.Does("POST", "subscription_schedules/"+k["id"].(string), append(form, mark, "noted")...)
		},
		"an end": func(s *Stripe, sub, _ string) { s.Does("POST", "subscriptions/"+sub, "cancel_at_period_end", "true") },
	} {
		for card, code := range map[Card]string{Refused: "card_declined", Asks: "subscription_payment_intent_requires_action"} {
			t.Run(note+", "+code, func(t *testing.T) {
				t.Parallel()
				s := New(t)
				s.Advance(theFirst(time.March))
				_, has := s.Sells("Lake", 1100, nil)
				_, big := s.Sells("Lake big", 3900, nil)
				_, small := s.Sells("Lake small", 700, nil)
				customer, sub := s.Bought("org-a", Good, has)
				s.Does("POST", "subscriptions/"+sub, mark, "before")
				notes(s, sub, small)
				s.picks(customer, card)
				is := func() string {
					t.Helper()
					now := s.Does("GET", "subscriptions/"+sub, "expand[]", "schedule")
					left := s.Does("GET", "invoiceitems", "customer", customer, "pending", "true")["data"]
					return fmt.Sprint(now["items"], now["schedule"], now["cancel_at_period_end"], now["cancel_at"], now["metadata"], now["pending_update"], now["latest_invoice"], left, len(ofIt(s, "invoices", sub)))
				}
				before := is()
				if !strings.Contains(before, "mark:before") || !strings.Contains(before, "<nil>") {
					t.Fatalf("before it there is %s", before)
				}
				item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
				status, said, err := try(t.Context(), s, "POST", "/v1/subscriptions/"+sub, "", "items[0][id]", item, "items[0][price]", big,
					"proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete", mark, "bought")
				if err != nil || status != 402 || !strings.Contains(said, `"`+code+`"`) {
					t.Errorf("it is answered %d %s, %v, want 402 %s", status, said, err, code)
				}
				if after := is(); after != before {
					t.Errorf("a refused purchase leaves\n%s\nwant what was there\n%s", after, before)
				}
			})
		}
	}
}

// TestASubscriptionIsDeletedWithItsSchedule, whatever that has after this month.
func TestASubscriptionIsDeletedWithItsSchedule(t *testing.T) { // PAY-AC37, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for _, ends := range []string{"release", "cancel"} {
		t.Run(ends, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Lake", 1100, nil)
			_, sub := s.Bought("org-a", Good, has)
			id := s.Does("POST", "subscription_schedules", "from_subscription", sub)["id"].(string)
			form := thisMonth(s.Does("GET", "subscription_schedules/"+id))
			form[1] = ends
			s.Does("POST", "subscription_schedules/"+id, form...)
			if is, k := s.Does("DELETE", "subscriptions/"+sub), s.Does("GET", "subscription_schedules/"+id); is["status"] != "canceled" || is["schedule"] != id || k["status"] != "canceled" {
				t.Errorf("it is %v with the schedule %v, and that is %v, want canceled, %s and canceled", is["status"], is["schedule"], k["status"], id)
			}
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			if n := len(ofIt(s, "invoices", sub)); n != 1 {
				t.Errorf("in April it has %d invoices, want the one of March", n)
			}
		})
	}
}

// TestWhatIsNotedBeginsThoughItIsSoldNoMore: its product was right when it was noted, and has another tax code or
// none by the turn.
func TestWhatIsNotedBeginsThoughItIsSoldNoMore(t *testing.T) { // PAY-R8, phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for _, code := range []string{"", Untaxed} {
		t.Run("to "+code, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.Advance(theFirst(time.March))
			_, has := s.Sells("Lake", 1100, nil)
			product, price := s.Sells("Harbour", 700, nil)
			_, sub := s.Bought("org-a", Good, has)
			if status, body := s.noting(sub, "a key", price); status != 200 {
				t.Fatalf("it is answered %d: %s", status, body)
			}
			s.Does("POST", "products/"+product, "tax_code", code)
			told := len(s.News())
			s.Advance(theFirst(time.April).Add(2 * time.Hour))
			is := s.Does("GET", "subscriptions/"+sub)
			now := is["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["price"].(map[string]any)["id"]
			last := ofIt(s, "invoices", sub)[0].(map[string]any)
			if is["status"] != "active" || now != price || last["status"] != "paid" || last["amount_paid"] != 700.0 || last["billing_reason"] != "subscription_cycle" {
				t.Errorf("in April it is %v of %v, and the last invoice is %v of %v for %v, want active of %s and 700 paid", is["status"], now, last["status"], last["amount_paid"], last["billing_reason"], price)
			}
			k := s.Does("GET", "subscription_schedules/"+fmt.Sprint(is["schedule"]))
			if k["status"] != "active" || len(k["phases"].([]any)) != 2 || k["end_behavior"] != "release" {
				t.Errorf("in April the schedule is %v, %v, of %v, want active, release and two phases", k["status"], k["end_behavior"], k["phases"])
			}
			for _, kind := range []string{"customer.subscription.updated", "subscription_schedule.updated", "invoice.paid"} {
				if has := kindsOf(s.News()[told:]); !slices.Contains(has, kind) {
					t.Errorf("in April the news are %v, want %s among them", has, kind)
				}
			}
		})
	}
}

// TestATaxCodeChangesWhereNobodyHasBought, and the news says what it was: also where a payment page is open for the
// product, or it is noted for the 1st.
func TestATaxCodeChangesWhereNobodyHasBought(t *testing.T) { // phase 3 Q7, tried on 2026-12-28
	t.Parallel()
	for what, does := range map[string]func(s *Stripe, sub, price string){
		"never sold": func(*Stripe, string, string) {}, "a page is open": func(s *Stripe, _, price string) { pageFor(s, price) },
		"it is noted": func(s *Stripe, sub, price string) { s.noting(sub, "a key", price) },
	} {
		for _, code := range []string{"", Untaxed} {
			t.Run(what+", "+code, func(t *testing.T) {
				t.Parallel()
				s := New(t)
				s.Advance(theFirst(time.March))
				_, has := s.Sells("Lake", 3300, nil)
				product, price := s.Sells("Harbour", 1100, nil)
				_, sub := s.Bought("org-a", Good, has)
				does(s, sub, price)
				s.Does("POST", "products/"+product, "tax_code", code)
				if is := s.Does("GET", "products/"+product)["tax_code"]; is != opt(code) {
					t.Errorf("it has %v, want %q", is, code)
				}
				news := s.News()
				var says struct {
					Data struct {
						Was map[string]any `json:"previous_attributes"`
					}
				}
				last := news[len(news)-1]
				if err := json.Unmarshal(last.Body, &says); err != nil || last.Kind != "product.updated" || says.Data.Was["tax_code"] != Taxed {
					t.Errorf("the news of it is %s, %v: %s", last.Kind, err, last.Body)
				}
			})
		}
	}
}

// TestWhatWasSoldKeepsItsTaxCode: it can't be taken off, so nobody has something that isn't sold any more by that.
func TestWhatWasSoldKeepsItsTaxCode(t *testing.T) { // phase 3 Q7, tried on 2026-12-28 with none
	t.Parallel()
	for _, code := range []string{"", Untaxed} {
		s := New(t)
		product, price := s.Sells("Harbour", 1100, nil)
		s.Bought("org-a", Good, price)
		told := len(s.News())
		status, body, err := try(t.Context(), s, "POST", "/v1/products/"+product, "a key", "tax_code", code)
		if err != nil || status != 400 || !strings.Contains(body, "cannot be updated to a Managed Payments ineligible code") || strings.Contains(body, `"code"`) || strings.Contains(body, `"param"`) {
			t.Errorf("to %q it is answered %d, %v: %s", code, status, err, body)
		}
		if is := s.Does("GET", "products/"+product)["tax_code"]; is != Taxed || len(s.News()) != told {
			t.Errorf("after %q it has %v, with %d news of it, want %s and none", code, is, len(s.News())-told, Taxed)
		}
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
