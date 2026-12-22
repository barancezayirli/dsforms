package handler

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// webhookCall is one recorded Send. Both halves are kept because asserting only
// that *a* webhook fired passes when the wrong form's webhook fires, or when the
// payload carries the wrong submission.
type webhookCall struct {
	Form store.Form
	Sub  store.Submission
}

type mockWebhookSender struct {
	mu    sync.Mutex
	calls []webhookCall
	ch    chan struct{}
}

func newMockWebhookSender() *mockWebhookSender {
	return &mockWebhookSender{ch: make(chan struct{}, 10)}
}

func (m *mockWebhookSender) Send(form store.Form, sub store.Submission) error {
	m.mu.Lock()
	m.calls = append(m.calls, webhookCall{Form: form, Sub: sub})
	m.mu.Unlock()
	m.ch <- struct{}{}
	return nil
}

func (m *mockWebhookSender) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

// lastCall returns the most recent recorded Send, and whether there was one.
func (m *mockWebhookSender) lastCall() (webhookCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return webhookCall{}, false
	}
	return m.calls[len(m.calls)-1], true
}

func (m *mockWebhookSender) wait(timeout time.Duration) bool {
	select {
	case <-m.ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func setupSubmit(t *testing.T) (*store.Store, *mail.MockMailer, *chi.Mux) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	m := mail.NewMockMailer()
	h := &SubmitHandler{Store: s, Notifier: m, BaseURL: "https://example.com", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)
	_ = s.CreateForm(store.Form{ID: "test-form", Name: "Test", EmailTo: "test@example.com", Redirect: "https://example.com/thanks"})
	return s, m, r
}

func TestSubmitUnknownForm(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	req := httptest.NewRequest("POST", "/f/nonexistent", strings.NewReader("name=test"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestSubmitHoneypotIgnored(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"name": {"test"}, "_honeypot": {"bot-value"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (honeypot)", len(subs))
	}
	// The honeypot is the one path that still drops rather than holds. Asserting
	// only an empty inbox would pass just as happily if it started quarantining
	// instead — which would bury the review queue under the highest-volume bot
	// traffic on the instance.
	held, err := s.HeldSubmissions(store.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 0 {
		t.Errorf("honeypot hits must be dropped, not held: %v", held)
	}
}

func TestSubmitValidStoresSubmission(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}, "email": {"alice@example.com"}, "message": {"Hello"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 1 {
		t.Fatalf("submissions = %d, want 1", len(subs))
	}
	if subs[0].Data["name"] != "Alice" {
		t.Errorf("Data[name] = %q, want Alice", subs[0].Data["name"])
	}
}

func TestSubmitTriggersEmail(t *testing.T) {
	t.Parallel()
	_, m, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if !m.Wait(2 * time.Second) {
		t.Fatal("email not sent within timeout")
	}
	if m.CallCount() != 1 {
		t.Errorf("email calls = %d, want 1", m.CallCount())
	}
}

// TestSubmitNotificationCarriesCreatedAt guards the notification timestamp. The
// submission handed to the Notifier is the in-memory struct, not a re-read row,
// so leaving CreatedAt to the DB default shipped a zero time.Time to the mailer
// and put "Date: Mon, 01 Jan 0001 00:00:00 +0000" on every notification email
// while the admin UI showed the correct time.
func TestSubmitNotificationCarriesCreatedAt(t *testing.T) {
	t.Parallel()
	s, m, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if !m.Wait(2 * time.Second) {
		t.Fatal("email not sent within timeout")
	}
	notified := m.Calls[0].Sub
	if notified.CreatedAt.IsZero() {
		t.Fatal("notified submission has zero CreatedAt; email Date header would read 01 Jan 0001")
	}
	subs, err := s.ListSubmissions("test-form")
	if err != nil {
		t.Fatalf("ListSubmissions error = %v", err)
	}
	if len(subs) != 1 {
		t.Fatalf("submissions = %d, want 1", len(subs))
	}
	if !notified.CreatedAt.Equal(subs[0].CreatedAt) {
		t.Errorf("notified CreatedAt = %v, stored CreatedAt = %v; email and admin UI must agree",
			notified.CreatedAt, subs[0].CreatedAt)
	}
}

// TestSubmitRedirectOffOriginRefused is the reproduction for the open redirect.
//
// This test used to assert the vulnerability: it posted an off-origin _redirect
// and required it to come back in the Location header. That is exactly what an
// attacker needs — a page anywhere can auto-submit a cross-site form to this
// endpoint and bounce the visitor to a phishing site carrying the trust of the
// domain they just submitted to.
//
// The fixture form's Redirect is https://example.com/thanks, so the submission
// lands there instead: refused, not failed. The submission itself is stored
// either way, which the sibling test below pins.
func TestSubmitRedirectOffOriginRefused(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}, "_redirect": {"https://other.com/done"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "https://example.com/thanks" {
		t.Errorf("Location = %q, want the form's configured redirect.\n"+
			"An off-origin _redirect must not reach the Location header — that is "+
			"the open redirect this exists to close.", loc)
	}
}

func TestSubmitFormRedirectUsed(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if loc := w.Header().Get("Location"); loc != "https://example.com/thanks" {
		t.Errorf("Location = %q, want https://example.com/thanks", loc)
	}
}

func TestSubmitDefaultRedirect(t *testing.T) {
	t.Parallel()
	s, m, _ := setupSubmit(t)
	_ = s.CreateForm(store.Form{ID: "no-redir", Name: "NoRedir", EmailTo: "t@t.com"})
	h := &SubmitHandler{Store: s, Notifier: m, BaseURL: "https://example.com", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/no-redir", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if loc := w.Header().Get("Location"); loc != "/success" {
		t.Errorf("Location = %q, want /success", loc)
	}
}

func TestSubmitJSONResponse(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	var resp map[string]bool
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("JSON decode error: %v", err)
	}
	if !resp["success"] {
		t.Error("success = false, want true")
	}
}

func TestSubmitEmptyFieldsReturns400(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	form := url.Values{"_redirect": {"https://x.com"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestSubmitInvalidEmailReturns400(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"email": {"' ORDER BY 1-- -"}, "message": {"hi"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (invalid email must not be stored)", len(subs))
	}
}

func TestSubmitInvalidEmailCaseInsensitiveField(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	form := url.Values{"Email": {"not-an-email"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

// TestSubmitTwoEmailFieldsAlwaysRejected pins the ambiguous-sender rejection,
// and pins it as *deterministic*.
//
// The previous implementation ranged the data map and returned on the first key
// that case-insensitively matched "email", so which of two such fields decided
// the request came down to Go's randomised map iteration: the same submission
// was a 400 or a 200 depending on the run. That nondeterminism was the visible
// half of a security bug — the same two-field trick unlocked an allow rule and
// skipped the spam filter entirely.
//
// One iteration proves nothing here, so this repeats: a "first key wins"
// regression would show up as an occasional 201, not a consistent one.
func TestSubmitTwoEmailFieldsAlwaysRejected(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)

	for i := 0; i < 50; i++ {
		form := url.Values{
			"email":   {"mallory@spam.example"},
			"Email":   {"vip@customer.com"},
			"message": {"hi"},
		}
		req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("run %d: status = %d, want 400 for two email fields", i, w.Code)
		}
	}

	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (an ambiguous sender must not be stored)", len(subs))
	}
}

func TestSubmitNoEmailFieldUnaffected(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}, "message": {"hi"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 (no email field must not be validated)", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 1 {
		t.Errorf("submissions = %d, want 1", len(subs))
	}
}

func TestSubmitXForwardedFor(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", "10.0.0.1, 192.168.1.1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) == 0 {
		t.Fatal("no submissions")
	}
	if subs[0].IP != "10.0.0.1" {
		t.Errorf("IP = %q, want 10.0.0.1", subs[0].IP)
	}
}

func TestSubmitXRealIP(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Real-IP", "10.0.0.2")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	subs, _ := s.ListSubmissions("test-form")
	if subs[0].IP != "10.0.0.2" {
		t.Errorf("IP = %q, want 10.0.0.2", subs[0].IP)
	}
}

func TestSubmitRemoteAddrFallback(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	subs, _ := s.ListSubmissions("test-form")
	if subs[0].IP != "192.0.2.1" {
		t.Errorf("IP = %q, want 192.0.2.1", subs[0].IP)
	}
}

func TestSubmitInternalFieldsNotStored(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{
		"name":      {"Alice"},
		"_honeypot": {""},
		"_redirect": {"https://x.com"},
		"_subject":  {"Custom Subject"},
	}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) == 0 {
		t.Fatal("no submissions")
	}
	for _, key := range []string{"_honeypot", "_redirect", "_subject"} {
		if _, ok := subs[0].Data[key]; ok {
			t.Errorf("internal field %q should not be stored", key)
		}
	}
}

func TestExtractIPXForwardedFor(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.5, 70.41.3.18")
	if got := ExtractIP(req); got != "203.0.113.5" {
		t.Errorf("ExtractIP = %q, want 203.0.113.5", got)
	}
}

func TestExtractIPXRealIP(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Real-IP", "203.0.113.6")
	if got := ExtractIP(req); got != "203.0.113.6" {
		t.Errorf("ExtractIP = %q, want 203.0.113.6", got)
	}
}

func TestExtractIPRemoteAddr(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	// httptest sets RemoteAddr to "192.0.2.1:1234"
	if got := ExtractIP(req); got != "192.0.2.1" {
		t.Errorf("ExtractIP = %q, want 192.0.2.1", got)
	}
}

func TestSubmitWebhookFired(t *testing.T) {
	t.Parallel()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	_ = s.CreateForm(store.Form{
		ID: "wh-form", Name: "WH", EmailTo: "test@test.com",
		WebhookURL: "https://hooks.example.com", WebhookFormat: "generic",
	})
	m := mail.NewMockMailer()
	wh := newMockWebhookSender()
	h := &SubmitHandler{Store: s, Notifier: m, Webhook: wh, BaseURL: "https://example.com", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)

	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/wh-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if !wh.wait(2 * time.Second) {
		t.Fatal("webhook not called within timeout")
	}
	if wh.callCount() != 1 {
		t.Errorf("webhook calls = %d, want 1", wh.callCount())
	}
}

func TestSubmitNoWebhook(t *testing.T) {
	t.Parallel()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	_ = s.CreateForm(store.Form{ID: "no-wh", Name: "NoWH", EmailTo: "test@test.com"})
	m := mail.NewMockMailer()
	wh := newMockWebhookSender()
	h := &SubmitHandler{Store: s, Notifier: m, Webhook: wh, BaseURL: "https://example.com", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)

	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/no-wh", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// Wait for email to fire (proves goroutine ran)
	if !m.Wait(2 * time.Second) {
		t.Fatal("email not sent")
	}
	// Webhook should NOT have been called
	if wh.callCount() != 0 {
		t.Errorf("webhook calls = %d, want 0", wh.callCount())
	}
}

func TestSubmitSpamHeld(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{
		"name":    {"bot"},
		"message": {"casino deals, buy backlinks now"},
	}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// The response still looks like success — a bot must not learn it was
	// caught — but the submission is now held for review rather than binned.
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 (indistinguishable from success)", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (spam kept out of the inbox)", len(subs))
	}
	// Asserting the inbox is empty is not enough on its own: that would also
	// hold if quarantine were reverted to a silent drop.
	held, err := s.HeldSubmissions(store.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("held = %d, want 1 — spam must be recoverable, not discarded", len(held))
	}
}

func TestSubmitSpamHeldJSON(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{
		"name":    {"bot"},
		"message": {"casino deals, buy backlinks now"},
	}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (JSON response indistinguishable from success)", w.Code)
	}
	var body map[string]bool
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("json unmarshal: %v", err)
	}
	if !body["success"] {
		t.Errorf("body = %v, want success=true", body)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (spam kept out of the inbox)", len(subs))
	}
	// As with the non-JSON twin: an empty inbox alone would also hold if
	// quarantine were reverted to a silent drop.
	held, err := s.HeldSubmissions(store.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 {
		t.Errorf("held = %d, want 1 — spam must be recoverable, not discarded", len(held))
	}
}

func TestSubmitHamWithOneLinkStored(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{
		"name":    {"Jane Doe"},
		"message": {"Loved the talk! Slides at https://example.com — thanks."},
	}
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 1 {
		t.Errorf("submissions = %d, want 1 (ham stored)", len(subs))
	}
}

func TestSubmitNoEmailNoWebhook(t *testing.T) {
	t.Parallel()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	_ = s.CreateForm(store.Form{ID: "silent", Name: "Silent"})
	h := &SubmitHandler{Store: s, Notifier: nil, Webhook: nil, BaseURL: "https://example.com", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)

	form := url.Values{"name": {"Alice"}}
	req := httptest.NewRequest("POST", "/f/silent", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("silent")
	if len(subs) != 1 {
		t.Errorf("submissions = %d, want 1", len(subs))
	}
}

func TestSubmitThirdSameIPHeld(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)

	submit := func() *httptest.ResponseRecorder {
		form := url.Values{"name": {"Alice"}, "message": {"hello there"}}
		req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	submit()
	submit()
	w := submit()

	if w.Code != http.StatusFound {
		t.Errorf("3rd submission status = %d, want 302 (indistinguishable from success)", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 2 {
		t.Errorf("submissions = %d, want 2 (1st and 2nd accepted, 3rd held)", len(subs))
	}
	held, err := s.HeldSubmissions(store.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("held = %d, want 1 — the 3rd is quarantined, not discarded", len(held))
	}
}

// TestSubmitContentSpamStillCountsTowardIPRepeat pins the invariant that
// Tracker.Seen runs on every submission, including ones already caught by
// content scoring. If Seen were moved inside the scoring branch, the two spam
// submissions below would never be counted, and the 3rd — clean content from
// the same IP — would be accepted instead of held.
func TestSubmitContentSpamStillCountsTowardIPRepeat(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)

	submit := func(message string) *httptest.ResponseRecorder {
		form := url.Values{"name": {"Alice"}, "message": {message}}
		req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", "203.0.113.44")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1st and 2nd: markup-link spam — an instant drop on content score alone.
	submit(`<a href="http://x.com">click</a>`)
	submit(`<a href="http://y.com">click</a>`)
	// 3rd: perfectly clean content, same IP — must still be held as a repeat.
	w := submit("hello there, loved the talk")

	if w.Code != http.StatusFound {
		t.Errorf("3rd submission status = %d, want 302 (indistinguishable from success)", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (2 spam held, 3rd held as IP repeat)", len(subs))
	}
	held, err := s.HeldSubmissions(store.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 3 {
		t.Errorf("held = %d, want all 3 recoverable", len(held))
	}
}

func TestSubmitSecondSameIPStillStored(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)

	submit := func() *httptest.ResponseRecorder {
		form := url.Values{"name": {"Alice"}, "message": {"hello there"}}
		req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", "203.0.113.10")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	submit()
	w := submit()

	if w.Code != http.StatusFound {
		t.Errorf("2nd submission status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("test-form")
	if len(subs) != 2 {
		t.Errorf("submissions = %d, want 2 (repeat threshold is 3rd, not 2nd)", len(subs))
	}
}

// TestREADMEDocumentsOnlyFieldsThatExist keeps the hidden-field table honest.
//
// The README advertised `_subject` as a custom notification subject line for
// five months. Nothing read it, and internalFields stripped it before storage —
// so a user who followed the documentation lost the value twice, with no error
// anywhere. Worse than the backup field-name bug, which at least printed
// something.
//
// It stays unimplemented deliberately: the notification goes to the form's owner
// and the value would come from an anonymous submitter, so honouring it hands a
// stranger the subject line of mail arriving in the operator's inbox. This test
// stops the row coming back without an implementation behind it.
func TestREADMEDocumentsOnlyFieldsThatExist(t *testing.T) {
	t.Parallel()

	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("read README: %v", err)
	}

	// Every `_field` the hidden-field table names must be read somewhere in this
	// package, or it is documentation for something that does not happen.
	documented := regexp.MustCompile(`\|\s*`+"`"+`(_\w+)`+"`").FindAllStringSubmatch(string(readme), -1)
	if len(documented) == 0 {
		t.Fatal("no hidden fields found in the README table; the scan is no longer matching it")
	}

	src, err := os.ReadFile("submit.go")
	if err != nil {
		t.Fatalf("read submit.go: %v", err)
	}
	waitlist, err := os.ReadFile("waitlist_submit.go")
	if err != nil {
		t.Fatalf("read waitlist_submit.go: %v", err)
	}
	handlers := string(src) + string(waitlist)

	for _, m := range documented {
		field := m[1]
		if !regexp.MustCompile(`FormValue\("` + field + `"\)`).MatchString(handlers) {
			t.Errorf("README documents %q but no handler reads it.\n"+
				"A user who follows the documentation gets no error and no effect — "+
				"either implement it or remove the row.", field)
		}
	}
	t.Logf("checked %d documented hidden field(s)", len(documented))
}

// The rest of the redirect rule. Each of these covers a way out of Handle, and
// the point of having them all is that the old code resolved the destination
// separately at each one — which is how the honeypot branch kept returning the
// raw value while the main path was being fixed.

func TestSubmitRedirectSameOriginAllowed(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	// The fixture form's Redirect is https://example.com/thanks, so the operator
	// has vouched for that origin and any page on it is fair game. This is the
	// documented feature the fix has to keep working.
	form := url.Values{"name": {"Alice"}, "_redirect": {"https://example.com/other-page"}}
	w := postSubmit(r, form, "")
	if loc := w.Header().Get("Location"); loc != "https://example.com/other-page" {
		t.Errorf("Location = %q, want the requested page on the configured origin", loc)
	}
}

func TestSubmitRedirectRelativeAllowed(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	w := postSubmit(r, url.Values{"name": {"Alice"}, "_redirect": {"/thanks"}}, "")
	if loc := w.Header().Get("Location"); loc != "/thanks" {
		t.Errorf("Location = %q, want /thanks", loc)
	}
}

// TestSubmitHoneypotRedirectOffOriginRefused covers the branch a four-call-site
// fix forgets. A bot filling the honeypot still gets a redirect, and it was the
// one computed from the raw submitted value.
func TestSubmitHoneypotRedirectOffOriginRefused(t *testing.T) {
	t.Parallel()
	s, _, r := setupSubmit(t)
	form := url.Values{
		"name":      {"Bot"},
		"_honeypot": {"filled"},
		"_redirect": {"https://evil.example.net/phish"},
	}
	w := postSubmit(r, form, "")
	if loc := w.Header().Get("Location"); loc != "https://example.com/thanks" {
		t.Errorf("Location = %q, want the configured redirect — the honeypot branch "+
			"is a separate exit and must apply the same rule", loc)
	}
	// Still dropped, not stored: the refusal must not change what the honeypot does.
	if subs, _ := s.ListSubmissions("test-form"); len(subs) != 0 {
		t.Errorf("stored %d submissions, want 0 — the honeypot still drops", len(subs))
	}
}

// TestSubmitRedirectRefusedStillStoresSubmission asserts the behaviour rather
// than its absence. Without it, a future "just return 400 on a bad redirect"
// passes every other test here while throwing away real mail over a query
// parameter.
func TestSubmitRedirectRefusedStillStoresSubmission(t *testing.T) {
	t.Parallel()
	s, m, r := setupSubmit(t)
	form := url.Values{
		"name":      {"Alice"},
		"email":     {"alice@example.org"},
		"_redirect": {"https://evil.example.net/phish"},
	}
	w := postSubmit(r, form, "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 — a refused destination is not a failed submission", w.Code)
	}
	subs, err := s.ListSubmissions("test-form")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(subs) != 1 {
		t.Fatalf("stored %d submissions, want 1 — the submission was lost over its redirect", len(subs))
	}
	if subs[0].Data["name"] != "Alice" {
		t.Errorf("stored name = %q, want Alice", subs[0].Data["name"])
	}
	// Delivery is asynchronous, so wait for it rather than sampling.
	if !m.Wait(2 * time.Second) {
		t.Error("no notification sent; a refused redirect must not suppress delivery")
	}
}

// TestSubmitRedirectJSONUnaffected: the JSON branch never emitted a Location and
// still must not, refused or otherwise.
func TestSubmitRedirectJSONUnaffected(t *testing.T) {
	t.Parallel()
	_, _, r := setupSubmit(t)
	form := url.Values{"name": {"Alice"}, "_redirect": {"https://evil.example.net/phish"}}
	w := postSubmit(r, form, "application/json")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "" {
		t.Errorf("Location = %q, want no Location header at all on the JSON path", loc)
	}
	if body := w.Body.String(); !strings.Contains(body, `"success":true`) {
		t.Errorf("body = %q, want the success payload", body)
	}
}

// TestSubmitRedirectWithNoAnchorsFallsBackToSuccess pins the accepted upgrade
// break as a decision rather than an accident: a form with no configured
// Redirect, on an instance with no BASE_URL, accepts relative paths only.
func TestSubmitRedirectWithNoAnchorsFallsBackToSuccess(t *testing.T) {
	t.Parallel()
	s, m, _ := setupSubmit(t)
	_ = s.CreateForm(store.Form{ID: "bare", Name: "Bare", EmailTo: "t@example.com"})
	h := &SubmitHandler{Store: s, Notifier: m, BaseURL: "", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)

	req := httptest.NewRequest("POST", "/f/bare",
		strings.NewReader(url.Values{"name": {"Alice"}, "_redirect": {"https://customer.example/thanks"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if loc := w.Header().Get("Location"); loc != "/success" {
		t.Errorf("Location = %q, want /success.\nWith no configured Redirect and no "+
			"BASE_URL there is no origin anyone vouched for, so an absolute _redirect "+
			"has nothing to match. This is the upgrade break, recorded deliberately.", loc)
	}
}

// TestSubmitRedirectAllowedBySameOriginBaseURL covers the third anchor, and is
// the first test to make BaseURL a field this handler actually reads.
func TestSubmitRedirectAllowedBySameOriginBaseURL(t *testing.T) {
	t.Parallel()
	s, m, _ := setupSubmit(t)
	_ = s.CreateForm(store.Form{ID: "bare", Name: "Bare", EmailTo: "t@example.com"})
	h := &SubmitHandler{Store: s, Notifier: m, BaseURL: "https://forms.example.com", Screener: screen.New(1000)}
	r := chi.NewRouter()
	r.Post("/f/{formID}", h.Handle)

	req := httptest.NewRequest("POST", "/f/bare",
		strings.NewReader(url.Values{"name": {"Alice"}, "_redirect": {"https://forms.example.com/thanks"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if loc := w.Header().Get("Location"); loc != "https://forms.example.com/thanks" {
		t.Errorf("Location = %q, want the requested page on this instance's own origin", loc)
	}
}

// postSubmit posts a form to the test-form endpoint.
func postSubmit(r *chi.Mux, form url.Values, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/f/test-form", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// TestRefusedRedirectLogsTheOriginAndNotThePath enforces a rule the code states
// three times and nothing checked.
//
// urlsafe.Origin strips the path, and TestOriginNeverLeaksThePath pins that. But
// nothing pinned that the call site uses it: changing redirectTarget to log the
// raw requested value writes the full submitter-supplied URL, query and all,
// into the log — and the whole suite stayed green. A redirect can carry a
// tracking token or an email address, and this repo's rule is that
// submission-adjacent values do not enter logs.
func TestRefusedRedirectLogsTheOriginAndNotThePath(t *testing.T) {
	// Not parallel: it swaps the global log output.
	_, _, r := setupSubmit(t)

	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	const secret = "tracking-token-9f83a"
	form := url.Values{
		"name":      {"Alice"},
		"_redirect": {"https://evil.example.net/landing?token=" + secret},
	}
	postSubmit(r, form, "")

	logged := buf.String()
	if !strings.Contains(logged, "refused off-origin _redirect") {
		t.Fatalf("no refusal was logged; an operator has nothing to correlate against.\ngot:\n%s", logged)
	}
	if !strings.Contains(logged, "https://evil.example.net") {
		t.Errorf("the refusal does not name the origin that was refused.\ngot:\n%s", logged)
	}
	if strings.Contains(logged, secret) {
		t.Errorf("the log line contains the redirect's query string (%q).\n"+
			"Refusals log the origin only — a redirect URL can carry a token or an "+
			"address, and those do not go into logs.\ngot:\n%s", secret, logged)
	}
	if strings.Contains(logged, "/landing") {
		t.Errorf("the log line contains the redirect's path.\ngot:\n%s", logged)
	}
}
