package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

// OAuthStore is what the authorization server needs from storage.
type OAuthStore interface {
	CreateOAuthClient(name string, redirectURIs, grantTypes []string) (access.OAuthClient, error)
	GetOAuthClient(id string) (access.OAuthClient, error)
	CreateAuthCode(c access.AuthCode) (string, error)
	ExchangeAuthCode(raw string, accept func(access.AuthCode) bool) (access.TokenPair, error)
	RefreshGrant(raw, clientID string) (access.TokenPair, error)
	MakeRoomForOAuthClient(max int) (int64, error)

	// ListForms is for the consent page's form picker, as on the token form.
	ListForms(forms access.FormScope) ([]store.FormSummary, error)
}

// OAuthHandler is the authorization server MCP clients sign in through when
// MCP_OAUTH is on. The protocol rules live in internal/oauth; this wires them
// to the store, the session and the consent page.
type OAuthHandler struct {
	Base
	Store   OAuthStore
	Consent oauth.ConsentSigner

	// Of is the organization that is chosen on the page of approving, on the hosted
	// service: nil on an install.
	Of Approving
	// Keep keeps an app that registers from a place, on the hosted service, where one
	// database is there for everybody: nil keeps it as an install does. ErrTooOften of it is
	// answered as somebody who registers too often.
	Keep func(place, name string, redirectURIs, grantTypes []string) (access.OAuthClient, error)
	// Full is access.ErrManyApps of a person who can't let one more app in, in the
	// organization that is chosen: nil on an install, which has no number.
	Full func(userID, clientID string) error
	// Apart is set where the agents that run the service are let in: nil for everybody else's apps.
	Apart *Apart
}

// manyApps is what whoever has as many connected apps as a person may have is told.
var manyApps = limitBox{"Kind": "warning",
	"Text": fmt.Sprintf("You have %d connected apps here. Disconnect one first.", store.MostApps)}

// standsInTheWay is the box in place of the rights: agents are not in the plan, or the person
// has as many apps as they may. It is nil where the app can be allowed.
func (h *OAuthHandler) standsInTheWay(r *http.Request, clientID string) (limitBox, error) {
	box, err := agentsBox(h.Of, h.Can(r, roles.ChangePlan))
	if err != nil || box != nil || h.Full == nil {
		return box, err
	}
	user, _ := auth.UserFromContext(r.Context())
	if err := h.Full(user.ID, clientID); errors.Is(err, access.ErrManyApps) {
		return manyApps, nil
	} else if err != nil {
		return nil, err
	}
	return nil, nil
}

// ErrTooOften says that a place has asked for as much as it may for now.
var ErrTooOften = errors.New("this place has asked too often")

// forApps is why the addresses an app calls ask nothing of a role.
const forApps = "an app, before anybody has signed in for it"

// Mount registers the OAuth routes. One function for main.go and the tests, so
// the routes under test are the routes that ship. requireAuth guards the
// consent page; limit rate-limits the endpoints anyone on the internet can call.
func (h *OAuthHandler) Mount(r chi.Router, requireAuth, limit func(http.Handler) http.Handler) {
	h.MountForApps(r, limit, limit)
	h.MountApproving(r, requireAuth)
}

