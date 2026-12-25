package hosted

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// What the program's own tests of the service do in a whole program is done here against
// the pages alone, with a mailer that keeps what it is given or refuses it.

type sent struct{ to, subject, link string }

type mailbox struct {
	mu      sync.Mutex
	all     []sent
	refuses bool
	breaks  bool          // a bug of the program, as it sends one
	after   time.Duration // before it answers
}

func (m *mailbox) SendLetter(to, subject string, l letter.Letter) error {
	time.Sleep(m.after) // on a clock that a test turns (synctest), or not at all
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.breaks {
		panic("a bug")
	}
	if m.refuses {
		return errors.New("refused")
	}
	s := sent{to: to, subject: subject}
	if l.Button != nil {
		s.link = strings.TrimPrefix(l.Button.URL, "http://forms.example")
	}
	m.all = append(m.all, s)
	return nil
}

// people is the main database, whose passwords are compared when a test lets them.
type people struct {
	*service.Main
	at   *support.Gate // nil lets each go on
	says error         // in place of a comparison
	who  string        // whose id a right password gives, when it is not whom it was asked for
	// after is what somebody else does right after a call, by its name.
	after map[string]func()
}

func (p *people) then(call string) {
	if do := p.after[call]; do != nil {
		do()
	}
}

func (p *people) CreateSession(u access.User, life time.Duration) (string, error) {
	defer p.then("CreateSession")
	return p.Main.CreateSession(u, life)
}

func (p *people) SetPasswordByLink(link, password string) (access.User, error) {
	defer p.then("SetPasswordByLink")
	return p.Main.SetPasswordByLink(link, password)
}

func (p *people) CheckPassword(email, password string) (access.User, error) {
	if p.at != nil {
		p.at.Pass()
	}
	if p.says != nil {
		return access.User{}, p.says
	}
	defer p.then("CheckPassword")
	u, err := p.Main.CheckPassword(email, password)
	if p.who != "" {
		u.ID = p.who
	}
	return u, err
}

type pages struct {
	t     *testing.T
	a     *Accounts
	r     chi.Router
	main  *people
	work  *underway.Work
	mail  *mailbox
	clock atomic.Int64
	jar   map[string]string
}

func (p *pages) now() time.Time { return time.Unix(0, p.clock.Load()) }

func templates(t *testing.T) map[string]*template.Template {
	t.Helper()
	all := map[string]*template.Template{}
	for _, page := range handler.Pages {
		if !page.Bare {
			continue
		}
		files := []string{"../../templates/" + page.File}
		for _, partial := range handler.TemplatePartials {
			files = append(files, "../../templates/"+partial)
		}
		all[page.File] = template.Must(template.New(page.File).Funcs(handler.TemplateFuncs()).ParseFiles(files...))
	}
	return all
}

func open(t *testing.T) *pages {
	t.Helper()
	main, err := service.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	name := "The first one" // without a plan the service is not open
	if _, err := main.SetPlan("first", service.PlanChange{Name: &name, First: true, Change: small(9, 9, 9)}); err != nil {
		t.Fatal(err)
	}
	return openOn(t, main)
}

// openOn is the pages over a main database that is open.
func openOn(t *testing.T, main *service.Main) *pages {
	t.Helper()
	p := &pages{t: t, main: &people{Main: main}, work: new(underway.Work), mail: &mailbox{}, jar: map[string]string{}, r: chi.NewRouter()}
	p.clock.Store(time.Now().UnixNano())
	main.Now = p.now
	p.a = New(Options{Store: p.main, Mailer: p.mail, Work: p.work, Templates: templates(t), SecretKey: strings.Repeat("k", 32),
		BaseURL: "http://forms.example", Terms: "1", Now: p.now})
	p.a.Routes(p.r, func(next http.Handler) http.Handler { return next })
	signIn := &handler.AuthHandler{Base: handler.Base{SecretKey: p.a.SecretKey, Templates: p.a.Templates, Hosted: true}, Store: p.main, Service: p.a}
	p.r.Post("/admin/login", signIn.LoginSubmit)
	t.Cleanup(func() {
		p.work.Stop()
		ctx, done := context.WithTimeout(context.Background(), support.Hangs)
		defer done()
		p.work.Wait(ctx)
		main.Close()
	})
	return p
}

