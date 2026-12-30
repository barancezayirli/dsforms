package hosted

// The question of an app whether it may in, kept in the browser while whoever it was asked
// makes their way to an organization: by signing up and the link in the email, by an invite,
// by naming one. Then they are led back to it.

import (
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

const (
	questionCookie = "formward_question"
	// QuestionHours is how long a browser keeps where it was when an app asked, and questionFor
	// the same as a time.
	QuestionHours = 24
	questionFor   = QuestionHours * time.Hour
	// questionKept is the longest address of a question that is kept: a cookie holds little.
	questionKept = 2500
)

// KeepQuestion notes where an app asked. Anything that is not the address of its question,
// or too long for a cookie, is left out.
func (a *Accounts) KeepQuestion(w http.ResponseWriter, at string) {
	if len(at) <= questionKept && strings.HasPrefix(at, oauth.PathAuthorize+"?") && urlsafe.RelativePath(at) {
		a.cookie(w, questionCookie, questionFor, at)
	}
}

// ForgetQuestion drops what was kept: the question is before them.
func (a *Accounts) ForgetQuestion(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(questionCookie); err == nil {
		http.SetCookie(w, &http.Cookie{Name: questionCookie, Path: "/", MaxAge: -1})
	}
}

// Onward is where somebody goes who has just come to an organization, or signed in: to the
// question that was kept, where there is one, and else to home.
func (a *Accounts) Onward(w http.ResponseWriter, r *http.Request, home string) string {
	kept, ok := a.fromCookie(r, questionCookie, 1)
	if !ok {
		return home
	}
	a.ForgetQuestion(w, r)
	return kept[0]
}
