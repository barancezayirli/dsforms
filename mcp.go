package main

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

// The address for agents: mounting it, the challenge of a 401 and the check of a token.

// mountMCP wires POST /mcp, when the operator has asked for it.
//
// The route is absent entirely when MCP_ENABLED is unset, rather than present
// and answering 401. A disabled feature that still has a live route is a thing
// to keep auditing; one that was never registered is not, and `chi.Walk` says so.
//
// It sits outside the RequireAuth group deliberately: an MCP client presents a
// bearer token, not a session cookie, and putting it inside would mean every
// request redirecting to an HTML login page. The route table test in
// routes_test.go only walks /admin*, so /mcp has its own refusal tests —
// TestMCPRefusesEveryUnauthenticatedShape.
func mountMCP(r *chi.Mux, d serverDeps, base handler.Base, runner mcpserver.Runner) {
	if !d.cfg.MCPEnabled {
		return
	}

	// Its own limiter and its own guard, rather than the ones the submit path
	// uses. An API client polling for new messages would otherwise evict the
	// token buckets of real form submitters, and a form submitter's traffic
	// would count towards an API client's budget. They are different populations
	// with different shapes.
	limiter := ratelimit.Running(mcpRateBurst, mcpRatePerMinute, time.Now, d.work)

	guard := tokenGuard(d.work)

	// Tokens and people are where the sign-in is: in the data file on an install, in
	// the main database for an organization of the hosted service.
	var tokens tokenStore = d.store
	var people auth.SessionStore = d.store
	var tools mcpserver.Store = d.store
	if d.people != nil {
		tokens, people, tools = d.people, d.people, organizationStore{d.people, d.store}
	}
	// Building the tools costs time and memory. The hosted service has a table for each
	// open organization, most of which no agent asks; an install builds them as it starts.
	agents := sync.OnceValue(func() http.Handler {
		return mcpserver.New(tools, version, mcpserver.Options{Setup: setupOfAgents(d), IncludeIPs: d.cfg.MCPIncludeIPs, Everyone: d.everyone, Limits: d.limits, Runner: runner, Now: d.limits.Now,
			SaysHidden: d.people != nil, Hosted: d.people != nil, HiddenMore: hiddenMoreOf(d.member), Marks: marksOf(d.member), Answering: answeringOf(d.member)}).Handler()
	})
	if d.people == nil {
		agents()
	}

	if d.cfg.MCPOAuth {
		oh := &handler.OAuthHandler{
			Base:    base,
			Store:   d.store,
			Consent: oauth.NewConsentSigner(d.cfg.SecretKey, time.Now),
		}
		if d.people == nil {
			oh.Mount(r, requireSignIn(people, d.root, base), rateLimitMiddleware(limiter))
			log.Printf("MCP OAuth enabled: clients sign in at %s%s", d.cfg.BaseURL, oauth.PathAuthorize)
		} else {
			// The front door answers what an app asks, and hands letting one in to here.
			oh.Store, oh.Of = organizationStore{d.people, d.store}, d.member
			oh.Full = func(userID, clientID string) error { return access.RoomForApp(d.people, userID, clientID) }
			oh.MountApproving(r, requireSignIn(people, d.root, base))
		}
	}

	r.Group(func(r chi.Router) {
		r.Use(rateLimitMiddleware(limiter))
		var whoIs func(userID string) (roles.Who, error)
		if d.member != nil {
			whoIs = d.member.Who
		}
		r.Use(bearerOnly(resourceMetadata(d.cfg), verifyMCPToken(tokens, guard, whoIs))...)
		if d.member != nil {
			// An agent of the hosted service has as long for what it sends as anybody, and its
			// connection no limit once that is read, when net/http lifts it.
			r.Use(planOfAgents(d.member))
		} else {
			r.Use(noHurry) // an agent's connection has no limit
		}
		handler.Open(r, agentsAsk).Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			agents().ServeHTTP(w, r)
		}))
	})

	if d.people == nil {
		log.Printf("MCP endpoint enabled at %s/mcp", d.cfg.BaseURL)
	}
}