// sends is a request from a place with the browser's cookies, which it leaves as they are.
func (p *pages) sends(place, method, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", place)
	for name, value := range p.jar {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	p.r.ServeHTTP(w, req)
	return w
}

// ask sends a request with the browser's cookies, waits for what it started, and gives the
// status and the page.
func (p *pages) ask(method, path string, form url.Values) (int, string) {
	p.t.Helper()
	w := p.sends("203.0.113.1", method, path, form)
	for _, c := range w.Result().Cookies() {
		if len(c.Name)+len(c.Value) > 4096 {
			continue // a browser keeps no cookie that is larger
		}
		p.jar[c.Name] = c.Value
	}
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := p.work.Wait(ctx); len(left) > 0 {
		p.t.Fatalf("still under way: %v", left)
	}
	return w.Code, strings.ReplaceAll(w.Body.String(), "<wbr>", "") // where a line may end: nobody reads it
}

func (p *pages) says(method, path string, form url.Values, status int, words string) {
	p.t.Helper()
	got, body := p.ask(method, path, form)
	if got != status || !strings.Contains(body, words) {
		p.t.Errorf("%s %s answers %d, want %d with %q: %s", method, path, got, status, words, regexp.MustCompile(`(?s)<main.*</main>`).FindString(body))
	}
}

func (p *pages) last() sent {
	p.t.Helper()
	p.mail.mu.Lock()
	defer p.mail.mu.Unlock()
	if len(p.mail.all) == 0 {
		p.t.Fatal("no email was sent")
	}
	return p.mail.all[len(p.mail.all)-1]
}

const theirEmail, password = "ada@people.example", "a passphrase of hers"

func signingUp() url.Values {
	return url.Values{"email": {theirEmail}, "password": {password}, "terms": {"on"}}
}

func TestSigningUpAndVerifying(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.says("GET", "/signup", nil, 200, "Create your account")
	p.says("POST", "/signup", url.Values{"email": {"ada"}}, 200, "This is not an email address.")
	p.says("GET", "/verify", nil, 302, "")
	p.says("POST", "/verify/again", nil, 302, "")

	p.says("POST", "/signup", signingUp(), 302, "")
	first := p.last()
	p.says("GET", "/verify", nil, 200, "We sent a link to")
	p.says("POST", "/verify/again", nil, 302, "")
	p.says("GET", "/verify", nil, 200, "Sent again.")
	p.says("GET", "/verify", nil, 200, "Send it again in 1 minute")
	p.says("POST", "/verify/again", nil, 302, "") // too soon: nothing goes out
	if n := len(p.mail.all); n != 2 {
		t.Errorf("%d emails, want 2", n)
	}
	p.says("GET", first.link, nil, 200, "This link is too old")

	link := p.last().link
	held := p.jar
	p.jar = map[string]string{} // another browser
	p.says("GET", link, nil, 200, `name="password"`)
	p.says("POST", link, nil, 200, "This is not the password.")
	p.says("POST", link, url.Values{"password": {"not hers at all"}}, 200, "This is not the password.")
	p.jar = held
	p.says("POST", link, nil, 302, "")
	if p.jar[auth.CookieName] == "" {
		t.Error("whoever confirms is not signed in")
	}
	p.says("GET", "/verify/done", nil, 200, "Your email is verified")
	p.says("GET", "/reset/done", nil, 302, "") // the page of another use

	p.later(2 * time.Minute)
	p.says("POST", "/verify/again", nil, 302, "")
	if got := p.last().subject; got != "You have an account already" {
		t.Errorf("asked again once verified, the email is %q", got)
	}
	p.later(4 * time.Hour) // or it is one email too many for the address
	p.says("POST", "/signup", signingUp(), 302, "")
	if got := p.last().subject; got != "You have an account already" {
		t.Errorf("signing up with a taken email sends %q", got)
	}
}

func (p *pages) later(d time.Duration) { p.clock.Add(int64(d)) }

// TestAnEmailThatIsRefused, or that breaks as it is sent: whoever waits for it is told.
func TestAnEmailThatIsRefused(t *testing.T) { // ORG-AC7, E15
	t.Parallel()
	for what, breaks := range map[string]bool{"refused": false, "broken": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := open(t)
			p.mail.refuses, p.mail.breaks = !breaks, breaks
			p.says("POST", "/signup", signingUp(), 302, "")
			p.says("GET", "/verify", nil, 200, "could not be sent")
			p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "a link is on its way")
			p.mail.refuses, p.mail.breaks = false, false
			p.says("POST", "/verify/again", nil, 302, "") // at once: nothing went out before
			p.says("GET", "/verify", nil, 200, "Sent again")
		})
	}
}

