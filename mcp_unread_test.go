package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
)

// A token that can't be read is not a wrong one, and the owner's agent is told the same: come again.
func TestAnAgentOfAnInstallIsToldToComeAgainWhenTokensCantBeRead(t *testing.T) {
	t.Parallel()
	_, r, s, token := installOf(t, roles.Everything())
	if _, err := s.DB().Exec("ALTER TABLE api_tokens RENAME TO zz_api_tokens"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || w.Header().Get("WWW-Authenticate") != "" || strings.Contains(w.Body.String(), "api_tokens") {
		t.Errorf("answered %d, Retry-After %q: %.200q; want 503 that names nothing", w.Code, w.Header().Get("Retry-After"), w.Body)
	}
}