// MountForApps registers what an app asks, before and after somebody lets it in. register
// and token rate-limit the two that are posted to.
func (h *OAuthHandler) MountForApps(r chi.Router, register, token func(http.Handler) http.Handler) {
	prm := mcpauth.ProtectedResourceMetadataHandler(oauth.NewResourceMetadata(h.BaseURL, h.scopeNames()))
	// The path-suffixed form is RFC 9728 §3.1's metadata URL for /mcp, and the
	// one the 401 names. The bare form is the MCP spec's root fallback for
	// clients that do not follow resource_metadata; it describes the same
	// resource, which a client that insists the root document name the origin
	// will reject — such a client still finds the suffixed one first.
	Open(r, forApps).Handle(oauth.PathResourceMetadata, prm)
	Open(r, forApps).Handle(oauth.PathResourceMetadata+oauth.PathMCP, prm)

	r.Group(func(r chi.Router) {
		r.Use(cors)
		Open(r, forApps).Get(oauth.PathServerMetadata, h.ServerMetadata)
		Open(r.With(register), forApps).Post(oauth.PathRegister, h.Register)
		Open(r.With(token), forApps).Post(oauth.PathToken, h.Token)
		for _, p := range []string{oauth.PathServerMetadata, oauth.PathRegister, oauth.PathToken} {
			Open(r, forApps).Options(p, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		}
	})
}

// MountApproving registers the page on which somebody lets an app in, which is for whoever
// may have access of their own.
func (h *OAuthHandler) MountApproving(r chi.Router, requireAuth func(http.Handler) http.Handler) {
	r.Group(func(r chi.Router) {
		r.Use(requireAuth)
		// An install knows no roles. In an organization it is for whoever may have access
		// of their own there.
		connecting := Open(r, "approving an app of one's own, which every role may")
		if h.Of != nil {
			connecting = h.Asking(r, roles.OwnTokens, nil)
		}
		connecting.Get(oauth.PathAuthorize, h.AuthorizePage)
		connecting.Post(oauth.PathAuthorize, h.AuthorizeSubmit)
	})
}

// cors opens the metadata, registration and token endpoints to browser-based
// clients. Safe with "*": nothing on these routes reads a cookie, so a
// cross-origin caller gets nothing a direct request would not.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Protocol-Version")
		next.ServeHTTP(w, r)
	})
}

// scopeNames is the scope vocabulary as mcpserver owns it.
func scopeNames() []string {
	return mcpserver.Scopes(mcpserver.AllScopes).Strings()
}

// ServerMetadata serves RFC 8414 authorization server metadata.
func (h *OAuthHandler) ServerMetadata(w http.ResponseWriter, r *http.Request) {
	oauth.WriteJSON(w, http.StatusOK, oauth.NewServerMetadata(h.BaseURL, h.scopeNames()))
}

// registrationResponse is RFC 7591 §3.2.1, for a public client.
type registrationResponse struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// MaxPendingOAuthClients caps registered clients with no live grant.
// Registration is open to anyone and the per-IP rate limit trusts
// X-Forwarded-For, so on its own it bounds nothing; this does. A real
// deployment approves a handful of clients, ever.
const MaxPendingOAuthClients = 500

// Register is open dynamic client registration. Registering grants nothing: a
// client can do nothing until an operator approves it on the consent page.
//
// At the cap, the oldest unapproved clients are evicted to make room, rather
// than new registrations refused: refusing would let anyone keep the door shut
// for every legitimate client with a few hundred requests. A real client is
// approved within a minute of registering, so it is never the oldest for long.
func (h *OAuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	if h.Keep == nil {
		if n, err := h.Store.MakeRoomForOAuthClient(MaxPendingOAuthClients); err != nil {
			log.Printf("oauth: making room for a registration: %v", err)
			oauth.WriteError(w, &oauth.Error{Code: oauth.CodeServerError, Status: http.StatusInternalServerError})
			return
		} else if n > 0 {
			log.Printf("oauth: evicted %d unapproved clients to stay under %d", n, MaxPendingOAuthClients)
		}
	}

	reg, err := oauth.ParseRegistration(r.Body)
	if err != nil {
		// ParseRegistration only returns *oauth.Error; anything else would be a
		// change there, and is answered as a bad request all the same.
		var oe *oauth.Error
		if !errors.As(err, &oe) {
			oe = &oauth.Error{Code: oauth.CodeInvalidClientMetadata}
		}
		oauth.WriteError(w, oe)
		return
	}
	// oauth imports nothing of ours, so a name that nobody can see is cleared here.
	if reg.Name = sender.TrimBlank(reg.Name); reg.Name == "" {
		reg.Name = oauth.DefaultClientName
	}
	var c access.OAuthClient
	if h.Keep == nil {
		c, err = h.Store.CreateOAuthClient(reg.Name, reg.RedirectURIs, reg.GrantTypes)
	} else {
		c, err = h.Keep(CountedAs(r), reg.Name, reg.RedirectURIs, reg.GrantTypes)
	}
	if errors.Is(err, ErrTooOften) {
		TooManyForAProgram(w, r)
		return
	}
	if err != nil {
		log.Printf("oauth: registering a client: %v", err)
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeServerError, Status: http.StatusInternalServerError})
		return
	}
	if h.Apart == nil {
		log.Printf("oauth: registered client %s (%q)", c.ID, c.Name)
	} else {
		log.Printf("service: an agent registered as client %s", c.ID)
	}
	oauth.WriteJSON(w, http.StatusCreated, registrationResponse{
		ClientID:                c.ID,
		ClientIDIssuedAt:        c.CreatedAt.Unix(),
		ClientName:              c.Name,
		RedirectURIs:            c.RedirectURIs,
		GrantTypes:              c.GrantTypes,
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
	})
}

