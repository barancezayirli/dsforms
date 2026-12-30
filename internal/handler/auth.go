package handler

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// AuthStore is what login and logout need from storage.
//
// No way to read or write a user record beyond checking a password. An auth
// handler holding CreateUser is how a login page grows a registration path
// nobody asked for.
type AuthStore interface {
	CheckPassword(username, password string) (access.User, error)
	CreateSession(u access.User, expiry time.Duration) (string, error)
	DeleteSession(token string) error
}

// AuthHandler handles login and logout.
type AuthHandler struct {
	Base
	Store      AuthStore
	LoginGuard *ratelimit.LoginGuard
	// Service is what signing in to the hosted service adds; nil on an install.
	Service SignInRules
}

// PasswordTries counts the passwords typed for one name, wherever they are typed. A try is
// counted as a wrong one before it is compared, so that of many at once no more are
// compared than may be wrong.
type PasswordTries interface {
	// Try counts one. back takes it off again, for one that was not wrong. Not ok: none is
	// left, and nothing is to be compared.
	Try(r *http.Request, name string) (back func(), ok bool)
	// SignedIn is told of whoever signed in to the browser, or chose a new password in it.
	// u is the account whose password was compared or written, as it was then.
	SignedIn(w http.ResponseWriter, r *http.Request, u access.User)
}

// SignInRules is the sign-in of the hosted service, where the name is an email: its own
// count of wrong passwords, and the accounts that can't sign in yet.
type SignInRules interface {
	PasswordTries
	// Refused says whether err, of CheckPassword or CreateSession, lets nobody in, and
	// where such a try is led; "" is the page of a wrong password.
	Refused(r *http.Request, name string, err error) (refused bool, to string)
	// Onward is where a sign-in goes that was on its way nowhere: home, or what this browser
	// was asked before, which it is led to once.
	Onward(w http.ResponseWriter, r *http.Request, root, home string) string
	// ForgetChoice drops what Onward would have led to but for the address that was named,
	// where that is not to be led to days later.
	ForgetChoice(w http.ResponseWriter, r *http.Request)
	// SignUpAt is where the sign-in page leads whoever wants an account.
	SignUpAt(r *http.Request) string
}

// LoginData holds data passed to the login template.
//
// AssetVer is carried here too: login.html does not extend base.html, but it
// links the same content-hashed stylesheet, and an unversioned URL would be
// cached for a year and go stale on the next upgrade.
type LoginData struct {
	SignUpAt   string // where "Create an account" leads, on the hosted service
	LoginError bool
	// Failed means the sign-in could not be finished, whatever was typed.
	Failed bool
	// Locked means too many wrong tries came from this address.
	Locked bool
	// LogoutIncomplete means the last logout could not delete the session
	// server-side, so the token it issued is still accepted until it expires.
	LogoutIncomplete bool
	// PasswordChanged means the password page sent the person here to sign in
	// with the new password.
	PasswordChanged bool
	// Restored means that this browser restored a copy, which signed it out.
	Restored bool
	// Username is the name still typed in.
	Username string
	AssetVer string
	Version  string
	Host     string
	// Next is where to go after signing in, already checked to be a path on
	// this server. Empty means the default landing page.
	Next string
	// Root is Base.Root, for the links of the page.
	Root   string
	Hosted bool // as Base.Hosted: an email signs in
}

// Refusal is what the page says of a sign-in that let nobody in. The hosted service says
// one thing whether or not there is an account, or one that waits for its link.
func (d LoginData) Refusal() string {
	if d.Hosted {
		return "Invalid email or password. Just signed up? Open the link in our email first."
	}
	return "Invalid username or password."
}

// loginNext returns raw if it is a path on this server, of this organization
// where the pages are of one, and "" otherwise.
//
// next exists so the OAuth authorize endpoint can send a signed-out operator
// through login and get them back. Everything else about it is an open
// redirect, so the check is urlsafe.RelativePath — the guard that already
// survived the known bypasses on _redirect — rather than a second one.
func (h *AuthHandler) loginNext(raw string) string {
	if raw == "" || !urlsafe.RelativePath(raw) {
		return ""
	}
	// An app that asks for access picks no organization.
	if h.Root != "" && !urlsafe.Within(raw, h.Root+"/admin") && !urlsafe.Within(raw, oauth.PathAuthorize) {
		return ""
	}
	return raw
}

