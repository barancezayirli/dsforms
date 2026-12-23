package hosted

// The pages behind the link of an invite (planning/design/batch-2 and batch-7), and the
// sending of its email. Nothing is done by opening one.

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
)

// inviteCookie keeps the secret of a link, which then leaves the address.
const inviteCookie = "formward_invite"

// noMore answers with one page for whatever works no more, the same for every reason.
func (a *Accounts) noMore(w http.ResponseWriter) {
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: "Invite", Icon: "hourglass-medium", Title: "This invite no longer works",
		Words: []handler.Piece{{Text: "An invite works once and for 7 days. Ask whoever invited you for a new one."}}})
}

// sendInvite sends the email of an invite after the answer, and keeps for the page of the
// members whether it went out.
func (a *Accounts) sendInvite(organization, to string, e email) {
	key := organization + "\x00" + countedAs(to)
	a.mu.Lock()
	delete(a.unsent, key)
	a.mu.Unlock()
	a.Work.Go("email", func() {
		if err := a.mail(to, e); err != nil {
			log.Printf("the email of an invite was not sent: %v", err)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.unsent[key] = a.Now().Add(inviteLife)
		}
	})
}

func (a *Accounts) inviteFailed(organization, to string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, failed := a.unsent[organization+"\x00"+countedAs(to)]
	return failed
}

// keepInvite takes the secret of a link out of its address. It looks nothing up, so that
// what it answers says nothing of the invite.
func (a *Accounts) keepInvite(w http.ResponseWriter, r *http.Request) {
	a.cookie(w, inviteCookie, inviteLife, chi.URLParam(r, "secret"))
	http.Redirect(w, r, "/invite", http.StatusFound)
}

func (a *Accounts) forgetInvite(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: inviteCookie, Path: "/", MaxAge: -1})
}

// visiting is who is signed in in this browser, or "" for nobody.
func (a *Accounts) visiting(r *http.Request) (access.User, error) {
	token, ok := auth.GetSessionToken(r)
	if !ok {
		return access.User{}, nil
	}
	id, err := a.Store.GetSession(token)
	if errors.Is(err, service.ErrNotFound) {
		return access.User{}, nil
	}
	if err != nil {
		return access.User{}, err
	}
	u, err := a.Store.GetUserByID(id)
	if errors.Is(err, service.ErrNotFound) {
		return access.User{}, nil
	}
	return u, err
}

// opened is an invite as a browser asks about it: by the secret it keeps, or by the id of
// one that waits for whoever is signed in.
type opened struct {
	invite service.Invite
	id     string // of one asked for by its id
	secret string
	who    access.User
}

// open reads which invite a request is about, and answers where there is none. id is ""
// for that of the letter's link.
func (a *Accounts) open(w http.ResponseWriter, r *http.Request, id string) (o opened, ok bool) {
	who, err := a.visiting(r)
	if err != nil {
		a.broke(w, err)
		return o, false
	}
	o = opened{who: who, id: id}
	if id != "" {
		var mine []service.Invite
		if who.ID != "" {
			if mine, err = a.Store.InvitesTo(who.ID); err != nil {
				a.broke(w, err)
				return o, false
			}
		}
		for _, one := range mine {
			if one.ID == id {
				o.invite = one
				return o, true
			}
		}
		a.notThere(w)
		return o, false
	}
	kept, has := a.fromCookie(r, inviteCookie, 1)
	if !has {
		a.noMore(w)
		return o, false
	}
	o.secret = kept[0]
	o.invite, err = a.Store.LookAtInvite(o.secret)
	switch {
	case errors.Is(err, service.ErrNotFound):
		a.noMore(w)
	case err != nil:
		a.broke(w, err)
	default:
		return o, true
	}
	return o, false
}

func (a *Accounts) notThere(w http.ResponseWriter) {
	handler.ErrorPage(w, a.Templates, "404.html", http.StatusNotFound, "Page not found", a.AssetVer, a.root)
}

// inviteData is what invite.html shows of an invite, in a state.
func (a *Accounts) inviteData(o opened) (d handler.InviteData, err error) {
	organization, err := a.Store.Organization(o.invite.Organization)
	if err != nil {
		return d, err
	}
	by, err := a.Store.GetUserByID(o.invite.By)
	if err != nil {
		return d, err
	}
	says := saysOf[o.invite.Role]
	d = handler.InviteData{AssetVer: a.AssetVer, Root: a.root, ID: o.id, Organization: organization.Name,
		Title: "Join " + handler.Isolate(organization.Name), Icon: "envelope-open", By: by.Username,
		Email: o.invite.Email, SignedInAs: o.who.Username, Terms: a.signUpData().Terms,
		SignIn: a.root + "/admin/login?next=" + url.QueryEscape("/invite"),
		Words: []handler.Piece{{Text: by.Username, Strong: true}, {Text: " invites you to "}, {Text: organization.Name, Strong: true},
			{Text: " as " + says.one + ". " + says.can + "."}}}
	switch {
	case o.who.ID != "" && strings.EqualFold(o.who.Username, o.invite.Email):
		d.State = "join"
		d.Title += "?"
	case o.who.ID != "":
		d.State, d.Icon, d.Title = "other", "user-circle", "This invite is for someone else"
		d.Words = []handler.Piece{{Text: "It was sent to "}, {Text: o.invite.Email, Strong: true}, {Text: ". You are signed in as "},
			{Text: o.who.Username, Strong: true}, {Text: "."}}
	default:
		has, err := a.hasAccount(o.invite.Email)
		if err != nil {
			return d, err
		}
		if has {
			d.State = "sign-in"
			d.Words = append(d.Words, handler.Piece{Text: " Sign in as "}, handler.Piece{Text: o.invite.Email, Strong: true}, handler.Piece{Text: " to join."})
		} else {
			d.State = "new"
			d.Words = append(d.Words, handler.Piece{Text: " First, choose a password."})
		}
	}
	return d, nil
}

