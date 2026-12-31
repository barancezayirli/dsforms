package hosted

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/service"
)

// What the pages answer when something fails half way, or somebody else is quicker.

// moment is the main database, and what happens right before one of its calls. An error of
// that is the answer in place of the call's.
type moment struct {
	*people
	call   string
	before func() error
	came   atomic.Int32
}

func (m *moment) at(call string) error {
	if call != m.call {
		return nil
	}
	m.came.Add(1)
	return m.before()
}

func (m *moment) SignUp(email, password, terms string, until time.Time, as ...service.Counted) (access.User, string, error) {
	if err := m.at("SignUp"); err != nil {
		return access.User{}, "", err
	}
	return m.people.SignUp(email, password, terms, until, as...)
}

func (m *moment) Verify(link string) (access.User, error) {
	if err := m.at("Verify"); err != nil {
		return access.User{}, err
	}
	return m.people.Verify(link)
}

func (m *moment) SetPasswordByLink(link, password string) (access.User, error) {
	if err := m.at("SetPasswordByLink"); err != nil {
		return access.User{}, err
	}
	return m.people.SetPasswordByLink(link, password)
}

func (m *moment) SetEmailByLink(link string) (access.User, string, error) {
	if err := m.at("SetEmailByLink"); err != nil {
		return access.User{}, "", err
	}
	return m.people.SetEmailByLink(link)
}

func (m *moment) CreateLink(l service.Link) (string, error) {
	if err := m.at("CreateLink"); err != nil {
		return "", err
	}
	return m.people.CreateLink(l)
}

func (m *moment) Waits(userID string) (bool, error) {
	if err := m.at("Waits"); err != nil {
		return false, err
	}
	return m.people.Waits(userID)
}

func (m *moment) GetUserByUsername(email string) (access.User, error) {
	if err := m.at("GetUserByUsername"); err != nil {
		return access.User{}, err
	}
	return m.people.GetUserByUsername(email)
}

func (m *moment) CheckPassword(email, password string) (access.User, error) {
	if err := m.at("CheckPassword"); err != nil {
		return access.User{}, err
	}
	return m.people.CheckPassword(email, password)
}

func (m *moment) CreateSession(u access.User, life time.Duration) (string, error) {
	if err := m.at("CreateSession"); err != nil {
		return "", err
	}
	return m.people.CreateSession(u, life)
}

func (m *moment) GetSession(token string) (string, error) {
	if err := m.at("GetSession"); err != nil {
		return "", err
	}
	return m.people.GetSession(token)
}

// before has something happen right before each such call of the pages, while do is done.
func (p *pages) before(call string, happens func() error, do func()) {
	p.t.Helper()
	was, m := p.a.Store, &moment{people: p.main, call: call, before: happens}
	p.a.Store = m
	defer func() { p.a.Store = was }()
	do()
	if m.came.Load() == 0 {
		p.t.Errorf("nobody asked for %s, so this tests nothing", call)
	}
}

const secretWords = "zz-disk"

func broken() error { return errors.New(secretWords + ": the database can't be read") }

// breaks sends what can't be done, and the page says only that.
func (p *pages) breaks(method, path string, form url.Values) {
	p.t.Helper()
	status, body := p.ask(method, path, form)
	if status != http.StatusInternalServerError || !strings.Contains(body, "Something went wrong") || strings.Contains(body, secretWords) {
		p.t.Errorf("%s %s answers %d, want 500 and no reason: %.300q", method, path, status, body)
	}
}

// mails is how many emails were sent.
func (p *pages) mails() int {
	p.mail.mu.Lock()
	defer p.mail.mu.Unlock()
	return len(p.mail.all)
}

// signsIn says whether this opens the account, in a browser of its own and from its own place.
func (p *pages) signsIn(email, password string) bool {
	p.t.Helper()
	w := p.sends("192.0.2.50", "POST", "/admin/login", url.Values{"username": {email}, "password": {password}})
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			return true
		}
	}
	return false
}

// resetLink asks for a link to choose a password.
func (p *pages) resetLink() string {
	p.t.Helper()
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	return p.last().link
}

func choosing(password string) url.Values {
	return url.Values{"new_password": {password}, "confirm_password": {password}}
}

func typing(password string) url.Values { return url.Values{"password": {password}} }

const nextPassword = "another passphrase"