// setupOfAgents is what the tools that set up a form go by: the same rules as the pages, and
// what only the program knows.
func setupOfAgents(d serverDeps) mcpserver.Setup {
	of := mcpserver.Setup{Rules: setup.Rules{Hosted: d.people != nil, Judge: d.judge}, Root: d.cfg.BaseURL + d.root, Make: d.limits.Make}
	if d.member == nil {
		of.People = func() ([]string, error) {
			users, err := d.store.ListUsers()
			names := make([]string, len(users))
			for i, one := range users {
				names[i] = one.Username
			}
			return names, err
		}
		return of
	}
	// An organization knows its own members alone, never everybody of the service.
	of.Rules.Plan, of.People, of.Left = d.member, d.member.People, d.member.Left
	of.Organization = func() (string, error) {
		more, err := d.member.More()
		return more.Organization, err
	}
	return of
}

// resourceMetadata is what a 401 names, which is how a client discovers where to sign in.
// With OAuth off there is nowhere to send one, and pointing anyway would advertise a flow
// that goes nowhere.
func resourceMetadata(cfg config.Config) string {
	if !cfg.MCPOAuth {
		return ""
	}
	return oauth.ResourceMetadataURL(cfg.BaseURL)
}

// agentsAsk is why the address for agents asks nothing of a role.
const agentsAsk = "an agent, whose person's role is asked at each tool"

// tokenStore is what checking a token needs.
type tokenStore interface {
	GetAPIToken(raw string) (access.APIToken, error)
	TouchAPITokenLater(id string)
}

// errLockedOut and errTokenRanOut are two ends of lookUp; store.ErrNotFound and errTokensUnread are the others.
var (
	errLockedOut   = errors.New("too many unknown tokens from there")
	errTokenRanOut = errors.New("the token has run out")
)

// lookUp reads the token that a request from there carries. Where it is locked out, nothing is looked for.
// An unknown token counts against it, unless ranOut, which may be nil, says that the token is there and has
// run out. Why the tokens can't be read goes to the log, under at, and not to whoever asks.
func lookUp(st tokenStore, guard *ratelimit.LoginGuard, from, raw, at string, ranOut func() (bool, error)) (access.APIToken, error) {
	if guard.IsLocked(from) {
		return access.APIToken{}, errLockedOut
	}
	tok, err := st.GetAPIToken(raw)
	ended := false
	if errors.Is(err, store.ErrNotFound) && ranOut != nil {
		var unread error
		if ended, unread = ranOut(); unread != nil {
			err = unread
		}
	}
	switch {
	case err == nil:
		return tok, nil
	case ended:
		return access.APIToken{}, errTokenRanOut
	case errors.Is(err, store.ErrNotFound):
		guard.RecordFailure(from)
		return access.APIToken{}, store.ErrNotFound
	}
	log.Printf("%s: verifying a token: %v", at, err)
	return access.APIToken{}, errTokensUnread
}

// bearerOnly lets in who presents a token that verify knows, and answers everybody else.
func bearerOnly(resourceMetadata string, verify mcpauth.TokenVerifier) chi.Middlewares {
	return chi.Middlewares{
		bearerChallenge(resourceMetadata),
		mcpauth.RequireBearerToken(verify, &mcpauth.RequireBearerTokenOptions{
			// Formward tokens may legitimately never expire — a client in a
			// config file is not somewhere a rotation reminder reaches — and
			// without this the SDK rejects every one of them for having no
			// expiry, whatever the database says.
			AllowMissingExpiration: true,
		}),
		func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c, ok := w.(*challengeWriter); ok {
					c.letIn = true
				}
				next.ServeHTTP(w, r)
			})
		},
	}
}

