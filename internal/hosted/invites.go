package hosted

// The pages behind the link of an invite (planning/design/batch-2 and batch-7), and the
// sending of its email. Nothing is done by opening one.

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
)

// inviteCookie keeps the secrets of links, which then leave the address.
const inviteCookie = "formward_invite"

// noMore answers with one page for whatever works no more, the same for every reason.
func (a *Accounts) noMore(w http.ResponseWriter) {
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: "Invite", Icon: "hourglass-medium", Title: "This invite no longer works",
		Words: []handler.Piece{{Text: "An invite works once and for 7 days. Ask whoever invited you for a new one."}}})
}

// emailSent is the last sending of an email whose outcome a later page tells.
type emailSent struct {
	to     string
	failed bool
	until  time.Time // as long as it is worth telling
}

// sendKept sends an email after the answer, and keeps under key whether it went out. A later
// one under the same key takes its place, and what becomes of the earlier is told no more.
// done is closed once that is known. Each of ended is called, with a.mu held, in the one step
// that notes it, and also where send panics.
func (a *Accounts) sendKept(key, to string, until time.Time, send func() error, ended ...func()) (done <-chan struct{}) {
	mine, over := &emailSent{to: to, until: until}, make(chan struct{})
	a.mu.Lock()
	a.sent[key] = mine
	a.mu.Unlock()
	a.Work.Go("email", func() {
		defer close(over)
		failed := true // until send has returned without an error
		defer func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			mine.failed = failed
			for _, end := range ended {
				end()
			}
		}()
		failed = send() != nil
	})
	return over
}

// couldNotSend says the address of the email under key, where it could not be sent. With
// once it is told this time and no more.
func (a *Accounts) couldNotSend(key string, once bool) (to string, failed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	one := a.sent[key]
	if one == nil || !one.failed {
		return "", false
	}
	if once {
		delete(a.sent, key)
	}
	return one.to, true
}

func sentKey(organization, to string) string { return organization + "\x00" + countedAs(to) }

// sendInvite sends the email of an invite after the answer, and keeps for the page of the
// members whether it went out.
func (a *Accounts) sendInvite(organization, id, to string, e email) {
	a.sendKept(sentKey(organization, to), to, a.Now().Add(inviteLife), func() error {
		err := a.mail(to, e, "invite "+id)
		if err != nil {
			log.Printf("the email of an invite was not sent: %v", err)
		}
		return err
	})
}

func (a *Accounts) inviteFailed(organization, to string) bool {
	_, failed := a.couldNotSend(sentKey(organization, to), false)
	return failed
}

// keepInvite takes the secret of a link out of its address. It looks nothing up, so that
// what it answers says nothing of the invite.
func (a *Accounts) keepInvite(w http.ResponseWriter, r *http.Request) {
	secret := chi.URLParam(r, "secret")
	if !access.IsLink(secret) {
		a.noMore(w)
		return
	}
	a.openedByLink(w, r, secret)
	http.Redirect(w, r, "/invite", http.StatusFound)
}

