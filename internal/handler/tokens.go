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
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// TokensStore is what the API token screen needs from storage.
//
// Every method here is scoped to one user, and there is deliberately no
// unscoped variant to reach for: a token is a personal credential, and its name
// and scopes describe what someone else's automation is allowed to do.
type TokensStore interface {
	CreateAPIToken(userID, name string, scopes, formIDs []string, expiry time.Duration) (string, access.APIToken, error)
	DeleteAPIToken(userID, id string) (bool, error)
	ListAPITokens(userID string) ([]access.APIToken, error)

	// The OAuth clients this user approved, and disconnecting one. Owner-scoped
	// for the same reason the token methods are.
	ListOAuthGrants(userID string) ([]access.OAuthGrant, error)
	RevokeOAuthGrant(userID, id string) (bool, error)

	// ListForms is the exception to the scoping above, and it reads no personal
	// data: the picker has to offer the forms that exist, and the list has to
	// name the ones a token reaches rather than printing ids at the operator.
	ListForms(forms access.FormScope) ([]store.FormSummary, error)
}

// TokensHandler serves the API token screen, where an operator mints and revokes
// the credentials MCP clients use.
type TokensHandler struct {
	Base
	Store TokensStore

	// Of is the organization whose page this is, on the hosted service: nil on an install,
	// where everybody sees their own tokens alone.
	Of OrganizationTokens

	// made holds each new token until its page has shown it, where Made is nil.
	made madeTokens
	// Made is that for the whole hosted service, whose organizations are closed and opened.
	Made *MadeTokens

	// TTLDays is how long a newly created token lasts, from
	// config.MCPTokenTTLDays. 0 means it never expires.
	TTLDays int

	// MCPEnabled reflects config. The page is reachable either way — an operator
	// should be able to prepare a token before switching the endpoint on, and to
	// revoke one after switching it off — but it says which it is, because a
	// token that silently does nothing is a confusing afternoon.
	MCPEnabled bool

	// OAuthEnabled reflects MCP_OAUTH. Connected apps are listed whenever any
	// exist, so one approved while it was on can still be disconnected after
	// it is switched off; the empty state is only shown while it is on.
	OAuthEnabled bool
}

// grantRow is one connected app as the page renders it.
type grantRow struct {
	ID         string
	ClientName string
	// Owner is who let it in, where that is another than whoever looks.
	Owner string
	// RedirectHost is where the client receives codes. The name is whatever
	// the client registered itself as; the host is the part that identifies it.
	RedirectHost string
	ScopeList    string
	Reach        string
	// Forms are the names of Reach one by one, for a page to keep apart.
	Forms     []string
	Connected string
	LastUsed  string
	// End is where the form that disconnects it is sent, "" for that of the page of tokens.
	End string
}

// noEnd is what the list says of a token that does not expire.
const noEnd = "No end"

// NameFocus says whether the focus belongs on the name: when the form is
// opened, and after a mistake there.
func (d tokenFormData) NameFocus() bool { return d.FirstOrNone("name") }

// tokenRow is one token as the page renders it.
type tokenRow struct {
	access.APIToken

	// Owner is who made it, where that is another than whoever looks.
	Owner string

	// ScopeList and LastUsed are precomputed rather than left to the template.
	// html/template cannot join a slice or branch on a zero time.Time without a
	// helper, and the alternative is the display rule living in two templates.
	ScopeList string
	LastUsed  string
	Expires   string
	Ended     bool

	// Forms is what this token can see: "All forms", or the names of the ones it
	// is bounded to. Names rather than ids, because an id tells an operator
	// deciding whether to revoke something nothing at all. Each is a name a
	// person typed, so the page keeps them apart.
	Forms []string
}

// scopeOption is one checkbox on the create form.
type scopeOption struct {
	Value       string
	Label       string
	Description string

	// Caution is what the scope costs if the client holding it is not the one
	// you meant. Rendered beneath Description, in the warning style, because
	// the decision an operator is making at this checkbox is a risk one.
	Caution string
}

