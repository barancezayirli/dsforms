package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// testRouter builds the real route table against a temporary database.
//
// No mailer and no webhook sender: both are nil in a default deployment too, and
// the routes must not depend on them being present.
func testRouter(t *testing.T) (*chi.Mux, *store.Store) {
	t.Helper()
	return testRouterWith(t, func(*serverDeps) {})
}

// testRouterWith is testRouter with something else in it: a mailer, a setting, or the rounds for
// what is due, which it has none of by itself: they come when they come, beside whatever is tested.
func testRouterWith(t *testing.T, change func(*serverDeps)) (*chi.Mux, *store.Store) {
	t.Helper()

	s, dbPath := firstInstall(t)

	deps := serverDeps{
		store:     s,
		cfg:       config.Config{DBPath: dbPath, BaseURL: "https://example.com", SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600},
		templates: shippedTemplates(t),
		everyone:  roles.Everything(),
		limits:    handler.NoLimits{},
		work:      untilTheEnd(t),
		noRounds:  true,
	}
	change(&deps)
	return routes(deps), s
}

// TestOnlyWithItsRoundsAnInstallSendsWhatIsDue by itself. What a test makes has none, or one would come
// into what is counted and into the log wherever a test takes longer than from one to the next.
func TestOnlyWithItsRoundsAnInstallSendsWhatIsDue(t *testing.T) { // T32, ACT-AC14
	t.Parallel()
	installs := map[string]func(*testing.T, *chat, bool) *store.Store{
		"testRouterWith": func(t *testing.T, to *chat, rounds bool) *store.Store {
			_, s := testRouterWith(t, func(d *serverDeps) {
				d.webhook = to
				if rounds {
					d.noRounds = false
				}
			})
			return s
		},
		"routerWith": func(t *testing.T, to *chat, rounds bool) *store.Store {
			makes := routerWith
			if rounds {
				makes = withItsRounds
			}
			_, s := makes(t, serverDeps{webhook: to})
			return s
		},
	}
	for _, tt := range []struct {
		of     string
		rounds bool
		sent   int
	}{{"testRouterWith", false, 0}, {"testRouterWith", true, 1}, {"routerWith", false, 0}, {"routerWith", true, 1}} {
		t.Run(fmt.Sprintf("%s, rounds %v", tt.of, tt.rounds), func(t *testing.T) {
			onAClockThatStands(t, func(t *testing.T) {
				to := &chat{}
				s := installs[tt.of](t, to, tt.rounds)
				if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: chatAddress, WebhookFormat: "slack"}); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Second) // after the look at the start
				accepted(t, s, "f1", "m1", 0, map[string]string{"message": "A price, please"})
				time.Sleep(time.Minute)
				synctest.Wait()
				if len(to.sent) != tt.sent {
					t.Errorf("in a minute it sent %d messages that were due, want %d", len(to.sent), tt.sent)
				}
			})
		})
	}
}

// TestRoutesServeTheStyledErrorPages pins the production wiring of the error
// pages, not just newRouter's ability to render them.
//
// The styled-page tests in main_test.go build their own router, so nothing
// checked that routes() hands its templates over. Passing nil there served
// plain-text 404s and 500s from the real route table with the whole suite green.
func TestRoutesServeTheStyledErrorPages(t *testing.T) {
	t.Parallel()
	r, _ := testRouter(t)
	r.Get("/boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })

	tests := []struct {
		name       string
		path       string
		wantStatus int
		want       string
	}{
		{"404", "/definitely-not-a-route", http.StatusNotFound, "/static/app.css"},
		{"500", "/boom", http.StatusInternalServerError, "Something went wrong"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))

			if w.Code != tt.wantStatus {
				t.Errorf("GET %s status = %d, want %d", tt.path, w.Code, tt.wantStatus)
			}
			if !strings.Contains(w.Body.String(), tt.want) {
				t.Errorf("GET %s did not serve the styled page (no %q); got %.160q",
					tt.path, tt.want, w.Body.String())
			}
		})
	}
}

