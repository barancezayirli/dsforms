package main

import (
	"context"
	"encoding/json"
	"html"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func oauthRouter(t *testing.T, base string, oauthOn bool) (*chi.Mux, *store.Store) {
	t.Helper()
	return oauthRouterWith(t, base, oauthOn, shippedTemplates(t))
}

// oauthRouterWith is oauthRouter with templates that the test can change.
func oauthRouterWith(t *testing.T, base string, oauthOn bool, templates map[string]*template.Template) (*chi.Mux, *store.Store) {
	t.Helper()
	s, dbPath := firstInstall(t)
	r := routes(serverDeps{
		store: s,
		cfg: config.Config{
			DBPath: dbPath, BaseURL: base,
			SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600,
			MCPEnabled: true, MCPOAuth: oauthOn,
		},
		templates: templates,
		everyone:  roles.Everything(),
		limits:    handler.NoLimits{},
		work:      untilTheEnd(t),
	})
	return r, s
}

// TestOAuthRoutesExistOnlyWhenEnabled. Registration is open to the internet,
// so an instance that did not ask for OAuth must not be serving it — asserted
// on the route table, since a 404 could come from a registered route too.
func TestOAuthRoutesExistOnlyWhenEnabled(t *testing.T) {
	t.Parallel()

	for _, on := range []bool{false, true} {
		r, _ := oauthRouter(t, "https://example.com", on)
		found := map[string]bool{}
		_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if strings.HasPrefix(route, "/oauth/") || strings.HasPrefix(route, "/.well-known/oauth") {
				found[method+" "+route] = true
			}
			return nil
		})
		if !on && len(found) > 0 {
			t.Errorf("OAuth off, but registered: %v", found)
		}
		if on {
			for _, want := range []string{
				"POST /oauth/register", "POST /oauth/token", "GET /oauth/authorize", "POST /oauth/authorize",
				"GET /.well-known/oauth-authorization-server", "GET /.well-known/oauth-protected-resource/mcp",
			} {
				if !found[want] {
					t.Errorf("OAuth on, but %s is not registered (have %v)", want, found)
				}
			}
		}
	}
}

// TestMCPChallengePointsAtTheResourceMetadata. With OAuth on, the 401 is how a
// client discovers where to sign in; with it off, pointing anywhere would
// advertise a flow that goes nowhere.
func TestMCPChallengePointsAtTheResourceMetadata(t *testing.T) {
	t.Parallel()

	for _, on := range []bool{false, true} {
		r, _ := oauthRouter(t, "https://example.com", on)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, mcpRequest(initialize, ""))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("oauth=%v: status %d", on, w.Code)
		}
		got := w.Header().Get("WWW-Authenticate")
		const want = `resource_metadata="https://example.com/.well-known/oauth-protected-resource/mcp"`
		if on != strings.Contains(got, want) {
			t.Errorf("oauth=%v: WWW-Authenticate = %q", on, got)
		}
		if !strings.Contains(got, `realm="formward"`) {
			t.Errorf("oauth=%v: the realm went missing: %q", on, got)
		}
	}
}

// TestARefusedProgramIsToldFormward is GRD-AC2: a program without a valid token
// is refused with the words of before, but for the name, and so is one that
// asks how to sign in.
func TestARefusedProgramIsToldFormward(t *testing.T) {
	t.Parallel()
	const base = "https://example.com"
	const refusal = `Bearer realm="formward", error="invalid_token", error_description="a Formward API token is required"`

	for _, on := range []bool{false, true} {
		r, _ := oauthRouter(t, base, on)
		want := refusal
		if on {
			want += `, resource_metadata="` + base + `/.well-known/oauth-protected-resource/mcp"`
		}
		for name, token := range map[string]string{
			"no token": "", "an unknown old one": "dsf_0000000000000000", "an unknown new one": "fwd_0000000000000000",
		} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, mcpRequest(initialize, token))
			if w.Code != http.StatusUnauthorized {
				t.Errorf("GRD-AC2 sign-in on: %v, %s: status %d, want 401", on, name, w.Code)
			}
			if got := w.Header().Get("WWW-Authenticate"); got != want {
				t.Errorf("GRD-AC2 sign-in on: %v, %s:\n got %s\nwant %s", on, name, got, want)
			}
		}
	}

	r, _ := oauthRouter(t, base, true)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/.well-known/oauth-protected-resource/mcp", nil))
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	want := map[string]any{
		"resource": base + "/mcp", "authorization_servers": []any{base},
		"scopes_supported": []any{"read", "write", "delete", "tag", "setup"}, "bearer_methods_supported": []any{"header"},
		"resource_name": "Formward",
	}
	if w.Code != http.StatusOK || !reflect.DeepEqual(got, want) {
		t.Errorf("GRD-AC2 how to sign in: status %d\n got %v\nwant %v", w.Code, got, want)
	}
}