// tokensData is the list page. It deliberately carries no form state: the
// create form moved to its own URL, and fields left here "in case" would be
// populated by the handler, rendered by nothing, and asserted by a stub
// template — which is how TestTokenPageOffersEveryScope went on passing while
// no longer touching the page that renders the checkboxes.
type tokensData struct {
	PageData
	Tokens  []tokenRow
	Enabled bool

	// BaseURL is the instance's public address, for the endpoint line shown
	// beside a freshly created token. It comes from Base rather than from
	// PageData, which does not carry it — the same arrangement the waitlist and
	// form pages use for the endpoints they print.
	BaseURL string

	// Grants are the OAuth clients this user approved.
	Grants       []grantRow
	OAuthEnabled bool

	// NewToken is the raw token, rendered once and never again.
	//
	// It is deliberately not carried in a flash. A flash is a signed cookie: the
	// value would be written to the browser's cookie jar, sent back on the next
	// request, and sit in whatever logs a proxy keeps of request headers.
	NewToken string
	// NotShown says that the page of a new token was asked for, and the token
	// can't be shown any more.
	NotShown bool
	// NewName is the name of the token that was just made.
	NewName string

	// A list that could not be read is not an empty one.
	TokensUnread bool
	GrantsUnread bool

	// Box says that the plan of the organization has no agents, and Closed that no token
	// can be made here: for that, or because the plan can't be read.
	Box    limitBox
	Closed bool
}

// tokenFormData is the create form, which now lives on its own URL so it can be
// both an overlay and an ordinary page.
type tokenFormData struct {
	PageData
	accessFields
	mistakes
	Error   string
	Enabled bool
	TTLDays int

	// Name keeps the operator's input when creation is refused, so a rejected
	// form does not also lose what they typed.
	Name string
}

// accessFields is what the access-fields template renders: which scopes and
// which forms a credential gets. The token form and the OAuth consent page
// embed it, so both offer the same choices and read them back the same way.
type accessFields struct {
	Scopes []scopeOption
	Ticked map[string]bool

	// Forms are the forms access can be bound to, and TickedForms is which of
	// them were chosen. AllForms is the radio's state: true is the default,
	// because a picker that starts at "none" grants access to nothing.
	Forms       []store.FormSummary
	TickedForms map[string]bool
	AllForms    bool

	// FormsUnavailable means the list of forms could not be read. The picker
	// then says so, rather than "no forms yet" — which on a consent page reads
	// as "this will reach every form you ever create".
	FormsUnavailable bool

	// What is wrong with the choice, and where the focus belongs for it.
	ScopesError, FormsError string
	FocusScopes, FocusForms bool
}

// say puts what is wrong with a choice beside it.
func (f *accessFields) say(wrong mistakes) {
	f.ScopesError, f.FormsError = wrong.At("scopes"), wrong.At("forms")
	f.FocusScopes, f.FocusForms = wrong.First("scopes"), wrong.First("forms")
}

// newAccessFields renders a choice back onto the form.
func newAccessFields(c accessChoice, forms []store.FormSummary) accessFields {
	f := accessFields{
		Scopes:      scopeOptions(),
		Ticked:      map[string]bool{},
		Forms:       forms,
		TickedForms: map[string]bool{},
		AllForms:    c.AllForms,
	}
	for _, s := range c.Scopes {
		f.Ticked[s] = true
	}
	for _, id := range c.Forms {
		f.TickedForms[id] = true
	}
	return f
}

// accessChoice is what a person ticked in the access fields.
type accessChoice struct {
	Scopes   []string
	Forms    []string
	AllForms bool
}

// readAccessChoice reads the access fields from a parsed form.
//
// Ticking a form binds access, whatever the radio says. The radio and the
// checkboxes can disagree — there is no JavaScript coupling them, and a browser
// submits boxes ticked before the radio moved. Reading the radio alone meant a
// person who ticked "Careers" and forgot to move it got access to everything,
// which is the one direction this must not fail in: granting more than was
// asked for, silently. Binding instead can only grant less than intended, which
// the list shows and a revoke undoes.
func readAccessChoice(r *http.Request) accessChoice {
	forms := r.Form["form_ids"]
	return accessChoice{
		Scopes:   r.Form["scopes"],
		Forms:    forms,
		AllForms: r.FormValue("reach") != "listed" && len(forms) == 0,
	}
}