func TestWhatIsAskedTooOften(t *testing.T) {
	t.Parallel()
	p := open(t)
	const forgot, signUp = "Too many emails were asked for. If there is an account, the newest one still works.", "Too many emails were asked for. The newest one still works."
	for range 3 {
		p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	}
	p.says("POST", "/forgot", url.Values{"email": {strings.ToUpper(theirEmail)}}, 429, forgot)
	for range 2 {
		p.says("POST", "/signup", signingUp(), 302, "")
	}
	p.says("POST", "/verify/again", nil, 302, "")
	p.later(2 * time.Minute)
	p.says("POST", "/verify/again", nil, 429, signUp)
	p.says("POST", "/signup", signingUp(), 429, signUp)
	p.later(30 * time.Minute)
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 429, forgot)
	p.says("POST", "/signup", signingUp(), 429, signUp)
	p.later(4 * time.Hour)
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("POST", "/signup", signingUp(), 429, signUp)
}

// verified is an account that can be used, signed in in this browser.
func (p *pages) verified() {
	p.t.Helper()
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("POST", p.last().link, nil, 302, "")
}

func TestANewPasswordThroughAnEmail(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.verified()
	p.says("GET", "/forgot", nil, 200, "Forgot your password?")
	p.says("POST", "/forgot", url.Values{"email": {"nobody"}}, 200, "This is not an email address.")
	n := len(p.mail.all)
	p.says("POST", "/forgot", url.Values{"email": {"nob@people.example"}}, 200, "Check your email")
	if len(p.mail.all) != n {
		t.Error("an email went to nobody")
	}
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	link := p.last().link
	p.says("GET", link, nil, 200, "Choose a new password")
	p.says("POST", link, url.Values{"new_password": {"short"}}, 200, "The two passwords are not the same.")
	const next = "another passphrase"
	p.says("POST", link, url.Values{"new_password": {next}, "confirm_password": {next}}, 302, "")
	p.says("GET", "/reset/done", nil, 200, "Password saved")
	p.says("GET", link, nil, 200, "This link is too old")
	p.says("POST", link, nil, 200, "This link is too old")
	p.says("GET", "/reset/", nil, 200, "This link is too old")
}

func TestAnotherEmail(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.verified()
	me, err := p.main.GetUserByUsername(theirEmail)
	if err != nil {
		t.Fatal(err)
	}
	const moved = "moved@people.example"
	if err := p.a.emailChange(me.ID, moved); err != nil {
		t.Fatal(err)
	}
	link := p.last().link
	held := p.jar
	p.jar = map[string]string{}
	p.says("GET", link, nil, 200, `name="password"`)
	p.jar = held
	p.says("POST", link, nil, 302, "")
	p.says("GET", "/address/done", nil, 200, "Your address was changed")
	if got := p.last(); got.to != theirEmail || got.subject != "Your address was changed" {
		t.Errorf("the old address is told by %+v", got)
	}
	p.says("GET", link, nil, 200, "It worked for 24 hours, and only once.")

	n := len(p.mail.all)
	if err := p.a.emailChange(me.ID, moved); err != nil || len(p.mail.all) != n+1 {
		t.Errorf("the address it has already: %v, %d emails", err, len(p.mail.all)-n)
	}
}

// ofTheShape is a secret as links have them, of none that was made.
var ofTheShape = strings.Repeat("0123456789abcdef", 4)

func TestWhatCanNotBeReadIsNoOldLink(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.verified()
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	link := p.last().link
	if err := p.main.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, "/verify/" + ofTheShape, "/address/" + ofTheShape} {
		p.says("GET", path, nil, 500, "Something went wrong")
	}
	p.a.sweep()
}