// consentData is the consent page.
type consentData struct {
	accessFields
	AssetVer string
	Version  string

	// Fatal replaces the form: the request cannot be trusted enough to send the
	// browser back to the client, so the page says so and goes nowhere.
	Fatal        string
	Username     string
	ClientName   string
	RedirectHost string
	// AskedFor is the scopes the client requested, by the names of their boxes, for the operator to read.
	// They are not pre-ticked; see AuthorizePage.
	AskedFor string

	// The request being approved, posted back with its signature.
	ClientID      string
	RedirectURI   string
	State         string
	CodeChallenge string
	Resource      string
	Signature     string

	// Hosted says that this is the page of the hosted service, where there are organizations.
	Hosted bool
	// Organizations are those the person can choose, by name, and Shown the one this page is
	// of, which the signature covers.
	Organizations []choiceOption
	Shown         string
	// Asked is those scopes as they were requested, sent back so that they are shown again for another
	// organization.
	Asked string
	// Box stands in place of the rights where the plan of the organization has no agents.
	Box limitBox
	// The rest is of the page for an agent that runs the service: its boxes, what is wrong with them and
	// with the password, and that too many passwords were tried.
	Rights                        []rightBox
	Wrong, PasswordWrong, TooMany string
}

// AuthorizePage validates an authorization request and shows the consent page.
//
// The order matters. The client and redirect URI are established first, and
// any failure there renders a page: until both are known good, redirecting
// would hand the browser — and the error — to a URI an attacker chose. Only
// then are protocol errors sent back to the client, as RFC 6749 §4.1.2.1 asks.
func (h *OAuthHandler) AuthorizePage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	client, ok := h.trustedClient(w, r, q.Get("client_id"), q.Get("redirect_uri"))
	if !ok {
		return
	}

	req, oe := oauth.ParseAuthorizeRequest(q, oauth.ResourceURL(h.BaseURL))
	if oe != nil {
		h.redirectError(w, r, req.RedirectURI, req.State, oe.Code, oe.Description)
		return
	}

	// The boxes start at read, whatever the client asked for — the rule the
	// token form follows, for the reason it gives: a form that opens with more
	// ticked makes granting more the path of least resistance. Clients ask for
	// every scope the server advertises — clients built on the MCP SDK do — so
	// pre-ticking the request would pre-tick delete for nearly everyone.
	// What was asked for is shown instead, and the operator ticks the rest.
	var asked []string
	for _, s := range req.Scopes {
		if slices.Contains(h.scopeNames(), s) && !slices.Contains(asked, s) {
			asked = append(asked, s)
		}
	}
	h.renderConsent(w, r, client, req, h.atFirst(),
		strings.Join(asked, ", "), nil, http.StatusOK)
}

