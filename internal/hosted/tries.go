package hosted

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/google/uuid"
)

const (
	// Wrong passwords before a wait: from one place, as on an install, and for one email
	// from anywhere, which is more, so that whoever mistypes elsewhere shuts nobody out.
	wrongFromPlace = 5
	wrongForEmail  = 20
	lockout        = 15 * time.Minute
)

const (
	// Emails that can be asked for one address at once, of each kind, by whoever and from
	// wherever.
	emailsAtOnce = 3
	// emailsFromPlace can be asked by one place at once, and one more after each minute.
	emailsFromPlace = 20
)

// Kinds of email that are asked for, each counted by itself. Whoever asks again for the
// email of a sign-up is counted with the sign-ups.
const (
	signUpEmail = "signup"
	resetEmail  = "reset"
	changeEmail = "change"
)

// moreAfter is when one more email of a kind can be asked for an address. A link to choose a
// password works for twice as long, so that the newest one always has time left.
var moreAfter = map[string]time.Duration{signUpEmail: 4 * time.Hour, resetEmail: resetFor / 2, changeEmail: 4 * time.Hour}

const (
	tooManyAsked = "Too many tries. Try again in a few minutes."
	// What is said of one address is the same whether or not it has an account.
	tooManyEmails = "Too many emails were asked for. The newest one still works."
	tooManyResets = "Too many emails were asked for. If there is an account, the newest one still works."
)

// passCookie is kept by a browser in which somebody signed in, or chose a new password
// through an email: its tries at that one account are counted by themselves, so that nobody
// else's can shut it out.
const passCookie = "formward_pass"

var _ handler.SignInRules = (*Accounts)(nil)

// count is one count that a wrong password is added to.
type count struct {
	in  *ratelimit.LoginGuard
	key string
}

// counted are the counts of the wrong passwords for an email, as this browser tries it.
func (a *Accounts) counted(r *http.Request, typed string) []count {
	email := countedAs(typed)
	if own, ok := a.fromCookie(r, passCookie, 2); ok && own[1] == email {
		return []count{{a.places, "own:" + own[0]}}
	}
	return []count{{a.emails, email}, {a.places, handler.ExtractIP(r)}}
}

// keepOwn gives the browser its own count for the account with this email.
func (a *Accounts) keepOwn(w http.ResponseWriter, email string) {
	a.cookie(w, passCookie, auth.SessionLife, uuid.NewString(), countedAs(email))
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

// Try counts a password before it is compared. It is the same for an email that has no
// account. A right one takes off no more than itself.
func (a *Accounts) Try(r *http.Request, email string) (back func(), ok bool) {
	var taken []func()
	back = func() {
		for _, one := range taken {
			one()
		}
	}
	for _, c := range a.counted(r, email) {
		one, ok := c.in.Try(c.key)
		if !ok {
			back()
			return nil, false
		}
		taken = append(taken, one)
	}
	return back, true
}

// Refused leads whoever signs in, in the browser that signed up with this email, to the page
// to wait on, when nobody is let in: whether or not an account was made, so that the answer
// tells nothing of that.
func (a *Accounts) Refused(r *http.Request, typed string, err error) (refused bool, to string) {
	if !errors.Is(err, access.ErrWrongPassword) && !errors.Is(err, service.ErrNotVerified) {
		return false, ""
	}
	if b, waits := a.waitingIn(r); waits && countedAs(b.email) == countedAs(typed) {
		return true, "/verify"
	}
	return true, ""
}

// SignedIn gives the browser its own count for the account.
func (a *Accounts) SignedIn(w http.ResponseWriter, _ *http.Request, u access.User) {
	a.keepOwn(w, u.Username)
}

// mayAsk takes one email off what may be asked, of a kind, by this place and for this
// address, whether or not one will be sent. refusal is what the page says when there is none
// left, and "" otherwise.
func (a *Accounts) mayAsk(r *http.Request, kind, email string) (refusal string) {
	switch {
	case !a.fromPlace.Allow(handler.ExtractIP(r)):
		return tooManyAsked
	case a.toAddress[kind].Allow(countedAs(email)):
		return ""
	case kind == resetEmail:
		return tooManyResets
	}
	return tooManyEmails
}
