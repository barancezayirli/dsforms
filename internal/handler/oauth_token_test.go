package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	accounts "github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/store"
)

// --- token ---

func TestTokenExchange(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	code := e.approve(t, clientID)

	w, body := e.token(t, codeExchange(clientID, code))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %v", w.Code, body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("token response may be cached")
	}
	if body["token_type"] != "Bearer" || body["scope"] != "read write" || body["expires_in"] != float64(3600) {
		t.Errorf("body = %v", body)
	}
	access, _ := body["access_token"].(string)
	tok, err := e.s.GetAPIToken(access)
	if err != nil {
		t.Fatalf("issued access token does not verify: %v", err)
	}
	if tok.Name != "Claude" {
		t.Errorf("token name = %q", tok.Name)
	}
	// What is stored, not just what the response says: a response that agreed
	// with the request while the token held more would pass on the body alone.
	if !slices.Equal(tok.Scopes, []string{"read", "write"}) || !tok.Scope().All() {
		t.Errorf("stored token scopes %v, all forms %v", tok.Scopes, tok.Scope().All())
	}
	if r, _ := body["refresh_token"].(string); !strings.HasPrefix(r, accounts.RefreshTokenPrefix) {
		t.Errorf("refresh_token = %v", body["refresh_token"])
	}
}

func TestTokenExchangeRefusals(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		mutate func(f url.Values, otherClient string)
		code   string
	}{
		{"wrong verifier", func(f url.Values, _ string) { f.Set("code_verifier", strings.Repeat("a", 43)) }, oauth.CodeInvalidGrant},
		{"no verifier", func(f url.Values, _ string) { f.Del("code_verifier") }, oauth.CodeInvalidGrant},
		{"another redirect", func(f url.Values, _ string) { f.Set("redirect_uri", "https://client.example.com/other") }, oauth.CodeInvalidGrant},
		{"another client", func(f url.Values, other string) { f.Set("client_id", other) }, oauth.CodeInvalidGrant},
		{"another resource", func(f url.Values, _ string) { f.Set("resource", "https://other.example/mcp") }, oauth.CodeInvalidGrant},
		{"unknown code", func(f url.Values, _ string) { f.Set("code", "nope") }, oauth.CodeInvalidGrant},
		{"unsupported grant", func(f url.Values, _ string) { f.Set("grant_type", "password") }, oauth.CodeUnsupportedGrantType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := setupOAuth(t)
			clientID := e.client(t)
			other := e.client(t)
			code := e.approve(t, clientID)

			form := codeExchange(clientID, code)
			tc.mutate(form, other)
			w, body := e.token(t, form)
			if w.Code != http.StatusBadRequest || body["error"] != tc.code {
				t.Errorf("status %d, body %v; want 400 %s", w.Code, body, tc.code)
			}
			if _, ok := body["access_token"]; ok {
				t.Error("an access token came back with an error")
			}
		})
	}
}

// A failed exchange spends the code: an attacker holding an intercepted code
// gets one guess at the verifier, not as many as they like.
func TestAFailedExchangeBurnsTheCode(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	code := e.approve(t, clientID)

	bad := codeExchange(clientID, code)
	bad.Set("code_verifier", strings.Repeat("a", 43))
	e.token(t, bad)

	w, body := e.token(t, codeExchange(clientID, code))
	if w.Code != http.StatusBadRequest || body["error"] != oauth.CodeInvalidGrant {
		t.Errorf("second attempt: status %d, body %v", w.Code, body)
	}
}

func TestTokenCodeReplayRevokesTheIssuedToken(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	code := e.approve(t, clientID)

	_, first := e.token(t, codeExchange(clientID, code))
	w, _ := e.token(t, codeExchange(clientID, code))
	if w.Code != http.StatusBadRequest {
		t.Errorf("replay status = %d", w.Code)
	}
	if _, err := e.s.GetAPIToken(first["access_token"].(string)); err == nil {
		t.Error("the token issued before the replay still works")
	}
}

func TestTokenAcceptsClientIDFromBasicAuth(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	code := e.approve(t, clientID)

	// Some clients send the id the client_secret_basic way even when told they
	// are public. An empty secret is still a public client.
	form := codeExchange(clientID, code)
	form.Del("client_id")
	req := httptest.NewRequest("POST", oauth.PathToken, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, "")
	if w := e.do(t, req); w.Code != http.StatusOK {
		t.Errorf("status = %d, body %s", w.Code, w.Body)
	}
}

func TestTokenRefresh(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	_, first := e.token(t, codeExchange(clientID, e.approve(t, clientID)))

	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {first["refresh_token"].(string)}, "client_id": {clientID}}
	w, second := e.token(t, refresh)
	if w.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, body %v", w.Code, second)
	}
	if second["refresh_token"] == first["refresh_token"] || second["access_token"] == first["access_token"] {
		t.Error("refresh did not rotate")
	}

	// The spent one again: reuse revokes everything.
	w, body := e.token(t, refresh)
	if w.Code != http.StatusBadRequest || body["error"] != oauth.CodeInvalidGrant {
		t.Errorf("reuse: status %d, body %v", w.Code, body)
	}
	if _, err := e.s.GetAPIToken(second["access_token"].(string)); err == nil {
		t.Error("reuse left the current access token live")
	}
}

