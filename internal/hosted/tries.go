package hosted

import (
	"crypto/hmac"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/google/uuid"
)

const (
	// Wrong passwords before a wait: from one place, as on an install, and for one email
	// from anywhere, which is more, so that whoever mistypes elsewhere shuts nobody out.
	wrongFromPlace = handler.SignInTries
	wrongForEmail  = 20
	lockout        = handler.SignInLockout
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

// TooManyTries is what is said to whoever has asked for something too often.
const TooManyTries = "Too many tries. Try again in a few minutes."

const (
	tooManyAsked = TooManyTries
	// What is said of one address is the same whether or not it has an account.
	tooManyEmails = "Too many emails were asked for. The newest one still works."
	tooManyResets = "Too many emails were asked for. If there is an account, the newest one still works."
)

// passCookie is kept by a browser in which somebody signed in, or chose a new password:
// its tries at that one account are counted by themselves, so that nobody else's can shut it
// out. It holds while the account has the password it was given for. It keeps the count's
// name, the account and the mark of its password.
const passCookie = "formward_pass"

// passLife is how long it is kept, and KnownBrowserDays the same in days.
const (
	passLife         = auth.SessionLife
	KnownBrowserDays = int(passLife / (24 * time.Hour))
)

var _ handler.SignInRules = (*Accounts)(nil)

// count is one count that a wrong password is added to.
type count struct {
	in  *ratelimit.LoginGuard
	key string
}

// counted are the counts of the wrong passwords for an email, as this browser tries it.
func (a *Accounts) counted(r *http.Request, typed string) []count {
	if own, ok := a.ownCount(r, typed); ok {
		return []count{{a.places, "own:" + own}}
	}
	return []count{{a.emails, countedAs(typed)}, {a.places, handler.CountedAs(r)}}
}

// ownCount names the count this browser has of its own for the account of an email. Only a
// browser with a cookie has the account looked up, and one that can't be is counted as any
// other, so that the answer says nothing of it.
func (a *Accounts) ownCount(r *http.Request, typed string) (string, bool) {
	own, ok := a.fromCookie(r, passCookie, 3)
	if !ok {
		return "", false
	}
	u, err := a.Store.GetUserByUsername(typed)
	if err != nil {
		if !errors.Is(err, service.ErrNotFound) {
			log.Printf("a browser's own count: %v", err)
		}
		return "", false
	}
	return own[0], a.holds(own, u)
}

// holds says whether what a browser kept is of this account, with the password it has.
func (a *Accounts) holds(own []string, u access.User) bool {
	return own[1] == u.ID && hmac.Equal([]byte(own[2]), []byte(a.mark(u)))
}

// mark tells an account and its password from any other. Nothing of the password can be
// read from it, or compared with it, without the key of the service.
func (a *Accounts) mark(u access.User) string {
	return u.Marked(func(text string) string { return flash.Mark(a.SecretKey, text) })
}

// countedAs is one spelling of everything that names one account.
func countedAs(typed string) string {
	email, err := service.ReadEmail(typed)
	if err != nil {
		email = strings.TrimSpace(typed)
	}
	const longest = 320 // no address is longer
	return sender.Folded(email[:min(len(email), longest)])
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

// SignedIn gives the browser a count of its own for the account. One that has one that
// holds keeps it, so that signing out and in begins none anew.
func (a *Accounts) SignedIn(w http.ResponseWriter, r *http.Request, u access.User) {
	name := uuid.NewString()
	if own, ok := a.fromCookie(r, passCookie, 3); ok && a.holds(own, u) {
		name = own[0]
	}
	a.cookie(w, passCookie, passLife, name, u.ID, a.mark(u))
}

// mayAsk takes one email off what may be asked, of a kind, by this place and for this
// address, whether or not one will be sent. refusal is what the page says when there is none
// left, and "" otherwise.
func (a *Accounts) mayAsk(r *http.Request, kind, email string) (refusal string) {
	switch {
	case !a.fromPlace.Allow(handler.CountedAs(r)):
		return tooManyAsked
	case a.toAddress[kind].Allow(countedAs(email)):
		return ""
	case kind == resetEmail:
		return tooManyResets
	}
	return tooManyEmails
}