// TestEveryAdminRouteRequiresAuth is the one this extraction exists for.
//
// Every route registration lived inline in main(), which no test could call — so
// nothing could catch a route registered outside the RequireAuth group. That is
// an authentication bypass, and it would be invisible: the page would render
// perfectly, for anyone.
//
// Walked from the real chi route table rather than a list written here, because
// a list is exactly what a new route gets left out of.
func TestEveryAdminRouteRequiresAuth(t *testing.T) {
	t.Parallel()
	r, _ := testRouter(t)

	// Reachable without a session by design: the login form itself, the static
	// assets the login page needs, health, and the public submit endpoints.
	public := map[string]bool{
		"/admin/login": true,
	}

	var checked int
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/admin") || public[route] {
			return nil
		}
		checked++

		// Concrete values for the URL params, so the request reaches the handler
		// rather than dying in the router.
		path := strings.NewReplacer(
			"{id}", "some-id", "{formID}", "some-id", "{subID}", "some-id",
			"{waitlistID}", "some-id", "{entryID}", "some-id", "{bid}", "some-id",
		).Replace(route)
		path = strings.TrimSuffix(path, "/*")

		req := httptest.NewRequest(method, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		// Unauthenticated, every admin route must refuse. A 302 to the login page
		// is the shape here; anything that renders is a bypass.
		if w.Code != http.StatusFound && w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s answered %d without a session.\n"+
				"An admin route outside the RequireAuth group serves the page to "+
				"anyone, and renders perfectly while doing it.", method, route, w.Code)
			return nil
		}
		if loc := w.Header().Get("Location"); w.Code == http.StatusFound && !strings.HasPrefix(loc, "/admin/login") {
			t.Errorf("%s %s redirected to %q, not the login page", method, route, loc)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking routes: %v", err)
	}

	if checked < 30 {
		t.Fatalf("only %d admin routes walked; the table is not being read", checked)
	}
	t.Logf("checked %d admin routes", checked)
}

// TestPublicRoutesAreReachableWithoutASession is the other half. A guard that
// only ever demands authentication would be satisfied by locking everything,
// including the login page nobody could then reach.
func TestPublicRoutesAreReachableWithoutASession(t *testing.T) {
	t.Parallel()
	r, _ := testRouter(t)

	for _, tc := range []struct {
		method, path string
		wantNot      int
	}{
		{"GET", "/healthz", http.StatusFound},
		{"GET", "/admin/login", http.StatusFound},
		{"GET", "/static/app.css", http.StatusFound},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code == tc.wantNot {
			t.Errorf("%s %s redirected to login; it must be reachable without a "+
				"session, or nobody can get one", tc.method, tc.path)
		}
	}
}

// mcpRouter builds the real route table with MCP enabled, and returns a token
// for it.
//
// It goes through routes() rather than mounting the handler directly, because
// everything this file is about — that the route exists, that the middleware is
// on it, that the body limit is exempted — is a property of the wiring rather
// than of the handler.
func mcpRouter(t *testing.T, scopes ...string) (*chi.Mux, *store.Store, string) {
	t.Helper()

	s, dbPath := firstInstall(t)

	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername(admin): %v", err)
	}
	raw, _, err := s.CreateAPIToken(admin.ID, "test", scopes, nil, 0)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}

	r := routes(serverDeps{
		store: s,
		cfg: config.Config{
			DBPath: dbPath, BaseURL: "https://example.com",
			SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600,
			MCPEnabled: true,
		},
		templates: shippedTemplates(t),
		everyone:  roles.Everything(),
		limits:    handler.NoLimits{},
	})
	return r, s, raw
}