// formLister is the one store capability validating a choice needs.
type formLister interface {
	ListForms(forms access.FormScope) ([]store.FormSummary, error)
}

// validate turns a choice into the scopes and form ids to store. formIDs is
// nil for every form. It names everything that is wrong, at the field
// "scopes" or "forms".
//
// ValidateScopes rather than ParseScopes: this is a person stating an intent,
// and silently granting less than they ticked is how someone spends an hour
// debugging a refusal the form could have named.
//
// err is set when the forms could not be read to check the choice against. What may says
// the person may not do is not theirs to give.
func (c accessChoice) validate(fl formLister, may func(roles.Action) bool) (_ mcpserver.Scopes, _ []string, wrong mistakes, err error) {
	scopes, scopeErr := mcpserver.ValidateScopes(c.Scopes)
	var theirs []string
	for _, s := range scopes {
		if !may(s.Asks()) {
			theirs = append(theirs, refusals[s.Asks()].what)
		}
	}
	switch {
	case len(c.Scopes) == 0:
		wrong = append(wrong, mistake{"scopes", "Pick at least one thing it may do."})
	case scopeErr != nil:
		wrong = append(wrong, mistake{"scopes", capitalise(scopeErr.Error()) + "."})
	case len(theirs) > 0:
		wrong = append(wrong, mistake{"scopes", capitalise(onlySome(strings.Join(theirs, " and ")))})
	}
	var formIDs []string
	if !c.AllForms {
		var formsErr error
		if formIDs, formsErr = validateForms(fl, c.Forms); formsErr != nil {
			wrong = append(wrong, mistake{"forms", capitalise(formsErr.Error()) + "."})
			if errors.Is(formsErr, errFormsUnread) {
				err = formsErr
			}
		}
	}
	if len(wrong) > 0 {
		return nil, nil, wrong, err
	}
	return scopes, formIDs, nil, nil
}

// offering leaves of the scopes those that may says the person may do.
func (f accessFields) offering(may func(roles.Action) bool) accessFields {
	f.Scopes = slices.DeleteFunc(f.Scopes, func(o scopeOption) bool { return !may(mcpserver.Scope(o.Value).Asks()) })
	return f
}

// scopeOptions builds the checkbox list from the package that owns the value
// set, rather than restating it in a template where it would fall behind.
func scopeOptions() []scopeOption {
	out := make([]scopeOption, 0, len(mcpserver.AllScopes))
	for _, s := range mcpserver.AllScopes {
		out = append(out, scopeOption{
			Value: string(s), Label: s.Label(), Description: s.Describe(), Caution: s.Caution(),
		})
	}
	return out
}

// Page renders the token list.
func (h *TokensHandler) Page(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get(madeParam)
	if id == "" {
		h.render(w, r, madeToken{}, false)
		return
	}
	// The page of a new token is kept by nobody.
	w.Header().Set("Cache-Control", "no-store")
	made, ok := h.waiting().take(id, h.shownTo(r))
	h.render(w, r, made, !ok)
}

// madeParam names, in the address of the list, the token that was just made.
const madeParam = "made"

// NewPage serves the create form in both of its presentations.
//
// app.js turns the "New token" link into the drawer by re-fetching this same URL
// with X-Fragment; without JavaScript, or when the link is opened directly or
// shared, the identical form renders as an ordinary page. This is the mechanism
// the submission reader already uses — the overlay is an enhancement over markup
// that works without it, never the only way in.
// A fresh form starts at read and nothing else. The scope set is the only
// control that bounds what a client can do with a token, and a form that opens
// with nothing ticked makes "tick all three" the path of least resistance —
// which is how delete ends up on a token that only ever needed to list an
// inbox. It applies to the untouched form only: once an operator has chosen,
// the rejected-form path below re-renders their actual choice, because
// re-ticking a box they cleared would be the handler overruling them.
func (h *TokensHandler) NewPage(w http.ResponseWriter, r *http.Request) {
	if h.makesNone(w, r) {
		return
	}
	h.renderForm(w, r, nil, nil, "", accessChoice{Scopes: []string{string(mcpserver.ScopeRead)}, AllForms: true})
}