// LoginPage renders the login form.
//
// ?error=1, ?logout=incomplete and ?password=changed are signals from a
// redirect rather than state, which is why they are parameters and not a
// flash: the login page is reached while logged out, and the flash cookie is
// read by the shell that this page deliberately does not render. Each picks a
// fixed notice; no text from the address is shown.
func (h *AuthHandler) LoginPage(w http.ResponseWriter, r *http.Request) {
	data := h.loginData(r)
	q := r.URL.Query()
	data.LoginError = q.Get("error") == "1"
	data.LogoutIncomplete = q.Get("logout") == "incomplete"
	data.PasswordChanged = q.Get("password") == "changed"
	// Said once: reading it removes it.
	// Any other message waits for someone to be signed in.
	data.Restored = flash.Take(r, w, h.SecretKey, h.Root, restored)
	h.show(w, "login.html", http.StatusOK, data)
}

// loginData is what the sign-in page shows in every state.
func (h *AuthHandler) loginData(r *http.Request) LoginData {
	d := LoginData{AssetVer: h.AssetVer, Version: h.Version, Host: r.Host, Next: h.loginNext(r.FormValue("next")), Root: h.Root, Hosted: h.Hosted}
	if h.Service != nil {
		d.SignUpAt = h.Service.SignUpAt(r)
	}
	return d
}