// bearerChallenge adds the WWW-Authenticate header RFC 6750 §3 asks a
// bearer-protected resource to send with a 401.
//
// The SDK writes one only from its own options, and never with the realm and
// error a generic client reads, so Formward writes its own. resourceMetadata is
// the RFC 9728 document URL when OAuth is on — the pointer an OAuth client
// follows to find where to sign in — and "" when it is off, because with
// static tokens only there is no authorization server to point at, and
// advertising one would send a client into a discovery flow that goes nowhere.
//
// Set before the response is written, because headers cannot be added once the
// status has gone out. It is attached at WriteHeader and only for a 401, which
// is cheaper than wrapping every write.
func bearerChallenge(resourceMetadata string) func(http.Handler) http.Handler {
	challenge := `Bearer realm="formward", error="invalid_token", ` +
		`error_description="a Formward API token is required"`
	if resourceMetadata != "" {
		challenge += `, resource_metadata="` + resourceMetadata + `"`
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&challengeWriter{ResponseWriter: w, challenge: challenge}, r)
		})
	}
}

// challengeWriter attaches the bearer challenge at the moment a 401 is written.
type challengeWriter struct {
	http.ResponseWriter
	challenge   string
	wroteHeader bool
	// letIn says that the token was checked and taken: what is answered then is the tools' own.
	letIn bool
}

// Unwrap lets noHurry reach the connection.
func (c *challengeWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *challengeWriter) WriteHeader(status int) {
	if !c.wroteHeader {
		c.wroteHeader = true
		switch {
		case status == http.StatusUnauthorized:
			c.Header().Set("WWW-Authenticate", c.challenge)
		case status == http.StatusInternalServerError && !c.letIn:
			// The library has no other answer for a check that could not be made.
			status = http.StatusServiceUnavailable
			c.Header().Set("Retry-After", auth.RetryAfter)
		}
	}
	c.ResponseWriter.WriteHeader(status)
}

// Write covers a handler that writes a body without calling WriteHeader, which
// implies 200 — recorded so a later WriteHeader cannot add the header after the
// status is already on the wire.
func (c *challengeWriter) Write(b []byte) (int, error) {
	c.wroteHeader = true
	return c.ResponseWriter.Write(b)
}

// MCP rate limits. Deliberately more generous than the form-submit budget — a
// client working through an inbox makes a burst of small calls, where a form
// submitter making six requests a minute is already suspicious — and deliberately
// finite, because the caller is an autonomous agent and a loop is one bug away.
const (
	mcpRateBurst     = 30
	mcpRatePerMinute = 120

	mcpMaxTokenFailures = 10
	mcpTokenLockout     = 15 * time.Minute
)

// tokenGuard counts the unknown tokens from one place, at an address for agents.
func tokenGuard(work *underway.Work) *ratelimit.LoginGuard {
	guard := ratelimit.NewLoginGuard(mcpMaxTokenFailures, mcpTokenLockout, time.Now)
	guard.StartCleanup(work, 30*time.Minute, 30*time.Minute)
	return guard
}

// errTokensUnread answers 503, and whoever asks comes again (bearerOnly). The library writes the text of the error into the
// answer, so it holds nothing of what went wrong.
var errTokensUnread = errors.New("internal error")

