package hosted

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/google/uuid"
)

const (
	// VerifyHours is how long the link that confirms an address works.
	VerifyHours = 24
	verifyFor   = VerifyHours * time.Hour
	// A browser can ask for the email again this long after it last did.
	againAfter = time.Minute
	// The page to wait on waits this long to say what became of the email.
	waitFor = 5 * time.Second
	// waitCookie is kept by a browser that waits for a link: its token, the account it
	// signed up, and the email.
	waitCookie = "formward_signup"
)

// signUp is what is known of a browser that waits, beside its cookie. It is gone after a
// restart, and the page then says that the email is on its way.
type signUp struct {
	until    time.Time
	again    time.Time // when it was last asked for again
	failed   bool      // the last email could not be sent
	justSent bool      // to be said once
	// sending is closed once it is known what became of the last email.
	sending <-chan struct{}
}

// waiting is a browser that waits, as its cookie says.
type waiting struct{ token, userID, email string }

func (a *Accounts) waitingIn(r *http.Request) (waiting, bool) {
	f, ok := a.fromCookie(r, waitCookie, 3)
	if !ok {
		return waiting{}, false
	}
	return waiting{f[0], f[1], f[2]}, true
}

// waits has the browser wait for a link, and gives the token it is known by. userID is the
// account it signed up; where it signed up none, a made up id stands for it, which looks
// the same.
func (a *Accounts) waits(w http.ResponseWriter, userID, email string) (token string) {
	token = uuid.NewString()
	a.keep(w, waiting{token, userID, email})
	return token
}

func (a *Accounts) keep(w http.ResponseWriter, b waiting) {
	a.cookie(w, waitCookie, verifyFor, b.token, b.userID, b.email)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.signUps[b.token] == nil {
		a.signUps[b.token] = &signUp{}
	}
	a.signUps[b.token].until = a.Now().Add(verifyFor)
}

// about changes what is known of a browser that waits.
func (a *Accounts) about(token string, change func(*signUp)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.signUps[token]; s != nil {
		change(s)
	}
}

func (a *Accounts) signUpData() handler.SignUpData {
	return handler.SignUpData{AssetVer: a.AssetVer, Root: a.root, Terms: []handler.Piece{
		{Text: "I accept the "}, {Text: "terms", Href: "/terms"}}, Privacy: []handler.Piece{
		{Text: "See what we keep about you in our "}, {Text: "privacy policy", Href: "/privacy"}, {Text: "."}}}
}

// signUpAgain is where the button of a link that is too old leads a browser that waits for
// nothing: the form, with what to do there.
const signUpAgain = "/signup?again=1"

func (a *Accounts) signUpPage(w http.ResponseWriter, r *http.Request) {
	if a.closed(w, r) || a.chooses(w, r) {
		return
	}
	data := a.signUpData()
	data.Again = r.URL.Query().Has("again")
	a.page(w, "signup.html", http.StatusOK, data)
}

const notAnEmail = "This is not an email address."

const acceptTheTerms = "Accept the terms to go on."

// accountMistakes is what is wrong with the password and the tick of one who asks for an account.
func accountMistakes(password string, ticked bool) (wrong handler.Mistakes) {
	if problem := handler.PasswordProblem(password); problem != "" {
		wrong = append(wrong, handler.Mistake{Field: "password", Text: problem})
	}
	if !ticked {
		wrong = append(wrong, handler.Mistake{Field: "terms", Text: acceptTheTerms})
	}
	return wrong
}

// couldNotBeSent follows the address of an email that did not go out.
const couldNotBeSent = " could not be sent. Try again in a moment."

func (a *Accounts) createAccount(w http.ResponseWriter, r *http.Request) {
	if a.closed(w, r) {
		return
	}
	typed, password := r.PostFormValue("email"), r.PostFormValue("password")
	data := a.signUpData()
	data.Again = r.PostFormValue("again") != ""
	data.Email, data.Ticked = typed, r.PostFormValue("terms") != ""

	email, err := service.ReadEmail(typed)
	if err != nil {
		data.Mistakes = append(data.Mistakes, handler.Mistake{Field: "email", Text: notAnEmail})
	}
	data.Mistakes = append(data.Mistakes, accountMistakes(password, data.Ticked)...)
	if len(data.Mistakes) > 0 {
		a.page(w, "signup.html", http.StatusOK, data)
		return
	}
	if refusal := a.mayAsk(r, signUpEmail, email); refusal != "" {
		data.Error = refusal
		a.page(w, "signup.html", http.StatusTooManyRequests, data)
		return
	}

	u, link, err := a.Store.SignUp(email, password, a.Terms, a.Now().Add(verifyFor))
	taken := errors.Is(err, service.ErrEmailTaken)
	switch {
	case taken:
		u = access.User{ID: uuid.NewString(), Username: email}
	case err != nil:
		a.broke(w, err)
		return
	}
	if !taken {
		for _, one := range a.visitCounted(r) {
			// The account is there all the same; of it nothing is told.
			if err := a.Store.KeepCounted(u.ID, one); err != nil {
				log.Printf("user %s: %v", u.ID, err)
			}
		}
	}
	token := a.waits(w, u.ID, email)
	a.send(token, func() error {
		if taken {
			// To the address as it was kept, not as it was typed.
			return a.emailAgain(email)
		}
		return a.mail(email, a.verifyEmail(link), "user "+u.ID)
	})
	http.Redirect(w, r, "/verify", http.StatusFound)
}

