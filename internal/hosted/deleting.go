package hosted

// Somebody deletes their account: the question, the password, and the way out (PAY-R22).
// What goes with the account is internal/service's to say.

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

const accountDeletedPath = "/account/deleted"

// ShowQuestion shows the question on the page it was asked from: that of the account, or a
// bare one for whoever is in no organization.
type ShowQuestion func(w http.ResponseWriter, r *http.Request, status int, q handler.DeleteQuestion)

// BareQuestion shows it outside of any organization.
func (a *Accounts) BareQuestion(w http.ResponseWriter, _ *http.Request, status int, q handler.DeleteQuestion) {
	q.Root, q.Bare = a.root, true
	a.state(w, status, handler.StateData{Root: a.root, Tab: "Delete your account", Delete: &q})
}

// AskDelete asks whether the account is to be deleted.
func (a *Accounts) AskDelete(show ShowQuestion) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, _ := auth.UserFromContext(r.Context())
		q, err := a.question(me.ID)
		if err != nil {
			a.broke(w, err)
			return
		}
		a.sayWhatStops(r.Context(), me.ID, &q)
		show(w, r, http.StatusOK, q)
	}
}

// askedFor is how long the question waits for the databases of the organizations, together.
const askedFor = 5 * time.Second

// sayWhatStops adds to the question, for each organization, which forms will notify nobody,
// in the words that leaving it has. An organization that can't be asked just now is left out.
func (a *Accounts) sayWhatStops(ctx context.Context, userID string, q *handler.DeleteQuestion) {
	if len(q.Owned) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, askedFor)
	defer cancel()
	all, err := a.Store.MembershipsOf(userID)
	if err != nil {
		log.Printf("delete an account: %v", err)
		return
	}
	var stops string
	for _, one := range all {
		emails, err := a.Store.AddressesOf(one.Organization, userID)
		if err == nil {
			err = a.Open(ctx, one.Organization, func(o *orgs.Org) error {
				names, err := formsTelling(o.Store, emails)
				stops += willStop("Your", names)
				return err
			})
		}
		if err != nil {
			log.Printf("delete an account: the forms of organization %s: %s", one.Organization, withoutPaths(err))
		}
	}
	if stops != "" { // before the last piece: what can't be undone is said last
		q.Says = slices.Insert(q.Says, len(q.Says)-1, handler.Piece{Text: stops})
	}
}

// question is what is asked of this person: what they leave, or what keeps them.
func (a *Accounts) question(userID string) (q handler.DeleteQuestion, err error) {
	alone, err := a.Store.OnlyOwnerOf(userID)
	if err != nil {
		return q, err
	}
	for _, one := range alone {
		root, _ := urlsafe.Root(one.ID)
		owned := handler.OwnedAlone{Name: one.Name, Delete: root + "/admin/organization/delete"}
		// Of a suspended one the page of its members is closed.
		is, err := a.Store.Suspended(one.ID)
		if err != nil {
			return q, err
		}
		if is.At.IsZero() {
			owned.Members = root + "/admin/members"
		}
		q.Owned = append(q.Owned, owned)
	}
	if len(alone) > 0 {
		return q, nil
	}
	all, err := a.Store.MembershipsOf(userID)
	if err != nil {
		return q, err
	}
	names := make([]string, 0, len(all))
	for _, one := range all {
		organization, err := a.Store.Organization(one.Organization)
		if err != nil {
			return q, err
		}
		names = append(names, organization.Name)
	}
	q.Says = leavingAll(names)
	return q, nil
}

// leavingAll names what is left, as a sentence has it: "A, B and C".
func leavingAll(names []string) (says []handler.Piece) {
	const end = "This can't be undone."
	if len(names) == 0 {
		return []handler.Piece{{Text: end}}
	}
	says = []handler.Piece{{Text: "You leave "}}
	for i, name := range names {
		switch {
		case i == 0:
		case i == len(names)-1:
			says = append(says, handler.Piece{Text: " and "})
		default:
			says = append(says, handler.Piece{Text: ", "})
		}
		says = append(says, handler.Piece{Text: name, Strong: true})
	}
	return append(says, handler.Piece{Text: ", and your access tokens stop working."}, handler.Piece{Text: " " + end})
}

// Delete takes the password and deletes the account of whoever is signed in, whatever else the
// form names. An only owner is refused before the password is looked at, so that nobody tries
// one here.
func (a *Accounts) Delete(show ShowQuestion) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, _ := auth.UserFromContext(r.Context())
		password := r.PostFormValue("password")
		q, err := a.question(me.ID)
		if err != nil {
			a.broke(w, err)
			return
		}
		if len(q.Owned) > 0 {
			show(w, r, http.StatusOK, q)
			return
		}
		again := func(status int) {
			a.sayWhatStops(r.Context(), me.ID, &q)
			show(w, r, status, q)
		}
		notCurrent := func() {
			q.Wrong = handler.Mistakes{{Field: "password", Text: handler.NotCurrentPassword}}
			again(http.StatusOK)
		}
		// Counted with those of signing in.
		back, ok := a.Try(r, me.Username)
		if !ok {
			q.Error = handler.TooManyTries
			again(http.StatusTooManyRequests)
			return
		}
		who, err := a.Store.CheckPassword(me.Username, password)
		// The session names the person, and the name alone may be another's by now.
		if err == nil && who.ID != me.ID {
			err = access.ErrWrongPassword
		}
		if errors.Is(err, access.ErrWrongPassword) {
			// An account that went a moment ago, by the same button, has no password any more.
			_, gone := a.Store.GetUserByID(me.ID)
			switch {
			case errors.Is(gone, service.ErrNotFound):
				back()
				a.deleted(w, r)
			case gone != nil:
				back()
				a.broke(w, gone)
			default:
				// Nothing typed is nothing tried.
				if password == "" {
					back()
				}
				notCurrent()
			}
			return
		}
		back()
		if err != nil {
			a.broke(w, err)
			return
		}
		// Read before they are out, to take their address off the forms afterwards. One joined
		// since is seen to at night.
		all, err := a.Store.MembershipsOf(me.ID)
		if err != nil {
			a.broke(w, err)
			return
		}
		switch err := a.Store.DeleteAccount(who); {
		case errors.Is(err, service.ErrNotFound):
		case errors.Is(err, access.ErrWrongPassword):
			notCurrent()
			return
		case errors.Is(err, service.ErrLastOwner): // they became the only one a moment ago
			if q, err = a.question(me.ID); err != nil {
				a.broke(w, err)
				return
			}
			show(w, r, http.StatusOK, q)
			return
		case err != nil:
			a.broke(w, err)
			return
		default:
			left := make([]string, len(all))
			for i, one := range all {
				left[i] = one.Organization
			}
			a.Left(left)
		}
		a.deleted(w, r)
	}
}

// deleted signs the browser out, which keeps nothing of the account, and says that it is gone.
func (a *Accounts) deleted(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, auth.ClearSessionCookie())
	http.SetCookie(w, &http.Cookie{Name: passCookie, Path: "/", MaxAge: -1})
	handler.EmptyBrowser(w)
	a.done(w, r, accountDeletedPath, "")
}

func (a *Accounts) accountDeletedPage(w http.ResponseWriter, r *http.Request) {
	a.after(w, r, func(string) handler.StateData {
		return handler.StateData{Root: a.root, Tab: "Account deleted", Icon: "check-circle", Title: "Your account is deleted",
			Words: []handler.Piece{{Text: "You are signed out everywhere."}},
			Link:  a.root + "/admin/login", LinkText: "Sign in"}
	})
}