// AuthorizeSubmit records the operator's decision.
func (h *OAuthHandler) AuthorizeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderFatal(w, "That request could not be read.")
		return
	}
	user, _ := auth.UserFromContext(r.Context())

	// The client is checked again, not trusted from the page: it may have been
	// pruned or evicted since the page was rendered.
	client, ok := h.trustedClient(w, r, r.PostForm.Get("client_id"), r.PostForm.Get("redirect_uri"))
	if !ok {
		return
	}
	// The signature covers the request and the operator it was shown to. A
	// form edited after rendering, posted by someone else, or left open past
	// its lifetime approves nothing, and goes nowhere.
	req, ok := h.Consent.VerifyForm(r.PostForm, user.ID)
	if !ok {
		h.renderFatal(w, notIssued)
		return
	}

	// Another organization than the page was of is shown, and nothing is granted by that.
	action := r.PostForm.Get("action")
	// A change of the choice sends the form with no button.
	if h.Of != nil && action != "deny" && (action != "approve" || choiceFrom(r.Context()).chosen != req.Organization) {
		h.again(w, r, client, req, readAccessChoice(r), nil)
		return
	}

	if action != "approve" {
		// The app is looked at no more. A no that can't be noted is a no all the same.
		if looks := h.looks(); looks != nil {
			if err := looks.LetGo(client.ID, user.ID); err != nil {
				log.Printf("oauth: letting client %s go: %v", client.ID, err)
			}
		}
		h.logDecision(user, "denied", client, "")
		h.redirectError(w, r, req.RedirectURI, req.State, oauth.CodeAccessDenied, "")
		return
	}

	// Without agents in the plan, or with too many apps, there is nothing to allow.
	if box, err := h.standsInTheWay(r, client.ID); err != nil {
		log.Printf("oauth: whether client %s can be allowed: %v", client.ID, err)
		h.renderUnchecked(w, http.StatusServiceUnavailable)
		return
	} else if box != nil {
		h.again(w, r, client, req, readAccessChoice(r), nil)
		return
	}

	choice := readAccessChoice(r)
	scopes, formIDs, wrong := h.granted(r, choice)
	if len(wrong) > 0 {
		h.again(w, r, client, req, choice, wrong)
		return
	}

	// To let an agent run the service takes the password, so that a session somebody else got hold of
	// isn't enough.
	if h.Apart != nil && !h.proved(w, r, client, req, choice, user) {
		return
	}

	code, err := h.Store.CreateAuthCode(access.AuthCode{
		ClientID:      client.ID,
		UserID:        user.ID,
		RedirectURI:   req.RedirectURI,
		CodeChallenge: req.CodeChallenge,
		Resource:      req.Resource,
		Scopes:        scopes,
		FormIDs:       formIDs,
	})
	if err != nil {
		log.Printf("oauth: creating a code for client %s: %v", client.ID, err)
		h.redirectError(w, r, req.RedirectURI, req.State, oauth.CodeServerError, "")
		return
	}
	with := " with scopes " + strings.Join(scopes, ",")
	if h.Apart == nil {
		with += fmt.Sprintf(", %s", access.ParseFormScope(strings.Join(formIDs, ",")))
	} else {
		h.Apart.LetIn(user, client, h.Apart.labels(scopes))
	}
	h.logDecision(user, "approved", client, with)

	h.redirect(w, r, req.RedirectURI, url.Values{
		"code":  {code},
		"state": {req.State},
		"iss":   {oauth.Issuer(h.BaseURL)},
	})
}

// trustedClient looks up a client and checks the redirect URI is one it
// registered, rendering a page — never a redirect — when either fails.
func (h *OAuthHandler) trustedClient(w http.ResponseWriter, r *http.Request, clientID, redirectURI string) (access.OAuthClient, bool) {
	client, err := h.Store.GetOAuthClient(clientID)
	if errors.Is(err, store.ErrNotFound) && h.Apart != nil {
		h.Apart.NotFound(w, r)
		return access.OAuthClient{}, false
	}
	if errors.Is(err, store.ErrNotFound) {
		h.renderFatal(w, "This app is not registered with this Formward.")
		return access.OAuthClient{}, false
	}
	if err != nil {
		log.Printf("oauth: looking up client %s: %v", logline.ID(clientID), err)
		h.renderUnchecked(w, http.StatusInternalServerError)
		return access.OAuthClient{}, false
	}
	if !oauth.MatchRedirectURI(client.RedirectURIs, redirectURI) {
		h.renderFatal(w, "This request names a return address the app did not register.")
		return access.OAuthClient{}, false
	}
	return client, true
}

// logDecision says who let which app in, or didn't. Of an agent that runs the service the log has the ids
// and what it may do, in our own words, and nothing that the app calls itself.
func (h *OAuthHandler) logDecision(user access.User, decided string, client access.OAuthClient, with string) {
	if h.Apart != nil {
		log.Printf("service: account %s %s the agent %s%s", user.ID, decided, client.ID, with)
		return
	}
	log.Printf("oauth: %s %s client %s (%q)%s", h.loggedUser(user), decided, client.ID, client.Name, with)
}

