package main

// The agents of whoever runs the hosted service (LCH-R9): everything of them is below /service/, with tools,
// rights, apps and tokens of its own. Its owner is the account that SERVICE_OWNER names, once it is
// confirmed. While there is none, each of these addresses answers as one that never was.

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/ownermcp"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

// ownersPath is where the addresses of the owner's agent begin, but for the two that say where to sign in.
// It is also who grants its tokens. The routes are written out below: the browser tests read the addresses.
const ownersPath = "/service"

// ownersAsk is why these addresses ask nothing of a role.
const ownersAsk = "the agent of whoever runs the service, who is asked for at each request"

// cleanOwnersEvery is how often what the owner's agents can use no more is removed.
const cleanOwnersEvery = time.Hour

// ownersRights are the boxes of the page on which the owner lets an agent in.
var ownersRights = []handler.Right{
	{Value: ownermcp.RightLook, Label: "Look things up", Text: "Organizations, accounts, plans, usage and how the service is doing. Never what is in a message.", First: true},
	{Value: ownermcp.RightStop, Label: "Stop and start", Text: "Suspend an organization and restore it, and give it other limits until a day.", First: true},
	{Value: ownermcp.RightAskToDelete, Label: "Ask to delete", Text: "It prepares a deletion. You say yes or no on a page of your own."},
}

// serviceOwner is who runs the service now.
func (h *hosting) serviceOwner() (access.User, bool, error) {
	return h.main.ServiceOwner(h.cfg.Hosted.Owner)
}

// ownsService says whether this person runs it. Where that can't be told, they don't.
func (h *hosting) ownsService(userID string) bool {
	owner, found, err := h.serviceOwner()
	if err != nil {
		log.Printf("service: %v", err)
	}
	return found && owner.ID == userID
}

// serviceAgents are the agents that run the service as this person's account page lists them: none but the
// owner's.
func (h *hosting) serviceAgents(userID string) ([]access.OAuthGrant, error) {
	if !h.ownsService(userID) {
		return nil, nil
	}
	return h.main.Agents.ListOAuthGrants(userID)
}

// endAgentsOfBefore ends what anybody but the owner of now was given, so that it never counts again, also
// where the setting comes back.
func (h *hosting) endAgentsOfBefore() error {
	owner, _, err := h.serviceOwner()
	if err != nil {
		return err
	}
	return h.main.EndAgentsBut(owner.ID)
}

// mountOwner mounts the addresses below /service/. never is the router's answer to an address that isn't.
func (h *hosting) mountOwner(r chi.Router, never http.HandlerFunc) {
	base := h.signIns.Base
	base.BaseURL = oauth.Issuer(h.cfg.BaseURL) + ownersPath
	pages := &handler.OAuthHandler{
		Base:  base,
		Store: organizationStore{h.main.Agents, nil},
		// Signed with a key of its own: a page of approving of one side is worth nothing at the other.
		Consent: oauth.NewConsentSigner(h.cfg.SecretKey+ownersPath, time.Now),
		Keep:    keepApps(h.main.Agents),
		Apart: &handler.Apart{NotFound: never, Rights: ownersRights, Looks: ofservice.Looks{Apps: h.main.Agents},
			Proves: h.accounts.Proves, LetIn: func(owner access.User, client access.OAuthClient, may []string) {
				h.accounts.TellOfAgent(owner, client.ID, client.Name, may)
			}},
	}
	limit := func(burst, perMinute int) func(http.Handler) http.Handler {
		return rateLimitMiddleware(ratelimit.Running(burst, perMinute, time.Now, h.work))
	}
	// owned answers as for an address that never was while nobody runs the service, whatever is asked of it,
	// and as the router does for a method that the address doesn't take.
	owned := func(next http.Handler, methods ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch _, found, err := h.serviceOwner(); {
			case err != nil:
				log.Printf("service: %v", err)
				h.trouble(w)
			case !found:
				never(w, r)
			case len(methods) > 0 && !slices.Contains(methods, r.Method):
				w.Header().Set("Allow", strings.Join(methods, ", "))
				http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			default:
				next.ServeHTTP(w, r)
			}
		}
	}
	at := handler.Open(r, ownersAsk)
	// None of these says yes to another website: the owner's agent is a program, and no browser sends for it.
	metadata := oauth.NewResourceMetadata(base.BaseURL, ownermcp.Rights)
	says := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { oauth.WriteJSON(w, http.StatusOK, metadata) })
	at.Handle("/.well-known/oauth-protected-resource/service/mcp", owned(says, http.MethodGet, http.MethodHead))
	at.Handle("/.well-known/oauth-authorization-server/service", owned(http.HandlerFunc(pages.ServerMetadata), http.MethodGet, http.MethodHead))
	at.Handle("/service/oauth/register", owned(limit(registerBurst, registerPerMinute)(http.HandlerFunc(pages.Register)), http.MethodPost))
	at.Handle("/service/oauth/token", owned(limit(mcpRateBurst, mcpRatePerMinute)(http.HandlerFunc(pages.Token)), http.MethodPost))

	// The page of approving. Signed out, the question leads to signing in; anybody else than the owner, and
	// every answer without a session, is told that there is nothing here.
	form := handler.ReadableForm(h.templates, h.signIns.AssetVer, "", readsItsOwnBody(""))
	signedIn := requireSignIn(h.main, "", h.signIns.Base)
	ofTheOwner := func(next http.Handler) http.Handler {
		theirs := signedIn(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if user, _ := auth.UserFromContext(r.Context()); !h.ownsService(user.ID) {
				never(w, r)
				return
			}
			next.ServeHTTP(w, r)
		}))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				token, ok := auth.GetSessionToken(r)
				if ok {
					_, err := h.main.GetSession(token)
					ok = err == nil
				}
				if !ok {
					never(w, r)
					return
				}
			}
			theirs.ServeHTTP(w, r)
		})
	}
	approve := form(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			pages.AuthorizeSubmit(w, r)
			return
		}
		pages.AuthorizePage(w, r)
	}))
	at.Handle("/service/oauth/authorize", owned(ofTheOwner(approve), http.MethodGet, http.MethodHead, http.MethodPost))
	disconnect := form(h.signIns.Base.DisconnectAgent(h.main.Agents.RevokeOAuthGrant))
	at.Handle("/service/apps/{id}/disconnect", owned(ofTheOwner(disconnect), http.MethodPost))

	deletion := form(h.accounts.Deletion(h.behind, never))
	at.Handle("/service/deletions/{id}", owned(ofTheOwner(deletion), http.MethodGet, http.MethodHead, http.MethodPost))

	at.Handle("/service/mcp", owned(h.ownersAgent(never)))

	h.work.Every("sweep of agents", cleanOwnersEvery, func() {
		// An access that ran out is kept while its key could renew it, so that it is told apart from a stranger's.
		h.work.Do("agents cleanup", func() {
			if err := access.CleanKeepingAccess(h.main.Agents, access.RefreshTokenTTL); err != nil {
				log.Printf("service: removing what agents can use no more: %v", err)
			}
		})
	})
}