// inviteAt is the address of the page of one invite.
func (a *Accounts) inviteAt(id string) string {
	return a.root + "/invite?id=" + url.QueryEscape(id)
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

// opened is an invite as a browser asks about it: by a secret it keeps, or by the id of
// one that waits for whoever is signed in, with no secret.
type opened struct {
	invite service.Invite
	secret string
	who    access.User
	notice string
}

// open reads which invite a request is about, and answers where there is none to read. id is
// "" for that of the link opened last. found is false, with nothing answered, where id is
// that of no invite this browser can act on.
func (a *Accounts) open(w http.ResponseWriter, r *http.Request, id string) (o opened, found, ok bool) {
	who, err := a.visiting(r)
	if err != nil {
		a.broke(w, err)
		return o, false, false
	}
	o = opened{who: who}
	kept := a.keptIn(r)
	at := 0
	if id != "" {
		at = slices.IndexFunc(kept, func(one keptInvite) bool { return one.id == id })
	}
	if id != "" && at < 0 {
		if who.ID == "" {
			return o, false, true
		}
		mine, err := a.Store.InvitesTo(who.ID)
		if err != nil {
			a.broke(w, err)
			return o, false, false
		}
		i := slices.IndexFunc(mine, func(one service.Invite) bool { return one.ID == id })
		if i < 0 {
			return o, false, true
		}
		o.invite = mine[i]
		return o, true, true
	}
	if len(kept) == 0 {
		a.noMore(w)
		return o, false, false
	}
	o.secret = kept[at].secret
	o.invite, err = a.Store.LookAtInvite(o.secret)
	switch {
	case errors.Is(err, service.ErrNotFound):
		a.gone(w, r)
	case err != nil:
		a.broke(w, err)
	// The invite of the secret is asked what it is: what a browser kept is not taken for it.
	case id != "" && o.invite.ID != id:
		return o, false, true
	default:
		return o, true, true
	}
	return o, false, false
}

func (a *Accounts) notThere(w http.ResponseWriter) {
	handler.ErrorPage(w, a.Templates, "404.html", http.StatusNotFound, "Page not found", a.AssetVer, a.root)
}

// notTheSame answers a form whose invite this browser can act on no more: nothing is done,
// and the page shows the one that was opened last, where there is one.
func (a *Accounts) notTheSame(w http.ResponseWriter, r *http.Request) {
	if o, _, ok := a.open(w, r, ""); ok {
		o.notice = openedMeanwhile
		a.showInvite(w, r, o, false, nil)
	}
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
	d = handler.InviteData{AssetVer: a.AssetVer, Root: a.root, ID: o.invite.ID, Notice: o.notice, Organization: organization.Name,
		Title: "Join " + handler.Isolate(organization.Name), Icon: "envelope-open", By: by.Username,
		Email: o.invite.Email, SignedInAs: o.who.Username, Terms: a.signUpData().Terms, Privacy: a.signUpData().Privacy,
		SignIn: a.root + "/admin/login?next=" + url.QueryEscape(a.inviteAt(o.invite.ID)),
		Words: []handler.Piece{{Text: by.Username, Strong: true}, {Text: " invites you to "}, {Text: organization.Name, Strong: true},
			{Text: " as " + says.one + ". " + says.sentence}}}
	switch {
	case o.who.ID != "" && sender.Folded(o.who.Username) == sender.Folded(o.invite.Email):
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

func (a *Accounts) showInvite(w http.ResponseWriter, r *http.Request, o opened, typed bool, wrong handler.Mistakes) {
	d, err := a.inviteData(o)
	if err != nil {
		a.broke(w, err)
		return
	}
	d.Ticked, d.Mistakes = typed, wrong
	if o.secret != "" {
		a.shownInvite(w, r, o.secret, o.invite.ID)
	}
	a.page(w, "invite.html", http.StatusOK, d)
}

func (a *Accounts) invitePage(w http.ResponseWriter, r *http.Request) {
	o, found, ok := a.open(w, r, r.URL.Query().Get("id"))
	switch {
	case !ok:
	case !found:
		a.notThere(w)
	default:
		a.showInvite(w, r, o, false, nil)
	}
}

// answerInvite is what the buttons of that page send.
func (a *Accounts) answerInvite(w http.ResponseWriter, r *http.Request) {
	do, id := r.PostFormValue("do"), r.PostFormValue("id")
	o, found, ok := a.open(w, r, id)
	if !ok {
		return
	}
	if !found || id == "" {
		if a.answeredBefore(w, r) {
			return
		}
		a.notTheSame(w, r)
		return
	}
	switch {
	case do == "signout":
		if err := handler.EndSession(w, r, a.Store.DeleteSession); err != nil {
			a.broke(w, err)
			return
		}
		http.Redirect(w, r, a.inviteAt(id), http.StatusSeeOther)
	case o.who.ID == "":
		a.joinAnew(w, r, o)
	case do == "no":
		takeBack := func() {}
		if theirs(o) {
			takeBack = a.keepAnswered(o, "no")
		}
		err := a.Store.DeclineInvite(o.invite.ID, o.who.ID)
		if errors.Is(err, service.ErrNotFound) {
			if !a.answeredBefore(w, r) {
				a.showInvite(w, r, o, false, nil) // it was sent to another address
			}
			return
		}
		if err != nil {
			takeBack()
			a.broke(w, err)
			return
		}
		a.forgetInvite(w, r, o.invite.ID)
		http.Redirect(w, r, a.root+"/admin", http.StatusSeeOther)
	case do == "join":
		takeBack := func() {}
		if theirs(o) {
			takeBack = a.keepAnswered(o, "join")
		}
		var err error
		if o.secret == "" {
			_, err = a.Store.JoinInvited(o.invite.ID, o.who.ID)
		} else {
			_, err = a.Store.Join(o.secret, o.who.ID)
		}
		a.joined(w, r, o, takeBack, err)
	default:
		a.showInvite(w, r, o, false, nil)
	}
}

// theirs says whether an invite was sent to whoever is signed in.
func theirs(o opened) bool { return sender.Folded(o.who.Username) == sender.Folded(o.invite.Email) }

// gone answers a request whose invite is no more.
func (a *Accounts) gone(w http.ResponseWriter, r *http.Request) {
	if !a.answeredBefore(w, r) {
		a.noMore(w)
	}
}

// signInFirst leads to the invite, for one whose address has an account, unless the invite
// went as this same button made it.
func (a *Accounts) signInFirst(w http.ResponseWriter, r *http.Request, o opened) {
	if o.secret != "" {
		_, err := a.Store.LookAtInvite(o.secret)
		if errors.Is(err, service.ErrNotFound) && a.answeredBefore(w, r) {
			return
		}
	}
	http.Redirect(w, r, a.inviteAt(o.invite.ID), http.StatusSeeOther)
}

// joinAnew makes the account of an address that has none, and joins it.
func (a *Accounts) joinAnew(w http.ResponseWriter, r *http.Request, o opened) {
	has, err := a.hasAccount(o.invite.Email)
	if err != nil {
		a.broke(w, err)
		return
	}
	if has || o.secret == "" { // one who has an account signs in first
		a.signInFirst(w, r, o)
		return
	}
	password, ticked := r.PostFormValue("password"), r.PostFormValue("terms") != ""
	if wrong := accountMistakes(password, ticked); len(wrong) > 0 {
		a.showInvite(w, r, o, ticked, wrong)
		return
	}
	takeBack := a.keepAnswered(o, "join")
	// Who is invited did not come by a visit: their number is made by chance.
	counted := a.visitCounted(r)
	for i := range counted {
		counted[i].Number = ""
	}
	u, _, err := a.Store.JoinAnew(o.secret, password, a.Terms, counted...)
	switch {
	case errors.Is(err, service.ErrEmailTaken):
		takeBack()
		a.signInFirst(w, r, o)
		return
	case err == nil:
		a.signIn(w, r, u, u)
		a.mailTerms(u)
		o.who = u
	}
	a.joined(w, r, o, takeBack, err)
}

// joined answers a try to join, by what internal/service made of it. takeBack withdraws the
// note of this press where nothing was written.
func (a *Accounts) joined(w http.ResponseWriter, r *http.Request, o opened, takeBack func(), err error) {
	// ErrNotFound is left noted: the invite went to another press. ErrAlreadyMember is written.
	if err != nil && !errors.Is(err, service.ErrNotFound) && !errors.Is(err, service.ErrAlreadyMember) {
		takeBack()
	}
	root, ok := urlsafe.Root(o.invite.Organization)
	var full *plan.FullError
	switch {
	case errors.Is(err, service.ErrNotFound):
		a.gone(w, r)
	case errors.Is(err, service.ErrForSomebodyElse), errors.Is(err, service.ErrNotVerified):
		a.showInvite(w, r, o, false, nil)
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
				{Text: ", who invited you. Your invite works until " + handler.Day(o.invite.Until) + ", so you can come back to this link."}}
		} else {
			a.forgetInvite(w, r, o.invite.ID)
			state.Title, state.Link, state.LinkText = "You are in "+handler.Isolate(d.Organization)+" already", root+"/admin", "Go to Home"
		}
		a.state(w, http.StatusOK, state)
	case err != nil:
		a.broke(w, err)
	case !ok:
		a.broke(w, errors.New("the organization of an invite has no address"))
	default:
		a.keepAnswered(o, "join") // once more: another press that failed may have taken it
		a.forgetInvite(w, r, o.invite.ID)
		http.Redirect(w, r, a.joinedOnward(w, r, o.invite.Role, root), http.StatusSeeOther)
	}
}