// verifyMCPToken resolves a bearer token into the scopes it carries.
//
// The guard is checked before the database is touched, so a caller grinding
// through token guesses is refused without a hash lookup per attempt. A correct
// token clears its own IP's failure count, so one client's typo cannot lock out
// a shared egress address for fifteen minutes once it is fixed.
//
// Unknown, revoked, expired and locked out are one answer on the wire,
// mcpauth.ErrInvalidToken and nothing else: telling them apart is a distinction
// available to whoever is guessing, and it is worth nothing to a legitimate
// client, which either has a working token or does not. When the tokens can't be
// read, the answer is errTokensUnread.
//
// whoIs says what whoever made the token may do now, at each request, where that is asked:
// nil on an install, where mcpserver.Options.Everyone says it.
//
// The token value itself is never logged, here or anywhere.
func verifyMCPToken(st tokenStore, guard *ratelimit.LoginGuard, whoIs func(userID string) (roles.Who, error)) mcpauth.TokenVerifier {
	return func(_ context.Context, token string, r *http.Request) (*mcpauth.TokenInfo, error) {
		ip := handler.CountedAs(r)
		tok, err := lookUp(st, guard, ip, token, "mcp", nil)
		if err != nil {
			// Only a credential that does not match counts against the lockout.
			// A database failure is not a bad token, and counting it made ten
			// requests during an outage lock a legitimate client out for fifteen
			// minutes *after* the database came back — turning a transient
			// problem into a longer one, for the client least deserving of it.
			//
			// Nor is it called invalid: an app may throw away a good token that
			// is. It is the same for every token, so a guesser learns nothing.
			if errors.Is(err, errTokensUnread) {
				return nil, errTokensUnread
			}
			return nil, mcpauth.ErrInvalidToken
		}
		guard.RecordSuccess(ip)

		var who roles.Who
		if whoIs != nil {
			// The role of now. Whoever has left is no one to this organization.
			if who, err = whoIs(tok.UserID); errors.Is(err, store.ErrNotFound) {
				return nil, mcpauth.ErrInvalidToken
			} else if err != nil {
				log.Printf("mcp: who made the token %s: %v", tok.ID, err)
				return nil, errTokensUnread
			}
		}

		// Best-effort and later: the request is already authenticated, and
		// neither a column that would not write nor a wait for another writer
		// may hold it up or refuse it.
		st.TouchAPITokenLater(tok.ID)

		return &mcpauth.TokenInfo{
			Scopes: tok.Scopes,
			UserID: tok.UserID,
			// The token's name, so a write can record which client made it and
			// not just which account. Tokens are per-user, so the username alone
			// cannot tell two of someone's clients apart — which is exactly the
			// question asked when one of them misbehaves. The key is owned by
			// mcpserver, the only reader.
			//
			// The forms it may reach travel the same way. A token with none
			// recorded reaches every form — see access.ParseFormScope, which
			// owns that reading — so an upgrade does not revoke what is already
			// issued, while mcpserver's zero FormAccess still denies, because
			// the one thing this must not do is grant on a wiring mistake.
			Extra: map[string]any{
				mcpserver.TokenNameKey: tok.Name,
				mcpserver.TokenIDKey:   cmp.Or(tok.GrantID, tok.ID),
				mcpserver.RoleKey:      who,
				mcpserver.FormsKey: mcpserver.FormAccess{
					All: tok.Scope().All(),
					IDs: tok.FormIDs,
				},
			},
			// Left zero for a token that never expires, which is why the
			// middleware is configured with AllowMissingExpiration. GetAPIToken
			// has already refused an expired one.
			Expiration: tok.ExpiresAt,
		}, nil
	}
}

// changesThePlan says whether whoever made the token of r may change the plan.
func changesThePlan(r *http.Request) bool {
	info := mcpauth.TokenInfoFromContext(r.Context())
	if info == nil {
		return false
	}
	who, _ := info.Extra[mcpserver.RoleKey].(roles.Who)
	return who.Can(roles.ChangePlan)
}

// planOfAgents answers an agent of an organization whose plan has none: with 403, as its
// token is good, and it works again with the plan. A plan that can't be read lets no agent
// in.
func planOfAgents(plan handler.AgentsPlan) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch in, more, err := plan.Agents(); {
			case err != nil:
				log.Printf("mcp: the plan: %v", err)
				http.Error(w, errTokensUnread.Error(), http.StatusServiceUnavailable)
			case !in:
				said := handler.AgentsNotInPlan
				asking := handler.Asking{More: more, Changes: changesThePlan(r)}
				if what := asking.ForAgent(more.Plans.Agents); what != "" {
					said += " " + what
				}
				http.Error(w, said, http.StatusForbidden)
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}