// renderForm draws the create form, as a fragment when the drawer asked for it
// and as a page otherwise.
//
// Both presentations are defined in one template and share one body, so they
// cannot drift into offering different scopes.
//
// failed is why the token could not be checked or saved, nil when it was not
// tried or only refused. The page says it at the field, or else at the top.
func (h *TokensHandler) renderForm(w http.ResponseWriter, r *http.Request, failed error, wrong mistakes, name string, choice accessChoice) {
	fragment := piece(w, r)
	data := tokenFormData{
		PageData: h.Shell(w, r, "New token", "tokens"),
		Enabled:  h.MCPEnabled,
		TTLDays:  h.TTLDays,
		Name:     name,
	}

	// A failure here loses the picker, not the page: the operator can still
	// mint an all-forms token, which is what they could do before this existed.
	forms, err := h.Store.ListForms(access.AllForms())
	if err != nil {
		log.Printf("tokens: listing forms for the picker: %v", err)
		data.Degraded = true
	}
	data.accessFields = newAccessFields(choice, forms).offering(h.gives(r, h.Of == nil))
	data.FormsUnavailable = err != nil
	data.mistakes = wrong
	data.say(wrong)

	// A mistake at a field is no failure; a token that could not be checked or
	// saved is.
	status, piece := http.StatusOK, "base"
	if failed != nil {
		status = http.StatusInternalServerError
		if len(wrong) == 0 {
			data.Error = "That token could not be made. Try again."
		}
	}
	if fragment {
		piece = "drawer"
	}
	h.send(w, "token_new.html", piece, status, data)
}

// render draws the list. Every exit that shows it goes through here, so the list
// is always rebuilt from storage and never rendered stale.
//
// made is the token to show this one time; notShown says that one was asked for
// and can't be.
func (h *TokensHandler) render(w http.ResponseWriter, r *http.Request, made madeToken, notShown bool) {
	user, _ := auth.UserFromContext(r.Context())

	data := tokensData{
		PageData:     h.Shell(w, r, "API tokens", "tokens"),
		Enabled:      h.MCPEnabled,
		OAuthEnabled: h.OAuthEnabled,
		BaseURL:      h.Base.BaseURL,
		NewToken:     made.raw,
		NewName:      made.name,
		NotShown:     notShown,
	}

	box, err := agentsBox(h.Of, h.Can(r, roles.ChangePlan))
	if err != nil {
		log.Printf("tokens: the plan: %v", err)
		data.Degraded = true
	}
	data.Box, data.Closed = box, box != nil || err != nil

	tokens, grants, tokensErr, grantsErr := h.lists(user.ID)
	if tokensErr != nil {
		// Degraded rather than 500: the create form still works, and the banner
		// says the list could not be read so an empty table is not mistaken for
		// "you have no tokens" — which would invite creating a duplicate of one
		// that already exists.
		log.Printf("tokens: list for %s: %v", user.ID, tokensErr)
		data.Degraded, data.TokensUnread = true, true
	}
	// Form names for the Forms column. A failure degrades that one column to
	// ids rather than the page, since an id is still an answer.
	names := map[string]string{}
	if forms, err := h.Store.ListForms(access.AllForms()); err != nil {
		log.Printf("tokens: naming the forms tokens reach: %v", err)
		data.Degraded = true
	} else {
		names = store.FormNames(forms)
	}

	for _, t := range tokens {
		expires := noEnd
		if !t.ExpiresAt.IsZero() {
			expires = t.ExpiresAt.Format("Jan 2, 2006")
		}
		data.Tokens = append(data.Tokens, tokenRow{
			APIToken:  t.APIToken,
			Owner:     ofAnother(t.UserID, t.Email, user.ID),
			ScopeList: strings.Join(t.Scopes, ", "),
			Forms:     describeReach(t.Scope(), t.FormIDs, names),
			LastUsed:  humanTime(t.LastUsedAt, "Never"),
			Expires:   expires,
			Ended:     !t.ExpiresAt.IsZero() && !t.ExpiresAt.After(time.Now()),
		})
	}

	if grantsErr != nil {
		// Degraded for the reason the token list is: an empty section must not
		// read as "nothing is connected" when it could not be read.
		log.Printf("tokens: listing connected apps for %s: %v", user.ID, grantsErr)
		data.Degraded, data.GrantsUnread = true, true
	}
	for _, g := range grants {
		row := rowOfGrant(g.OAuthGrant)
		row.Owner = ofAnother(g.UserID, g.Email, user.ID)
		row.Forms = describeReach(g.Scope(), g.FormIDs, names)
		data.Grants = append(data.Grants, row)
	}

	h.Render(w, "tokens.html", data)
}