// initialize is the MCP handshake, as the smallest request that proves the
// endpoint is really serving the protocol rather than merely answering 200.
const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":` +
	`{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func mcpRequest(body, token string) *http.Request {
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

// TestMCPRefusesEveryUnauthenticatedShape is the test routes_test.go could not
// give us for free.
//
// TestEveryAdminRouteRequiresAuth walks the table for routes under /admin, so
// /mcp is invisible to it — an endpoint that reads and deletes every submission
// in the database, outside the one guard that checks every other route. This is
// its replacement, and it asserts 401 specifically rather than "not 200",
// because a 500 would also be "not 200" and would mean something very different.
func TestMCPRefusesEveryUnauthenticatedShape(t *testing.T) {
	t.Parallel()
	r, s, valid := mcpRouter(t, "read")

	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	revoked, revokedTok, err := s.CreateAPIToken(admin.ID, "revoked", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	if _, err := s.DeleteAPIToken(admin.ID, revokedTok.ID); err != nil {
		t.Fatalf("DeleteAPIToken: %v", err)
	}
	expired, _, err := s.CreateAPIToken(admin.ID, "expired", []string{"read"}, nil, -time.Hour)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}

	tests := []struct {
		name  string
		token string
	}{
		{"no Authorization header at all", ""},
		{"an empty bearer token", " "},
		{"a token that was never issued", "dsf_0000000000000000"},
		{"a revoked token", revoked},
		{"an expired token", expired},
		{"the right shape, wrong value", valid + "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			r.ServeHTTP(w, mcpRequest(initialize, tt.token))
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("POST /mcp with %s answered %d, want 401.\n"+
					"This endpoint reads and can delete every submission in the "+
					"database; anything but a refusal here is a data breach.\nBody: %.200q",
					tt.name, w.Code, w.Body.String())
			}
		})
	}

	// And the control: the valid token is actually served, or the test above
	// would pass just as well against an endpoint that refuses everyone.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, mcpRequest(initialize, valid))
	if w.Code != http.StatusOK {
		t.Fatalf("a valid token was refused with %d; the refusals above prove nothing.\nBody: %.300q",
			w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Formward") {
		t.Errorf("the initialize response does not name the server: %.300q", w.Body.String())
	}
}

// TestMCPRouteIsAbsentWhenDisabled. Off by default has to mean the route was
// never registered, not that it is registered and answering 401 — a live route
// for a disabled feature is a thing to keep auditing forever.
func TestMCPRouteIsAbsentWhenDisabled(t *testing.T) {
	t.Parallel()

	s, dbPath := firstInstall(t)

	r := routes(serverDeps{
		store: s,
		cfg: config.Config{
			DBPath: dbPath, BaseURL: "https://example.com",
			SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600,
			// MCPEnabled deliberately left false.
		},
		templates: shippedTemplates(t),
		everyone:  roles.Everything(),
		limits:    handler.NoLimits{},
	})

	// Asserted on the route table, not just on a response: a 404 could equally
	// come from a registered route that happens to reject this request.
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/mcp") {
			t.Errorf("%s %s is registered although MCP_ENABLED is unset", method, route)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking routes: %v", err)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, mcpRequest(initialize, "anything"))
	if w.Code != http.StatusNotFound {
		t.Errorf("POST /mcp answered %d with MCP disabled, want 404", w.Code)
	}
}

// TestMCPTokenScopesReachTheTools is the wiring assertion between the store and
// the MCP server: a token's scopes column has to arrive at the tool gate.
//
// Without it, verifyMCPToken could return an empty Scopes on every call and
// every package-level test would still pass, because those supply their own
// token info.
func TestMCPTokenScopesReachTheTools(t *testing.T) {
	t.Parallel()

	listTools := `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`

	tests := []struct {
		name       string
		scopes     []string
		wantSome   string
		wantNoneOf string
	}{
		{"read only", []string{"read"}, "list_submissions", "delete_submission"},
		{"read and write", []string{"read", "write"}, "mark_spam", "delete_submission"},
		{"everything", []string{"read", "write", "delete"}, "delete_submission", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, _, token := mcpRouter(t, tt.scopes...)

			// Stateless mode, so tools/list needs no prior session — but it does
			// need the protocol version header the handshake would have set.
			req := mcpRequest(listTools, token)
			req.Header.Set("MCP-Protocol-Version", "2025-06-18")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("tools/list answered %d: %.300q", w.Code, w.Body.String())
			}
			body := w.Body.String()
			if !strings.Contains(body, tt.wantSome) {
				t.Errorf("a token scoped %v was not offered %q; scopes are not reaching the tools.\n%.400q",
					tt.scopes, tt.wantSome, body)
			}
			if tt.wantNoneOf != "" && strings.Contains(body, tt.wantNoneOf) {
				t.Errorf("a token scoped %v was offered %q", tt.scopes, tt.wantNoneOf)
			}
		})
	}
}

// TestMCPIsExemptFromTheGlobalBodyLimit. The 64KB cap is applied by middleware
// before any route runs, and a MaxBytesReader cannot be unwrapped afterwards —
// so an exemption has to be named in that middleware or the limit mcpserver
// sets is a setting that does nothing.
func TestMCPIsExemptFromTheGlobalBodyLimit(t *testing.T) {
	t.Parallel()
	r, _, token := mcpRouter(t, "read")

	// A call carrying more than 64KB of arguments. It is a nonsense search, but
	// what is asserted is that the body was read at all rather than truncated.
	big := strings.Repeat("a", 80*1024)
	body := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":` +
		`{"name":"search_submissions","arguments":{"query":"` + big + `"}}}`

	req := mcpRequest(body, token)
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code == http.StatusRequestEntityTooLarge || w.Code == http.StatusBadRequest {
		t.Fatalf("an 80KB MCP request answered %d; the global 64KB cap is still applied to /mcp", w.Code)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("an 80KB MCP request answered %d: %.200q", w.Code, w.Body.String())
	}
}

