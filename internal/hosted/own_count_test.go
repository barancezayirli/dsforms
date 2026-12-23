package hosted

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/flash"
)

// The cookie that gives a browser a count of its own (passCookie): whose it is, and until when.

// signedIn signs in, in a browser of its own, and gives that cookie.
func (p *pages) signedIn(email, password string) string {
	p.t.Helper()
	p.jar = map[string]string{}
	given := givenBy(p.sends("192.0.2.1", "POST", "/admin/login", url.Values{"username": {email}, "password": {password}}))
	if given == "" {
		p.t.Fatalf("whoever signs in to %s has no count of their own", email)
	}
	return given
}

// givenBy is the cookie an answer gives, or "".
func givenBy(w interface{ Result() *http.Response }) (value string) {
	for _, c := range w.Result().Cookies() {
		if c.Name == passCookie {
			value = c.Value
		}
	}
	return value
}

// holds says whether a browser with this cookie is counted by itself at an account: it signs
// in where nobody else can any more.
func (p *pages) holds(cookie, email, password string) bool {
	p.t.Helper()
	const shut = "192.0.2.99"
	signsIn := func(email, password string) int {
		return p.sends(shut, "POST", "/admin/login", url.Values{"username": {email}, "password": {password}}).Code
	}
	p.jar = map[string]string{}
	for n := 0; signsIn("eve@people.example", "not hers at all") != http.StatusTooManyRequests; n++ {
		if n == 50 {
			p.t.Fatal("the place is not shut out")
		}
	}
	p.jar[passCookie] = cookie
	defer func() { p.jar = map[string]string{} }()
	return signsIn(email, password) != http.StatusTooManyRequests
}

const benEmail = "ben@people.example"

// two accounts, both with this password.
func (p *pages) two() (ada, ben access.User) {
	p.t.Helper()
	p.verified()
	p.jar = map[string]string{}
	p.says("POST", "/signup", url.Values{"email": {benEmail}, "password": {password}, "terms": {"on"}}, 302, "")
	p.says("POST", p.last().link, nil, 302, "")
	var all [2]access.User
	for n, email := range []string{theirEmail, benEmail} {
		u, err := p.main.GetUserByUsername(email)
		if err != nil {
			p.t.Fatal(err)
		}
		all[n] = u
	}
	return all[0], all[1]
}

// hash is what is stored of the password of an account.
func (p *pages) hash(id string) (hash string) {
	p.t.Helper()
	if err := p.main.DB().QueryRow("SELECT password FROM users WHERE id = ?", id).Scan(&hash); err != nil {
		p.t.Fatal(err)
	}
	return hash
}

