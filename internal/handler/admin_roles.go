package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
)

// What a role may do on the pages: each route says what it asks, one refusal answers
// whoever may not, and what only some may see is taken out before a page gets it.

// Team is who else is in an organization of the hosted service: what a refusal names.
type Team interface {
	// Organization is its name, and who in it can change the role of another.
	Organization() (name string, canChangeRoles []string, err error)
}

// Routes registers routes that all ask the same thing. Get and Post can't be had without
// saying what, so a route that nobody said it for does not compile.
type Routes struct {
	on     chi.Router
	before func(http.Handler) http.Handler // what reads the request, after the question
	base   *Base
	action roles.Action
	none   string
}

// Asking registers on router what asks for action. Whoever may not do it is refused before
// before, which may be nil, reads anything of the request.
func (b *Base) Asking(router chi.Router, action roles.Action, before func(http.Handler) http.Handler) Routes {
	return Routes{on: router, before: before, base: b, action: action}
}

// Open registers on router what asks nothing of a role, and why.
func Open(router chi.Router, why string) Routes { return Routes{on: router, none: why} }

// Get registers a page or a file.
func (to Routes) Get(pattern string, h http.HandlerFunc) {
	to.on.Method(http.MethodGet, pattern, to.asking(h))
}

// Head registers what is only asked about, at an address that Get has.
func (to Routes) Head(pattern string, h http.HandlerFunc) {
	to.on.Method(http.MethodHead, pattern, to.asking(h))
}

// Post registers what is sent to.
func (to Routes) Post(pattern string, h http.HandlerFunc) {
	to.on.Method(http.MethodPost, pattern, to.asking(h))
}

// Options registers the answer to a browser that asks what it may send.
func (to Routes) Options(pattern string, h http.HandlerFunc) {
	to.on.Method(http.MethodOptions, pattern, to.asking(h))
}

// Handle registers what answers every method.
func (to Routes) Handle(pattern string, h http.Handler) { to.on.Handle(pattern, to.asking(h)) }

func (to Routes) asking(h http.Handler) Asks {
	if to.before != nil {
		h = to.before(h)
	}
	return Asks{Action: to.action, None: to.none, base: to.base, then: h}
}

// Asks is what answers a route, with what it asks somebody to be allowed, or why nothing.
type Asks struct {
	Action roles.Action
	None   string
	base   *Base
	then   http.Handler
}

func (a Asks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.None == "" && !a.base.Allows(w, r, a.Action) {
		return
	}
	a.then.ServeHTTP(w, r)
}

// shown is a form as whoever sent the request may see it.
func (b *Base) shown(r *http.Request, f store.Form) store.Form {
	if b.Can(r, roles.Forms) {
		return f
	}
	return f.WithoutAddresses()
}

// refusedNotice is the kind of the notice that says nothing was done.
const refusedNotice = "refused"

// refusal says what was not done, and what only some do.
type refusal struct{ notDone, what string }

// ownersAlone says whether an admin may not do it either.
func ownersAlone(a roles.Action) bool { return !roles.As(roles.Admin).Can(a) }

var refusals = map[roles.Action]refusal{
	roles.Delete:             {"Nothing was deleted.", "delete messages"},
	roles.Forms:              {"Nothing was changed.", "change forms"},
	roles.Waitlists:          {"Nothing was changed.", "change waitlists"},
	roles.Rules:              {"Nothing was changed.", "change filter rules"},
	roles.Send:               {"Nothing was sent.", "send to a waitlist"},
	roles.TakeAll:            {"Nothing was made.", "export everything"},
	roles.Name:               {"Nothing was changed.", "change the name"},
	roles.DeleteOrganization: {"Nothing was deleted.", "delete the organization"},
}

// refusalOf is what is said of an action that r asks for, on a page and to what is sent.
func (b *Base) refusalOf(r *http.Request, a roles.Action) refusal {
	said, ok := refusals[a]
	switch {
	case a == roles.People:
		return ofPeople(r.URL.Path)
	case !ok:
		return refusal{"Nothing was changed.", "do that"}
	case a == roles.Delete && b.section(r) == "waitlists":
		return notRemoved
	}
	return said
}

// said is what somebody reads who is a member of the organization named by now, or of none
// that can be named.
func (r refusal) said(organization string) string {
	if organization == "" {
		return r.notDone
	}
	return r.notDone + " You are a member of " + isolate(organization) + " now, and " + onlySome(r.what)
}

// toOwners is said for what an owner alone does. who is "a member" or "an admin".
func (r refusal) toOwners(who, organization string) string {
	if organization == "" {
		return r.notDone
	}
	return r.notDone + " You are " + who + " of " + isolate(organization) + " now, and only owners " + r.what + "."
}

// NotWithPeople is that for what is done with people, by the address of the request.
func NotWithPeople(path, organization string) string { return ofPeople(path).said(organization) }