// send sends an email after the answer, and keeps for the page of the browser that waits
// whether it went out.
func (a *Accounts) send(token string, email func() error) {
	done := make(chan struct{})
	a.about(token, func(s *signUp) { s.sending = done })
	a.Work.Go("email", func() {
		defer close(done)
		if err := email(); err != nil {
			log.Printf("an email of an account was not sent: %v", err)
			a.about(token, func(s *signUp) { s.failed, s.justSent, s.again = true, false, time.Time{} })
		}
	})
}

func (a *Accounts) waitingPage(w http.ResponseWriter, r *http.Request) {
	b, ok := a.waitingIn(r)
	if !ok {
		http.Redirect(w, r, "/signup", http.StatusFound)
		return
	}
	a.awaitEmail(r, b.token)
	a.showWaiting(w, r, http.StatusOK, b, "")
}

// awaitEmail waits a while for what becomes of the last email, so that the page says it
// without being opened again: it has no script and doesn't reload itself.
func (a *Accounts) awaitEmail(r *http.Request, token string) {
	var done <-chan struct{}
	a.about(token, func(s *signUp) { done = s.sending })
	if done != nil {
		a.await(r, done)
	}
}

// await waits a while for what is being done, and says whether it is over.
func (a *Accounts) await(r *http.Request, done <-chan struct{}) bool {
	// The time of the request, not a.Now: this is how long a browser is kept.
	timer := time.NewTimer(waitFor)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
	case <-a.Work.Stopping():
	case <-r.Context().Done():
	}
	return false
}

// onItsWay says whether it isn't known yet what became of the last email.
func (s signUp) onItsWay() bool {
	if s.sending == nil {
		return false
	}
	select {
	case <-s.sending:
		return false
	default:
		return true
	}
}

func (a *Accounts) showWaiting(w http.ResponseWriter, r *http.Request, status int, b waiting, problem string) {
	var s signUp
	a.about(b.token, func(kept *signUp) {
		s = *kept
		kept.justSent = false
	})
	address := handler.Piece{Text: b.email, Strong: true}
	d := handler.StateData{Root: a.root, Tab: "Check your email", Icon: "envelope-simple", Title: "Check your email", Error: problem,
		Do: "again", To: b.email, Button: "Send it again", Secondary: true,
		Foot: "Wrong address?", FootLink: "/signup", FootLinkText: "Start again"}
	if _, chose := a.chosen(r); chose {
		d.FootLink = "/signup?" + startOver
	}
	if s.failed {
		d.Tab, d.Title = "Email not sent", "The email was not sent"
		d.Words = []handler.Piece{{Text: "The email to "}, address, {Text: couldNotBeSent}}
		a.state(w, status, d)
		return
	}
	sent := "We sent a link to "
	if s.onItsWay() {
		sent = "We are sending a link to "
	}
	d.Words = []handler.Piece{{Text: sent}, address, {Text: ". Open it to start. It works for 24 hours."}}
	cooling := !s.again.IsZero() && a.Now().Before(s.again.Add(againAfter))
	if s.justSent {
		d.Notice = "Sent again. It can take a minute."
	}
	if s.justSent || cooling {
		d.Words = append(d.Words, handler.Piece{Text: " Look in spam too."})
	}
	if cooling {
		d.Button, d.Disabled = "Send it again in 1 minute", true
	}
	a.state(w, status, d)
}

// anotherSignUp is said to a page whose sign-up is not the one this browser waits for.
const anotherSignUp = "Another sign-up was started in this browser meanwhile. Nothing was sent."

// sendAgain sends what a sign-up with this email is answered with by now.
func (a *Accounts) sendAgain(w http.ResponseWriter, r *http.Request) {
	b, ok := a.waitingIn(r)
	if !ok {
		http.Redirect(w, r, signUpAgain, http.StatusFound)
		return
	}
	// The page names an address: the cookie can be that of another sign-up by now.
	if named := r.PostFormValue("email"); named != "" && named != b.email {
		a.showWaiting(w, r, http.StatusOK, b, anotherSignUp)
		return
	}
	var cooling bool
	a.about(b.token, func(s *signUp) {
		cooling = !s.failed && !s.again.IsZero() && a.Now().Before(s.again.Add(againAfter))
	})
	if cooling {
		http.Redirect(w, r, "/verify", http.StatusFound)
		return
	}
	if refusal := a.mayAsk(r, signUpEmail, b.email); refusal != "" {
		a.showWaiting(w, r, http.StatusTooManyRequests, b, refusal)
		return
	}
	// Renewed only when an email goes out, so that it never outlasts the link in it.
	a.keep(w, b)
	a.about(b.token, func(s *signUp) { s.again, s.justSent, s.failed = a.Now(), true, false })
	a.send(b.token, func() error { return a.emailAgain(b.email) })
	http.Redirect(w, r, "/verify", http.StatusFound)
}

func (a *Accounts) emailAgain(email string) error {
	u, err := a.Store.GetUserByUsername(email)
	if err != nil {
		return err
	}
	waits, err := a.Store.Waits(u.ID)
	if err != nil {
		return err
	}
	if !waits {
		return a.mail(u.Username, a.accountAlready(u.Username), "user "+u.ID)
	}
	link, err := a.Store.CreateLink(service.Link{UserID: u.ID, For: service.VerifyEmail, Email: u.Username, Until: a.Now().Add(verifyFor)})
	if err != nil {
		return err
	}
	return a.mail(u.Username, a.verifyEmail(link), "user "+u.ID)
}