func TestThereIsNoMailServer(t *testing.T) {
	t.Parallel()
	a := &Accounts{}
	if err := a.mail(theirEmail, a.addressChanged("a", "b")); err == nil {
		t.Error("an email went nowhere and nothing was said")
	}
}

// account serves the page's other email as the program does, behind the sign-in.
func (p *pages) account() {
	p.t.Helper()
	all := p.a.Templates
	files := []string{"../../templates/base.html", "../../templates/account.html"}
	for _, partial := range handler.TemplatePartials {
		files = append(files, "../../templates/"+partial)
	}
	all["account.html"] = template.Must(template.New("base").Funcs(handler.TemplateFuncs()).ParseFiles(files...))
	page := &handler.UsersHandler{Base: handler.Base{SecretKey: p.a.SecretKey, Templates: all, Hosted: true}, Store: p.main, Tries: p.a}
	p.r.With(auth.RequireAuth(p.main, "", nil)).Get("/admin/account", p.a.AccountPage(page))
	p.r.With(auth.RequireAuth(p.main, "", nil)).Post("/admin/account/email", p.a.ChangeEmail(page))
	p.r.With(auth.RequireAuth(p.main, "", nil)).Post("/admin/account/password", page.UpdatePassword)
	p.r.Get("/none", p.a.NoOrganization)
}

func TestAskingForAnotherEmail(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.verified()
	p.account()
	const to = "/admin/account/email"
	ask := func(address, password string) url.Values {
		return url.Values{"email": {address}, "email_password": {password}}
	}
	p.says("GET", "/none", nil, 200, "Name your organization")
	p.says("POST", to, ask("moved", password), 200, "This is not an email address.")
	n := len(p.mail.all)
	p.says("POST", to, ask("moved@people.example", password), 302, "")
	if got := p.last(); len(p.mail.all) != n+1 || got.to != "moved@people.example" || got.subject != "Confirm your new address" {
		t.Errorf("the link to the new address is %+v", got)
	}
	for range 2 {
		p.says("POST", to, ask("moved@people.example", password), 302, "")
	}
	p.says("POST", to, ask("Moved@people.example", password), 429, "Too many emails were asked for.")
	for range 5 {
		p.says("POST", to, ask("moved@people.example", "not hers at all"), 200, "This is not your current password.")
	}
	p.says("POST", to, ask("moved@people.example", password), 429, "Too many failed attempts.")
}

func TestACookieThatWasChangedIsNone(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("GET", "/verify", nil, 200, "Check your email")
	p.jar[waitCookie] = "altered"
	p.says("GET", "/verify", nil, 302, "")
}

// inPages are the ways to try a password, each in a browser that is ready for it, with how
// many wrong ones there may be before a wait.
var inPages = map[string]struct {
	limit int
	path  func(p *pages) string // where it is sent to, by a browser that may
	form  func(password string) url.Values
	place func(n int) string
}{
	"signing in from one place": {5, func(p *pages) string { p.jar = map[string]string{}; return "/admin/login" }, signingIn, onePlace},
	"signing in from many":      {20, func(p *pages) string { p.jar = map[string]string{}; return "/admin/login" }, signingIn, manyPlaces},
	"a link in another browser": {5, func(p *pages) string {
		p.says("POST", "/signup", url.Values{"email": {"new@people.example"}, "password": {password}, "terms": {"on"}}, 302, "")
		p.jar = map[string]string{}
		return p.last().link
	}, func(password string) url.Values { return url.Values{"password": {password}} }, onePlace},
	"another email": {5, func(*pages) string { return "/admin/account/email" }, func(password string) url.Values {
		return url.Values{"email": {"moved@people.example"}, "email_password": {password}}
	}, onePlace},
	"another password": {5, func(*pages) string { return "/admin/account/password" }, func(typed string) url.Values {
		return url.Values{"current_password": {typed}, "new_password": {password}, "confirm_password": {password}}
	}, onePlace},
}

func signingIn(password string) url.Values {
	return url.Values{"username": {theirEmail}, "password": {password}}
}
func onePlace(int) string     { return "203.0.113.9" }
func manyPlaces(n int) string { return fmt.Sprintf("198.51.%d.%d", n/250, 1+n%250) }

