package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testToken = "dsf_test"

// bearer adds the Authorization header the middleware reads.
type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// harness is one MCP endpoint plus the store behind it.
type harness struct {
	store   *store.Store
	server  *Server
	http    *httptest.Server
	adminID string
}

// newHarness stands up the endpoint with a token carrying exactly scopes, with
// submitter IPs withheld — the shipped default.
func newHarness(t *testing.T, scopes ...string) *harness {
	t.Helper()
	return newHarnessOpts(t, Options{}, "test-token", scopes...)
}

// newHarnessWithIPs is the same, for an instance that has opted into returning
// submitter IPs.
func newHarnessWithIPs(t *testing.T, scopes ...string) *harness {
	t.Helper()
	return newHarnessOpts(t, Options{IncludeIPs: true}, "test-token", scopes...)
}

// newHarnessNamed is the same with a named token, for the audit-trail tests.
func newHarnessNamed(t *testing.T, tokenName string, scopes ...string) *harness {
	t.Helper()
	return newHarnessOpts(t, Options{}, tokenName, scopes...)
}

// newHarnessScoped stands the endpoint up with a token bounded to these forms.
func newHarnessScoped(t *testing.T, formIDs []string, scopes ...string) *harness {
	t.Helper()
	return newHarnessFull(t, Options{}, "test-token", FormAccess{IDs: formIDs}, scopes...)
}

func newHarnessOpts(t *testing.T, opts Options, tokenName string, scopes ...string) *harness {
	t.Helper()
	return newHarnessFull(t, opts, tokenName, FormAccess{All: true}, scopes...)
}

func newHarnessFull(t *testing.T, opts Options, tokenName string, forms FormAccess, scopes ...string) *harness {
	t.Helper()
	opts.Everyone = roles.Everything()
	return serve(t, opts, map[string]any{TokenNameKey: tokenName, FormsKey: forms}, scopes...)
}

// newHarnessFor stands the endpoint up as the hosted service does, for a token of somebody
// who may do this: a roles.Who, or whatever else stands in its place. nil is nothing at all.
func newHarnessFor(t *testing.T, who any, scopes ...string) *harness {
	t.Helper()
	extra := map[string]any{TokenNameKey: "test-token", FormsKey: FormAccess{All: true}}
	if who != nil {
		extra[RoleKey] = who
	}
	return serve(t, Options{}, extra, scopes...)
}

// serve is the endpoint with a token that carries extra.
func serve(t *testing.T, opts Options, extra map[string]any, scopes ...string) *harness {
	t.Helper()

	st, err := store.New(dbfail.NewFile(t))
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	admin, err := st.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername(admin): %v", err)
	}

	verify := func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		if token != testToken {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{
			Scopes: scopes, UserID: admin.ID, Extra: extra,
		}, nil
	}
	// AllowMissingExpiration mirrors the production wiring: Formward tokens may
	// legitimately never expire, and without this the SDK rejects every one.
	mw := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})

	if opts.Limits == nil {
		opts.Limits = noLimits{}
	}
	server := New(st, "test", opts)
	ts := httptest.NewServer(mw(server.Handler()))
	t.Cleanup(ts.Close)

	return &harness{store: st, server: server, http: ts, adminID: admin.ID}
}

// connect opens an MCP session over the endpoint.
func (h *harness) connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   h.http.URL,
		HTTPClient: &http.Client{Transport: bearer{token: testToken}},
		// The server is stateless, so it answers GET with 405 by design and
		// there is no standalone stream to open.
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

// toolNames lists what the session is told it can call.
func toolNames(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

// call invokes a tool and returns the result. A transport-level failure is
// fatal; a tool error is returned for the caller to assert on.
func call(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	return res
}

// resultText flattens a tool result's content, for asserting on messages.
func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// decode reads a successful result's structured output.
func decode[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool returned an error: %s", resultText(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshalling structured content: %v", err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decoding structured content %s: %v", raw, err)
	}
	return out
}

// seed puts a form and some submissions in the store.
func (h *harness) seed(t *testing.T) {
	t.Helper()
	if err := h.store.CreateForm(store.Form{ID: "contact", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	base := time.Now().UTC().Truncate(time.Second)
	subs := []store.Submission{
		{ID: "s1", FormID: "contact", RawData: `{"name":"Ada","message":"hello"}`, IP: "198.51.100.1", CreatedAt: base.Add(-2 * time.Hour), SpamScore: 1, HeldThreshold: 6},
		{ID: "s2", FormID: "contact", RawData: `{"name":"Grace","message":"about the pricing"}`, IP: "198.51.100.2", CreatedAt: base.Add(-time.Hour), SpamScore: 2, HeldThreshold: 6},
	}
	for _, sub := range subs {
		if _, err := h.store.TakeSubmission(sub, store.NoLimit()); err != nil {
			t.Fatalf("TakeSubmission(%s): %v", sub.ID, err)
		}
	}
	if err := h.store.MarkRead("s1"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	if _, err := h.store.TakeHeldSubmission(
		store.Submission{ID: "spam1", FormID: "contact", RawData: `{"message":"[url=http://x]buy[/url]"}`, CreatedAt: base},
		9, 6, []store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 9}}, store.NoLimit(),
	); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}
}

// noLimits is what a self-hosted install gives.
type noLimits struct{}

func (noLimits) Allowance() store.Allowance { return store.NoLimit() }