var consentField = regexp.MustCompile(`<input type="hidden" name="([a-z_]+)" value="([^"]*)">`)

// TestOAuthInteropWithTheSDKClient drives the MCP Go SDK's own OAuth client
// through discovery, registration, consent, token exchange and a tools/list
// against the real router. It is the regression test for everything the unit
// tests cannot see: which metadata path the client reads, whether it accepts
// our iss, our registration response and our token response — the details on
// which a real connector either connects or silently gives up.
func TestOAuthInteropWithTheSDKClient(t *testing.T) {
	t.Parallel()

	srv := httptest.NewUnstartedServer(nil)
	base := "http://" + srv.Listener.Addr().String()
	r, s := oauthRouter(t, base, true)
	srv.Config.Handler = r
	srv.Start()
	t.Cleanup(srv.Close)

	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.CreateSession(admin, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cookie := auth.CreateSessionCookie(session, base)
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// The operator's part: open the consent page signed in, approve read only.
	approve := func(ctx context.Context, args *mcpauth.AuthorizationArgs) (*mcpauth.AuthorizationResult, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", args.URL, nil)
		req.AddCookie(cookie)
		resp, err := browser.Do(req)
		if err != nil {
			return nil, err
		}
		page := new(strings.Builder)
		_, _ = io.Copy(page, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("consent page: %d %s", resp.StatusCode, page)
		}
		form := url.Values{}
		for _, m := range consentField.FindAllStringSubmatch(page.String(), -1) {
			form.Set(m[1], html.UnescapeString(m[2]))
		}
		form.Set("action", "approve")
		form.Set("scopes", "read")
		form.Set("reach", "all")

		post, _ := http.NewRequestWithContext(ctx, "POST", base+"/oauth/authorize", strings.NewReader(form.Encode()))
		post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		post.AddCookie(cookie)
		resp, err = browser.Do(post)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
		loc, err := url.Parse(resp.Header.Get("Location"))
		if err != nil || loc.Query().Get("code") == "" {
			t.Fatalf("approval redirect: %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		q := loc.Query()
		return &mcpauth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
	}

	const redirect = "http://127.0.0.1:1/callback"
	handler, err := mcpauth.NewAuthorizationCodeHandler(&mcpauth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &mcpauth.DynamicClientRegistrationConfig{
			Metadata: &oauthex.ClientRegistrationMetadata{
				ClientName:   "interop",
				RedirectURIs: []string{redirect},
				GrantTypes:   []string{"authorization_code", "refresh_token"},
			},
		},
		RedirectURL:              redirect,
		AuthorizationCodeFetcher: approve,
		RequestRefreshToken:      true,
	})
	if err != nil {
		t.Fatalf("NewAuthorizationCodeHandler: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), support.Hangs)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "interop", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             base + "/mcp",
		OAuthHandler:         handler,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("Connect through OAuth: %v", err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "list_forms") {
		t.Errorf("tools = %v, want list_forms", names)
	}
	// Consent said read; the scopes reached the tool gate.
	if strings.Contains(joined, "mark_spam") || strings.Contains(joined, "delete_submission") {
		t.Errorf("a read-only grant was offered write or delete tools: %v", names)
	}

	grants, err := s.ListOAuthGrants(admin.ID)
	if err != nil || len(grants) != 1 || grants[0].ClientName != "interop" {
		t.Errorf("grants = %+v, %v", grants, err)
	}
}