// TestATryIsCountedBeforeItIsCompared: whoever sends many at once has no more of them
// compared than one after another, wherever a password is asked for.
func TestATryIsCountedBeforeItIsCompared(t *testing.T) { // ORG-AC7
	t.Parallel()
	for what, way := range inPages {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := open(t)
			p.verified()
			p.account()
			to := way.path(p)
			p.main.at = support.Shut()
			var refused atomic.Int32
			compared, err := p.main.at.Rush(100, func(n int) {
				if p.sends(way.place(n), "POST", to, way.form(fmt.Sprint("wrong number ", n))).Code == http.StatusTooManyRequests {
					refused.Add(1)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if compared == 0 || compared > way.limit || int(refused.Load()) != 100-compared {
				t.Errorf("ORG-AC7 of 100 at once %d are compared and %d refused, want %d and the others", compared, refused.Load(), way.limit)
			}
			if w := p.sends(way.place(0), "POST", to, way.form(password)); w.Code != http.StatusTooManyRequests {
				t.Errorf("ORG-AC7 after them the right one is answered %d, want 429", w.Code)
			}
		})
	}
}

// TestWhatIsNoWrongTryIsTakenBack: the right password, and one that could not be compared.
func TestWhatIsNoWrongTryIsTakenBack(t *testing.T) { // ORG-AC7
	t.Parallel()
	for what, way := range inPages {
		if strings.HasPrefix(what, "a link") {
			continue // the right one uses it
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := open(t)
			p.verified()
			p.account()
			to := way.path(p)
			// The page of the account gives a new session with a new password, which no other request has.
			right := func(when string, times int) {
				t.Helper()
				for n := range times {
					w := p.sends(way.place(n), "POST", to, way.form(password))
					if w.Code == http.StatusTooManyRequests && !strings.Contains(w.Body.String(), "Too many emails") || strings.Contains(w.Body.String(), "Invalid email or password") {
						t.Fatalf("ORG-AC7 %s, the right one is answered %d to %q the %dth time", when, w.Code, w.Header().Get("Location"), n+1)
					}
					for _, c := range w.Result().Cookies() {
						if c.Name == auth.CookieName || what == "another password" {
							p.jar[c.Name] = c.Value
						}
					}
				}
			}
			for n := range way.limit - 1 {
				p.sends(way.place(n), "POST", to, way.form("not hers at all"))
			}
			right("after all but one of the wrong ones there may be", way.limit+2)
			p.main.says = errors.New("the disk is gone")
			for n := range way.limit + 2 {
				if w := p.sends(way.place(n), "POST", to, way.form(password)); w.Code != http.StatusInternalServerError {
					t.Fatalf("one that can't be compared is answered %d", w.Code)
				}
			}
			p.main.says = nil
			right("after trouble", 1)
			// A right one takes nothing off either: the next wrong one is the last there may be.
			// But with a new password the browser that chose it has a new count.
			left := 1
			if what == "another password" {
				left = way.limit
			}
			for n := range left {
				if w := p.sends(way.place(0), "POST", to, way.form("not hers at all")); w.Code == http.StatusTooManyRequests {
					t.Errorf("ORG-AC7 after %d of the %d wrong ones there may be the next is answered 429", n, left)
				}
			}
			if w := p.sends(way.place(0), "POST", to, way.form("not hers at all")); w.Code != http.StatusTooManyRequests && what != "signing in from many" {
				t.Errorf("ORG-AC7 after the last wrong one there may be the next is answered %d", w.Code)
			}
		})
	}
}

// TestThePasswordOfAnotherAccountIsNoneHere: between looking who somebody is and comparing
// the password, their email may have become somebody else's.
func TestThePasswordOfAnotherAccountIsNoneHere(t *testing.T) { // ORG-AC34, ORG-AC6
	t.Parallel()
	for what, says := range map[string]string{
		"a link in another browser": "This is not the password.",
		"another email":             "This is not your current password.",
		"another password":          "This is not your current password.",
	} {
		p := open(t)
		p.verified()
		p.account()
		to := inPages[what].path(p)
		p.main.who = "somebody else"
		p.says("POST", to, inPages[what].form(password), http.StatusOK, says)
	}
}

