package handler

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// AuthStore is what login and logout need from storage.
//
// No way to read or write a user record beyond checking a password. An auth
// handler holding CreateUser is how a login page grows a registration path
// nobody asked for.
type AuthStore interface {
	CheckPassword(username, password string) (store.User, error)
	CreateSession(u store.User, expiry time.Duration) (string, error)
	DeleteSession(token string) error
}

// AuthHandler handles login and logout.
type AuthHandler struct {
	Base
	Store      AuthStore
	LoginGuard *ratelimit.LoginGuard
}

// LoginData holds data passed to the login template.
//
// AssetVer is carried here too: login.html does not extend base.html, but it
// links the same content-hashed stylesheet, and an unversioned URL would be
// cached for a year and go stale on the next upgrade.
type LoginData struct {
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
	// Username is the name still typed in.
	Username string
	AssetVer string
	Version  string
	Host     string
	// Next is where to go after signing in, already checked to be a path on
	// this server. Empty means the default landing page.
	Next string
}

// loginNext returns raw if it is a path on this server and "" otherwise.
//
// next exists so the OAuth authorize endpoint can send a signed-out operator
// through login and get them back. Everything else about it is an open
// redirect, so the check is urlsafe.RelativePath — the guard that already
// survived the known bypasses on _redirect — rather than a second one.
func loginNext(raw string) string {
	if raw == "" || !urlsafe.RelativePath(raw) {
		return ""
	}
	return raw
}

// LoginPage renders the login form.
//
// It reads ?error=1 and ?logout=incomplete from the query string. Both are
// signals from a redirect rather than state, which is why they are parameters
// and not a flash: the login page is reached while logged out, and the flash
// cookie is read by the shell that this page deliberately does not render.
func (h *AuthHandler) LoginPage(w http.ResponseWriter, r *http.Request) {
	data := h.loginData(r)
	data.LoginError = r.URL.Query().Get("error") == "1"
	data.LogoutIncomplete = r.URL.Query().Get("logout") == "incomplete"
	data.Next = loginNext(r.URL.Query().Get("next"))
	h.show(w, "login.html", http.StatusOK, data)
}

// loginData is what the sign-in page shows in every state.
func (h *AuthHandler) loginData(r *http.Request) LoginData {
	return LoginData{AssetVer: h.AssetVer, Version: h.Version, Host: r.Host}
}

// LoginSubmit processes a login form submission.
// Flow:
//  1. Extract IP via ExtractIP(r)
//  2. If LoginGuard.IsLocked(ip) → 429
//  3. Parse form: username, password
//  4. Call store.CheckPassword(username, password)
//  5. On failure: guard.RecordFailure(ip), redirect to /admin/login?error=1
//  6. On success: guard.RecordSuccess(ip), create session cookie, redirect to
//     next if it is a local path, else /admin/forms
func (h *AuthHandler) LoginSubmit(w http.ResponseWriter, r *http.Request) {
	ip := ExtractIP(r)
	next := loginNext(r.FormValue("next"))
	// A failed attempt keeps next, so a mistyped password does not lose the
	// authorization the operator was in the middle of.
	failed := "/admin/login?error=1"
	if next != "" {
		failed += "&next=" + url.QueryEscape(next)
	}

	if h.LoginGuard.IsLocked(ip) {
		data := h.loginData(r)
		data.Locked, data.Next = true, next
		h.show(w, "login.html", http.StatusTooManyRequests, data)
		return
	}

	username := r.FormValue("username")
	password := r.FormValue("password")

	user, err := h.Store.CheckPassword(username, password)
	if err != nil {
		h.LoginGuard.RecordFailure(ip)
		http.Redirect(w, r, failed, http.StatusFound)
		return
	}

	h.LoginGuard.RecordSuccess(ip)
	token, err := h.Store.CreateSession(user, 30*24*time.Hour)
	if err != nil {
		log.Printf("login: failed to create session: %v", err)
		http.Redirect(w, r, failed, http.StatusFound)
		return
	}
	cookie := auth.CreateSessionCookie(token, h.BaseURL)
	http.SetCookie(w, cookie)
	// The new session stands whether or not the old one could be ended.
	if err := h.endFromBefore(w, r); err != nil {
		log.Printf("login: the session from before the new name was not ended: %v", err)
	}
	if next == "" {
		next = "/admin/forms"
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// endFromBefore expires the cookies a browser still has from before the new
// name, and ends the session in one of them, which nothing else would.
func (h *AuthHandler) endFromBefore(w http.ResponseWriter, r *http.Request) error {
	var err error
	for _, name := range []string{auth.OldCookieName, flash.OldCookieName} {
		c, missing := r.Cookie(name)
		if missing != nil {
			continue
		}
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1})
		if name == auth.OldCookieName && c.Value != "" {
			err = h.Store.DeleteSession(c.Value)
		}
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
	http.SetCookie(w, auth.ClearSessionCookie())

	err := h.endFromBefore(w, r)
	if token, _ := auth.GetSessionToken(r); token != "" {
		err = errors.Join(err, h.Store.DeleteSession(token))
	}
	if err != nil {
		// A token is still valid on the server and only the operator can act
		// on that — changing their password revokes every session they have.
		// Telling them costs one query parameter; not telling them costs a live
		// credential nobody knows about.
		log.Printf("logout: session NOT invalidated, it remains valid until it "+
			"expires: %v", err)
		http.Redirect(w, r, "/admin/login?logout=incomplete", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/admin/login", http.StatusFound)
}