// onlySome says who may do something that a member may not.
func onlySome(what string) string { return "only owners and admins " + what + "." }

// notRemoved is for deleting on a waitlist, where what would go is a person.
var notRemoved = refusal{"Nobody was removed.", "remove people from a waitlist"}

// What only owners and admins do with people, by the address of the page it is done on:
// an invite, or somebody's removal, and their role otherwise.
var (
	notInvited     = refusal{"Nobody was invited.", "invite people"}
	notTakenOut    = refusal{"Nobody was removed.", "remove people"}
	notChangedRole = refusal{"Nothing was changed.", "change roles"}
	notTakenBack   = refusal{"Nothing was changed.", "take back invites"}
)

// ofPeople is which of those a request asks for.
func ofPeople(path string) refusal {
	switch {
	case strings.Contains(path, "/invites/") && strings.HasSuffix(path, "/back"):
		return notTakenBack
	case strings.Contains(path, "/invite"):
		return notInvited
	case strings.HasSuffix(path, "/remove"):
		return notTakenOut
	}
	return notChangedRole
}

// section is the part of the app that a request is for: "forms" of /admin/forms/….
func (b *Base) section(r *http.Request) string {
	section, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, b.Root+"/admin/"), "/")
	return section
}

// refusedPage is the page for whoever may not see one.
type refusedPage struct {
	PageData
	Text       string
	OwnersOnly bool // and not admins either
	// Words goes on after Text: those who can help, each name set apart.
	Words []Piece
}

// Allows says whether whoever sent r may do a, and answers them where they may not.
func (b *Base) Allows(w http.ResponseWriter, r *http.Request, a roles.Action) bool {
	if b.Can(r, a) {
		return true
	}
	b.turnAway(w, r, a)
	return false
}

// turnAway answers whoever may not do this: a page that was asked for says who can help, and
// what was sent is answered above the page it was sent from.
func (b *Base) turnAway(w http.ResponseWriter, r *http.Request, a roles.Action) {
	var name string
	var helpers []string
	if !isNil(b.Team) {
		var err error
		if name, helpers, err = b.Team.Organization(); err != nil {
			b.Broke(w, fmt.Errorf("refusal: %w", err))
			return
		}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		b.turnAwayFromPage(w, r, a, name, helpers)
		return
	}
	said := b.refusalOf(r, a)
	words := said.said(name)
	if ownersAlone(a) {
		words = said.toOwners(b.roleNamed(r), name)
	}
	b.tell(w, refusedNotice, words)
	http.Redirect(w, r, b.cameFrom(r), http.StatusSeeOther)
}

// roleNamed is what somebody is who is turned away from what only owners do.
func (b *Base) roleNamed(r *http.Request) string {
	if b.Can(r, roles.People) {
		return "an admin"
	}
	return "a member"
}

func (b *Base) turnAwayFromPage(w http.ResponseWriter, r *http.Request, a roles.Action, name string, helpers []string) {
	title := "Home"
	switch b.section(r) {
	case "forms", "submissions":
		title = "Forms"
	case "waitlists":
		title = "Waitlists"
	case "quarantine":
		title = "Quarantine"
	case "rules":
		title = "Filter rules"
	}
	data := refusedPage{PageData: b.Shell(w, r, title, "home")}
	// The page that was asked for is not the one shown: nothing of the menu is marked.
	data.Active, data.Crumb = "", ""
	if name != "" {
		data.Text = "You are a member of " + isolate(name) + ": you read messages and mark them."
	}
	if len(helpers) > 0 {
		data.Words = append([]Piece{{Text: " "}}, named(helpers, " and ")...)
		data.Words = append(data.Words, Piece{Text: " can change your role."})
	}
	// An admin can't help to what owners alone do, and an admin's words are their own.
	if ownersAlone(a) {
		data.OwnersOnly, data.Words = true, nil
		if name != "" {
			data.Text = "You are " + b.roleNamed(r) + " of " + isolate(name) + ". Only an owner can " + b.refusalOf(r, a).what + "."
		}
	}
	b.send(w, "role_no.html", "base", http.StatusForbidden, data)
}

// cameFrom is the page that something was sent from, when it is a page of this
// organization, and Home when not. The browser says where that was, so nothing of it is
// taken but a path that a page answers.
func (b *Base) cameFrom(r *http.Request) string {
	home := b.Root + "/admin"
	from, err := url.Parse(r.Referer())
	if err != nil {
		return home
	}
	to := from.EscapedPath()
	if from.RawQuery != "" {
		to += "?" + from.RawQuery
	}
	routes := chi.RouteContext(r.Context())
	// A file is no page to be led to.
	if !urlsafe.Within(to, home) || strings.HasSuffix(from.Path, "/export") ||
		routes == nil || routes.Routes == nil || !routes.Routes.Match(chi.NewRouteContext(), http.MethodGet, from.Path) {
		return home
	}
	return to
}
