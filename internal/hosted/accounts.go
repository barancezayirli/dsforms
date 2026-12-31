// Package hosted is what only the service for many organizations has: the pages that stand
// outside any organization (sign up, verify, choose a new password, confirm another email,
// and what the sign-in and the page of the account have there), and what it does between its
// main database and the database of one organization (its limits). An install runs nothing
// of it.
//
// What a page answers never depends on whether there is an account. What does depend on
// that is done after the answer, in the background.
package hosted

import (
	"context"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
)

// Store is what these pages need of the main database.
type Store interface {
	FreeOneOwned(userID string) (string, error)
	WithEachPlan(organization string) (plan.InForce, []plan.InForce, error)
	SignUp(email, password, terms string, until time.Time, as ...service.Counted) (access.User, string, error)
	Verify(link string) (access.User, error)
	SetPasswordByLink(link, password string) (access.User, error)
	SetEmailByLink(link string) (access.User, string, error)
	CreateLink(l service.Link) (string, error)
	LookAtLink(raw string, what service.LinkFor) (service.Link, error)
	Waits(userID string) (bool, error)
	DropUnverified() error

	GetUserByUsername(email string) (access.User, error)
	GetUserByID(id string) (access.User, error)
	CheckPassword(email, password string) (access.User, error)
	CreateSession(u access.User, expiry time.Duration) (string, error)
	GetSession(token string) (string, error)
	DeleteSession(token string) error

	Organization(id string) (service.Organization, error)
	HasFreeOne(userID string) (bool, error)
	CreateOrganization(name, userID string) (service.Organization, error)
	// FirstPlan is the plan of who is new, without which nobody signs up.
	FirstPlan() (service.Plan, error)
	// LastUsed is where whoever leaves an organization is led.
	LastUsed(userID string, preferred ...service.Role) (string, error)
	// OnSale is what can be chosen now.
	OnSale() ([]service.Plan, []service.Extra, error)

	NoticeAddress(organization, key string) (service.NoticeAddress, error)
	NoticeAddresses(organization string, keys []string) (map[string]service.NoticeAddress, error)
	NewNoticeLink(organization, key string, until time.Time, again bool, take func() (back func(), ok bool)) (service.NoticeLink, error)
	LookAtNoticeLink(secret string) (service.NoticeQuestion, error)
	SayYes(secret string) (organization, email string, err error)
	LookAtNoticeEnd(key string) (service.NoticeEnd, error)
	SayNo(key string) (service.NoticeEnd, error)

	LookAtInvite(secret string) (service.Invite, error)
	InvitesTo(userID string) ([]service.Invite, error)
	Join(secret, userID string) (service.Membership, error)
	JoinInvited(id, userID string) (service.Membership, error)
	JoinAnew(secret, password, terms string, as ...service.Counted) (access.User, service.Membership, error)
	DeclineInvite(id, userID string) error
	MembershipsOf(userID string) ([]service.Membership, error)
	Members(organization string) ([]service.Membership, error)
	Suspended(organization string) (service.Suspension, error)

	OnlyOwnerOf(userID string) ([]service.Organization, error)
	AddressesOf(organization, userID string) ([]string, error)
	DeleteAccount(u access.User) error

	ToldOfTerms(userID, version string) (accepted bool, told time.Time, err error)
	AcceptedTerms(userID string) (service.Terms, error)
	AcceptTerms(userID, version string) error
}

// Mailer sends an email.
type Mailer interface {
	SendLetter(to, subject string, l letter.Letter) error
}

// Options is what the pages are made of.
type Options struct {
	Store     Store
	Mailer    Mailer // nil where there is none: every email then fails
	Work      *underway.Work
	Templates map[string]*template.Template
	AssetVer  string
	SecretKey string
	BaseURL   string // the address every link is made of

	Terms string       // which version of the terms somebody accepts
	Texts []legal.Page // the legal texts of now, the terms first: asked for again once they change, and sent to whoever is new

	// Left takes the address of somebody who deleted their account off the forms of the
	// organizations they were in, behind the answer.
	Left func(organizations []string)
	// Open does something with the database of an organization, waiting for it no longer
	// than ctx.
	Open func(ctx context.Context, organization string, do func(*orgs.Org) error) error

	Contact string                // whom to ask for more than a plan has
	Sells   bool                  // plans can be chosen and paid: Stripe is set up
	Make    func(id string) error // makes the database of a new organization

	Now func() time.Time // the clock of every count, cookie and link; nil is time.Now

	// Counted is what is known of whoever makes an account with a request, for the count of
	// use. nil is nothing.
	Counted func(*http.Request) service.Counted

	// Agents lists the agents that run the service for this person: none but its owner's. nil is none.
	Agents func(userID string) ([]access.OAuthGrant, error)
}

// visitCounted is what is known of whoever makes an account with this request.
func (a *Accounts) visitCounted(r *http.Request) []service.Counted {
	if a.Options.Counted == nil {
		return nil
	}
	return []service.Counted{a.Options.Counted(r)}
}

