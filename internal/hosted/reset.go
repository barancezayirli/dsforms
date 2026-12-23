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
)

const resetFor = time.Hour

func (a *Accounts) forgotData() handler.ForgotData {
	return handler.ForgotData{AssetVer: a.AssetVer, Root: a.root}
}

func (a *Accounts) forgotPage(w http.ResponseWriter, r *http.Request) {
	a.page(w, "forgot.html", http.StatusOK, a.forgotData())
}

// forgot answers before it looks for the account, and writes nothing until then.
func (a *Accounts) forgot(w http.ResponseWriter, r *http.Request) {
	data := a.forgotData()
	data.Email = r.PostFormValue("email")
	email, err := service.ReadEmail(data.Email)
	if err != nil {
		data.Mistakes = handler.Mistakes{{Field: "email", Text: notAnEmail}}
		a.page(w, "forgot.html", http.StatusOK, data)
		return
	}
	if refusal := a.mayAsk(r, resetEmail, email); refusal != "" {
		data.Error = refusal
		a.page(w, "forgot.html", http.StatusTooManyRequests, data)
		return
	}
	a.Work.Go("email", func() {
		if err := a.emailReset(email); err != nil {
			log.Printf("an email to choose a new password was not sent: %v", err)
		}
	})
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: "Check your email", Icon: "envelope-simple", Title: "Check your email",
		Words: []handler.Piece{{Text: "If there is an account with "}, {Text: email, Strong: true}, {Text: ", a link is on its way. It works for 1 hour."}},
		Link:  a.root + "/admin/login", LinkText: "Back to sign in", Secondary: true})
}

// emailReset sends a link to the account of an email, where there is one.
func (a *Accounts) emailReset(email string) error {
	u, err := a.Store.GetUserByUsername(email)
	if errors.Is(err, service.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	link, err := a.Store.CreateLink(service.Link{UserID: u.ID, For: service.ResetPassword, Email: u.Username, Until: a.Now().Add(resetFor)})
	if err != nil {
		return err
	}
	return a.mail(u.Username, a.newPassword(u.Username, link))
}

func (a *Accounts) showReset(w http.ResponseWriter, secret string, wrong handler.Mistakes) {
	a.page(w, "reset.html", http.StatusOK, handler.ResetData{AssetVer: a.AssetVer, Root: a.root, Secret: secret, Mistakes: wrong})
}

func (a *Accounts) resetPage(w http.ResponseWriter, r *http.Request) {
	if l, ok := a.find(w, r, service.ResetPassword); ok {
		a.showReset(w, l.secret, nil)
	}
}

// usedLink is what is kept of a link to choose a password that somebody sent: whose it is,
// until its hour is over. It is gone after a restart, and the link is then too old.
type usedLink struct {
	userID, email string
	until         time.Time
}

func (a *Accounts) keepUsed(secret string, l service.Link) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.used[access.LinkHash(secret)] = usedLink{l.UserID, l.Email, l.Until}
}

func (a *Accounts) usedBefore(secret string) (usedLink, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u, ok := a.used[access.LinkHash(secret)]
	return u, ok && a.Now().Before(u.until)
}

// usedAgain answers a form of a link that was just used, as "Save password" pressed twice
// sends it. With the password that is the account's now it is done, as the first time was;
// the password is a try like any other.
func (a *Accounts) usedAgain(w http.ResponseWriter, r *http.Request, u usedLink) {
	password := r.PostFormValue("new_password")
	back, ok := a.Try(r, u.email)
	if !ok {
		a.tooOld(w, service.ResetPassword, http.StatusTooManyRequests, handler.TooManyTries)
		return
	}
	// Nothing typed is nothing tried.
	if password == "" {
		back()
		a.tooOld(w, service.ResetPassword, http.StatusOK, "")
		return
	}
	who, err := a.Store.CheckPassword(u.email, password)
	switch {
	case err == nil && who.ID == u.userID:
		back()
		a.keepOwn(w, u.email)
		a.done(w, r, "/reset/done", "")
	case err == nil || errors.Is(err, access.ErrWrongPassword) || errors.Is(err, service.ErrNotVerified):
		a.tooOld(w, service.ResetPassword, http.StatusOK, "")
	default:
		back()
		a.broke(w, err)
	}
}

func (a *Accounts) reset(w http.ResponseWriter, r *http.Request) {
	secret := chi.URLParam(r, "secret")
	if u, used := a.usedBefore(secret); used {
		if _, err := a.Store.LookAtLink(secret, service.ResetPassword); errors.Is(err, service.ErrNotFound) {
			a.usedAgain(w, r, u)
			return
		}
	}
	l, ok := a.find(w, r, service.ResetPassword)
	if !ok {
		return
	}
	password := r.PostFormValue("new_password")
	var wrong handler.Mistakes
	if problem := handler.PasswordProblem(password); problem != "" {
		wrong = append(wrong, handler.Mistake{Field: "new_password", Text: problem})
	}
	if password != r.PostFormValue("confirm_password") {
		wrong = append(wrong, handler.Mistake{Field: "confirm_password", Text: "The two passwords are not the same."})
	}
	if len(wrong) > 0 {
		a.showReset(w, l.secret, wrong)
		return
	}
	a.keepUsed(l.secret, l.Link) // before the write, for whoever sends the same at once
	u, err := a.Store.SetPasswordByLink(l.secret, password)
	switch {
	case errors.Is(err, service.ErrNotFound):
		used, _ := a.usedBefore(l.secret)
		a.usedAgain(w, r, used)
	case err != nil:
		a.broke(w, err)
	default:
		a.keepOwn(w, u.Username)
		a.done(w, r, "/reset/done", "")
	}
}
