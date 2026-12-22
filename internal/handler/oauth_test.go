package handler

import (
	"encoding/json"
	"errors"
	"html"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

const (
	oauthBase     = "https://forms.example.com"
	oauthRedirect = "https://client.example.com/cb"
	// RFC 7636 Appendix B, so the token step has a verifier that matches.
	pkceVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	pkceChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

type oauthEnv struct {
	s *store.Store
	r http.Handler
	// now is the consent signer's clock; tests move it to expire a page.
	now *time.Time
}

// consentTemplate parses the real consent page with the real partials, so the
// hidden fields these tests read back are the ones that ship.
func consentTemplate(t *testing.T) *template.Template {
	t.Helper()
	return standaloneTemplate(t, "oauth_consent.html")
}

// standaloneTemplate parses a page that does not use the shell, as main.go does.
func standaloneTemplate(t *testing.T, name string) *template.Template {
	t.Helper()
	files := []string{filepath.Join(templateDir, name)}
	for _, p := range TemplatePartials {
		files = append(files, filepath.Join(templateDir, p))
	}
	tmpl, err := template.New(name).Funcs(TemplateFuncs()).ParseFiles(files...)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return tmpl
}

func setupOAuth(t *testing.T) oauthEnv {
	return setupOAuthWith(t, func(s *store.Store) OAuthStore { return s })
}

// setupOAuthWith lets a test put a failing store between the handler and the
// real one, for the paths a healthy database never takes.
func setupOAuthWith(t *testing.T, wrap func(*store.Store) OAuthStore) oauthEnv {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	h := &OAuthHandler{
		Base: Base{
			BaseURL:   oauthBase,
			SecretKey: testSecretKey,
			Templates: map[string]*template.Template{"oauth_consent.html": consentTemplate(t)},
		},
		Store:   wrap(s),
		Consent: oauth.NewConsentSigner(testSecretKey, func() time.Time { return now }),
	}
	r := chi.NewRouter()
	h.Mount(r, auth.RequireAuth(s, nil), func(next http.Handler) http.Handler { return next })
	return oauthEnv{s: s, r: r, now: &now}
}

// codes counts authorization codes ever issued, so a refusal can be shown to
// have issued nothing rather than merely to have rendered an error.
func (e oauthEnv) codes(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.s.DB().QueryRow("SELECT COUNT(*) FROM oauth_auth_codes").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// failingStore wraps the real store and fails the methods a test names.
type failingStore struct {
	*store.Store
	getClient, exchange, refresh, listForms error
}

var errDatabase = errors.New("database is locked")

func (f failingStore) GetOAuthClient(id string) (store.OAuthClient, error) {
	if f.getClient != nil {
		return store.OAuthClient{}, f.getClient
	}
	return f.Store.GetOAuthClient(id)
}

func (f failingStore) ExchangeAuthCode(raw string, accept func(store.AuthCode) bool) (store.TokenPair, error) {
	if f.exchange != nil {
		return store.TokenPair{}, f.exchange
	}
	return f.Store.ExchangeAuthCode(raw, accept)
}

func (f failingStore) RefreshGrant(raw, clientID string) (store.TokenPair, error) {
	if f.refresh != nil {
		return store.TokenPair{}, f.refresh
	}
	return f.Store.RefreshGrant(raw, clientID)
}

func (f failingStore) ListForms(scope store.FormScope) ([]store.FormSummary, error) {
	if f.listForms != nil {
		return nil, f.listForms
	}
	return f.Store.ListForms(scope)
}

func (e oauthEnv) do(t *testing.T, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

func (e oauthEnv) cookie(t *testing.T, username string) *http.Cookie {
	t.Helper()
	u, err := e.s.GetUserByUsername(username)
	if err != nil {
		if err := e.s.CreateUser(username, "hunter2hunter2"); err != nil {
			t.Fatal(err)
		}
		u, _ = e.s.GetUserByUsername(username)
	}
	tok, err := e.s.CreateSession(u, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return auth.CreateSessionCookie(tok, oauthBase)
}

func (e oauthEnv) register(t *testing.T, body string) map[string]any {
	t.Helper()
	w := e.do(t, httptest.NewRequest("POST", oauth.PathRegister, strings.NewReader(body)))
	if w.Code != http.StatusCreated {
		t.Fatalf("register status = %d, body %s", w.Code, w.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e oauthEnv) client(t *testing.T) string {
	t.Helper()
	return e.register(t, `{"client_name":"Claude","redirect_uris":["`+oauthRedirect+`","https://client.example.com/other"]}`)["client_id"].(string)
}

func authorizeQuery(clientID string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {oauthRedirect},
		"state":                 {"st&ate"},
		"code_challenge":        {pkceChallenge},
		"code_challenge_method": {"S256"},
		"scope":                 {"read write"},
		"resource":              {oauthBase + "/mcp"},
	}
}

var hiddenField = regexp.MustCompile(`<input type="hidden" name="([a-z_]+)" value="([^"]*)">`)

// consentForm loads the consent page and returns the form it would post.
func (e oauthEnv) consentForm(t *testing.T, c *http.Cookie, q url.Values) url.Values {
	t.Helper()
	req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+q.Encode(), nil)
	req.AddCookie(c)
	w := e.do(t, req)
	if w.Code != http.StatusOK {
		t.Fatalf("consent page status = %d, Location %q, body %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	form := url.Values{}
	for _, m := range hiddenField.FindAllStringSubmatch(w.Body.String(), -1) {
		form.Set(m[1], html.UnescapeString(m[2]))
	}
	if form.Get("consent") == "" {
		t.Fatalf("no consent signature on the page: %s", w.Body)
	}
	return form
}

func (e oauthEnv) postConsent(t *testing.T, c *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", oauth.PathAuthorize, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(c)
	return e.do(t, req)
}

// approve walks consent and returns the authorization code.
func (e oauthEnv) approve(t *testing.T, clientID string) string {
	t.Helper()
	c := e.cookie(t, "admin")
	form := e.consentForm(t, c, authorizeQuery(clientID))
	form.Set("action", "approve")
	form["scopes"] = []string{"read", "write"}
	form.Set("reach", "all")
	w := e.postConsent(t, c, form)
	loc := redirectTo(t, w)
	if loc.Query().Get("code") == "" {
		t.Fatalf("no code in %s", loc)
	}
	return loc.Query().Get("code")
}

func redirectTo(t *testing.T, w *httptest.ResponseRecorder) *url.URL {
	t.Helper()
	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body %s", w.Code, w.Body)
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (e oauthEnv) token(t *testing.T, form url.Values) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", oauth.PathToken, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := e.do(t, req)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w, body
}

func codeExchange(clientID, code string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {oauthRedirect},
		"client_id":     {clientID},
		"code_verifier": {pkceVerifier},
		"resource":      {oauthBase + "/mcp"},
	}
}

// --- discovery ---

func TestOAuthMetadataEndpoints(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	w := e.do(t, httptest.NewRequest("GET", oauth.PathServerMetadata, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("server metadata status = %d", w.Code)
	}
	var meta map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &meta)
	if meta["issuer"] != oauthBase || meta["token_endpoint"] != oauthBase+oauth.PathToken {
		t.Errorf("server metadata = %v", meta)
	}
	// Browser-based clients (the MCP Inspector, for one) read these cross-origin.
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Error("server metadata has no CORS header")
	}

	for _, path := range []string{oauth.PathResourceMetadata, oauth.PathResourceMetadata + "/mcp"} {
		w := e.do(t, httptest.NewRequest("GET", path, nil))
		var prm map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &prm)
		if w.Code != http.StatusOK || prm["resource"] != oauthBase+"/mcp" {
			t.Errorf("%s: status %d, body %v", path, w.Code, prm)
		}
	}
}

// --- registration ---

func TestOAuthRegister(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	out := e.register(t, `{"client_name":"Claude","redirect_uris":["`+oauthRedirect+`"],"token_endpoint_auth_method":"client_secret_basic"}`)
	id, _ := out["client_id"].(string)
	if id == "" {
		t.Fatalf("no client_id in %v", out)
	}
	// Replaced, never honoured: there are no secrets to issue.
	if out["token_endpoint_auth_method"] != "none" {
		t.Errorf("auth method = %v, want none", out["token_endpoint_auth_method"])
	}
	if _, ok := out["client_secret"]; ok {
		t.Error("a client secret was issued")
	}
	c, err := e.s.GetOAuthClient(id)
	if err != nil || c.Name != "Claude" {
		t.Errorf("stored client = %+v, %v", c, err)
	}
}

func TestOAuthRegisterRefusesABadRedirect(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	w := e.do(t, httptest.NewRequest("POST", oauth.PathRegister, strings.NewReader(`{"redirect_uris":["http://evil.example/cb"]}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
	var body map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["error"] != oauth.CodeInvalidRedirectURI {
		t.Errorf("error = %q", body["error"])
	}
}

func TestOAuthPreflight(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	for _, path := range []string{oauth.PathRegister, oauth.PathToken, oauth.PathServerMetadata} {
		req := httptest.NewRequest("OPTIONS", path, nil)
		req.Header.Set("Origin", "https://inspector.example")
		req.Header.Set("Access-Control-Request-Method", "POST")
		w := e.do(t, req)
		if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s preflight: status %d, headers %v", path, w.Code, w.Header())
		}
	}
}

// --- authorize ---

func TestAuthorizeSendsASignedOutOperatorThroughLogin(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	target := oauth.PathAuthorize + "?" + authorizeQuery(e.client(t)).Encode()
	w := e.do(t, httptest.NewRequest("GET", target, nil))
	loc := redirectTo(t, w)
	if loc.Path != "/admin/login" || loc.Query().Get("next") != target {
		t.Errorf("Location = %s, want login with next=%s", loc, target)
	}
}

// An authorization request whose client or redirect URI cannot be trusted gets
// a page and never a redirect (RFC 6749 §4.1.2.1): redirecting to an
// unverified URI is an open redirect that also carries the error to whoever
// owns it.
func TestAuthorizeNeverRedirectsForAnUntrustedClientOrURI(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	cases := []struct {
		name   string
		mutate func(url.Values)
	}{
		{"unknown client", func(q url.Values) { q.Set("client_id", "nope") }},
		{"unregistered redirect", func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") }},
		{"redirect prefix", func(q url.Values) { q.Set("redirect_uri", oauthRedirect+"/x") }},
		{"no redirect", func(q url.Values) { q.Del("redirect_uri") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			q := authorizeQuery(clientID)
			tc.mutate(q)
			req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+q.Encode(), nil)
			req.AddCookie(c)
			w := e.do(t, req)
			if w.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", w.Code)
			}
			if loc := w.Header().Get("Location"); loc != "" {
				t.Errorf("redirected to %q", loc)
			}
		})
	}
}

func TestAuthorizeReturnsProtocolErrorsToTheClient(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	clientID := e.client(t)
	c := e.cookie(t, "admin")

	q := authorizeQuery(clientID)
	q.Set("code_challenge_method", "plain")
	req := httptest.NewRequest("GET", oauth.PathAuthorize+"?"+q.Encode(), nil)
	req.AddCookie(c)
	loc := redirectTo(t, e.do(t, req))

	if loc.Scheme+"://"+loc.Host+loc.Path != oauthRedirect {
		t.Errorf("redirected to %s", loc)
	}
	got := loc.Query()
	if got.Get("error") != oauth.CodeInvalidRequest || got.Get("state") != "st&ate" || got.Get("iss") != oauthBase {
		t.Errorf("query = %v", got)
	}
}

// Registration is open to anyone, and the per-IP rate limit trusts
// X-Forwarded-For, so it bounds nothing on its own. At the cap, the oldest
// unapproved clients make room: refusing instead would let a few hundred
// requests keep every legitimate client out. An approved client is never
// evicted.
func TestRegistrationAtTheCapEvictsTheOldestUnapproved(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)
	approved := e.client(t)
	e.token(t, codeExchange(approved, e.approve(t, approved)))
	for i := 0; i < MaxPendingOAuthClients; i++ {
		if _, err := e.s.CreateOAuthClient("filler", []string{oauthRedirect}, []string{"authorization_code"}); err != nil {
			t.Fatal(err)
		}
	}

	w := e.do(t, httptest.NewRequest("POST", oauth.PathRegister, strings.NewReader(`{"redirect_uris":["`+oauthRedirect+`"]}`)))
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", w.Code, w.Body)
	}
	var pending int
	if err := e.s.DB().QueryRow("SELECT COUNT(*) FROM oauth_clients WHERE id NOT IN (SELECT client_id FROM oauth_grants)").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending > MaxPendingOAuthClients {
		t.Errorf("%d unapproved clients, want at most %d", pending, MaxPendingOAuthClients)
	}
	if _, err := e.s.GetOAuthClient(approved); err != nil {
		t.Errorf("an approved client was evicted: %v", err)
	}
}

func TestRegistrationRefusesMalformedRequests(t *testing.T) {
	t.Parallel()
	e := setupOAuth(t)

	for body, code := range map[string]string{
		`not json`:             oauth.CodeInvalidClientMetadata,
		`{"redirect_uris":[]}`: oauth.CodeInvalidRedirectURI,
		`{"client_name":"x"}`:  oauth.CodeInvalidRedirectURI,
		`{"redirect_uris":["https://a.example/cb"],"response_types":["token"]}`: oauth.CodeInvalidClientMetadata,
	} {
		w := e.do(t, httptest.NewRequest("POST", oauth.PathRegister, strings.NewReader(body)))
		var got map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		if w.Code != http.StatusBadRequest || got["error"] != code {
			t.Errorf("%s: status %d, error %q; want 400 %s", body, w.Code, got["error"], code)
		}
	}
}