// ownersAgent answers /service/mcp. Without a token, and to the owner's own that has run out, it says where to
// sign in; to every other token there is nothing here.
func (h *hosting) ownersAgent(never http.HandlerFunc) http.Handler {
	clock := h.now
	if clock == nil {
		clock = time.Now
	}
	agents := h.main.Agents
	tools := ownermcp.New(h.main, version, clock, oauth.Issuer(h.cfg.BaseURL)+ownersPath+"/deletions/").Handler()
	guard := tokenGuard(h.work)
	signsInAt := oauth.Issuer(h.cfg.BaseURL) + oauth.PathResourceMetadata + ownersPath + oauth.PathMCP
	// bearer lets in as info, or answers 401 and says where to sign in.
	bearer := func(info *mcpauth.TokenInfo) http.Handler {
		return bearerOnly(signsInAt, func(context.Context, string, *http.Request) (*mcpauth.TokenInfo, error) {
			if info == nil {
				return nil, mcpauth.ErrInvalidToken
			}
			return info, nil
		}).Handler(tools)
	}
	unreadNow := func(w http.ResponseWriter) {
		w.Header().Set("Retry-After", auth.RetryAfter)
		http.Error(w, errTokensUnread.Error(), http.StatusServiceUnavailable)
	}
	unread := func(w http.ResponseWriter, err error) {
		log.Printf("service mcp: verifying a token: %v", err)
		unreadNow(w)
	}
	answer := func(w http.ResponseWriter, r *http.Request) {
		f := strings.Fields(r.Header.Get("Authorization"))
		if len(f) == 0 {
			bearer(nil).ServeHTTP(w, r)
			return
		}
		from := handler.CountedAs(r)
		if guard.IsLocked(from) {
			handler.TooManyForAProgram(w, r)
			return
		}
		owner, found, err := h.serviceOwner()
		if err != nil || !found || len(f) != 2 || !strings.EqualFold(f[0], "bearer") {
			if err != nil {
				unread(w, err)
				return
			}
			guard.RecordFailure(from)
			never(w, r)
			return
		}
		token, err := lookUp(agents, guard, from, f[1], "service mcp", func() (bool, error) { return agents.EndedToken(owner.ID, f[1]) })
		switch {
		case errors.Is(err, errTokenRanOut):
			bearer(nil).ServeHTTP(w, r)
			return
		case errors.Is(err, store.ErrNotFound):
			never(w, r)
			return
		case errors.Is(err, errLockedOut):
			handler.TooManyForAProgram(w, r)
			return
		case err != nil: // said in the log
			unreadNow(w)
			return
		}
		grants, err := agents.ListOAuthGrants(owner.ID)
		if err != nil {
			unread(w, err)
			return
		}
		// The agent's id is that of its app, which it keeps for as long as it is connected.
		i := slices.IndexFunc(grants, func(g access.OAuthGrant) bool { return g.ID == token.GrantID })
		if token.UserID != owner.ID || i < 0 {
			never(w, r)
			return
		}
		guard.RecordSuccess(from)
		// Written before the answer, as the log of a use is: the owner sees at once that it was used.
		if err := agents.TouchAPIToken(token.ID); err != nil {
			log.Printf("service mcp: %v", err)
		}
		bearer(&mcpauth.TokenInfo{Scopes: token.Scopes, UserID: owner.ID,
			Extra: map[string]any{ownermcp.AgentKey: grants[i].ClientID}}).ServeHTTP(w, r)
	}
	return rateLimitMiddleware(ratelimit.Running(mcpRateBurst, mcpRatePerMinute, time.Now, h.work))(http.HandlerFunc(answer))
}