// TestNamesThatAreTooLongAreCountedAsOne, so that nobody fills the memory with what they type.
func TestNamesThatAreTooLongAreCountedAsOne(t *testing.T) { // ORG-AC7
	t.Parallel()
	p := open(t)
	for n := range 20 {
		if w := p.sends(manyPlaces(n), "POST", "/admin/login", url.Values{"username": {strings.Repeat("a", 4000) + fmt.Sprint(n)}, "password": {password}}); w.Code == http.StatusTooManyRequests {
			t.Fatalf("try %d is answered %d", n, w.Code)
		}
	}
	if w := p.sends(manyPlaces(20), "POST", "/admin/login", url.Values{"username": {strings.Repeat("a", 4000) + "z"}, "password": {password}}); w.Code != http.StatusTooManyRequests {
		t.Errorf("ORG-AC7 after 20 names of 4000 letters another one is answered %d, want 429", w.Code)
	}
}

// TestNothingTypedIsNothingTried, wherever a password is asked for.
func TestNothingTypedIsNothingTried(t *testing.T) { // ORG-AC7
	t.Parallel()
	for what, way := range inPages {
		p := open(t)
		p.verified()
		p.account()
		to := way.path(p)
		for n := range way.limit + 5 {
			if w := p.sends(way.place(n), "POST", to, way.form("")); w.Code == http.StatusTooManyRequests {
				t.Errorf("ORG-AC7 %s, after %d times without a password it is slowed down", what, n)
				break
			}
		}
	}
}

// TestEverySpellingOfAnAddressIsCountedAsOne: whatever kind of email is asked for.
func TestEverySpellingOfAnAddressIsCountedAsOne(t *testing.T) { // ORG-AC7
	t.Parallel()
	for path, form := range map[string]url.Values{
		"/signup":              {"password": {password}, "terms": {"on"}},
		"/forgot":              {},
		"/admin/account/email": {"email_password": {password}},
	} {
		p := open(t)
		p.verified()
		p.account()
		asks := func(n int, email string) int {
			form.Set("email", email)
			return p.sends(manyPlaces(n), "POST", path, form).Code
		}
		const most = 50
		n := 0
		for n < most && asks(n, "new@people.example") != http.StatusTooManyRequests {
			n++
		}
		if n == most {
			t.Fatalf("ORG-AC7 %s is not slowed down in %d times", path, most)
		}
		for _, same := range []string{"NEW@people.example", "New@People.Example", " new@people.example "} {
			if got := asks(n+1, same); got != http.StatusTooManyRequests {
				t.Errorf("ORG-AC7 %s, asked too often for an address, answers %d for %q", path, got, same)
			}
		}
	}
}

// ---- what is kept of browsers ----

// isALimit says so of what counts and is swept.
func isALimit(t reflect.Type) bool {
	_, swept := t.MethodByName("StartCleanup")
	return swept
}

// counts is how much is kept of whoever came, by where it is kept: every map of the pages
// themselves and of each limit they have, so that a new one is among them by itself.
func (p *pages) counts() map[string]int {
	all := map[string]int{}
	var look func(name string, v reflect.Value)
	look = func(name string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Map:
			if isALimit(v.Type().Elem()) { // one for each kind
				for _, key := range v.MapKeys() {
					look(fmt.Sprintf("%s[%v]", name, key), v.MapIndex(key))
				}
				return
			}
			all[name] = v.Len()
		case reflect.Pointer:
			if isALimit(v.Type()) && !v.IsNil() {
				look(name, v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if f := v.Type().Field(i); !f.Anonymous { // Options is what the pages are given
					look(name+"."+f.Name, v.Field(i))
				}
			}
		}
	}
	look("", reflect.ValueOf(p.a).Elem())
	return all
}