// redirectError sends an error back to a client whose redirect URI has
// already been matched against its registration.
func (h *OAuthHandler) redirectError(w http.ResponseWriter, r *http.Request, redirectURI, state, code, description string) {
	params := url.Values{"error": {code}, "iss": {oauth.Issuer(h.BaseURL)}}
	if state != "" {
		params.Set("state", state)
	}
	if description != "" {
		params.Set("error_description", description)
	}
	h.redirect(w, r, redirectURI, params)
}

// redirect sends the browser to a verified redirect URI with params. A URI
// that will not parse cannot have passed registration, so it is a page and a
// log line, never a redirect that drops the code and leaves the client waiting.
func (h *OAuthHandler) redirect(w http.ResponseWriter, r *http.Request, redirectURI string, params url.Values) {
	to, err := oauth.RedirectURL(redirectURI, params)
	if err != nil {
		log.Printf("oauth: a registered redirect URI does not parse: %q: %v", redirectURI, err)
		h.renderFatal(w, "This app's return address is invalid.")
		return
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// again is the page once more for what was sent from it: of the organization that is chosen
// now, with what was ticked, and what was asked for where the page had that.
func (h *OAuthHandler) again(w http.ResponseWriter, r *http.Request, client access.OAuthClient, req oauth.AuthorizeRequest, choice accessChoice, wrong mistakes) {
	req.Scopes = strings.Split(r.PostForm.Get("asked"), ", ")
	// What was ticked was for the organization the page was of, and its forms.
	if choiceFrom(r.Context()).chosen != req.Organization {
		choice, wrong = h.atFirst(), nil
	}
	var asked []string
	for _, s := range req.Scopes {
		if slices.Contains(h.scopeNames(), s) && !slices.Contains(asked, s) {
			asked = append(asked, s)
		}
	}
	h.renderConsent(w, r, client, req, choice, strings.Join(asked, ", "), wrong, http.StatusOK)
}

// boxNames is these scopes, joined as askedFor is, by the labels of their boxes.
func boxNames(askedFor string) string {
	if askedFor == "" {
		return ""
	}
	names := strings.Split(askedFor, ", ")
	for i, s := range names {
		names[i] = mcpserver.Scope(s).Label()
	}
	return strings.Join(names, ", ")
}

// firstChoice is what the page is ticked with before anybody has ticked.
func firstChoice() accessChoice {
	return accessChoice{Scopes: []string{string(mcpserver.ScopeRead)}, AllForms: true}
}

func (h *OAuthHandler) renderConsent(w http.ResponseWriter, r *http.Request, client access.OAuthClient, req oauth.AuthorizeRequest, choice accessChoice, askedFor string, wrong mistakes, status int) {
	user, _ := auth.UserFromContext(r.Context())
	choosing := choiceFrom(r.Context())
	req.Organization = choosing.chosen
	if h.Apart != nil {
		if err := h.lookedAt(client.ID, user.ID); err != nil {
			log.Printf("oauth: the page of approving client %s: %v", client.ID, err)
			h.renderUnchecked(w, http.StatusServiceUnavailable)
			return
		}
		h.renderApart(w, status, user.ID, client, req, choice, wrong, "")
		return
	}
	box, err := h.standsInTheWay(r, client.ID)
	if err == nil {
		err = h.lookedAt(client.ID, user.ID)
	}
	if err != nil {
		log.Printf("oauth: the page of approving client %s: %v", client.ID, err)
		h.renderUnchecked(w, http.StatusServiceUnavailable)
		return
	}
	var forms []store.FormSummary
	formsUnavailable := false
	if box == nil {
		if forms, err = h.Store.ListForms(access.AllForms()); err != nil {
			formsUnavailable = true
			log.Printf("oauth: listing forms for the consent page: %v", err)
		}
	}
	fields := newAccessFields(choice, forms).offering(h.gives(r, h.Of == nil))
	// Without the list, the page must not say there are no forms: on a consent
	// screen that reads as "this reaches everything you will ever create".
	fields.FormsUnavailable = formsUnavailable
	fields.say(wrong)
	data := consentData{
		accessFields:  fields,
		AssetVer:      h.AssetVer,
		Version:       h.Version,
		AskedFor:      boxNames(askedFor),
		Username:      user.Username,
		ClientName:    client.Name,
		RedirectHost:  hostOf(req.RedirectURI),
		ClientID:      client.ID,
		RedirectURI:   req.RedirectURI,
		State:         req.State,
		CodeChallenge: req.CodeChallenge,
		Resource:      req.Resource,
		Signature:     h.Consent.Sign(user.ID, req),
		Hosted:        h.Hosted,
		Organizations: choosing.options(),
		Shown:         req.Organization,
		Box:           box,
	}
	if data.Shown != "" {
		data.Asked = askedFor
	}
	h.renderPage(w, status, data)
}

// looks is who keeps note of who has a question open here: nil on an install.
func (h *OAuthHandler) looks() Looks {
	switch {
	case h.Of != nil:
		return h.Of
	case h.Apart != nil:
		return h.Apart.Looks
	}
	return nil
}

// lookedAt notes that userID has the question of an app open for as long as it can be answered.
func (h *OAuthHandler) lookedAt(clientID, userID string) error {
	if looks := h.looks(); looks != nil {
		return looks.LookedAt(clientID, userID, time.Now().Add(oauth.ConsentTTL))
	}
	return nil
}

// What the page says where it goes nowhere.
const (
	notIssued = "This approval has expired or was not issued to you."
	unchecked = "This request could not be checked right now. Try again in a moment."
)

// Refuse answers an approval that is not the person's to give.
func (h *OAuthHandler) Refuse(w http.ResponseWriter) { h.renderFatal(w, notIssued) }

// The status is 503 where it is the plan of an organization that can't be read, which lets
// nobody in for now.
func (h *OAuthHandler) renderUnchecked(w http.ResponseWriter, status int) {
	h.renderStopped(w, status, unchecked)
}

func (h *OAuthHandler) renderFatal(w http.ResponseWriter, msg string) {
	h.renderStopped(w, http.StatusBadRequest, msg)
}

// renderStopped is the page with no way on: nothing is approved and the browser
// goes nowhere.
func (h *OAuthHandler) renderStopped(w http.ResponseWriter, status int, msg string) {
	h.renderPage(w, status, consentData{AssetVer: h.AssetVer, Version: h.Version, Hosted: h.Hosted, Fatal: msg})
}

// renderPage sends the consent page. It carries a signed approval, so it must
// not be served from a cache.
func (h *OAuthHandler) renderPage(w http.ResponseWriter, status int, data consentData) {
	w.Header().Set("Cache-Control", "no-store")
	h.show(w, "oauth_consent.html", status, data)
}

// tokenResponse is RFC 6749 §5.1.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope"`
}

// Token is the token endpoint: authorization_code and refresh_token grants for
// public clients. Every refusal of a presented credential is invalid_grant, with
// no detail on which check failed — that detail is for whoever is guessing.
func (h *OAuthHandler) Token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeInvalidRequest})
		return
	}
	clientID := r.PostForm.Get("client_id")
	_, _, usedBasic := r.BasicAuth()
	if clientID == "" {
		// Public clients, but some send their id the client_secret_basic way.
		clientID, _, _ = r.BasicAuth()
	}
	client, err := h.Store.GetOAuthClient(clientID)
	if errors.Is(err, store.ErrNotFound) && h.Apart != nil {
		h.Apart.NotFound(w, r)
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		// RFC 6749 §5.2: a client that authenticated with the Authorization
		// header is told which scheme failed.
		if usedBasic {
			w.Header().Set("WWW-Authenticate", `Basic realm="formward"`)
		}
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeInvalidClient, Status: http.StatusUnauthorized})
		return
	}
	if err != nil {
		// Not "you are not registered": a client told that discards its
		// registration and starts over, for a database hiccup.
		log.Printf("oauth: looking up client %s at the token endpoint: %v", logline.ID(clientID), err)
		oauth.WriteError(w, serverError)
		return
	}

	switch r.PostForm.Get("grant_type") {
	case oauth.GrantAuthorizationCode:
		h.exchangeCode(w, r, client)
	case oauth.GrantRefreshToken:
		h.refresh(w, r, client)
	default:
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeUnsupportedGrantType})
	}
}

