package hosted

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// What a link in an email leads to. Opening it changes nothing, as mail programs open every
// link; the button of its page does what it is for.

const (
	// doneCookie is what the page after a link is shown to: the browser that used it.
	doneCookie, doneFor = "formward_done", UsedLinkMinutes * time.Minute
	// UsedLinkMinutes is how long that lasts.
	UsedLinkMinutes = 10

	notThePassword = "This is not the password."
)

// linkUse is a link as it was found, and what its page asks of this browser.
type linkUse struct {
	service.Link
	secret      string
	owner       access.User // whose account it is, as it is now
	askPassword bool        // the browser did not show that it is theirs
}

// find reads the link of a request, and answers when it no longer works or can't be read.
func (a *Accounts) find(w http.ResponseWriter, r *http.Request, what service.LinkFor) (linkUse, bool) {
	u := linkUse{secret: chi.URLParam(r, "secret")}
	if !access.IsLink(u.secret) {
		a.tooOld(w, what, http.StatusOK, "")
		return u, false
	}
	var err error
	u.Link, err = a.Store.LookAtLink(u.secret, what)
	if err == nil && what != service.ResetPassword {
		u.owner, err = a.Store.GetUserByID(u.UserID)
	}
	if err == nil {
		switch what {
		case service.VerifyEmail:
			// The browser that signed up this account, and no other: whoever only clicks
			// would verify a stranger's sign-up.
			b, waits := a.waitingIn(r)
			u.askPassword = !waits || b.userID != u.UserID
		case service.ChangeEmail:
			var signedIn bool
			signedIn, err = a.signedInAs(r, u.UserID)
			u.askPassword = !signedIn
		}
	}
	switch {
	case errors.Is(err, service.ErrNotFound):
		// Looked for only now: a use is kept before it is written, so that whoever finds the
		// link gone finds that too.
		if used, ok := a.doneBefore(access.LinkHash(u.secret)); ok && r.Method == http.MethodPost {
			a.usedAgain(w, r, used)
		} else {
			a.tooOld(w, what, http.StatusOK, "")
		}
	case err != nil:
		a.broke(w, err)
	default:
		return u, true
	}
	return u, false
}

// tooOld answers a link that no longer works, and names nobody.
func (a *Accounts) tooOld(w http.ResponseWriter, what service.LinkFor, status int, problem string) {
	d := handler.StateData{Root: a.root, Tab: "Link too old", Icon: "hourglass-medium", Title: "This link is too old", Error: problem}
	switch what {
	case service.VerifyEmail:
		d.Words = []handler.Piece{{Text: "It worked for 24 hours. Ask for a new one and open it from the newest email."}}
		d.Do, d.Button = "again", "Send a new link"
	case service.ResetPassword:
		d.Words = []handler.Piece{{Text: "It worked for 1 hour, and only once."}}
		d.Link, d.LinkText = "/forgot", "Ask for a new link"
	default:
		d.Words = []handler.Piece{{Text: "It worked for 24 hours, and only once. To try again, change your email under Your account."}}
		d.Link, d.LinkText = a.root+"/admin/login", "Sign in"
	}
	a.state(w, status, d)
}

func (a *Accounts) showConfirm(w http.ResponseWriter, status int, l linkUse, what service.LinkFor, problem, wrong string) {
	email := handler.Piece{Text: l.Email, Strong: true}
	d := handler.StateData{Root: a.root, Icon: "envelope-open", Error: problem, AskPassword: l.askPassword,
		Do: "verify", Secret: l.secret, Button: "Confirm",
		Tab: "Confirm your email", Title: "Confirm your email",
		Words: []handler.Piece{{Text: "You create an account for "}, email, {Text: "."}},
		Foot:  "It was not you? Then close this page."}
	if what == service.ChangeEmail {
		d.Do, d.Button = "address", "Use the new address"
		d.Tab, d.Title = "New address", "Use this address from now on?"
		d.Words = []handler.Piece{{Text: "You sign in with "}, email, {Text: " instead of "},
			{Text: l.owner.Username, Strong: true}, {Text: ". Your password stays the same."}}
		d.Foot = "You did not ask for this? Then close this page."
	}
	if wrong != "" {
		d.Mistakes = handler.Mistakes{{Field: "password", Text: wrong}}
	}
	a.state(w, status, d)
}

func (a *Accounts) confirmPage(what service.LinkFor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if l, ok := a.find(w, r, what); ok {
			a.showConfirm(w, http.StatusOK, l, what, "", "")
		}
	}
}