// TestACountIsOfOneBrowserAndOneAccount: a cookie that is not whole, or is for something else,
// is as none.
func TestACountIsOfOneBrowserAndOneAccount(t *testing.T) { // ORG-AC7
	t.Parallel()
	p := open(t)
	ada, _ := p.two()
	hers, his := p.signedIn(theirEmail, password), p.signedIn(benEmail, password)
	if !p.holds(hers, theirEmail, password) || !p.holds(his, benEmail, password) {
		t.Fatal("ORG-AC7 whoever signed in has no count of their own")
	}
	if p.holds(his, theirEmail, password) || p.holds(hers, benEmail, password) {
		t.Error("ORG-AC7 the cookie of one account counts at another")
	}
	for n := range hers {
		if p.holds(hers[:n], theirEmail, password) {
			t.Fatalf("ORG-AC7 cut after %d of %d letters it still counts", n, len(hers))
		}
		other := "A"
		if hers[n] == 'A' {
			other = "B"
		}
		if p.holds(hers[:n]+other+hers[n+1:], theirEmail, password) {
			t.Fatalf("ORG-AC7 with letter %d changed it still counts", n)
		}
	}

	// The same password typed anew is another one: what is stored of it is.
	checked, err := p.main.Main.CheckPassword(theirEmail, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.main.ChangePassword(checked, password); err != nil {
		t.Fatal(err)
	}
	if p.holds(hers, theirEmail, password) {
		t.Error("ORG-AC7 the cookie counts after the password was chosen anew")
	}

	// Deleted, and made anew with the same email and password.
	hers = p.signedIn(theirEmail, password)
	stored := p.hash(ada.ID)
	if err := p.main.DeleteUser(ada.ID); err != nil {
		t.Fatal(err)
	}
	if p.holds(hers, theirEmail, password) {
		t.Error("ORG-AC7 the cookie counts for an account that is gone")
	}
	p.verified()
	if p.holds(hers, theirEmail, password) {
		t.Error("ORG-AC7 the cookie counts for another account under the same email")
	}
	if _, err := p.main.DB().Exec("UPDATE users SET password = ? WHERE username = ?", stored, theirEmail); err != nil {
		t.Fatal(err)
	}
	if p.holds(hers, theirEmail, password) {
		t.Error("ORG-AC7 the cookie counts for another account of which the same is stored")
	}
	if !p.holds(p.signedIn(theirEmail, password), theirEmail, password) {
		t.Error("ORG-AC7 whoever signs in to the new account has no count of their own")
	}
}

// TestOnlyWhoeverChoseThePasswordHasACountForIt: each way to a new password gives the browser
// it was done in a new cookie, and ends the others. A wrong password gives none.
func TestOnlyWhoeverChoseThePasswordHasACountForIt(t *testing.T) { // ORG-AC7, ORG-AC5, ORG-AC4
	t.Parallel()
	const next = "another passphrase"
	form := url.Values{"current_password": {password}, "new_password": {next}, "confirm_password": {next}}
	for how, path := range map[string]func(p *pages) string{
		"on the page of the account": func(p *pages) string {
			p.says("POST", "/admin/login", signingIn(password), 302, "")
			return "/admin/account/password"
		},
		"by an email": func(p *pages) string {
			p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
			return p.last().link
		},
	} {
		p := open(t)
		p.verified()
		p.account()
		other := p.signedIn(theirEmail, password)
		to := path(p)
		own, session := p.jar[passCookie], p.jar
		wrong := url.Values{"current_password": {"not hers at all"}, "new_password": {next}, "confirm_password": {"yet another passphrase"}}
		if given := givenBy(p.sends("192.0.2.1", "POST", to, wrong)); given != "" {
			t.Errorf("ORG-AC7 %s, refused, the browser gets a count of its own", how)
		}
		p.jar = session
		given := givenBy(p.sends("192.0.2.1", "POST", to, form))
		if p.holds(other, theirEmail, next) || own != "" && p.holds(own, theirEmail, next) {
			t.Errorf("ORG-AC7 %s, a cookie from before counts for the new password", how)
		}
		if given == "" || !p.holds(given, theirEmail, next) {
			t.Errorf("ORG-AC7 %s, the browser that did it has no count for the new password: it is given %q", how, given)
		}
	}
}

// TestACountIsForThePasswordThatWasTyped: when another one is stored in the moment before the
// answer, the browser has a count for the old one, which is none.
func TestACountIsForThePasswordThatWasTyped(t *testing.T) { // ORG-AC7
	t.Parallel()
	const next, later = "another passphrase", "a passphrase after that"
	form := url.Values{"username": {theirEmail}, "password": {password}, "current_password": {password}, "new_password": {next}, "confirm_password": {next}}
	reset := func(p *pages) string {
		p.says("POST", "/forgot", url.Values{"email": {theirEmail}}, 200, "Check your email")
		return p.last().link
	}
	for what, tc := range map[string]struct {
		last string // what the page asks of the database before it answers
		path func(p *pages) string
	}{
		"signing in": {"CreateSession", func(p *pages) string { return "/admin/login" }},
		"on the page of the account": {"CreateSession", func(p *pages) string {
			p.says("POST", "/admin/login", signingIn(password), 302, "")
			return "/admin/account/password"
		}},
		"by an email": {"SetPasswordByLink", reset},
		"by an email, pressed again": {"CheckPassword", func(p *pages) string {
			link := reset(p)
			p.says("POST", link, form, 302, "")
			return link
		}},
	} {
		p := open(t)
		p.verified()
		p.account()
		me, err := p.main.GetUserByUsername(theirEmail)
		if err != nil {
			t.Fatal(err)
		}
		p.jar = map[string]string{}
		to := tc.path(p)
		changed := false
		p.main.after = map[string]func(){tc.last: func() {
			changed = true
			if err := p.main.UpdatePassword(me.ID, later); err != nil {
				t.Error(err)
			}
		}}
		given := givenBy(p.sends("192.0.2.1", "POST", to, form))
		p.main.after = nil
		if !changed {
			t.Fatalf("%s doesn't end with %s, so nothing was changed in between", what, tc.last)
		}
		if given != "" && p.holds(given, theirEmail, later) {
			t.Errorf("ORG-AC7 %s, the browser has a count for a password that was not typed there", what)
		}
	}
}

// TestACookieTellsNothingOfThePassword: neither what is stored of it, nor anything that
// somebody without the key of the service could work out from that and compare.
func TestACookieTellsNothingOfThePassword(t *testing.T) { // ORG-AC34, ORG-AC7
	t.Parallel()
	p := open(t)
	ada, _ := p.two()
	fields := func() (all []string) {
		cookie := p.signedIn(theirEmail, password)
		payload, _, _ := strings.Cut(cookie, ".")
		plain, err := base64.URLEncoding.DecodeString(payload)
		if err != nil {
			t.Fatal(err)
		}
		_, stored, _ := strings.Cut(strings.TrimPrefix(p.hash(ada.ID), "$2"), "$04$") // the salt and what follows from it
		if len(stored) != 53 {
			t.Fatalf("%d letters are stored of a password, want 53", len(stored))
		}
		for n := range len(stored) - 6 {
			if part := stored[n : n+6]; strings.Contains(cookie, part) || strings.Contains(string(plain), part) {
				t.Errorf("ORG-AC34 the cookie has %d letters of what is stored of the password", len(part))
				break
			}
		}
		text, ok := flash.Unseal(p.a.SecretKey, cookie)
		if !ok {
			t.Fatal("the cookie is not signed by the service")
		}
		return strings.Split(text, "\x00")
	}
	one := fields()
	p.a.SecretKey = strings.Repeat("q", 32)
	for _, same := range fields() {
		// Its name, its end and whose it is may be read by whoever has the cookie.
		if slices.Contains(one, same) && same != passCookie && same != one[1] && same != ada.ID && same != ada.Username {
			t.Errorf("ORG-AC34 with another key the cookie of the same password has the same %q", same)
		}
	}
}