// serverError is a transient failure. Clients retry it, and keep the code or
// refresh token they hold — which is right, because the transaction that
// failed did not spend it. invalid_grant would make them discard a credential
// that still works.
var serverError = &oauth.Error{Code: oauth.CodeServerError, Status: http.StatusInternalServerError}

func (h *OAuthHandler) exchangeCode(w http.ResponseWriter, r *http.Request, client access.OAuthClient) {
	resource := r.PostForm.Get("resource")
	// Checked inside the exchange's transaction, after the code is spent: a
	// failed check spends it too, so an intercepted code is worth one guess at
	// the verifier. The grant is written from the stored code, not from this.
	accept := func(code access.AuthCode) bool {
		return code.ClientID == client.ID &&
			code.RedirectURI == r.PostForm.Get("redirect_uri") &&
			oauth.VerifyPKCE(r.PostForm.Get("code_verifier"), code.CodeChallenge) &&
			(resource == "" || oauth.SameResource(resource, code.Resource))
	}
	pair, err := h.Store.ExchangeAuthCode(r.PostForm.Get("code"), accept)
	if err != nil {
		h.grantError(w, client, "an authorization code", err, access.ErrCodeReused)
		return
	}
	h.writeTokens(w, client, pair)
}

func (h *OAuthHandler) refresh(w http.ResponseWriter, r *http.Request, client access.OAuthClient) {
	if !slices.Contains(client.GrantTypes, oauth.GrantRefreshToken) {
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeUnauthorizedClient})
		return
	}
	pair, err := h.Store.RefreshGrant(r.PostForm.Get("refresh_token"), client.ID)
	if err != nil {
		h.grantError(w, client, "a refresh token", err, access.ErrRefreshReused)
		return
	}
	h.writeTokens(w, client, pair)
}

