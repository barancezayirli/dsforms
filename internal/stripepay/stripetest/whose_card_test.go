package stripetest

import (
	"fmt"
	"testing"
	"time"
)

// TestTheCustomersCardPaysWhereThePlanHasNone: a month, a change and an open invoice are charged to the
// subscription's own card, and where it has none to the one that the customer has chosen
// (https://docs.stripe.com/api/subscriptions/object#subscription_object-default_payment_method). One
// request names both, for one subscription and in the list, as on the real Stripe on 2026-12-28.
func TestTheCustomersCardPaysWhereThePlanHasNone(t *testing.T) { // PAY-AC24, PAY-R12, design E11
	t.Parallel()
	s := New(t)
	_, small := s.Sells("Made up", 1100, nil)
	_, big := s.Sells("Made up too", 3300, nil)
	customer, sub := s.Bought("org-1", Good, small)
	const beside = "customer.invoice_settings.default_payment_method"
	card := func(v any) string {
		is, _ := v.(map[string]any)
		if is == nil {
			return fmt.Sprint(v)
		}
		digits, _ := is["card"].(map[string]any)
		if is["customer"] == nil {
			return fmt.Sprint(digits["last4"], " of nobody")
		}
		return fmt.Sprint(digits["last4"])
	}
	named := func(is map[string]any) string {
		return card(is["default_payment_method"]) + ", " + card(is["customer"].(map[string]any)["invoice_settings"].(map[string]any)["default_payment_method"])
	}
	names := func(when, want string) {
		t.Helper()
		if got := named(s.Does("GET", "subscriptions/"+sub, "expand[0]", "default_payment_method", "expand[1]", beside)); got != want {
			t.Errorf("%s it names %s, want %s", when, got, want)
		}
		all := s.Does("GET", "subscriptions", "customer", customer, "expand[0]", "data.default_payment_method", "expand[1]", "data."+beside)["data"].([]any)
		if len(all) != 1 || named(all[0].(map[string]any)) != want {
			t.Errorf("%s the list has %d, and not one that names %s", when, len(all), want)
		}
	}
	charged := func(when, want string) {
		t.Helper()
		last := s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)
		if got := fmt.Sprint(last["payment_method_details"].(map[string]any)["card"].(map[string]any)["last4"], " ", last["status"]); got != want {
			t.Errorf("%s the last charge is of %s, want %s", when, got, want)
		}
	}
	turnsTo := func(month time.Month) { s.Advance(time.Date(2027, month, 1, 12, 0, 0, 0, time.UTC)) }
	pays := func(want string) { // the code of the refusal, "" for none
		t.Helper()
		open := s.Does("GET", "invoices", "customer", customer, "status", "open")["data"].([]any)
		if len(open) != 1 {
			t.Fatalf("%d invoices are open, want the month", len(open))
		}
		no, _ := s.Does("POST", "invoices/"+open[0].(map[string]any)["id"].(string)+"/pay")["error"].(map[string]any)
		if got, _ := no["code"].(string); got != want || (no != nil) != (want != "") {
			t.Errorf("to pay the month is answered with %v, want the code %q", no, want)
		}
	}

	names("bought", "4242, <nil>")
	s.Chooses(customer, Slow)
	names("with another one beside", "4242, 7726")
	turnsTo(time.February)
	charged("with both, in February,", "4242 succeeded")

	s.DetachesOwn(sub)
	names("once its own one is taken away", "4242 of nobody, 7726")
	item := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	if got := s.Does("POST", "subscriptions/"+sub, "items[0][id]", item, "items[0][price]", big, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete"); got["error"] != nil {
		t.Errorf("a dearer price is refused: %v", got["error"])
	}
	charged("in that moment, for a change,", "7726 succeeded")
	s.RemovesOwn(sub)
	names("after it", "<nil>, 7726")
	turnsTo(time.March)
	charged("with the customer's alone, in March,", "7726 succeeded")

	s.Chooses(customer, Refused)
	turnsTo(time.April)
	charged("with one that the bank refuses, in April,", "0341 failed")
	pays("card_declined")
	s.Chooses(customer, Slow)
	pays("")
	charged("with another one", "7726 succeeded")

	told := len(s.News())
	s.Removes(customer)
	names("once that is taken away too", "<nil>, <nil>")
	if news := s.News()[told:]; len(news) != 1 || news[0].Kind != "payment_method.detached" {
		t.Errorf("of it Stripe tells %d things, want that the card is gone", len(news))
	}
	turnsTo(time.May)
	pays("missing")
}
