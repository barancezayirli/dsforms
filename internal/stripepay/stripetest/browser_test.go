package stripetest

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The pages of Stripe as a browser comes to them (T22 of phase 3).

// browses opens a page, or sends what is chosen there, and gives what comes: the status, where
// it leads and the page.
func browses(t *testing.T, at string, chosen ...string) (status int, to, page string) {
	t.Helper()
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var got *http.Response
	var err error
	if len(chosen) == 0 {
		got, err = client.Get(at)
	} else {
		form := url.Values{}
		for n := 0; n < len(chosen); n += 2 {
			form.Set(chosen[n], chosen[n+1])
		}
		got, err = client.PostForm(at, form)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	body, err := io.ReadAll(got.Body)
	if err != nil {
		t.Fatal(err)
	}
	return got.StatusCode, got.Header.Get("Location"), string(body)
}

// served has a payment page for the days left of 10.00 from 20 January, which are 3.84.
func served(t *testing.T) (s *Stripe, at, id string) {
	t.Helper()
	s = New(t).Serve()
	_, price := s.Sells("One", 1000, nil)
	page := pageFor(s, price)
	return s, page["url"].(string), page["id"].(string)
}

func TestABrowserPaysOnThePaymentPage(t *testing.T) { // PAY-AC7
	t.Parallel()
	s, at, id := served(t)
	if !strings.HasPrefix(at, s.URL+"/c/") {
		t.Fatalf("the payment page is at %q, which no browser comes to", at)
	}
	if status, _, page := browses(t, at); status != http.StatusOK || !strings.Contains(page, "3.84 usd") || !strings.Contains(page, "10.00 usd") || !strings.Contains(page, "One") {
		t.Errorf("it answers %d and doesn't say what is to be paid: %s", status, page)
	}
	if status, to, page := browses(t, at, "card", string(Refused), "do", "pay"); status != http.StatusPaymentRequired || to != "" || !strings.Contains(page, "refused") || !strings.Contains(page, "<form") {
		t.Errorf("a card that is refused is answered %d, to %q: %s", status, to, page)
	}
	if status, to, page := browses(t, at, "card", string(Asks), "do", "pay"); status != http.StatusOK || to != "" || !strings.Contains(page, "Yes, it is me") {
		t.Errorf("where the bank asks it is answered %d, to %q: %s", status, to, page)
	}
	if status, _, page := browses(t, at, "card", string(Asks), "do", "no"); status != http.StatusPaymentRequired || !strings.Contains(page, "refused") {
		t.Errorf("a no to the bank is answered %d: %s", status, page)
	}
	if paid := s.Does("GET", "checkout/sessions/"+id)["status"]; paid != "open" {
		t.Fatalf("with nothing paid the page is %v", paid)
	}
	status, to, _ := browses(t, at, "card", string(Asks), "do", "yes")
	if want := s.Does("GET", "checkout/sessions/"+id)["success_url"]; status != http.StatusSeeOther || to != want {
		t.Errorf("paid, it is answered %d and leads to %q, want %v", status, to, want)
	}
	if again, to, _ := browses(t, at, "card", string(Good), "do", "pay"); again != http.StatusConflict || to != "" {
		t.Errorf("paid a second time it is answered %d, to %q", again, to)
	}
	if n := len(s.Does("GET", "subscriptions")["data"].([]any)); n != 1 {
		t.Errorf("there are %d subscriptions, want one", n)
	}
}

func TestAPaymentPageInABrowserRunsOut(t *testing.T) { // PAY-AC9, PAY-E27
	t.Parallel()
	s, at, _ := served(t)
	s.Advance(s.Now().Add(25 * time.Hour))
	if _, _, page := browses(t, at); !strings.Contains(page, "run out") || strings.Contains(page, "<form") {
		t.Errorf("a page that ran out says %s", page)
	}
	if status, to, _ := browses(t, at, "card", string(Good), "do", "pay"); status != http.StatusConflict || to != "" {
		t.Errorf("it is still paid: %d, to %q", status, to)
	}
	if status, _, _ := browses(t, s.URL+"/c/never"); status != http.StatusNotFound {
		t.Errorf("a page that never was answers %d", status)
	}
}

// TestABrowserPaysAnOpenInvoiceAndChangesTheCard: what the later pages need.
func TestABrowserPaysAnOpenInvoiceAndChangesTheCard(t *testing.T) { // PAY-AC24, PAY-AC26
	t.Parallel()
	s := New(t).Serve()
	_, price := s.Sells("One", 1000, nil)
	customer, sub := s.Bought("org", Good, price)
	setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
	card := s.Does("POST", "billing_portal/sessions", "customer", customer, "configuration", setting, "return_url", "https://forms.example/back")["url"].(string)
	if status, _, page := browses(t, card, "card", string(Refused), "do", "pay"); status != http.StatusOK || !strings.Contains(page, "saved") || !strings.Contains(page, "https://forms.example/back") {
		t.Errorf("the page of the card answers %d: %s", status, page)
	}
	if by := s.Does("GET", "subscriptions/"+sub, "expand[]", "default_payment_method")["default_payment_method"]; by.(map[string]any)["card"].(map[string]any)["last4"] != string(Refused) {
		t.Errorf("the plan is paid with %v", by)
	}

	s.Advance(time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	latest := func() map[string]any {
		return s.Does("GET", "invoices", "customer", customer)["data"].([]any)[0].(map[string]any)
	}
	at := latest()["hosted_invoice_url"].(string)
	if _, _, page := browses(t, at); !strings.Contains(page, "10.00 usd") {
		t.Errorf("the open invoice says %s", page)
	}
	if status, _, _ := browses(t, at, "card", string(Refused), "do", "pay"); status != http.StatusPaymentRequired || latest()["status"] != "open" {
		t.Errorf("refused, it is answered %d and the invoice is %v", status, latest()["status"])
	}
	if status, _, page := browses(t, at, "card", string(Good), "do", "pay"); status != http.StatusOK || !strings.Contains(page, "was paid") || latest()["status"] != "paid" {
		t.Errorf("paid, it is answered %d: %s", status, page)
	}
}

// TestACardThatIsOnlyAddedPaysNothing: on Stripe's page of the card it has to be chosen for the
// plan too, as the real one was found to do it.
func TestACardThatIsOnlyAddedPaysNothing(t *testing.T) { // PAY-AC24
	t.Parallel()
	s := New(t).Serve()
	_, price := s.Sells("One", 1000, nil)
	customer, sub := s.Bought("org", Good, price)
	setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
	at := s.Does("POST", "billing_portal/sessions", "customer", customer, "configuration", setting, "return_url", "https://forms.example/back")["url"].(string)
	pays := func() any {
		return s.Does("GET", "subscriptions/"+sub, "expand[]", "default_payment_method")["default_payment_method"].(map[string]any)["card"].(map[string]any)["last4"]
	}
	told := len(s.News())
	s.Adds(at, Disputed)
	if status, _, page := browses(t, at, "card", string(Disputed), "do", "add"); status != http.StatusOK || !strings.Contains(page, "still paid with the other one") || !strings.Contains(page, "<form") {
		t.Errorf("to only add a card is answered %d: %s", status, page)
	}
	if pays() != string(Good) || len(s.News()) != told {
		t.Errorf("with a card that was only added the plan is paid with %v, and %d news were told", pays(), len(s.News())-told)
	}
	if browses(t, at, "card", string(Disputed), "do", "pay"); pays() != string(Disputed) || len(s.News()) == told {
		t.Errorf("chosen and saved, the plan is paid with %v, and %d news were told", pays(), len(s.News())-told)
	}
}

// TestAnInvoiceIsAFile, and one that is a draft or never was has none.
func TestAnInvoiceIsAFile(t *testing.T) { // PAY-AC23
	t.Parallel()
	s := New(t).Serve()
	_, price := s.Sells("One", 1000, nil)
	customer, _ := s.Bought("org", Good, price)
	file := func(at string) (status int, kind, name string) {
		got, err := http.Get(at)
		if err != nil {
			t.Fatal(err)
		}
		defer got.Body.Close()
		return got.StatusCode, got.Header.Get("Content-Type"), got.Header.Get("Content-Disposition")
	}
	one := s.Does("GET", "invoices", "customer", customer)["data"].([]any)[0].(map[string]any)
	if status, kind, name := file(one["invoice_pdf"].(string)); status != http.StatusOK || kind != "application/pdf" || !strings.Contains(name, one["number"].(string)) {
		t.Errorf("the file of an invoice is answered %d, %q, %q", status, kind, name)
	}
	s.Advance(time.Date(2027, 2, 1, 10, 30, 0, 0, time.UTC)) // the month is a draft for an hour
	draft := s.Does("GET", "invoices", "customer", customer)["data"].([]any)[0].(map[string]any)
	if draft["status"] != "draft" || draft["invoice_pdf"] != nil {
		t.Fatalf("this tests no draft: %v, %v", draft["status"], draft["invoice_pdf"])
	}
	for _, id := range []string{draft["id"].(string), "in_never"} {
		if status, _, _ := file(s.URL + "/i/" + id + "/pdf"); status != http.StatusNotFound {
			t.Errorf("the file of %s is answered %d", id, status)
		}
	}
}

func TestItBeginsOnAnotherDay(t *testing.T) { // PAY-AC7
	t.Parallel()
	s, day := New(t), time.Date(2026, 5, 6, 7, 8, 9, 10, time.UTC)
	s.Begins(day)
	if !s.Now().Equal(day.Truncate(time.Second)) {
		t.Errorf("it is %v there, want %v", s.Now(), day)
	}
}