// ---- signing up ----

func TestASignUpThatCanNotBeKeptPromisesNothing(t *testing.T) { // ORG-AC1, ORG-AC7
	t.Parallel()
	p := open(t)
	p.before("SignUp", broken, func() { p.breaks("POST", "/signup", signingUp()) })
	if p.mails() != 0 || p.known() != 0 || p.jar[waitCookie] != "" {
		t.Errorf("ORG-AC7 nobody was signed up: %d emails, %d browsers that wait, the cookie %q", p.mails(), p.known(), p.jar[waitCookie])
	}
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("GET", "/verify", nil, 200, "We sent a link to")
}

// TestAnEmailThatCanNotBeWrittenWasNotSent: whatever of the account can't be read, the page
// says it, and the email can be asked for again at once.
func TestAnEmailThatCanNotBeWrittenWasNotSent(t *testing.T) { // ORG-AC7
	t.Parallel()
	for _, call := range []string{"GetUserByUsername", "Waits", "CreateLink"} {
		p := open(t)
		p.says("POST", "/signup", signingUp(), 302, "")
		p.before(call, broken, func() { p.says("POST", "/verify/again", nil, 302, "") })
		if p.mails() != 1 {
			t.Errorf("ORG-AC7 without %s an email went out: %+v", call, p.last())
		}
		p.says("GET", "/verify", nil, 200, "The email was not sent")
		p.says("POST", "/verify/again", nil, 302, "")
		if got := p.last(); p.mails() != 2 || got.subject != "Verify your email" {
			t.Errorf("ORG-AC7 asked again after %s failed there are %d emails, the last %+v", call, p.mails(), got)
		}
	}
}

// TestABrowserThatWaitsIsKnownAfterARestart by its cookie. What became of its email is not
// known any more, so the page waits for nothing.
func TestABrowserThatWaitsIsKnownAfterARestart(t *testing.T) { // ORG-AC1, ORG-AC7
	t.Parallel()
	p := open(t)
	p.says("POST", "/signup", signingUp(), 302, "")
	p.a.mu.Lock()
	clear(p.a.signUps) // as a restart leaves it
	p.a.mu.Unlock()
	p.says("GET", "/verify", nil, 200, "We sent a link to")
	link := p.last().link
	p.says("POST", "/verify/again", nil, 302, "")
	p.says("GET", "/verify", nil, 200, "Sent again.")
	if p.last().link == link {
		t.Error("ORG-AC7 asked for again after a restart, no email goes out")
	}
}

// TestWhoeverWaitedTooLongWaitsNoMore: the cookie says when its time is over, whatever the
// browser does with it.
func TestWhoeverWaitedTooLongWaitsNoMore(t *testing.T) { // ORG-AC3, ORG-AC34
	t.Parallel()
	p := open(t)
	p.says("POST", "/signup", signingUp(), 302, "")
	p.later(verifyFor - time.Minute)
	p.says("GET", "/verify", nil, 200, "Check your email")
	p.later(2 * time.Minute)
	p.says("GET", "/verify", nil, 302, "")
	p.says("POST", "/verify/again", nil, 302, "")
	if p.mails() != 1 {
		t.Error("ORG-AC34 a browser whose time is over has an email sent")
	}
}

// TestAPageNobodyWaitsForIsNotHeldUp: the browser went away while the email was on its way.
func TestAPageNobodyWaitsForIsNotHeldUp(t *testing.T) { // ORG-AC7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := open(t)
		p.mail.slowly(time.Minute)
		for _, c := range p.sends("203.0.113.1", "POST", "/signup", signingUp()).Result().Cookies() {
			p.jar[c.Name] = c.Value
		}
		ctx, leaves := context.WithTimeout(context.Background(), time.Second)
		defer leaves()
		req := httptest.NewRequestWithContext(ctx, "GET", "/verify", nil)
		req.AddCookie(&http.Cookie{Name: waitCookie, Value: p.jar[waitCookie]})
		began := time.Now()
		p.r.ServeHTTP(httptest.NewRecorder(), req)
		if took := time.Since(began); took != time.Second {
			t.Errorf("a browser that went after a second is kept for %v", took)
		}
		time.Sleep(time.Minute) // until the server has answered
	})
}

// ---- links ----

