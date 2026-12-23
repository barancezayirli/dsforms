package handler

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// connect walks one OAuth client through to a grant for a user, the way the
// authorize and token endpoints do, and returns the access token.
func connect(t *testing.T, s *store.Store, userID, clientName string, formIDs []string) access.TokenPair {
	t.Helper()
	return connectVia(t, s, userID, clientName, formIDs, "https://client.example/cb")
}

// connectVia approves the client for one of several registered redirect URIs.
func connectVia(t *testing.T, s *store.Store, userID, clientName string, formIDs []string, redirect string) access.TokenPair {
	t.Helper()
	c, err := s.CreateOAuthClient(clientName, []string{"https://client.example/cb", "https://second.example/cb"}, []string{"authorization_code", "refresh_token"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := s.CreateAuthCode(access.AuthCode{ClientID: c.ID, UserID: userID, RedirectURI: redirect,
		CodeChallenge: "x", Scopes: []string{"read", "write"}, FormIDs: formIDs})
	if err != nil {
		t.Fatal(err)
	}
	pair, err := s.ExchangeAuthCode(raw, func(access.AuthCode) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func TestTokenPageListsYourConnectedApps(t *testing.T) {
	t.Parallel()
	s, r := setupTokens(t)
	admin, _ := s.GetUserByUsername("admin")
	if err := s.CreateUser("other", "hunter2hunter2"); err != nil {
		t.Fatal(err)
	}
	other, _ := s.GetUserByUsername("other")
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Careers", EmailTo: "a@b.com"}); err != nil {
		t.Fatal(err)
	}

	connect(t, s, admin.ID, "Claude", []string{"f1"})
	connect(t, s, other.ID, "Someone else's client", nil)

	body := doAdminRequest(t, s, r, "GET", "/admin/tokens", "").Body.String()
	// Reach in form names, as for tokens; the client's own name, as registered.
	if !regexp.MustCompile(`Claude:read, write:\[Careers\]:Never`).MatchString(body) {
		t.Errorf("connected app not listed as expected: %s", body)
	}
	if strings.Contains(body, "Someone else's client") {
		t.Error("another user's connected app is listed")
	}
	// The access tokens behind it are not listed as hand-made tokens.
	if strings.Contains(body, `class="token"`) {
		t.Errorf("an OAuth access token is listed among the tokens: %s", body)
	}
}

func TestRevokeGrantDisconnectsYourApp(t *testing.T) {
	t.Parallel()
	s, r := setupTokens(t)
	admin, _ := s.GetUserByUsername("admin")
	pair := connect(t, s, admin.ID, "Claude", nil)

	w := doAdminRequest(t, s, r, "POST", "/admin/tokens/grants/"+pair.GrantID+"/delete", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 back to the page", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/admin/tokens" {
		t.Errorf("Location = %q", loc)
	}
	if _, err := s.GetAPIToken(pair.Access); err == nil {
		t.Error("the app's access token still works after disconnecting")
	}
	if grants, _ := s.ListOAuthGrants(admin.ID); len(grants) != 0 {
		t.Errorf("grants after disconnect = %d", len(grants))
	}
}

func TestRevokeGrantCannotDisconnectAnothersApp(t *testing.T) {
	t.Parallel()
	s, r := setupTokens(t)
	if err := s.CreateUser("victim", "hunter2hunter2"); err != nil {
		t.Fatal(err)
	}
	victim, _ := s.GetUserByUsername("victim")
	pair := connect(t, s, victim.ID, "Theirs", nil)

	// admin is signed in and posts the victim's grant id.
	w := doAdminRequest(t, s, r, "POST", "/admin/tokens/grants/"+pair.GrantID+"/delete", "")
	if _, err := s.GetAPIToken(pair.Access); err != nil {
		t.Errorf("another user's app was disconnected through the admin page: %v", err)
	}
	// And the page does not claim it did.
	if w.Code != http.StatusSeeOther {
		t.Errorf("status = %d", w.Code)
	}
	if typ, msg := flashOf(t, w); typ != "success" || !strings.Contains(msg, "already disconnected") {
		t.Errorf("flash = %s %q, want the already-gone message", typ, msg)
	}
}

// flashOf reads the flash a response set.
func flashOf(t *testing.T, w *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
	}
	return flash.Get(req, httptest.NewRecorder(), testSecretKey, "")
}

type failingTokensStore struct {
	*store.Store
	listGrants, revoke error
}

func (f failingTokensStore) ListOAuthGrants(userID string) ([]access.OAuthGrant, error) {
	if f.listGrants != nil {
		return nil, f.listGrants
	}
	return f.Store.ListOAuthGrants(userID)
}

func (f failingTokensStore) RevokeOAuthGrant(userID, id string) (bool, error) {
	if f.revoke != nil {
		return false, f.revoke
	}
	return f.Store.RevokeOAuthGrant(userID, id)
}

func TestRevokeGrantSaysWhenItFails(t *testing.T) {
	t.Parallel()
	s, r := setupTokensWith(t, func(s *store.Store) TokensStore {
		return failingTokensStore{Store: s, revoke: errors.New("database is locked")}
	})
	admin, _ := s.GetUserByUsername("admin")
	pair := connect(t, s, admin.ID, "Claude", nil)

	w := doAdminRequest(t, s, r, "POST", "/admin/tokens/grants/"+pair.GrantID+"/delete", "")
	if typ, msg := flashOf(t, w); typ != "error" || !strings.Contains(msg, "could not be disconnected") {
		t.Errorf("flash = %s %q, want the failure named", typ, msg)
	}
	if _, err := s.GetAPIToken(pair.Access); err != nil {
		t.Errorf("token = %v; the failed disconnect should have left it", err)
	}
}

// When connected apps cannot be read the page says so, rather than showing an
// empty section an operator would read as "nothing is connected". Rendered
// through the shipped templates, since the banner lives in the shell.
func TestTokenPageDegradesWhenConnectedAppsCannotBeRead(t *testing.T) {
	t.Parallel()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	th := &TokensHandler{
		Store:        failingTokensStore{Store: s, listGrants: errors.New("database is locked")},
		OAuthEnabled: true,
		Base:         Base{Nav: s, Everyone: roles.Everything(), SecretKey: testSecretKey, Templates: allTemplates(t)},
	}
	r := chi.NewRouter()
	r.With(auth.RequireAuth(s, "", nil)).Get("/admin/tokens", th.Page)

	body := doAdminRequest(t, s, r, "GET", "/admin/tokens", "").Body.String()
	if !strings.Contains(body, "Some data could not be loaded") {
		t.Error("the page does not say connected apps could not be read")
	}
}

// The host listed is the one the approved code went to, not merely the
// client's first registered redirect URI: a client can register several.
func TestConnectedAppsShowTheApprovedAddress(t *testing.T) {
	t.Parallel()
	s, _ := setupTokens(t)
	admin, _ := s.GetUserByUsername("admin")
	connectVia(t, s, admin.ID, "Claude", nil, "https://second.example/cb")

	grants, err := s.ListOAuthGrants(admin.ID)
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants = %v, %v", grants, err)
	}
	if grants[0].RedirectURI != "https://second.example/cb" {
		t.Errorf("grant redirect = %q, want the approved one", grants[0].RedirectURI)
	}
}

func TestConnectedAppsEmptyStateWhileOAuthIsOn(t *testing.T) {
	t.Parallel()
	tmpl := allTemplates(t)["tokens.html"]
	for _, on := range []bool{true, false} {
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, "base", tokensData{PageData: PageData{Title: "API tokens", Who: roles.Everything()}, OAuthEnabled: on, BaseURL: "https://x.example"}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(buf.String(), "No apps connected"); got != on {
			t.Errorf("oauth=%v: empty state shown = %v", on, got)
		}
	}
}
