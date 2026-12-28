package handler

import (
	"log"
	"net/http"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/roles"
)

// The tokens and connected apps of an organization of the hosted service, where more than
// one person has some: whose each is, and who may end which, is asked of the main database.

// OwnedToken is a token, with the email of whoever made it.
type OwnedToken struct {
	access.APIToken
	Email string
}

// OwnedApp is a connected app, with the email of whoever let it in.
type OwnedApp struct {
	access.OAuthGrant
	Email string
}

// OrganizationTokens is what the page of the tokens asks of an organization.
type OrganizationTokens interface {
	AgentsPlan
	// Tokens lists those that userID may end, by their role of now.
	Tokens(userID string) ([]OwnedToken, []OwnedApp, error)
	// EndToken and EndApp end one, where by may do that now. there is false for one that
	// by may not end, as for one that never was.
	EndToken(id, by string) (there bool, err error)
	EndApp(id, by string) (there bool, err error)
}

// lists is what somebody sees on the page of the tokens: on an install their own, and in an
// organization whose they may end.
func (h *TokensHandler) lists(userID string) (tokens []OwnedToken, apps []OwnedApp, tokensErr, appsErr error) {
	if h.Of != nil {
		tokens, apps, tokensErr = h.Of.Tokens(userID)
		return tokens, apps, tokensErr, tokensErr
	}
	own, tokensErr := h.Store.ListAPITokens(userID)
	for _, one := range own {
		tokens = append(tokens, OwnedToken{APIToken: one})
	}
	grants, appsErr := h.Store.ListOAuthGrants(userID)
	for _, one := range grants {
		apps = append(apps, OwnedApp{OAuthGrant: one})
	}
	return tokens, apps, tokensErr, appsErr
}

// ofAnother is whose a row is, where it is another's than userID's.
func ofAnother(owner, email, userID string) string {
	if owner == userID {
		return ""
	}
	return email
}

// makesNone answers whoever asks for a new token in an organization whose plan has no
// agents, or whose plan can't be read, and says whether it has answered.
func (h *TokensHandler) makesNone(w http.ResponseWriter, r *http.Request) bool {
	box, err := agentsBox(h.Of, h.Can(r, roles.ChangePlan))
	switch {
	case err != nil:
		h.Broke(w, err)
	case box != nil:
		// The list says why there is nothing to make.
		http.Redirect(w, r, h.Root+"/admin/tokens", http.StatusSeeOther)
	default:
		return false
	}
	return true
}

// gives says what whoever sent r may give an agent of theirs: everything on an install,
// whose people have no roles, and in an organization what they may do themselves.
func (b *Base) gives(r *http.Request, install bool) func(roles.Action) bool {
	return func(a roles.Action) bool { return install || b.Can(r, a) }
}

// ended answers what was asked to be ended in an organization.
func (h *TokensHandler) ended(w http.ResponseWriter, r *http.Request, end func(id, by string) (bool, error), id, by, done, not string) {
	there, err := end(id, by)
	switch {
	case err != nil:
		log.Printf("tokens: ending %s for %s: %v", logline.ID(id), by, err)
		h.tell(w, "error", not)
	case !there:
		h.NotFound(w, r)
		return
	default:
		log.Printf("tokens: %s ended by %s", id, by)
		h.tell(w, "success", done)
	}
	http.Redirect(w, r, h.Root+"/admin/tokens", http.StatusSeeOther)
}