// TestMCPSendsABearerChallenge closes the follow-up about the missing
// WWW-Authenticate header.
//
// RFC 6750 §3 asks a bearer-protected resource to say so on a 401. The SDK
// emits one only when it has OAuth resource metadata to point at, and Formward
// has none: these are static tokens an operator mints, with no authorization
// server behind them. Serving RFC 9728 metadata anyway would advertise a
// discovery flow that goes nowhere, so the plain challenge is what ships — and
// it must not leak onto successful responses, which would be a different lie.
func TestMCPSendsABearerChallenge(t *testing.T) {
	t.Parallel()
	r, _, valid := mcpRouter(t, "read")

	for _, tc := range []struct{ name, token string }{
		{"no token", ""},
		{"a token that was never issued", "dsf_0000000000000000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, mcpRequest(initialize, tc.token))

			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
			got := w.Header().Get("WWW-Authenticate")
			if got == "" {
				t.Fatal("no WWW-Authenticate header on a 401; a client has nothing to tell it a token is wanted")
			}
			if !strings.HasPrefix(got, "Bearer") {
				t.Errorf("WWW-Authenticate = %q, want a Bearer challenge", got)
			}
			if !strings.Contains(got, `realm="formward"`) {
				t.Errorf("WWW-Authenticate = %q, want it to name the realm", got)
			}
		})
	}

	// Not on a success. A challenge on a 200 tells a client its working token
	// was rejected.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, mcpRequest(initialize, valid))
	if w.Code != http.StatusOK {
		t.Fatalf("a valid token answered %d", w.Code)
	}
	if got := w.Header().Get("WWW-Authenticate"); got != "" {
		t.Errorf("WWW-Authenticate = %q on a successful request, want none", got)
	}

	// And not on some other failure. This is the case that actually exercises
	// the status check: the 200 above never reaches WriteHeader at all, because
	// the SDK writes its body straight out, so on its own it would pass against
	// a middleware that attached the challenge unconditionally. A GET is 405
	// here — the server is stateless — and goes through WriteHeader with a
	// status that is not 401.
	authed := httptest.NewRequest("GET", "/mcp", nil)
	authed.Header.Set("Authorization", "Bearer "+valid)
	authed.Header.Set("Accept", "text/event-stream")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, authed)
	if w.Code == http.StatusUnauthorized {
		t.Fatalf("an authenticated GET answered 401; this case no longer tests what it claims")
	}
	if got := w.Header().Get("WWW-Authenticate"); got != "" {
		t.Errorf("WWW-Authenticate = %q on a %d, want none — the challenge must be "+
			"attached to a 401 and nothing else", got, w.Code)
	}
}