// showsPassword says whether the password of the account was typed, and answers when it
// was not. It counts as at sign-in.
func (a *Accounts) showsPassword(w http.ResponseWriter, r *http.Request, l linkUse, what service.LinkFor) (access.User, bool) {
	password := r.PostFormValue("password")
	back, ok := a.Try(r, l.owner.Username)
	if !ok {
		a.showConfirm(w, http.StatusTooManyRequests, l, what, handler.TooManyTries, "")
		return access.User{}, false
	}
	// Nothing typed is nothing tried.
	if password == "" {
		back()
		a.showConfirm(w, http.StatusOK, l, what, "", notThePassword)
		return access.User{}, false
	}
	who, err := a.Store.CheckPassword(l.owner.Username, password)
	switch {
	case (err == nil || errors.Is(err, service.ErrNotVerified)) && who.ID == l.UserID:
		back()
		return who, true
	case err == nil || errors.Is(err, service.ErrNotVerified) || errors.Is(err, access.ErrWrongPassword):
		a.showConfirm(w, http.StatusOK, l, what, "", notThePassword)
	default:
		back()
		a.broke(w, err)
	}
	return access.User{}, false
}

func (a *Accounts) confirm(what service.LinkFor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l, ok := a.find(w, r, what)
		if !ok {
			return
		}
		var checked access.User
		if l.askPassword {
			if checked, ok = a.showsPassword(w, r, l, what); !ok {
				return
			}
		}
		var err error
		if what == service.VerifyEmail {
			var u access.User
			if u, err = a.Store.Verify(l.secret); err == nil {
				if !l.askPassword {
					checked = u // as the link verified it: no password was typed here
				}
				a.signIn(w, r, u, checked)
				a.done(w, r, "/verify/done", "")
				return
			}
		} else {
			var u access.User
			var before string
			if u, before, err = a.Store.SetEmailByLink(l.secret); err == nil {
				a.Work.Go("email", func() {
					if err := a.mail(before, a.addressChanged(u.Username, before), "user "+u.ID); err != nil {
						log.Printf("the old address of user %s was not told of the new one: %v", u.ID, err)
					}
				})
				a.done(w, r, "/address/done", u.Username)
				return
			}
		}
		switch {
		// An address that is another account's by now changes nothing, and the page says
		// no more of it than of any link that does nothing.
		case errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrEmailTaken):
			a.tooOld(w, what, http.StatusOK, "")
		default:
			a.broke(w, err)
		}
	}
}

// done leads to the page that says a link did what it is for, whose address has no secret.
func (a *Accounts) done(w http.ResponseWriter, r *http.Request, to, email string) {
	a.cookie(w, doneCookie, doneFor, to, email, uuid.NewString())
	http.Redirect(w, r, to, http.StatusFound)
}

// after shows the page of a use that this browser made, and leads anybody else to sign in.
func (a *Accounts) after(w http.ResponseWriter, r *http.Request, show func(email string) handler.StateData) {
	f, ok := a.fromCookie(r, doneCookie, 3)
	if !ok || f[0] != r.URL.Path {
		http.Redirect(w, r, a.root+"/admin/login", http.StatusFound)
		return
	}
	a.state(w, http.StatusOK, show(f[1]))
}

func (a *Accounts) verifiedPage(w http.ResponseWriter, r *http.Request) {
	a.after(w, r, func(string) handler.StateData {
		return handler.StateData{Root: a.root, Tab: "Email verified", Icon: "check-circle", Title: "Your email is verified",
			Words: []handler.Piece{{Text: "Next, name your organization. It holds your forms and the people who share them."}},
			Link:  a.root + "/admin", LinkText: "Go on"}
	})
}

func (a *Accounts) resetDonePage(w http.ResponseWriter, r *http.Request) {
	a.after(w, r, func(string) handler.StateData {
		return handler.StateData{Root: a.root, Tab: "Password saved", Icon: "check-circle", Title: "Password saved",
			Words: []handler.Piece{{Text: "You are signed out everywhere. Sign in with the new password. Connected agents stay connected."}},
			Link:  a.root + "/admin/login", LinkText: "Sign in"}
	})
}

func (a *Accounts) changedPage(w http.ResponseWriter, r *http.Request) {
	a.after(w, r, func(email string) handler.StateData {
		return handler.StateData{Root: a.root, Tab: "Address changed", Icon: "check-circle", Title: "Your address was changed",
			Words: []handler.Piece{{Text: "You sign in with "}, {Text: email, Strong: true}, {Text: " from now on."}},
			Link:  a.root + "/admin", LinkText: "Go on"}
	})
}