// Accounts answers the pages.
type Accounts struct {
	Options
	// root is what stands before /admin in the addresses these pages lead to: they are
	// below no organization.
	root string

	// agreed holds, by the id of a person, the version of the terms that they are known to have
	// accepted (terms.go).
	agreed sync.Map

	// emails and places count wrong passwords.
	emails, places *ratelimit.LoginGuard
	// toAddress counts the emails that are asked for one address, of each kind, and
	// fromPlace those that one place asks for.
	toAddress map[string]*ratelimit.Limiter
	fromPlace *ratelimit.Limiter
	// invitesOf counts the invites of one organization, invitesBy those of one person and
	// invitesTo those to one address (people.go).
	invitesOf, invitesBy, invitesTo *ratelimit.Limiter
	// linksOf and linksBy count the links that ask an address for its yes, by organization and
	// by person.
	linksOf, linksBy *ratelimit.Limiter
	// exportsOf and exportsBy count the files of everything, by organization and by person.
	exportsOf, exportsBy *ratelimit.Limiter
	// linksOnTheirWay counts, by the key of an address, the links that this program is sending.
	linksOnTheirWay map[string]int

	mu      sync.Mutex
	signUps map[string]*signUp // by the token of the browser that waits
	used    map[string]done    // what was done once, by its key (pressed.go)
	turns   map[string]*turn   // by the key that is in somebody's turn
	// sent is what became of the last email of each invite, by organization and address, and
	// of each link to another email, by account, until the link in it no longer works.
	sent map[string]*emailSent
}

// notOpen is the page of a service that has no plan yet to give to somebody new. It leads
// whoever is signed in Home, and anybody else to sign in.
func (a *Accounts) notOpen(w http.ResponseWriter, r *http.Request) {
	to, words := a.root+"/admin/login", "Sign in"
	who, err := a.visiting(r)
	if err != nil {
		log.Print(err)
	}
	if who.ID != "" {
		to, words = a.root+"/admin", "Back to Home"
	}
	a.state(w, http.StatusOK, handler.StateData{Root: a.root, Tab: "Not open yet", Icon: "hourglass-medium",
		Title: "Formward isn't open for new accounts yet.", Link: to, LinkText: words})
}

// closed answers where nobody new is taken yet. It is asked at each request, so that the
// first plan opens the service without a restart. Where that can't be read nobody is turned
// away here: the page then answers as it does when nothing can be read.
func (a *Accounts) closed(w http.ResponseWriter, r *http.Request) bool {
	_, err := a.Store.FirstPlan()
	if errors.Is(err, service.ErrNotOpen) {
		a.notOpen(w, r)
		return true
	}
	if err != nil {
		log.Print(err)
	}
	return false
}

// New makes the pages and starts what is done for them in the background.
func New(o Options) *Accounts {
	if o.Now == nil {
		o.Now = time.Now
	}
	a := &Accounts{Options: o,
		emails:          ratelimit.NewLoginGuard(wrongForEmail, lockout, o.Now),
		places:          ratelimit.NewLoginGuard(wrongFromPlace, lockout, o.Now),
		toAddress:       map[string]*ratelimit.Limiter{},
		fromPlace:       ratelimit.NewLimiter(emailsFromPlace, 1, o.Now),
		signUps:         map[string]*signUp{},
		used:            map[string]done{},
		turns:           map[string]*turn{},
		linksOnTheirWay: map[string]int{},
		sent:            map[string]*emailSent{},
	}
	for _, g := range []*ratelimit.LoginGuard{a.emails, a.places} {
		g.StartCleanup(o.Work, 30*time.Minute, 30*time.Minute)
	}
	for kind, every := range moreAfter {
		a.toAddress[kind] = ratelimit.NewSlowLimiter(emailsAtOnce, every, o.Now)
		// Kept until it is full again, so that no count begins anew too soon.
		a.toAddress[kind].StartCleanup(o.Work, 10*time.Minute, emailsAtOnce*every)
	}
	a.fromPlace.StartCleanup(o.Work, 10*time.Minute, time.Hour)
	a.countSent()
	o.Work.Every("sweep", time.Hour, a.sweep)
	return a
}

// sweep drops the accounts that were never verified, and what was kept of browsers that
// waited and of what was done once.
func (a *Accounts) sweep() {
	if err := a.Store.DropUnverified(); err != nil {
		log.Printf("sweep: %v", err)
	}
	now := a.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	for token, s := range a.signUps {
		if now.After(s.until) {
			delete(a.signUps, token)
		}
	}
	for key, one := range a.sent {
		if now.After(one.until) {
			delete(a.sent, key)
		}
	}
	for key, d := range a.used {
		if now.After(d.until) {
			delete(a.used, key)
		}
	}
}

// signedInToNothing is why no page here asks anything of a role: it is for somebody who is
// not signed in yet, and about their own account.
const signedInToNothing = "one's own account, before signing in"