// TestWhatIsKeptOfSomebodyEnds: a count that is over is dropped by a round of the sweep, so
// that nobody fills the memory by coming from many places.
func TestWhatIsKeptOfSomebodyEnds(t *testing.T) { // ORG-AC7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := open(t)
		p.verified()
		p.account()
		for n := range 3 {
			p.sends(manyPlaces(n), "POST", "/admin/login", signingIn("not hers at all"))
			p.ask("POST", "/forgot", url.Values{"email": {theirEmail}})
			p.ask("POST", "/admin/account/email", url.Values{"email": {"moved@people.example"}, "email_password": {password}})
		}
		p.says("POST", "/forgot", url.Values{"email": {"nobody@people.example"}}, 200, "Check your email")
		p.invited("an invite", "org", "person", "ivy@people.example", true)
		filled := 0
		for _, n := range p.counts() {
			if n > 0 {
				filled++
			}
		}
		if filled < 8 { // two of wrong passwords, two of emails, the browsers that wait, and three of invites
			t.Fatalf("something is kept in %d places, want 8 or more: %v", filled, p.counts())
		}
		const days = 3 * 24 * time.Hour
		p.later(days)
		support.Passes(days)
		for where, n := range p.counts() {
			if n > 0 {
				t.Errorf("ORG-AC7 three days later %d are still kept in %s", n, where)
			}
		}
	})
}

// TestNoScriptAndNoOtherSiteGetsACookie, and none goes over a connection that others can read
// where the service has a better one.
func TestNoScriptAndNoOtherSiteGetsACookie(t *testing.T) { // ORG-AC34
	t.Parallel()
	for address, secure := range map[string]bool{"https://forms.example": true, "http://forms.example": false} {
		p := open(t)
		p.a.BaseURL = address
		names := map[string]bool{}
		look := func(w *httptest.ResponseRecorder) {
			for _, c := range w.Result().Cookies() {
				names[c.Name] = true
				if !c.HttpOnly || c.Secure != secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 {
					t.Errorf("at %s the cookie %s is kept with HttpOnly %v, Secure %v, SameSite %v, for %d seconds", address, c.Name, c.HttpOnly, c.Secure, c.SameSite, c.MaxAge)
				}
			}
		}
		sent := func(method, path string, form url.Values) {
			w := p.sends("203.0.113.1", method, path, form)
			look(w)
			for _, c := range w.Result().Cookies() {
				p.jar[c.Name] = c.Value
			}
			p.ask("GET", "/signup", nil) // until the email is there
		}
		sent("POST", "/signup", signingUp())
		sent("POST", p.last().link, nil)
		sent("POST", "/forgot", url.Values{"email": {theirEmail}})
		sent("POST", p.last().link, url.Values{"new_password": {password}, "confirm_password": {password}})
		for _, name := range []string{waitCookie, doneCookie, passCookie, auth.CookieName} {
			if !names[name] {
				t.Errorf("no page gave the cookie %s, so this looks at another way", name)
			}
		}
	}
}

// known is how many browsers that wait are kept.
func (p *pages) known() int {
	p.a.mu.Lock()
	defer p.a.mu.Unlock()
	return len(p.a.signUps)
}

func TestSigningInKeepsNothingOfABrowser(t *testing.T) { // ORG-AC34
	t.Parallel()
	p := open(t)
	p.says("POST", "/signup", signingUp(), 302, "")
	signedUp, had := p.jar, p.known()
	for n, typed := range []string{password, "not hers at all", password} {
		p.jar = map[string]string{waitCookie: signedUp[waitCookie]}
		if n == 2 {
			p.jar = map[string]string{}
		}
		if p.ask("POST", "/admin/login", signingIn(typed)); p.known() != had {
			t.Errorf("after signing in %d browsers are kept, and there were %d", p.known(), had)
		}
	}
}

// TestACookieIsReadAsWhatItWasMadeFor: each is signed with its name, so that what one page
// gave is no answer to another.
func TestACookieIsReadAsWhatItWasMadeFor(t *testing.T) { // ORG-AC34
	t.Parallel()
	p := open(t)
	p.verified()
	done := p.jar[doneCookie]
	if done == "" {
		t.Fatal("whoever used a link has no cookie for the page after it")
	}
	p.jar = map[string]string{waitCookie: done}
	p.says("GET", "/verify", nil, 302, "")
	p.says("POST", "/verify/again", nil, 302, "")

	// And by the service: with another key there is no such cookie.
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("GET", "/verify", nil, 200, "Check your email")
	p.a.SecretKey = strings.Repeat("q", 32)
	p.says("GET", "/verify", nil, 302, "")
}