// rowOfGrant is what every list of connected apps says of one.
func rowOfGrant(g access.OAuthGrant) grantRow {
	return grantRow{
		ID:         g.ID,
		ClientName: g.ClientName,
		// The address the approved code went to, not the client's first registered one: a client may register
		// several, and the one the operator saw on the consent page is the one to show.
		RedirectHost: hostOf(g.RedirectURI),
		ScopeList:    strings.Join(g.Scopes, ", "),
		Connected:    humanTime(g.CreatedAt, "Unknown"),
		LastUsed:     humanTime(g.LastUsedAt, "Never"),
	}
}

// hostOf is the host of an address, or all of it where it doesn't read as one.
func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil {
		return u.Host
	}
	return address
}

// humanTime renders a timestamp for the table, or a word for the zero time.
//
// The fallback is a parameter rather than a hardcoded dash because "Never" means
// two different true things in this table — never used, never expires — and a
// dash would make both read as missing data.
func humanTime(t time.Time, zero string) string {
	if t.IsZero() {
		return zero
	}
	return t.Format("Jan 2, 2006 15:04")
}

// Create mints a token and leads to the page that shows it, once.
//
// The redirect means that a reload, or "Back", makes no second token. The
// address names the waiting token and holds nothing of it.
func (h *TokensHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	if h.makesNone(w, r) {
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	name := sender.TrimBlank(r.FormValue("name"))
	choice := readAccessChoice(r)

	var wrong mistakes
	switch {
	case name == "":
		wrong = append(wrong, mistake{"name", "Type a name."})
	case utf8.RuneCountInString(name) > 64:
		wrong = append(wrong, mistake{"name", "That name is too long — 64 characters at most."})
	}
	scopes, formIDs, refused, unread := choice.validate(h.Store, h.gives(r, h.Of == nil))
	// A refusal comes back on the form, carrying what was typed. Sending someone
	// to the list on a typo drops them somewhere the form is not.
	if wrong = append(wrong, refused...); len(wrong) > 0 {
		h.renderForm(w, r, unread, wrong, name, choice)
		return
	}

	var expiry time.Duration
	if h.TTLDays > 0 {
		expiry = time.Duration(h.TTLDays) * 24 * time.Hour
	}

	raw, tok, err := h.Store.CreateAPIToken(user.ID, name, scopes.Strings(), formIDs, expiry)
	if errors.Is(err, access.ErrManyTokens) {
		many := mistake{"name", fmt.Sprintf("You have %d tokens here. Revoke one first.", store.MostTokens)}
		h.renderForm(w, r, nil, mistakes{many}, name, choice)
		return
	}
	if err != nil {
		log.Printf("tokens: create for %s: %v", user.ID, err)
		h.renderForm(w, r, err, nil, name, choice)
		return
	}
	// The id and the scopes, never the value. This line is the reason the value
	// is a local and not a field on anything.
	who := h.loggedUser(user)
	// What a key is called can be an address: only an install's log, its owner's, says it.
	named := ""
	if !h.Hosted {
		named = fmt.Sprintf("%q, ", tok.Name)
	}
	log.Printf("tokens: created %s (%sscopes %s, %s) for user %s",
		tok.ID, named, scopes, tok.Scope(), who)

	id := h.waiting().keep(h.shownTo(r), raw, name)
	http.Redirect(w, r, h.Root+"/admin/tokens?"+madeParam+"="+id, http.StatusSeeOther)
}

// describeReach says what a token or a connected app can see, in form names.
//
// A form that has since been deleted keeps its id here rather than vanishing:
// the credential still names it, and a reach that silently shortened would tell
// an operator it is narrower than it is.
func describeReach(scope access.FormScope, formIDs []string, names map[string]string) []string {
	if scope.All() {
		return []string{"All forms"}
	}
	out := make([]string, 0, len(formIDs))
	for _, id := range formIDs {
		if name, ok := names[id]; ok {
			out = append(out, name)
			continue
		}
		out = append(out, id)
	}
	return out
}

// errFormsUnread is no mistake of who chose: the answer is a failure.
var errFormsUnread = errors.New("the list of forms could not be read, so access cannot be limited to one")

// validateForms checks the ids a person ticked against the forms that exist.
//
// Named rather than dropped, for the reason ValidateScopes gives: these arrive
// from a person stating an intent, and silently discarding one produces access
// to less than they asked for — or, if all of them go, nothing at all, which
// would look like the feature is broken rather than like a typo.
func validateForms(fl formLister, ids []string) ([]string, error) {
	forms, err := fl.ListForms(access.AllForms())
	if err != nil {
		log.Printf("access: listing forms to validate a choice: %v", err)
		return nil, errFormsUnread
	}
	out, err := store.ChosenForms(forms, ids)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("choose at least one form, or allow every form")
	}
	return out, nil
}

