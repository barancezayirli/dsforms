package hosted

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/service"
)

// ChangeEmail takes the other email that was typed on the page of the account, which page
// shows. The one there is counts until the link sent to the new one is used.
func (a *Accounts) ChangeEmail(page *handler.UsersHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, _ := auth.UserFromContext(r.Context())
		typed, password := r.PostFormValue("email"), r.PostFormValue("email_password")
		refuse := func(status int, s handler.AccountState) {
			s.Email = typed
			page.ShowAccount(w, r, status, s)
		}
		notDone := func(err error) {
			log.Printf("email of user %s not changed: %v", me.ID, err)
			refuse(http.StatusInternalServerError, handler.AccountState{Error: "Something went wrong and your email was not changed. Try again."})
		}
		var wrong handler.Mistakes
		email, notRead := service.ReadEmail(typed)
		if notRead != nil {
			wrong = append(wrong, handler.Mistake{Field: "email", Text: notAnEmail})
		}
		_, _, err := a.proves(r, me, password)
		switch {
		case errors.Is(err, handler.ErrTooOften):
			refuse(http.StatusTooManyRequests, handler.AccountState{Error: handler.TooManyTries})
			return
		case errors.Is(err, access.ErrWrongPassword):
			wrong = append(wrong, handler.Mistake{Field: "email_password", Text: handler.NotCurrentPassword})
		case err != nil:
			notDone(err)
			return
		}
		if len(wrong) > 0 {
			refuse(http.StatusOK, handler.AccountState{Wrong: wrong})
			return
		}
		if refusal := a.mayAsk(r, changeEmail, email); refusal != "" {
			refuse(http.StatusTooManyRequests, handler.AccountState{Error: refusal})
			return
		}
		key := changeKey(me.ID)
		done := a.sendKept(key, email, a.Now().Add(verifyFor), func() error {
			err := a.emailChange(me.ID, email)
			if err != nil {
				log.Printf("user %s was not sent a link to their new email: %v", me.ID, err)
			}
			return err
		})
		kind, said := "success", fmt.Sprintf("We are sending a link to %s.", email)
		if a.await(r, done) {
			said = fmt.Sprintf("Open the link we sent to %s to finish.", email)
			// Told now, so the account's next page has nothing left to tell.
			if to, failed := a.couldNotSend(key, true); failed {
				kind, said = "error", unsentWords(to)
			}
		}
		flash.Set(w, a.SecretKey, page.Root, kind, said)
		http.Redirect(w, r, page.Root+"/admin/account", http.StatusFound)
	}
}

// proves says whether typed is the password of whoever is signed in, as a weighty deed asks for it, with
// the tries counted with those of signing in: nil, access.ErrWrongPassword, handler.ErrTooOften, or why
// it could not be asked; who is the account as the password was found. A wrong one stays counted, unless nothing was typed; back takes that back too.
func (a *Accounts) proves(r *http.Request, me access.User, typed string) (who access.User, back func(), err error) {
	taken, ok := a.Try(r, me.Username)
	if !ok {
		return who, func() {}, handler.ErrTooOften
	}
	back = sync.OnceFunc(taken)
	who, err = a.Store.CheckPassword(me.Username, typed)
	// The session names the person, and the name alone may be another's by now.
	if err == nil && who.ID != me.ID {
		err = access.ErrWrongPassword
	}
	// Nothing typed is nothing tried.
	if typed == "" || !errors.Is(err, access.ErrWrongPassword) {
		back()
	}
	return who, back, err
}

// Proves is proves for whoever takes no try back.
func (a *Accounts) Proves(r *http.Request, me access.User, typed string) error {
	if typed == "" { // nothing to compare, so no count is asked either
		return access.ErrWrongPassword
	}
	_, _, err := a.proves(r, me, typed)
	return err
}

// TellOfAgent tells the owner of the service that an agent was let in, without holding up its answer.
// client is the agent's id, name what its app calls itself and may the labels of what it may do.
func (a *Accounts) TellOfAgent(owner access.User, client, name string, may []string) {
	a.Work.Go("", func() {
		if err := a.mail(owner.Username, a.agentLetter(name, may), "user "+owner.ID, "about the agent "+client); err != nil {
			log.Printf("%v", err)
		}
	})
}

func changeKey(userID string) string { return "\x00change\x00" + userID } // no organization has an empty id

func unsentWords(to string) string { return "The email to " + to + couldNotBeSent }

// AccountPage is the page of the account, which says once that a link to another email could
// not be sent, where that was known only after the page that asked for it.
func (a *Accounts) AccountPage(page *handler.UsersHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, _ := auth.UserFromContext(r.Context())
		if to, failed := a.couldNotSend(changeKey(me.ID), true); failed {
			page.ShowAccount(w, r, http.StatusOK, handler.AccountState{Error: unsentWords(to)})
			return
		}
		page.AccountPage(w, r)
	}
}

// emailChange sends the link to the new address. Where a verified account has that one, its
// owner is told instead: either way an email goes out, and can fail alike.
func (a *Accounts) emailChange(userID, email string) error {
	link, err := a.Store.CreateLink(service.Link{UserID: userID, For: service.ChangeEmail, Email: email, Until: a.Now().Add(verifyFor)})
	if errors.Is(err, service.ErrEmailTaken) {
		u, err := a.Store.GetUserByUsername(email)
		if err != nil {
			return err
		}
		return a.mail(u.Username, a.accountAlready(u.Username), "user "+u.ID)
	}
	if err != nil {
		return err
	}
	return a.mail(email, a.newAddress(email, link), "user "+userID)
}