// Routes registers the pages. readable refuses a form that can't be read.
func (a *Accounts) Routes(r chi.Router, readable func(http.Handler) http.Handler) {
	r.Group(func(r chi.Router) {
		r.Use(readable)
		open := handler.Open(r, signedInToNothing)
		open.Get("/signup", a.signUpPage)
		open.Post("/signup", a.createAccount)
		open.Post(termsPage, a.acceptTerms)
		open.Get("/forgot", a.forgotPage)
		open.Post("/forgot", a.forgot)
		open.Get("/verify", a.waitingPage)
		open.Post("/verify/again", a.sendAgain)
	})
	// What holds the secret of a link, or follows from one, is kept by no browser, and its
	// address is named to nobody.
	r.Group(func(r chi.Router) {
		r.Use(unkept)
		open, sent := handler.Open(r, signedInToNothing), handler.Open(r.With(readable), signedInToNothing)
		open.Get("/invite/{secret}", a.keepInvite)
		open.Get("/invite", a.invitePage)
		sent.Post("/invite", a.answerInvite)
		open.Get("/verify/done", a.verifiedPage)
		open.Get("/reset/done", a.resetDonePage)
		open.Get("/address/done", a.changedPage)
		open.Get("/notify/done", a.noticeDonePage)
		open.Get(organizationDeletedPath, a.organizationDeletedPage)
		open.Get(accountDeletedPath, a.accountDeletedPage)
		open.Get("/notify/{secret}", a.noticePage)
		sent.Post("/notify/{secret}", a.sayYes)
		open.Get(noticeEndPath+"{key}", a.endPage)
		sent.Post(noticeEndPath+"{key}", a.sayNo)
		for _, at := range []string{"/verify/", "/verify/{secret}"} {
			open.Get(at, a.confirmPage(service.VerifyEmail))
			sent.Post(at, a.confirm(service.VerifyEmail))
		}
		for _, at := range []string{"/address/", "/address/{secret}"} {
			open.Get(at, a.confirmPage(service.ChangeEmail))
			sent.Post(at, a.confirm(service.ChangeEmail))
		}
		for _, at := range []string{"/reset/", "/reset/{secret}"} {
			open.Get(at, a.resetPage)
			sent.Post(at, a.reset)
		}
	})
}

func unkept(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The address of the service and never the path, so that the form of the page says
		// where it is from in every browser.
		w.Header().Set("Referrer-Policy", "strict-origin")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// page sends one of the pages, whole or not at all.
func (a *Accounts) page(w http.ResponseWriter, file string, status int, data any) {
	if err := handler.WritePage(w, a.Templates[file], file, status, data); err != nil {
		a.broke(w, err)
	}
}

// broke answers when a page can't be made or what it needs can't be read. The reason is
// logged, not shown; no caller puts the secret of a link in it.
func (a *Accounts) broke(w http.ResponseWriter, err error) {
	pages := handler.Base{Templates: a.Templates, AssetVer: a.AssetVer, Root: a.root}
	pages.Broke(w, err)
}

func (a *Accounts) state(w http.ResponseWriter, status int, d handler.StateData) {
	d.AssetVer = a.AssetVer
	a.page(w, "account_state.html", status, d)
}

// cookie keeps fields in the browser for as long as given, signed, so that they come back
// as they were. The browser can read them.
func (a *Accounts) cookie(w http.ResponseWriter, name string, life time.Duration, fields ...string) {
	until := a.Now().Add(life)
	text := joinFields(append([]string{name, stamp(until)}, fields...))
	http.SetCookie(w, &http.Cookie{Name: name, Value: flash.Seal(a.SecretKey, text), Path: "/", MaxAge: int(life.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.BaseURL, "https")})
}

// fromCookie is what cookie kept, while its time lasts, where that is so many fields.
func (a *Accounts) fromCookie(r *http.Request, name string, fields int) ([]string, bool) {
	kept, ok := a.sealed(r, name)
	return kept, ok && len(kept) == fields
}

// sealed is what cookie kept, however many fields, while its time lasts.
func (a *Accounts) sealed(r *http.Request, name string) ([]string, bool) {
	c, err := r.Cookie(name)
	if err != nil {
		return nil, false
	}
	text, ok := flash.Unseal(a.SecretKey, c.Value)
	if !ok {
		return nil, false
	}
	all, ok := splitFields(text)
	if !ok || len(all) < 2 || all[0] != name {
		return nil, false
	}
	until, err := time.Parse(time.RFC3339, all[1])
	if err != nil || !a.Now().Before(until) {
		return nil, false
	}
	return all[2:], true
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// signIn gives the browser a session of u, and its own count of tries at it, which is for
// the password of checked: the account as it was when that was compared or written. What was done stands when none can be made: the
// person signs in by hand then.
func (a *Accounts) signIn(w http.ResponseWriter, r *http.Request, u, checked access.User) {
	token, err := a.Store.CreateSession(u, auth.SessionLife)
	if err != nil {
		log.Printf("sign in user %s after their link: %v", u.ID, err)
		return
	}
	http.SetCookie(w, auth.CreateSessionCookie(token, a.BaseURL))
	a.SignedIn(w, r, checked)
}

// signedInAs says whether the browser is signed in to the account.
func (a *Accounts) signedInAs(r *http.Request, userID string) (bool, error) {
	token, ok := auth.GetSessionToken(r)
	if !ok {
		return false, nil
	}
	who, err := a.Store.GetSession(token)
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	return err == nil && who == userID, err
}