// LoginSubmit processes a login form submission.
// Flow:
//  1. Extract IP via ExtractIP(r)
//  2. Parse form: username, password
//  3. Count the try, before anything is compared: LoginGuard.Try(ip), or on the hosted
//     service Service.Try. None left → 429
//  4. Call store.CheckPassword, then store.CreateSession
//  5. ErrWrongPassword from either: the try stays counted, redirect to
//     Root+"/admin/login?error=1", keeping next. The hosted service says in
//     Service.Refused what else lets nobody in, and where such a try is led; where it
//     is led nowhere, the page answers itself, with the email kept
//  6. Any other error from either: the try is taken back, and the page says that
//     something went wrong, status 500
//  7. On success: guard.RecordSuccess(ip), or the try is taken back and Service is told;
//     set the session cookie, redirect to next where loginNext takes it, else
//     Root+"/admin/forms"
func (h *AuthHandler) LoginSubmit(w http.ResponseWriter, r *http.Request) {
	ip := CountedAs(r)
	next := h.loginNext(r.FormValue("next"))

	username := r.FormValue("username")
	password := r.FormValue("password")

	back, ok := h.try(r, ip, username)
	if !ok {
		data := h.loginData(r)
		data.Locked = true
		if h.Hosted {
			data.Username = username
		}
		h.show(w, "login.html", http.StatusTooManyRequests, data)
		return
	}

	var token string
	user, err := h.Store.CheckPassword(username, password)
	if err == nil {
		token, err = h.Store.CreateSession(user, auth.SessionLife)
	}
	refused, to := errors.Is(err, access.ErrWrongPassword), ""
	if h.Service != nil {
		refused, to = h.Service.Refused(r, username, err)
	}
	if refused {
		// On the hosted service, nothing typed is nothing tried.
		if h.Service != nil && password == "" {
			back()
		}
		// The hosted service answers the post itself, so that what was typed stays in its
		// field and goes into no address.
		if to == "" && h.Service != nil {
			data := h.loginData(r)
			data.LoginError, data.Username = true, username
			h.show(w, "login.html", http.StatusOK, data)
			return
		}
		if to == "" {
			// A failed attempt keeps next, so a mistyped password does not lose the
			// authorization the operator was in the middle of.
			to = h.Root + "/admin/login?error=1"
			if next != "" {
				to += "&next=" + url.QueryEscape(next)
			}
		}
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	if err != nil {
		back()
		// Neither the name nor the password goes to the log.
		log.Printf("login: could not sign in: %v", err)
		data := h.loginData(r)
		data.Failed, data.Username = true, username
		h.show(w, "login.html", http.StatusInternalServerError, data)
		return
	}

	// On the hosted service any stranger can have an account, and could sign in to it
	// between tries at another's: there a success takes off its own try alone.
	if h.Service != nil {
		back()
		h.Service.SignedIn(w, r, user)
	} else {
		h.LoginGuard.RecordSuccess(ip)
	}
	cookie := auth.CreateSessionCookie(token, h.BaseURL)
	http.SetCookie(w, cookie)
	// The new session stands whether or not the old one could be ended.
	if err := endFromBefore(w, r, h.deleteSession); err != nil {
		log.Printf("login: the session from before the new name was not ended: %v", err)
	}
	if next == "" {
		next = h.Root + "/admin/forms"
		// After "Forgot your password?" the question of an app is in no address any more.
		if h.Service != nil {
			next = h.Service.Onward(w, r, h.Root, next)
		}
	} else if h.Service != nil {
		h.Service.ForgetChoice(w, r)
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// try counts a sign-in before its password is compared: by the place it comes from, or on
// the hosted service as its pages count.
func (h *AuthHandler) try(r *http.Request, ip, name string) (back func(), ok bool) {
	if h.Service != nil {
		return h.Service.Try(r, name)
	}
	return h.LoginGuard.Try(ip)
}

// deleteSession ends a session where the sign-ins are kept.
func (h *AuthHandler) deleteSession(token string) error { return h.Store.DeleteSession(token) }

// endFromBefore expires the cookies a browser still has from before the new
// name, and ends the session in one of them, which nothing else would.
func endFromBefore(w http.ResponseWriter, r *http.Request, end func(token string) error) error {
	var err error
	for _, name := range []string{auth.OldCookieName, flash.OldCookieName} {
		c, missing := r.Cookie(name)
		if missing != nil {
			continue
		}
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1})
		if name == auth.OldCookieName && c.Value != "" {
			err = end(c.Value)
		}
	}
	return err
}

// EmptyBrowser has the browser drop what it kept of this site, so that "Back" shows no
// private page after somebody is out.
func EmptyBrowser(w http.ResponseWriter) { w.Header().Set("Clear-Site-Data", `"cache"`) }

// EndSession signs the browser of a request out: whatever ends a session does it so. end
// ends one on the server, and an error says that one may still be good there.
//
// The cookie is cleared first and unconditionally. It is the half that cannot
// fail, it strictly reduces exposure, and doing it up front means no later
// branch can skip it.
func EndSession(w http.ResponseWriter, r *http.Request, end func(token string) error) error {
	http.SetCookie(w, auth.ClearSessionCookie())
	EmptyBrowser(w)
	err := endFromBefore(w, r, end)
	if token, _ := auth.GetSessionToken(r); token != "" {
		err = errors.Join(err, end(token))
	}
	return err
}

// Logout ends the session, and says so plainly when it cannot.
//
// The delete used to be called bare, with the error dropped. The cookie was
// cleared either way, so a failed logout was pixel-identical to a successful
// one — while the session row survived and RequireAuth went on accepting that
// token for up to 30 days. The operator was shown a security guarantee that had
// not been met, which is the one kind of message worth never getting wrong.
//
// The cookie is cleared first and unconditionally. It is the half that cannot
// fail, it strictly reduces exposure, and doing it up front means no later
// branch can skip it.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if err := EndSession(w, r, h.deleteSession); err != nil {
		// A token is still valid on the server and only the operator can act
		// on that — changing their password revokes every session they have.
		// Telling them costs one query parameter; not telling them costs a live
		// credential nobody knows about.
		log.Printf("logout: session NOT invalidated, it remains valid until it "+
			"expires: %v", err)
		http.Redirect(w, r, h.Root+"/admin/login?logout=incomplete", http.StatusFound)
		return
	}
	http.Redirect(w, r, h.Root+"/admin/login", http.StatusFound)
}