// TestALinkWhoseUseCanNotBeWrittenStillWorks: nothing is said to be done, and the same link
// does it a moment later.
func TestALinkWhoseUseCanNotBeWrittenStillWorks(t *testing.T) { // ORG-AC1, ORG-AC4, ORG-AC6
	t.Parallel()
	for call, tc := range map[string]struct {
		link func(p *pages) string
		form url.Values
		done string
	}{
		"Verify": {func(p *pages) string {
			p.says("POST", "/signup", signingUp(), 302, "")
			return p.last().link
		}, nil, "/verify/done"},
		"SetPasswordByLink": {func(p *pages) string { p.verified(); return p.resetLink() }, choosing(nextPassword), "/reset/done"},
		"SetEmailByLink":    {func(p *pages) string { p.verified(); return p.movingTo("moved@people.example") }, nil, "/address/done"},
	} {
		p := open(t)
		link := tc.link(p)
		session, mails := p.jar[auth.CookieName], p.mails()
		delete(p.jar, doneCookie)
		p.before(call, broken, func() { p.breaks("POST", link, tc.form) })
		if p.jar[doneCookie] != "" || p.jar[auth.CookieName] != session || p.mails() != mails {
			t.Errorf("%s failed, and the browser is told it is done, signed in, or an email went out", call)
		}
		p.says("GET", tc.done, nil, 302, "")
		p.says("POST", link, tc.form, 302, "")
		p.says("GET", tc.done, nil, 200, "")
	}
}

// movingTo asks for another email, for whoever is signed in here, and gives its link.
func (p *pages) movingTo(email string) string {
	p.t.Helper()
	me, err := p.main.GetUserByUsername(theirEmail)
	if err != nil {
		p.t.Fatal(err)
	}
	if err := p.a.emailChange(me.ID, email); err != nil {
		p.t.Fatal(err)
	}
	return p.last().link
}

// TestWhoeverVerifiesAndCanNotBeSignedInIsVerified, and signs in by hand.
func TestWhoeverVerifiesAndCanNotBeSignedInIsVerified(t *testing.T) { // ORG-AC1
	t.Parallel()
	p := open(t)
	p.says("POST", "/signup", signingUp(), 302, "")
	p.before("CreateSession", broken, func() { p.says("POST", p.last().link, nil, 302, "") })
	if p.jar[auth.CookieName] != "" || p.jar[passCookie] != "" {
		t.Error("without a session the browser has a cookie of somebody signed in")
	}
	p.says("GET", "/verify/done", nil, 200, "Your email is verified")
	if !p.signsIn(theirEmail, password) {
		t.Error("ORG-AC1 whoever verified their email can't sign in")
	}
}

// TestInAnotherBrowserThePasswordOpensTheLink, and one that can't be compared does nothing
// and is no wrong try.
func TestInAnotherBrowserThePasswordOpensTheLink(t *testing.T) { // ORG-AC34, ORG-AC7
	t.Parallel()
	for what, link := range map[string]func(p *pages) string{
		"to verify": func(p *pages) string {
			p.says("POST", "/signup", signingUp(), 302, "")
			return p.last().link
		},
		"to another email": func(p *pages) string { p.verified(); return p.movingTo("moved@people.example") },
	} {
		p := open(t)
		link := link(p)
		p.jar = map[string]string{}
		p.main.says = broken()
		for range wrongFromPlace + 1 {
			p.breaks("POST", link, typing(password))
		}
		p.main.says = nil
		p.says("POST", link, typing("not hers at all"), 200, notThePassword)
		p.says("GET", link, nil, 200, `name="password"`)
		p.says("POST", link, typing(password), 302, "")
		if p.jar[doneCookie] == "" {
			t.Errorf("ORG-AC34 with the password the link %s does nothing", what)
		}
	}
}

// TestALinkToAnotherEmailAsksWhoHasNoSession: one that is over is none, and with one that
// can't be read nobody is taken for the person or for a stranger.
func TestALinkToAnotherEmailAsksWhoHasNoSession(t *testing.T) { // ORG-AC34, ORG-AC6
	t.Parallel()
	p := open(t)
	p.verified()
	link := p.movingTo("moved@people.example")
	for _, method := range []string{"GET", "POST"} {
		p.before("GetSession", broken, func() { p.breaks(method, link, nil) })
	}
	p.says("GET", link, nil, 200, "Use this address from now on?")
	if _, body := p.ask("GET", link, nil); strings.Contains(body, `name="password"`) {
		t.Error("ORG-AC34 whoever is signed in is asked for the password")
	}
	if _, err := p.main.DB().Exec("DELETE FROM sessions"); err != nil {
		t.Fatal(err)
	}
	p.says("GET", link, nil, 200, `name="password"`)
	p.says("POST", link, nil, 200, notThePassword)
	if !p.signsIn(theirEmail, password) {
		t.Error("ORG-AC6 a browser whose session is over changed the email")
	}
}

