package hosted

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/service"
)

const (
	// Wrong passwords before a wait: from one place, as on an install, and for one email
	// from anywhere, which is more, so that whoever mistypes elsewhere shuts nobody out.
	wrongFromPlace = 5
	wrongForEmail  = 20
	lockout        = 15 * time.Minute
	// Emails that can be asked at once for one address, and by one place. One more can be
	// asked for after each minute.
	emailsToAddress = 5
	emailsFromPlace = 20
)

const tooManyAsked = "Too many tries. Try again in a few minutes."

// passCookie is kept by the browser that chose a new password through an email: its tries at
// that one account are counted by themselves, so that nobody else's can shut it out.
const passCookie, passFor = "formward_pass", time.Hour

var _ handler.SignInRules = (*Accounts)(nil)

// count is one count that a wrong password is added to.
type count struct {
	in  *ratelimit.LoginGuard
	key string
}

// counted are the counts of the wrong passwords for an email, as this browser tries it.
func (a *Accounts) counted(r *http.Request, typed string) []count {
	email := countedAs(typed)
	if pass, ok := a.fromCookie(r, passCookie, 2); ok && pass[1] == email {
		return []count{{a.places, "pass:" + pass[0]}}
	}
	return []count{{a.emails, email}, {a.places, handler.ExtractIP(r)}}
}

// countedAs is one spelling of everything that names one account.
func countedAs(typed string) string {
	email, err := service.ReadEmail(typed)
	if err != nil {
		email = strings.TrimSpace(typed)
	}
	const longest = 320 // no address is longer
	return strings.ToLower(email[:min(len(email), longest)])
}

// Locked says whether the tries for this email, or from this place, are used up. It is the
// same for an email that has no account.
func (a *Accounts) Locked(r *http.Request, email string) bool {
	for _, c := range a.counted(r, email) {
		if c.in.IsLocked(c.key) {
			return true
		}
	}
	return false
}

// Wrong counts a wrong password. A right one takes nothing off.
func (a *Accounts) Wrong(r *http.Request, email string) {
	for _, c := range a.counted(r, email) {
		c.in.RecordFailure(c.key)
	}
}

// Answer leads whoever signs in to an account that waits, with its password, to the page to
// wait on.
func (a *Accounts) Answer(w http.ResponseWriter, r *http.Request, u access.User, err error) bool {
	if !errors.Is(err, service.ErrNotVerified) {
		return false
	}
	a.waits(w, u.ID, u.Username)
	http.Redirect(w, r, "/verify", http.StatusFound)
	return true
}

// mayAsk takes one email off what may be asked, of a kind, by this place and for this
// address, whether or not one will be sent.
func (a *Accounts) mayAsk(r *http.Request, kind, email string) bool {
	return a.fromPlace.Allow(handler.ExtractIP(r)) && a.toAddress.Allow(kind+":"+strings.ToLower(email))
}