// Delete revokes one of the signed-in user's own tokens.
//
// Scoped by owner in the store, not here: the id arrives from a form post, and
// an id-only delete would revoke another user's credential and flash success.
func (h *TokensHandler) Delete(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	const done = "Token revoked. Any client using it is refused from now on."
	const not = "That token could not be revoked."
	if h.Of != nil {
		h.ended(w, r, h.Of.EndToken, id, user.ID, done, not)
		return
	}

	removed, err := h.Store.DeleteAPIToken(user.ID, id)
	switch {
	case err != nil:
		log.Printf("tokens: delete %s for %s: %v", logline.ID(id), user.ID, err)
		h.tell(w, "error", not)
	case !removed:
		// Not an error. A double-submitted form, or a token another session
		// already revoked, both land here — and saying "could not be revoked"
		// about a token that is already gone sends an operator looking for it.
		h.tell(w, "success", "That token is already gone.")
	default:
		log.Printf("tokens: revoked %s for user %s", id, h.loggedUser(user))
		h.tell(w, "success", done)
	}
	http.Redirect(w, r, h.Root+"/admin/tokens", http.StatusSeeOther)
}

// RevokeGrant disconnects one of the signed-in user's OAuth clients: its grant,
// access tokens and refresh tokens go together. Scoped by owner in the store,
// as Delete is.
func (h *TokensHandler) RevokeGrant(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")

	if h.Of != nil {
		h.ended(w, r, h.Of.EndApp, id, user.ID, appDisconnected, appNotDisconnected)
		return
	}
	h.disconnect(w, r, h.Store.RevokeOAuthGrant, user, id, h.Root+"/admin/tokens", appDisconnected)
}

const (
	appDisconnected    = "App disconnected. It is refused from now on and has to be approved again to reconnect."
	appNotDisconnected = "That app could not be disconnected."
)

// disconnect ends an app that this person let in, says how it went, and leads to the page at back.
func (b *Base) disconnect(w http.ResponseWriter, r *http.Request, remove func(userID, id string) (bool, error), user access.User, id, back, done string) {
	removed, err := remove(user.ID, id)
	switch {
	case err != nil:
		log.Printf("tokens: disconnecting grant %s for %s: %v", logline.ID(id), user.ID, err)
		b.tell(w, "error", appNotDisconnected)
	case !removed:
		b.tell(w, "success", "That app is already disconnected.")
	default:
		log.Printf("tokens: disconnected grant %s for user %s", id, b.loggedUser(user))
		b.tell(w, "success", done)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// capitalise uppercases the first letter, so an error written for a log reads as
// a sentence on the page.
func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
