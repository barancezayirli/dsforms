package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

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
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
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
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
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
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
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
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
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
