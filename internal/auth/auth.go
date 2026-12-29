package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

const CookieName = "formward_session"

// OldCookieName is what the session cookie was called before the new name. It
// signs nobody in: it is known so that signing in or out can end it.
const OldCookieName = "dsforms_session"

type contextKey string

const userContextKey contextKey = "user"

// SessionStore is the interface the auth package needs from the store.
type SessionStore interface {
	GetSession(token string) (userID string, err error)
	GetUserByID(id string) (access.User, error)
}

// SessionLife is how long a sign-in lasts: the session and its cookie.
const SessionLife = 30 * 24 * time.Hour

// CreateSessionCookie wraps a session token in an HTTP cookie.
func CreateSessionCookie(token, baseURL string) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionLife.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   strings.HasPrefix(baseURL, "https"),
	}
}

// GetSessionToken reads the session token from the request cookie.
func GetSessionToken(r *http.Request) (string, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	return c.Value, true
}

// ClearSessionCookie returns a cookie that instructs the browser to delete the session.
func ClearSessionCookie() *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	}
}

// RequireAuth validates the session token via DB lookup. A session or a person
// that is gone signs the browser out. When the database can't be read, nobody
// knows that, and unchecked answers: nil is TryLater without a page, which
// keeps the cookie and says 503. Signing out has its own answer.
//
// root is what stands before /admin in the pages this guards, and so in the
// address of their sign-in page: empty on a self-hosted install.
func RequireAuth(ss SessionStore, root string, unchecked http.Handler) func(http.Handler) http.Handler {
	if unchecked == nil {
		unchecked = TryLater(nil)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A fragment request gets 401, not a redirect to the login page.
			//
			// fetch follows redirects transparently, and /admin/login answers
			// 200 with a full HTML document — so an expired session made r.ok
			// true and the login page was injected into the reader drawer,
			// where none of the close controls exist. 401 makes the failure a
			// failure, so the client can navigate deliberately.
			unauthorized := func() {
				if r.Header.Get("X-Fragment") != "" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				// A GET carries the page it asked for, so signing in comes back
				// to it — the OAuth consent page depends on this. LoginSubmit
				// follows it only if it is a path on this server.
				login := root + "/admin/login"
				if r.Method == http.MethodGet {
					login += "?next=" + url.QueryEscape(r.URL.RequestURI())
				}
				http.Redirect(w, r, login, http.StatusFound)
			}

			refuse := func(err error) {
				if errors.Is(err, store.ErrNotFound) {
					http.SetCookie(w, ClearSessionCookie())
					unauthorized()
					return
				}
				log.Printf("auth: can't check the sign-in of %s %s: %v", r.Method, RoutedAs(r), err)
				unchecked.ServeHTTP(w, r)
			}

			token, ok := GetSessionToken(r)
			if !ok {
				unauthorized()
				return
			}
			userID, err := ss.GetSession(token)
			if err != nil {
				refuse(err)
				return
			}
			user, err := ss.GetUserByID(userID)
			if err != nil {
				refuse(fmt.Errorf("load user %s: %w", userID, err))
				return
			}
			ctx := context.WithValue(r.Context(), userContextKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RoutedAs is how the log names the address of a request: by the pattern of its route. The
// address itself holds what whoever asked put into it, the secret of a link from an email
// among that.
func RoutedAs(r *http.Request) string {
	if route := chi.RouteContext(r.Context()); route != nil && route.RoutePattern() != "" {
		return route.RoutePattern()
	}
	return "a page"
}

// RetryAfter is how many seconds whoever met a database that can't answer now is told to
// wait, in a Retry-After header.
const RetryAfter = "30"

// triedLater is what somebody is told when the sign-in can't be checked.
const triedLater = "Your sign-in can't be checked right now. Try again in a moment."

// TryLater answers 503 in the form the request reads: a part of a page gets
// plain words, a program JSON, and a browser what page writes, or plain words
// when page is nil.
func TryLater(page func(http.ResponseWriter)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", RetryAfter)
		asksForPage := strings.Contains(r.Header.Get("Accept"), "text/html")
		switch {
		case r.Header.Get("X-Fragment") != "":
			http.Error(w, triedLater, http.StatusServiceUnavailable)
		case !asksForPage:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			if err := json.NewEncoder(w).Encode(map[string]any{"success": false, "error": triedLater}); err != nil {
				log.Printf("auth: answer: %v", err) // the browser has gone
			}
		case page != nil:
			page(w)
		default:
			http.Error(w, triedLater, http.StatusServiceUnavailable)
		}
	})
}

// UserFromContext retrieves the authenticated user from the request context.
func UserFromContext(ctx context.Context) (access.User, bool) {
	u, ok := ctx.Value(userContextKey).(access.User)
	return u, ok
}

// WithUser returns a context with the user stored.
// Exported for the tests of other packages: the program calls it nowhere.
func WithUser(ctx context.Context, u access.User) context.Context {
	return context.WithValue(ctx, userContextKey, u)
}