func TestTokenRefreshForAClientThatDidNotRegisterForIt(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.register(t, `{"redirect_uris":["`+oauthRedirect+`"],"grant_types":["authorization_code"]}`)["client_id"].(string)
	_, first := e.token(t, codeExchange(clientID, e.approve(t, clientID)))

	if _, ok := first["refresh_token"]; ok {
		t.Error("a refresh token was issued to a client that did not register for one")
	}
}

// RFC 6749 §5.2: a client that authenticated with the Authorization header and
// failed gets a 401 with a challenge naming the scheme it used.
func TestTokenUnknownClientChallengesBasicAuth(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	req := httptest.NewRequest("POST", oauth.PathToken, strings.NewReader("grant_type=authorization_code&code=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("no-such-client", "")
	w := e.do(t, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if got := w.Header().Get("WWW-Authenticate"); !strings.HasPrefix(got, "Basic") {
		t.Errorf("WWW-Authenticate = %q, want a Basic challenge", got)
	}
}

func TestTokenWithNoClientAtAll(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	w, body := e.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {"x"}})
	if w.Code != http.StatusUnauthorized || body["error"] != oauth.CodeInvalidClient {
		t.Errorf("status %d, body %v; want 401 invalid_client", w.Code, body)
	}
	// No Authorization header was sent, so there is no scheme to challenge.
	if got := w.Header().Get("WWW-Authenticate"); got != "" {
		t.Errorf("WWW-Authenticate = %q on a request that used no header", got)
	}
}

// A database failure is not a bad credential. Answering invalid_grant or
// invalid_client would make the client throw away a code or registration that
// still works; server_error makes it retry.
func TestTransientFailuresAreServerErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		fail  failingStore
		grant string
	}{
		{"client lookup", failingStore{getClient: errDatabase}, "authorization_code"},
		{"code exchange", failingStore{exchange: errDatabase}, "authorization_code"},
		{"refresh", failingStore{refresh: errDatabase}, "refresh_token"},
		// A detected replay whose revocation failed: tokens may be live, and
		// the answer must not look like routine refusal.
		{"failed revocation after replay", failingStore{exchange: errors.Join(accounts.ErrCodeReused, accounts.ErrRevokeFailed, errDatabase)}, "authorization_code"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := setupOAuthWith(t, func(s *store.Store) OAuthStore { f := tc.fail; f.Store = s; return f })
			c, err := e.s.CreateOAuthClient("x", []string{oauthRedirect}, []string{"authorization_code", "refresh_token"})
			if err != nil {
				t.Fatal(err)
			}
			w, body := e.token(t, url.Values{"grant_type": {tc.grant}, "client_id": {c.ID}, "code": {"c"}, "refresh_token": {"r"}})
			if w.Code != http.StatusInternalServerError || body["error"] != oauth.CodeServerError {
				t.Errorf("status %d, body %v; want 500 server_error", w.Code, body)
			}
		})
	}
}

func TestTokenRefreshRefusals(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	other := e.client(t)
	_, first := e.token(t, codeExchange(clientID, e.approve(t, clientID)))
	refresh := first["refresh_token"].(string)

	cases := map[string]url.Values{
		"another client's token": {"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {other}},
		"no token":               {"grant_type": {"refresh_token"}, "client_id": {clientID}},
	}
	for name, form := range cases {
		w, body := e.token(t, form)
		if w.Code != http.StatusBadRequest || body["error"] != oauth.CodeInvalidGrant {
			t.Errorf("%s: status %d, body %v; want 400 invalid_grant", name, w.Code, body)
		}
	}
	// And the refused attempt from the other client did not spend it.
	w, _ := e.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}})
	if w.Code != http.StatusOK {
		t.Errorf("the owner's refresh after a refused one: %d", w.Code)
	}
}

// The unauthorized_client branch itself: a client that registered without
// refresh presents a refresh token anyway.
func TestRefreshFromAClientNotRegisteredForIt(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	c, err := e.s.CreateOAuthClient("x", []string{oauthRedirect}, []string{"authorization_code"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := e.s.GetUserByUsername("admin")
	raw, err := e.s.CreateAuthCode(accounts.AuthCode{ClientID: c.ID, UserID: u.ID, RedirectURI: oauthRedirect, CodeChallenge: pkceChallenge, Scopes: []string{"read"}})
	if err != nil {
		t.Fatal(err)
	}
	pair, err := e.s.ExchangeAuthCode(raw, func(accounts.AuthCode) bool { return true })
	if err != nil {
		t.Fatal(err)
	}

	w, body := e.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {pair.Refresh}, "client_id": {c.ID}})
	if w.Code != http.StatusBadRequest || body["error"] != oauth.CodeUnauthorizedClient {
		t.Errorf("status %d, body %v; want 400 unauthorized_client", w.Code, body)
	}
}
