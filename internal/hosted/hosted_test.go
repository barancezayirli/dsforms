package hosted

import (
	"context"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
)

// What the program's own tests of the service do in a whole program is done here against
// the pages alone, with a mailer that keeps what it is given or refuses it.

type sent struct{ to, subject, link string }

type mailbox struct {
	mu      sync.Mutex
	all     []sent
	refuses bool
}

func (m *mailbox) SendLetter(to, subject string, l letter.Letter) error {
	m.mu.Lock()
	defer m.mu.Unlock()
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

type pages struct {
	t     *testing.T
	a     *Accounts
	r     chi.Router
	main  *service.Main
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
	p := &pages{t: t, main: main, work: new(underway.Work), mail: &mailbox{}, jar: map[string]string{}, r: chi.NewRouter()}
	p.clock.Store(time.Now().UnixNano())
	main.Now = p.now
	p.a = New(Options{Store: main, Mailer: p.mail, Work: p.work, Templates: templates(t), SecretKey: strings.Repeat("k", 32),
		BaseURL: "http://forms.example", Terms: "1", Now: p.now})
	p.a.Routes(p.r, func(next http.Handler) http.Handler { return next })
	t.Cleanup(func() {
		p.work.Stop()
		ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		p.work.Wait(ctx)
		main.Close()
	})
	return p
}

// ask sends a request with the browser's cookies, waits for what it started, and gives the
// status and the page.
func (p *pages) ask(method, path string, form url.Values) (int, string) {
	p.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for name, value := range p.jar {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	p.r.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		p.jar[c.Name] = c.Value
	}
	body, _ := io.ReadAll(w.Result().Body)
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	if left := p.work.Wait(ctx); len(left) > 0 {
		p.t.Fatalf("still under way: %v", left)
	}
	return w.Code, string(body)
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
	p.says("POST", "/signup", signingUp(), 302, "")
	if got := p.last().subject; got != "You have an account already" {
		t.Errorf("signing up with a taken email sends %q", got)
	}
}

func (p *pages) later(d time.Duration) { p.clock.Add(int64(d)) }

func TestAnEmailThatIsRefused(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.mail.refuses = true
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("GET", "/verify", nil, 200, "could not be sent")
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "a link is on its way")
}

func TestWhatIsAskedTooOften(t *testing.T) {
	t.Parallel()
	p := open(t)
	for range emailsToAddress {
		p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	}
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 429, "Too many tries.")
	for range emailsToAddress {
		p.says("POST", "/signup", signingUp(), 302, "")
	}
	p.says("POST", "/signup", signingUp(), 429, "Too many tries.")
	p.later(2 * time.Minute)
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("POST", "/signup", signingUp(), 302, "")
	p.says("POST", "/verify/again", nil, 429, "Too many tries.")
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

	// The browser that chose it is counted by itself.
	req := httptest.NewRequest("POST", "/", nil)
	for name, value := range p.jar {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	other := httptest.NewRequest("POST", "/", nil)
	for range wrongForEmail {
		p.a.Wrong(other, theirEmail)
	}
	if !p.a.Locked(other, " ADA@people.example ") || p.a.Locked(req, theirEmail) {
		t.Error("the wrong ones of others shut out the browser that chose the password, or nobody")
	}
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

func TestWhatCanNotBeReadIsNoOldLink(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.verified()
	p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
	link := p.last().link
	if err := p.main.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, "/verify/abc", "/address/abc"} {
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
	p.r.With(auth.RequireAuth(p.main, "", nil)).Post("/admin/account/email", p.a.ChangeEmail(page))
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
	p.says("GET", "/none", nil, 200, "No organization yet")
	p.says("POST", to, ask("moved", password), 200, "This is not an email address.")
	n := len(p.mail.all)
	p.says("POST", to, ask("moved@people.example", password), 302, "")
	if got := p.last(); len(p.mail.all) != n+1 || got.to != "moved@people.example" || got.subject != "Confirm your new address" {
		t.Errorf("the link to the new address is %+v", got)
	}
	for range emailsToAddress {
		p.ask("POST", to, ask("moved@people.example", password))
	}
	p.says("POST", to, ask("moved@people.example", password), 429, "Too many tries.")
	for range wrongFromPlace {
		p.says("POST", to, ask("moved@people.example", "not hers at all"), 200, "This is not your current password.")
	}
	p.says("POST", to, ask("moved@people.example", password), 429, "Too many failed attempts.")
}

func TestSigningInToAnAccountThatWaits(t *testing.T) {
	t.Parallel()
	p := open(t)
	p.says("POST", "/signup", signingUp(), 302, "")
	u, err := p.main.CheckPassword(theirEmail, password)
	w, r := httptest.NewRecorder(), httptest.NewRequest("POST", "/admin/login", nil)
	if !p.a.Answer(w, r, u, err) || w.Header().Get("Location") != "/verify" || len(w.Result().Cookies()) == 0 {
		t.Errorf("whoever waits is answered %d, to %q", w.Code, w.Header().Get("Location"))
	}
	if p.a.Answer(w, r, u, errors.New("something else")) {
		t.Error("another failure is answered as if the account waited")
	}
	p.jar["formward_signup"] = "altered"
	p.says("GET", "/verify", nil, 302, "")
}
