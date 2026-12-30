package handler

// The agents that run the hosted service (internal/ownermcp): the page on which its owner lets one in, and
// the card on their account page where they end it. Everything else of letting an app in is OAuthHandler's.

import (
	"errors"
	"log"
	"net/http"
	"slices"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/go-chi/chi/v5"
)

// Apart is what differs where an app is let in that is of no organization and reaches no forms: an agent that
// runs the service.
type Apart struct {
	// NotFound answers for an app that isn't known there, as for an address that never was.
	NotFound http.HandlerFunc
	// Rights are what may be granted there, in the order of the boxes.
	Rights []Right
	// Looks keeps note of who has the question of such an app open.
	Looks Looks
	// Proves says whether typed is the password of this person, counted as at signing in: nil, or
	// access.ErrWrongPassword, ErrTooOften, or why it could not be asked.
	Proves func(r *http.Request, user access.User, typed string) error
	// LetIn tells the person that an app was let in, with the labels of what it may do. It holds up
	// nothing.
	LetIn func(user access.User, client access.OAuthClient, may []string)
}

// Right is one box of that page. First says that it is ticked before anybody has ticked.
type Right struct {
	Value, Label, Text string
	First              bool
}

// pageOfService is the page on which the owner of the service lets an agent in.
const pageOfService = "service_approve.html"

// rightBox is one box as the page shows it.
type rightBox struct {
	Right
	Ticked bool
}

// values are the names of what may be granted.
func (a *Apart) values() (all []string) {
	for _, one := range a.Rights {
		all = append(all, one.Value)
	}
	return all
}

// labels are those of the boxes that these values are of, in the order of the boxes.
func (a *Apart) labels(values []string) (all []string) {
	for _, one := range a.Rights {
		if slices.Contains(values, one.Value) {
			all = append(all, one.Label)
		}
	}
	return all
}

// proved says that the password of the person was sent with the answer. Where it wasn't, the page is shown
// again as it was ticked, and the request is answered.
func (h *OAuthHandler) proved(w http.ResponseWriter, r *http.Request, client access.OAuthClient, req oauth.AuthorizeRequest, choice accessChoice, user access.User) bool {
	switch err := h.Apart.Proves(r, user, r.PostForm.Get("password")); {
	case err == nil:
		return true
	case errors.Is(err, access.ErrWrongPassword):
		h.renderApart(w, http.StatusOK, user.ID, client, req, choice, mistakes{{Field: "password", Text: NotCurrentPassword}}, "")
	case errors.Is(err, ErrTooOften):
		h.renderApart(w, http.StatusTooManyRequests, user.ID, client, req, choice, nil, TooManyTries)
	default:
		log.Printf("oauth: whether client %s can be allowed: %v", client.ID, err)
		h.renderUnchecked(w, http.StatusServiceUnavailable)
	}
	return false
}

// atFirst is what the page is ticked with before anybody has ticked.
func (h *OAuthHandler) atFirst() accessChoice {
	if h.Apart == nil {
		return firstChoice()
	}
	var choice accessChoice
	for _, one := range h.Apart.Rights {
		if one.First {
			choice.Scopes = append(choice.Scopes, one.Value)
		}
	}
	return choice
}

// scopeNames is the vocabulary of what may be granted here: mcpserver's, or that of Apart.
func (h *OAuthHandler) scopeNames() []string {
	if h.Apart != nil {
		return h.Apart.values()
	}
	return scopeNames()
}

// granted is what was ticked: the scopes and forms to grant, or what is wrong with the choice.
func (h *OAuthHandler) granted(r *http.Request, choice accessChoice) (scopes, formIDs []string, wrong mistakes) {
	if h.Apart == nil {
		may, forms, wrong, _ := choice.validate(h.Store, h.gives(r, h.Of == nil))
		return may.Strings(), forms, wrong
	}
	rights := h.Apart.values()
	unknown := slices.ContainsFunc(choice.Scopes, func(one string) bool { return !slices.Contains(rights, one) })
	if len(choice.Scopes) == 0 || unknown {
		return nil, nil, mistakes{{Field: "scopes", Text: "Pick at least one thing it may do."}}
	}
	for _, one := range rights { // in their order, and each once
		if slices.Contains(choice.Scopes, one) {
			scopes = append(scopes, one)
		}
	}
	return scopes, nil, nil
}

// renderApart is the page for an agent that runs the service.
func (h *OAuthHandler) renderApart(w http.ResponseWriter, status int, userID string, client access.OAuthClient, req oauth.AuthorizeRequest, choice accessChoice, wrong mistakes, tooMany string) {
	data := consentData{AssetVer: h.AssetVer, ClientName: client.Name,
		RedirectHost: hostOf(req.RedirectURI), ClientID: client.ID, RedirectURI: req.RedirectURI, State: req.State,
		CodeChallenge: req.CodeChallenge, Resource: req.Resource, Signature: h.Consent.Sign(userID, req),
		Wrong: wrong.At("scopes"), PasswordWrong: wrong.At("password"), TooMany: tooMany}
	for _, one := range h.Apart.Rights {
		data.Rights = append(data.Rights, rightBox{one, slices.Contains(choice.Scopes, one.Value)})
	}
	w.Header().Set("Cache-Control", "no-store")
	h.show(w, pageOfService, status, data)
}

// agentDisconnected is what the account page says once one of them is ended.
const agentDisconnected = "Agent disconnected. It has to be approved again to come back."

// AgentsUnread is what the account page says where the agents of the owner can't be read.
const AgentsUnread = "The agents that run the service can't be read right now."

// AgentRows are the agents that run the service, as the card on the account page lists them: list gives
// those of the person, and none for whoever doesn't own the service. unread says that they can't be read,
// which is not "there are none".
func AgentRows(userID string, list func(userID string) ([]access.OAuthGrant, error)) (rows []grantRow, unread bool) {
	if list == nil {
		return nil, false
	}
	grants, err := list(userID)
	if err != nil {
		log.Printf("account: listing the agents that run the service for %s: %v", userID, err)
		return nil, true
	}
	for _, g := range grants {
		row := rowOfGrant(g)
		row.End = "/service/apps/" + g.ID + "/disconnect"
		rows = append(rows, row)
	}
	return rows, false
}

// DisconnectAgent ends one of the agents that run the service, which is in the address. remove ends one of
// this person's alone. The person is led to their account page.
func (b *Base) DisconnectAgent(remove func(userID, id string) (bool, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, _ := auth.UserFromContext(r.Context())
		b.disconnect(w, r, remove, user, chi.URLParam(r, "id"), b.Root+"/admin/account", agentDisconnected)
	}
}