// grantError answers a failed exchange or refresh.
//
// A refused credential is invalid_grant, with no detail on which check failed —
// that detail is for whoever is guessing. A replay is invalid_grant too, after
// the store has revoked what the credential issued; if that revocation failed,
// tokens it meant to kill may be live, so it is logged as exactly that and
// answered 500. Anything else is a transient failure: server_error, so the
// client retries with a credential that still works.
func (h *OAuthHandler) grantError(w http.ResponseWriter, client access.OAuthClient, what string, err, replay error) {
	switch {
	case errors.Is(err, access.ErrRevokeFailed):
		log.Printf("oauth: SECURITY: client %s presented %s that was already used, and revoking what it issued FAILED; "+
			"those tokens may still be live — revoke the connection in the admin: %v", client.ID, what, err)
		oauth.WriteError(w, serverError)
	case errors.Is(err, replay):
		log.Printf("oauth: client %s presented %s that was already used; anything it issued is revoked", client.ID, what)
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeInvalidGrant})
	case errors.Is(err, store.ErrNotFound), errors.Is(err, access.ErrCodeRejected), errors.Is(err, access.ErrManyApps):
		oauth.WriteError(w, &oauth.Error{Code: oauth.CodeInvalidGrant})
	default:
		log.Printf("oauth: client %s presenting %s: %v", client.ID, what, err)
		oauth.WriteError(w, serverError)
	}
}

// writeTokens answers a successful grant. A client that did not register for
// refresh is not given a refresh token, though the grant holds one.
func (h *OAuthHandler) writeTokens(w http.ResponseWriter, client access.OAuthClient, pair access.TokenPair) {
	resp := tokenResponse{
		AccessToken: pair.Access,
		TokenType:   "Bearer",
		ExpiresIn:   int64(pair.ExpiresIn.Seconds()),
		Scope:       strings.Join(pair.Scopes, " "),
	}
	if slices.Contains(client.GrantTypes, oauth.GrantRefreshToken) {
		resp.RefreshToken = pair.Refresh
	}
	oauth.WriteJSON(w, http.StatusOK, resp)
}