// ---- another email ----

// TestAnEmailThatCanNotBeChangedIsSaidToBeAsItWas: what was typed stays there to be sent
// again, no link goes out, and none of it counts as a wrong password.
func TestAnEmailThatCanNotBeChangedIsSaidToBeAsItWas(t *testing.T) { // ORG-AC6
	t.Parallel()
	p := open(t)
	p.verified()
	p.account()
	const to, moved = "/admin/account/email", "moved@people.example"
	form, sent := url.Values{"email": {moved}, "email_password": {password}}, p.mails()
	p.before("CheckPassword", broken, func() {
		for range 6 { // one more than there are tries
			p.breaks("POST", to, form)
			p.says("POST", to, form, 500, "Something went wrong and your email was not changed. Try again.")
			p.says("POST", to, form, 500, `value="`+moved+`"`)
		}
	})
	if n := p.mails() - sent; n != 0 {
		t.Errorf("ORG-AC6 %d emails went out about a change that was not made", n)
	}
	p.says("POST", to, form, 302, "")
	if got := p.last(); got.to != moved || p.mails() != sent+1 {
		t.Errorf("ORG-AC6 sent again there are %d emails, the last to %q", p.mails()-sent, got.to)
	}
}

// TestAnAddressThatIsTakenAnswersAsAnyOther, before the link is sent and before it is used.
// Nobody else's account is touched.
func TestAnAddressThatIsTakenAnswersAsAnyOther(t *testing.T) { // ORG-AC6, ORG-AC34
	t.Parallel()
	p := open(t)
	p.two() // the browser is Ben's
	p.account()
	ask := func(email string) (int, string) {
		w := p.sends("203.0.113.1", "POST", "/admin/account/email", url.Values{"email": {email}, "email_password": {password}})
		p.ask("GET", "/signup", nil) // until what it began is over
		return w.Code, w.Header().Get("Location")
	}
	mails := p.mails()
	takenStatus, takenTo := ask(theirEmail)
	// Its owner is told what the page can't say, as at a sign-up: with an email for either, the
	// page can say of both that it could not be sent.
	if got := p.last(); p.mails() != mails+1 || got.to != theirEmail || got.subject != "You have an account already" {
		t.Errorf("ORG-AC6 for an address of somebody else %d emails went out, the last %+v; want one that tells its owner", p.mails()-mails, got)
	}
	freeStatus, freeTo := ask("free@people.example")
	if got := p.last(); p.mails() != mails+2 || got.to != "free@people.example" {
		t.Errorf("for a free address %d emails went out, the last %+v; want 1", p.mails()-mails-1, got)
	}
	if takenStatus != http.StatusFound || takenStatus != freeStatus || takenTo != freeTo {
		t.Errorf("ORG-AC34 a taken address is answered %d to %q, a free one %d to %q", takenStatus, takenTo, freeStatus, freeTo)
	}
	p.before("CreateLink", broken, func() {
		if status, to := ask("other@people.example"); status != freeStatus || to != freeTo {
			t.Errorf("one whose link can't be made is answered %d to %q", status, to)
		}
	})

	// The free one gets an account after the page of the link was asked for.
	link := p.last().link
	signsUp := func() error {
		_, made, err := p.main.SignUp("free@people.example", nextPassword, "1", p.now().Add(verifyFor))
		if err == nil {
			_, err = p.main.Verify(made)
		}
		if err != nil {
			t.Error(err)
		}
		return nil
	}
	mails = p.mails()
	p.before("SetEmailByLink", signsUp, func() { p.says("POST", link, nil, 200, "This link is too old") })
	if p.mails() != mails {
		t.Errorf("ORG-AC6 nothing changed, and somebody is told: %+v", p.last())
	}
	for email, theirs := range map[string]string{theirEmail: password, benEmail: password, "free@people.example": nextPassword} {
		if !p.signsIn(email, theirs) {
			t.Errorf("ORG-AC6 %s can't sign in any more", email)
		}
	}
}