// TestACountIsKeptForAsLongAsItLasts: the hourly rounds drop what is over, and nothing before.
func TestACountIsKeptForAsLongAsItLasts(t *testing.T) { // ORG-AC7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := open(t)
		pass := func(d time.Duration) {
			p.later(d)
			support.Passes(d)
		}
		for range 3 {
			p.says("POST", "/signup", signingUp(), 302, "")
		}
		pass(3*time.Hour + 50*time.Minute)
		p.says("POST", "/signup", signingUp(), 429, "Too many emails were asked for.")
		pass(20 * time.Minute)
		p.says("POST", "/signup", signingUp(), 302, "")
		p.says("POST", "/signup", signingUp(), 429, "Too many emails were asked for.")
	})
}

// TestWhatWaitedIsSweptEachHour: accounts that nobody verified, and what is kept of browsers.
func TestWhatWaitedIsSweptEachHour(t *testing.T) { // ORG-AC1
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := open(t)
		p.says("POST", "/signup", signingUp(), 302, "")
		accounts := func() (n int) {
			support.Passes(time.Second)
			if err := p.main.DB().QueryRow("SELECT count(*) FROM users").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		p.later(23 * time.Hour) // the clock of the pages, which is not that of the rounds
		time.Sleep(23 * time.Hour)
		if n, kept := accounts(), p.known(); n != 1 || kept != 1 {
			t.Errorf("after 23 hours there are %d accounts and %d browsers, want both", n, kept)
		}
		p.later(2 * time.Hour)
		time.Sleep(2 * time.Hour)
		if n, kept := accounts(), p.known(); n != 0 || kept != 0 {
			t.Errorf("a round after its link ended %d accounts and %d browsers are kept", n, kept)
		}
	})
}

// ---- what became of an email ----

// slowly answers an email after a while, as a mail server does.
func (m *mailbox) slowly(after time.Duration) { m.after = after }

// TestThePageToWaitOnSaysWhatBecameOfTheEmail, without being opened again: it waits for that,
// for five seconds at most and no longer than the program runs.
func TestThePageToWaitOnSaysWhatBecameOfTheEmail(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	const sent, notSent, sending = "We sent a link to", "The email was not sent", "We are sending a link to"
	for what, tc := range map[string]struct {
		after   time.Duration
		refuses bool
		stop    time.Duration // the program is told to stop then
		says    string
		at      time.Duration // when the page is there
	}{
		"it is sent soon":             {after: 3 * time.Second, says: sent, at: 3 * time.Second},
		"it is refused soon":          {after: 3 * time.Second, refuses: true, says: notSent, at: 3 * time.Second},
		"it takes longer":             {after: time.Minute, says: sending, at: 5 * time.Second},
		"it is refused later":         {after: time.Minute, refuses: true, says: sending, at: 5 * time.Second},
		"the program stops meanwhile": {after: 4 * time.Second, stop: 2 * time.Second, says: sending, at: 2 * time.Second},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			for _, email := range []string{theirEmail, "new@people.example"} {
				synctest.Test(t, func(t *testing.T) {
					p := open(t)
					p.verified()
					p.jar = map[string]string{}
					p.mail.slowly(tc.after)
					p.mail.refuses = tc.refuses
					w := p.sends("203.0.113.1", "POST", "/signup", url.Values{"email": {email}, "password": {password}, "terms": {"on"}})
					for _, c := range w.Result().Cookies() {
						p.jar[c.Name] = c.Value
					}
					began := time.Now()
					if tc.stop > 0 {
						go func() { time.Sleep(tc.stop); p.work.Stop() }()
					}
					page := p.sends("203.0.113.1", "GET", "/verify", nil)
					took, says := time.Since(began), page.Body.String()
					if !strings.Contains(says, tc.says) || took < tc.at || took > tc.at+time.Second/4 || page.Code != http.StatusOK {
						t.Errorf("ORG-AC7 with %s after %v it answers %d: %s, want %q after %v", email, took, page.Code,
							regexp.MustCompile(`(?s)<main.*</main>`).FindString(says), tc.says, tc.at)
					}
					again := !strings.Contains(says, "disabled")
					if tc.refuses && tc.says == notSent && !again {
						t.Error("ORG-AC7 it can't be sent again at once")
					}
					time.Sleep(tc.after) // until the server has answered
				})
			}
		})
	}
}
