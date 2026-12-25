package flash

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const testSecret = "test-secret-key-32-chars-long!!"

func TestSetWritesCookie(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Set(w, testSecret, "", "success", "Password updated.")
	cookies := w.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == CookieName {
			found = true
			if c.Value == "" {
				t.Error("cookie value is empty")
			}
		}
	}
	if !found {
		t.Fatal("flash cookie not set")
	}
}

// TestTheFlashCookieHasTheNewName is GRD-D5.
func TestTheFlashCookieHasTheNewName(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Set(w, testSecret, "", "success", "Done!")
	set := w.Result().Cookies()[0]
	if set.Name != "formward_flash" {
		t.Errorf("GRD-D5 the cookie is named %q, want formward_flash", set.Name)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: OldCookieName, Value: set.Value})
	if _, message := Get(req, httptest.NewRecorder(), testSecret, ""); message != "" {
		t.Errorf("GRD-D5 the old cookie still shows %q", message)
	}
}

func TestGetReadsAndClears(t *testing.T) {
	t.Parallel()
	w1 := httptest.NewRecorder()
	Set(w1, testSecret, "", "success", "Done!")
	cookies := w1.Result().Cookies()

	req := httptest.NewRequest("GET", "/", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w2 := httptest.NewRecorder()
	msgType, message := Get(req, w2, testSecret, "")
	if msgType != "success" {
		t.Errorf("msgType = %q, want %q", msgType, "success")
	}
	if message != "Done!" {
		t.Errorf("message = %q, want %q", message, "Done!")
	}
	clearCookies := w2.Result().Cookies()
	found := false
	for _, c := range clearCookies {
		if c.Name == CookieName && c.MaxAge == -1 {
			found = true
		}
	}
	if !found {
		t.Error("flash cookie not cleared after Get")
	}
}

func TestGetMissingCookie(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	msgType, message := Get(req, w, testSecret, "")
	if msgType != "" || message != "" {
		t.Errorf("expected empty strings, got %q %q", msgType, message)
	}
}

func TestGetTamperedCookie(t *testing.T) {
	t.Parallel()
	w1 := httptest.NewRecorder()
	Set(w1, testSecret, "", "error", "Bad thing happened")
	cookies := w1.Result().Cookies()

	req := httptest.NewRequest("GET", "/", nil)
	for _, c := range cookies {
		c.Value = c.Value + "tampered"
		req.AddCookie(c)
	}
	w2 := httptest.NewRecorder()
	msgType, message := Get(req, w2, testSecret, "")
	if msgType != "" || message != "" {
		t.Errorf("expected empty strings for tampered, got %q %q", msgType, message)
	}
}

func TestFlashRoundTripTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		msgType string
		message string
	}{
		{"success", "Password updated."},
		{"error", "Something went wrong."},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.msgType, func(t *testing.T) {
			t.Parallel()
			w1 := httptest.NewRecorder()
			Set(w1, testSecret, "", tt.msgType, tt.message)
			req := httptest.NewRequest("GET", "/", nil)
			for _, c := range w1.Result().Cookies() {
				req.AddCookie(c)
			}
			w2 := httptest.NewRecorder()
			gotType, gotMsg := Get(req, w2, testSecret, "")
			if gotType != tt.msgType {
				t.Errorf("msgType = %q, want %q", gotType, tt.msgType)
			}
			if gotMsg != tt.message {
				t.Errorf("message = %q, want %q", gotMsg, tt.message)
			}
		})
	}
}

// The page to sign in shows one message, that a restore is done. Any other was put
// there for the page behind it, so it has to be there still.
func TestTakeLeavesAMessageForThePageItIsMeantFor(t *testing.T) { // T15-AC2
	t.Parallel()
	carrying := func(msgType, message, secret string) *http.Request {
		w := httptest.NewRecorder()
		Set(w, secret, "", msgType, message)
		r := httptest.NewRequest("GET", "/admin/login", nil)
		for _, c := range w.Result().Cookies() {
			r.AddCookie(c)
		}
		return r
	}
	for _, tt := range []struct {
		name string
		r    *http.Request
		took bool
	}{
		{"the one that is asked for", carrying("restored", "yes", testSecret), true},
		{"another one", carrying("success", "Form saved.", testSecret), false},
		{"one that only says the word", carrying("success", "restored:yes", testSecret), false},
		{"one that this program did not sign", carrying("restored", "yes", "another-secret"), false},
		{"none", httptest.NewRequest("GET", "/admin/login", nil), false},
	} {
		w := httptest.NewRecorder()
		if took := Take(tt.r, w, testSecret, "", "restored"); took != tt.took {
			t.Errorf("T15-AC2 %s: taken %v, want %v", tt.name, took, tt.took)
		}
		var cleared bool
		for _, c := range w.Result().Cookies() {
			cleared = cleared || c.Name == CookieName && c.MaxAge < 0
		}
		if cleared != tt.took {
			t.Errorf("T15-AC2 %s: the browser is told to drop the message: %v, want %v", tt.name, cleared, tt.took)
		}
	}
}