func TestAnOldAddressThatCanNotBeToldHoldsNothingUp(t *testing.T) { // ORG-AC6
	t.Parallel()
	p := open(t)
	p.verified()
	link := p.movingTo("moved@people.example")
	p.mail.refuses = true
	p.says("POST", link, nil, 302, "")
	p.says("GET", "/address/done", nil, 200, "Your address was changed")
	if !p.signsIn("moved@people.example", password) || p.signsIn(theirEmail, password) {
		t.Error("ORG-AC6 it is not the new address that signs in, and it alone")
	}
}

// ---- a new password ----

// TestAResetThatCanNotBeSentIsAnsweredAsAnyOther: the page is the one for an address without
// an account.
func TestAResetThatCanNotBeSentIsAnsweredAsAnyOther(t *testing.T) { // ORG-AC4, ORG-AC34
	t.Parallel()
	for _, call := range []string{"GetUserByUsername", "CreateLink"} {
		p := open(t)
		p.verified()
		const nobody = "nob@people.example"
		_, unknown := p.ask("POST", "/forgot", url.Values{"email": {nobody}})
		mails := p.mails()
		p.before(call, broken, func() {
			status, page := p.ask("POST", "/forgot", url.Values{"email": {theirEmail}})
			if want := strings.ReplaceAll(unknown, nobody, theirEmail); status != http.StatusOK || page != want {
				t.Errorf("ORG-AC34 without %s the answer is %d and another page than for nobody: %.300q", call, status, page)
			}
		})
		if p.mails() != mails {
			t.Errorf("without %s an email went out: %+v", call, p.last())
		}
		p.says("GET", p.resetLink(), nil, 200, "Choose a new password")
	}
}

// TestOfTwoTabsWithOneLinkTheFirstChoosesThePassword: the other finds the link used when it
// writes. With the same password it is done there too, as for "Save password" pressed twice.
func TestOfTwoTabsWithOneLinkTheFirstChoosesThePassword(t *testing.T) { // ORG-AC4
	t.Parallel()
	for typed, first := range map[string]bool{nextPassword: true, "a third passphrase": false} {
		p := open(t)
		p.verified()
		link := p.resetLink()
		p.jar = map[string]string{}
		secret := strings.TrimPrefix(link, "/reset/")
		quicker := func() error {
			if _, err := p.main.SetPasswordByLink(secret, nextPassword); err != nil {
				t.Error(err)
			}
			return nil
		}
		p.before("SetPasswordByLink", quicker, func() {
			if first {
				p.says("POST", link, choosing(typed), 302, "")
				return
			}
			p.says("POST", link, choosing(typed), 200, "This link is too old")
		})
		if first != (p.jar[doneCookie] != "") || first != (p.jar[passCookie] != "") {
			t.Errorf("ORG-AC4 the second tab typed %q, and its cookies are %v", typed, p.jar)
		}
		if !p.signsIn(theirEmail, nextPassword) || !first && p.signsIn(theirEmail, typed) {
			t.Error("ORG-AC4 the password is not the one of the first tab")
		}
	}
}

// TestALinkThatWasUsedIsNoWayToTryPasswords: what is typed there is counted as anywhere,
// but for nothing at all and for what could not be compared.
func TestALinkThatWasUsedIsNoWayToTryPasswords(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	p := open(t)
	p.verified()
	link := p.resetLink()
	p.says("POST", link, choosing(nextPassword), 302, "")
	p.jar = map[string]string{}
	p.main.says = broken()
	for range wrongFromPlace + 1 {
		p.breaks("POST", link, choosing(nextPassword))
	}
	p.main.says = nil
	for range wrongFromPlace + 1 {
		p.says("POST", link, choosing(""), 200, "This link is too old")
	}
	p.says("POST", link, choosing(nextPassword), 302, "")
	p.jar = map[string]string{}
	p.main.who = "somebody else" // whose email it is by now
	p.says("POST", link, choosing(nextPassword), 200, "This link is too old")
	p.main.who = ""
	for range wrongFromPlace - 1 {
		p.says("POST", link, choosing("not hers at all"), 200, "This link is too old")
	}
	p.says("POST", link, choosing(nextPassword), 429, "Too many failed attempts.")
	if len(p.jar) != 0 {
		t.Errorf("ORG-AC34 whoever guessed has the cookies %v", p.jar)
	}
}