// hasAccount says whether an address has an account that is verified.
func (a *Accounts) hasAccount(email string) (bool, error) {
	u, err := a.Store.GetUserByUsername(email)
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	waits, err := a.Store.Waits(u.ID)
	return !waits && err == nil, err
}

func (a *Accounts) showInvite(w http.ResponseWriter, o opened, typed bool, wrong handler.Mistakes) {
	d, err := a.inviteData(o)
	if err != nil {
		a.broke(w, err)
		return
	}
	d.Ticked, d.Mistakes = typed, wrong
	a.page(w, "invite.html", http.StatusOK, d)
}

func (a *Accounts) invitePage(w http.ResponseWriter, r *http.Request) {
	if o, ok := a.open(w, r, r.URL.Query().Get("id")); ok {
		a.showInvite(w, o, false, nil)
	}
}

// answerInvite is what the buttons of that page send.
func (a *Accounts) answerInvite(w http.ResponseWriter, r *http.Request) {
	do := r.PostFormValue("do")
	if do == "signout" {
		if token, ok := auth.GetSessionToken(r); ok {
			if err := a.Store.DeleteSession(token); err != nil {
				a.broke(w, err)
				return
			}
		}
		http.SetCookie(w, auth.ClearSessionCookie())
		http.Redirect(w, r, "/invite", http.StatusSeeOther)
		return
	}
	o, ok := a.open(w, r, r.PostFormValue("id"))
	if !ok {
		return
	}
	switch {
	case o.who.ID == "":
		a.joinAnew(w, r, o)
	case do == "no":
		err := a.Store.DeclineInvite(o.invite.ID, o.who.ID)
		if errors.Is(err, service.ErrNotFound) {
			a.showInvite(w, o, false, nil) // it was sent to another address
			return
		}
		if err != nil {
			a.broke(w, err)
			return
		}
		a.forgetInvite(w)
		http.Redirect(w, r, a.root+"/admin", http.StatusSeeOther)
	case do == "join":
		var err error
		if o.id != "" {
			_, err = a.Store.JoinInvited(o.id, o.who.ID)
		} else {
			_, err = a.Store.Join(o.secret, o.who.ID)
		}
		a.joined(w, r, o, err)
	default:
		a.showInvite(w, o, false, nil)
	}
}

// joinAnew makes the account of an address that has none, and joins it.
func (a *Accounts) joinAnew(w http.ResponseWriter, r *http.Request, o opened) {
	has, err := a.hasAccount(o.invite.Email)
	if err != nil {
		a.broke(w, err)
		return
	}
	if has || o.secret == "" { // one who has an account signs in first
		http.Redirect(w, r, "/invite", http.StatusSeeOther)
		return
	}
	password, ticked := r.PostFormValue("password"), r.PostFormValue("terms") != ""
	var wrong handler.Mistakes
	if problem := handler.PasswordProblem(password); problem != "" {
		wrong = append(wrong, handler.Mistake{Field: "password", Text: problem})
	}
	if !ticked {
		wrong = append(wrong, handler.Mistake{Field: "terms", Text: "Accept the terms to go on."})
	}
	if len(wrong) > 0 {
		a.showInvite(w, o, ticked, wrong)
		return
	}
	u, _, err := a.Store.JoinAnew(o.secret, password, a.Terms)
	switch {
	case errors.Is(err, service.ErrEmailTaken):
		http.Redirect(w, r, "/invite", http.StatusSeeOther)
		return
	case err == nil:
		a.signIn(w, r, u, u)
	}
	a.joined(w, r, o, err)
}

// joined answers a try to join, by what internal/service made of it.
func (a *Accounts) joined(w http.ResponseWriter, r *http.Request, o opened, err error) {
	root, ok := urlsafe.Root(o.invite.Organization)
	var full *plan.FullError
	switch {
	case errors.Is(err, service.ErrNotFound):
		a.noMore(w)
	case errors.Is(err, service.ErrForSomebodyElse), errors.Is(err, service.ErrNotVerified):
		a.showInvite(w, o, false, nil)
	case errors.As(err, &full), errors.Is(err, service.ErrAlreadyMember):
		d, readErr := a.inviteData(o)
		if readErr != nil {
			a.broke(w, readErr)
			return
		}
		state := handler.StateData{Root: a.root, Tab: "Invite", Icon: "users-three"}
		if full != nil {
			state.Title = handler.Isolate(d.Organization) + " has no free place"
			state.Words = []handler.Piece{{Text: "All its places for people are taken. Ask "}, {Text: d.By, Strong: true},
				{Text: ", who invited you. Your invite works until " + o.invite.Until.Format("January 2") + ", so you can come back to this link."}}
		} else {
			a.forgetInvite(w)
			state.Title, state.Link, state.LinkText = "You are in "+handler.Isolate(d.Organization)+" already", root+"/admin", "Go to Home"
		}
		a.state(w, http.StatusOK, state)
	case err != nil:
		a.broke(w, err)
	case !ok:
		a.broke(w, errors.New("the organization of an invite has no address"))
	default:
		a.forgetInvite(w)
		http.Redirect(w, r, root+"/admin", http.StatusSeeOther)
	}
}