// TestMCPRecordsTheActingTokenInTheAuditTrail guards the wiring, not the
// formatting.
//
// internal/mcpserver decides what an actor string looks like, and tests it — but
// with its own verifier, so nothing over there can notice main.go's verifier
// forgetting to pass the token name through TokenInfo.Extra. Removing that one
// line left every mcpserver test green. This is the only place the real
// verifier runs, so it is the only place that can catch it.
func TestMCPRecordsTheActingTokenInTheAuditTrail(t *testing.T) {
	t.Parallel()
	r, s, token := mcpRouter(t, "read", "write")

	if err := s.CreateForm(store.Form{ID: "contact", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	if _, err := s.TakeSubmission(store.Submission{
		ID: "s1", FormID: "contact", RawData: `{"message":"hello"}`, CreatedAt: time.Now(),
	}, store.NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` +
		`{"name":"mark_spam","arguments":{"submission_id":"s1"}}}`
	req := mcpRequest(body, token)
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("mark_spam answered %d: %.200q", w.Code, w.Body.String())
	}

	signals, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 1 {
		t.Fatalf("got %d signals, want 1", len(signals))
	}
	// mcpRouter names its token "test"; the account is the seeded admin.
	if signals[0].Match != "admin (test)" {
		t.Errorf("the recorded actor is %q, want it to name the token as well as "+
			"the account — with several tokens on one account, the username alone "+
			"cannot say which client acted", signals[0].Match)
	}
}

// storedBefore turns a token just made into one made before the product's new
// name: it started with "dsf_", and the database holds the SHA-256 of all of it.
func storedBefore(t *testing.T, s *store.Store, raw, id string) string {
	t.Helper()
	_, secret, _ := strings.Cut(raw, "_")
	old := "dsf_" + secret
	sum := sha256.Sum256([]byte(old))
	res, err := s.DB().Exec("UPDATE api_tokens SET token_hash = ? WHERE id = ?", hex.EncodeToString(sum[:]), id)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); n != 1 || err != nil {
		t.Fatalf("storing the old token changed %d rows, %v", n, err)
	}
	return old
}

// TestATokenMadeBeforeTheNewNameWorksAsItDid is GRD-D6, through the check every
// agent's request passes.
func TestATokenMadeBeforeTheNewNameWorksAsItDid(t *testing.T) {
	t.Parallel()
	r, s, _ := mcpRouter(t, "read")
	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(store.Form{ID: "careers", Name: "Careers"}); err != nil {
		t.Fatal(err)
	}
	before := func(name string, scopes, forms []string, expiry time.Duration) (string, access.APIToken) {
		raw, tok, err := s.CreateAPIToken(admin.ID, name, scopes, forms, expiry)
		if err != nil {
			t.Fatal(err)
		}
		return storedBefore(t, s, raw, tok.ID), tok
	}
	ask := func(token, body string) *httptest.ResponseRecorder {
		req := mcpRequest(body, token)
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	bounded, made := before("bounded", []string{"read"}, []string{"careers"}, 30*24*time.Hour)
	unbounded, _ := before("unbounded", []string{"read", "write", "delete"}, nil, 0)

	t.Run("GRD-D6 the same rights", func(t *testing.T) {
		for _, tc := range []struct {
			token         string
			writes, stats bool // stats are for a token that reaches every form
		}{{bounded, false, false}, {unbounded, true, true}} {
			w := ask(tc.token, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"list_submissions"`) {
				t.Fatalf("an old token was answered %d: %.300q", w.Code, w.Body.String())
			}
			if got := strings.Contains(w.Body.String(), `"delete_submission"`); got != tc.writes {
				t.Errorf("offered to delete: %v, want %v", got, tc.writes)
			}
			if got := strings.Contains(w.Body.String(), `"list_filter_rules"`); got != tc.stats {
				t.Errorf("offered what needs every form: %v, want %v", got, tc.stats)
			}
		}
	})
	t.Run("GRD-D6 the same forms and end date", func(t *testing.T) {
		got, err := s.GetAPIToken(bounded)
		if err != nil {
			t.Fatal(err)
		}
		if !got.ExpiresAt.Equal(made.ExpiresAt) || got.ExpiresAt.IsZero() {
			t.Errorf("ends at %v, want %v", got.ExpiresAt, made.ExpiresAt)
		}
		if !slices.Equal(got.FormIDs, []string{"careers"}) {
			t.Errorf("reaches %v, want careers alone", got.FormIDs)
		}
		if never, err := s.GetAPIToken(unbounded); err != nil || !never.ExpiresAt.IsZero() {
			t.Errorf("a token without an end now ends at %v, %v", never.ExpiresAt, err)
		}
	})

	revoked, tok := before("revoked", []string{"read"}, nil, 0)
	if gone, err := s.DeleteAPIToken(admin.ID, tok.ID); err != nil || !gone {
		t.Fatalf("revoking: %v, %v", gone, err)
	}
	expired, _ := before("expired", []string{"read"}, nil, -time.Hour)
	for name, token := range map[string]string{
		"GRD-D6 revoked":                           revoked,
		"GRD-D6 expired":                           expired,
		"GRD-D6 only its prefix changed":           "fwd_" + strings.TrimPrefix(unbounded, "dsf_"),
		"GRD-D6 the prefix cut off":                strings.TrimPrefix(unbounded, "dsf_"),
		"GRD-D6 the new prefix put before the old": "fwd_" + unbounded,
	} {
		t.Run(name, func(t *testing.T) {
			if w := ask(token, initialize); w.Code != http.StatusUnauthorized {
				t.Errorf("answered %d, want 401: %.200q", w.Code, w.Body.String())
			}
		})
	}
}