// TestALinkThatWasUsedIsForgottenAfterItsHour, by the hourly round, and not before.
func TestALinkThatWasUsedIsForgottenAfterItsHour(t *testing.T) { // ORG-AC4, ORG-AC7
	t.Parallel()
	p := open(t)
	p.verified()
	link := p.resetLink()
	p.says("POST", link, choosing(nextPassword), 302, "")
	p.later(resetFor - time.Minute)
	p.a.sweep()
	p.says("POST", link, choosing(nextPassword), 302, "")
	p.later(2 * time.Minute)
	p.says("POST", link, choosing(nextPassword), 200, "This link is too old")
	if n := p.counts()[".used"]; n != 1 {
		t.Fatalf("%d used links are kept before the round, want 1: this looks at the wrong place", n)
	}
	p.a.sweep()
	if n := p.counts()[".used"]; n != 0 {
		t.Errorf("%d used links are kept after their hour", n)
	}
}

// ---- tries ----

// TestOnePlaceAsksForSoManyEmails, whomever they are for. Another place still can.
func TestOnePlaceAsksForSoManyEmails(t *testing.T) { // ORG-AC7
	t.Parallel()
	p := open(t)
	asks := func(place string, n int) *httptest.ResponseRecorder {
		return p.sends(place, "POST", "/forgot", url.Values{"email": {strings.Repeat("a", n+1) + "@people.example"}})
	}
	for n := range emailsFromPlace {
		if w := asks("203.0.113.1", n); w.Code != http.StatusOK {
			t.Fatalf("email %d is answered %d", n+1, w.Code)
		}
	}
	w := asks("203.0.113.1", emailsFromPlace)
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Too many tries. Try again in a few minutes.") {
		t.Errorf("ORG-AC7 after %d emails for others the next is answered %d", emailsFromPlace, w.Code)
	}
	if w := asks("203.0.113.2", emailsFromPlace); w.Code != http.StatusOK {
		t.Errorf("ORG-AC7 another place is answered %d", w.Code)
	}
	p.later(time.Minute)
	if w := asks("203.0.113.1", emailsFromPlace); w.Code != http.StatusOK {
		t.Errorf("ORG-AC7 a minute later one more is answered %d", w.Code)
	}
}

// TestACountThatCanNotBeLookedUpIsNobodysOwn: the browser is counted as any other then, and
// has its own count again once the account can be read.
func TestACountThatCanNotBeLookedUpIsNobodysOwn(t *testing.T) { // ORG-AC7
	t.Parallel()
	p := open(t)
	p.verified()
	own := p.signedIn(theirEmail, password)
	p.before("GetUserByUsername", broken, func() {
		if p.holds(own, theirEmail, password) {
			t.Error("ORG-AC7 where the account can't be read, whoever has a cookie is let past the count of the place")
		}
	})
	if !p.holds(own, theirEmail, password) {
		t.Error("ORG-AC7 its own count is gone after that")
	}
}

// ---- a page ----

// TestAPageThatBreaksHalfWayIsNotSent, nor a piece of it.
func TestAPageThatBreaksHalfWayIsNotSent(t *testing.T) { // ORG-AC34
	t.Parallel()
	p := open(t)
	half := template.Must(template.New("forgot.html").Parse(`zz-half {{.NothingHasThisName}}`))
	for what, page := range map[string]*template.Template{"breaks": half, "is not there": nil} {
		p.a.Templates["forgot.html"] = page
		p.breaks("GET", "/forgot", nil)
		if _, body := p.ask("GET", "/forgot", nil); strings.Contains(body, "zz-half") || strings.Contains(body, "NothingHasThisName") {
			t.Errorf("a page that %s is sent in part: %.200q", what, body)
		}
	}
}

func TestPagesWithoutAClockGoByTheComputers(t *testing.T) { // ORG-AC34
	t.Parallel()
	p := open(t)
	a := New(Options{Store: p.main, Work: p.work})
	before := time.Now()
	if got := a.Now(); got.Before(before) || got.After(time.Now()) {
		t.Errorf("their clock says %v at %v", got, before)
	}
}
