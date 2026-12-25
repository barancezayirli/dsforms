package hosted

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/service"
)

// What a cookie of the service keeps comes back field for field (C2), a link has the shape of
// those that the service makes, and an invite that is found is the one that was asked for.

// aCookie is one kind of cookie with three fields, as its own code writes and reads it.
type aCookie struct {
	write func(a *Accounts, w http.ResponseWriter, f [3]string)
	read  func(a *Accounts, r *http.Request) ([]string, bool)
}

func threeOf(name string) aCookie {
	return aCookie{
		func(a *Accounts, w http.ResponseWriter, f [3]string) { a.cookie(w, name, inviteLife, f[:]...) },
		func(a *Accounts, r *http.Request) ([]string, bool) { return a.fromCookie(r, name, 3) },
	}
}

// cookiesOf are all that keep something for a later page, by name.
var cookiesOf = map[string]aCookie{
	inviteCookie: {
		func(a *Accounts, w http.ResponseWriter, f [3]string) {
			a.keepInvites(w, []keptInvite{{secret: f[0], id: f[1]}, {secret: f[2]}})
		},
		func(a *Accounts, r *http.Request) ([]string, bool) {
			kept := a.keptIn(r)
			if len(kept) == 0 {
				return nil, false
			}
			var f []string
			for _, one := range kept {
				f = append(f, one.secret, one.id)
			}
			if f[len(f)-1] == "" {
				f = f[:len(f)-1]
			}
			return f, true
		},
	},
	waitCookie: {
		func(a *Accounts, w http.ResponseWriter, f [3]string) { a.keep(w, waiting{f[0], f[1], f[2]}) },
		func(a *Accounts, r *http.Request) ([]string, bool) {
			b, ok := a.waitingIn(r)
			return []string{b.token, b.userID, b.email}, ok
		},
	},
	doneCookie:     threeOf(doneCookie),
	passCookie:     threeOf(passCookie),
	questionCookie: threeOf(questionCookie),
}

// TestEveryCookieOfTheServiceGoesThroughOneEncoding: each name of one is among those tested
// here, and none is sealed or set but by the code that joins its fields.
func TestEveryCookieOfTheServiceGoesThroughOneEncoding(t *testing.T) { // C2
	t.Parallel()
	named, sealing := regexp.MustCompile(`"formward_\w+"`), regexp.MustCompile(`\bflash\.(?:Seal|Unseal)\(|\bhttp\.Cookie\{Name: [^}]*\bValue:`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	doors, err := filepath.Glob("../../*.go")
	if err != nil {
		t.Fatal(err)
	}
	names, sealed := map[string]bool{}, 0
	for _, file := range append(files, doors...) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range named.FindAllString(string(text), -1) {
			names[strings.Trim(name, `"`)] = true
		}
		found := sealing.FindAllString(string(text), -1)
		if file == "accounts.go" {
			sealed = len(found)
		} else if len(found) > 0 {
			t.Errorf("C2 %s seals or sets a cookie by itself: %q", file, found)
		}
	}
	if sealed != 3 {
		t.Errorf("C2 accounts.go seals, sets and opens a cookie in %d places, want one each: this may no longer know them", sealed)
	}
	for name := range names {
		if _, tested := cookiesOf[name]; !tested {
			t.Errorf("C2 the cookie %s is not among those whose fields are tested here", name)
		}
	}
	if len(names) != len(cookiesOf) {
		t.Errorf("C2 the source names %d cookies, and %d are tested", len(names), len(cookiesOf))
	}
}

// awkward is what a field can hold that some way of joining fields takes for its own sign.
var awkward = []string{
	"", "\x00", "\x00\x00", "a\x00b", "\x00a", "a\x00", "\n", "\r\n", "a\nb", "\t", " ", " a ", `"`, `'`, `\`, `\x00`, `\u0000`, "%00", "%", "+",
	",", ";", ":", "|", ".", "&", "=", "a=b&a=c", "[]", `["a","b"]`, `a","b`, "null", "{}", "0", "3:abc", "\x1d", "\x1e", "\x1f", "\x7f",
	"\xff", "\xc3(", "\ufffd", "\u2028", "שלום", "\U0001F600", "<&>", strings.Repeat("a", 300),
}

func TestWhatACookieKeepsComesBackAsItWas(t *testing.T) { // C2, ORG-AC34
	t.Parallel()
	for name, of := range cookiesOf {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := open(t).a
			back := func(f [3]string) ([]string, bool) {
				w := httptest.NewRecorder()
				of.write(a, w, f)
				r := httptest.NewRequest("GET", "/", nil)
				for _, c := range w.Result().Cookies() {
					r.AddCookie(c)
				}
				return of.read(a, r)
			}
			if got, ok := back([3]string{"one", "two", "three"}); !ok || !slices.Equal(got, []string{"one", "two", "three"}) {
				t.Fatalf("C2 plain fields come back as %q, %v", got, ok)
			}
			wrong := 0
			for _, one := range awkward {
				for _, other := range awkward {
					for _, f := range [][3]string{{one, other, "z"}, {"z", one, other}, {one, "z", other}} {
						if got, ok := back(f); ok && !slices.Equal(got, f[:]) {
							if wrong++; wrong <= 5 {
								t.Errorf("C2 %.60q comes back as %.60q", f, got)
							}
						}
					}
				}
			}
			if wrong > 5 {
				t.Errorf("C2 and %d others", wrong-5)
			}
		})
	}
}

// TestACookieWithItsFieldsJoinedIsNone: the way that let one field become several.
func TestACookieWithItsFieldsJoinedIsNone(t *testing.T) { // C2
	t.Parallel()
	for name, of := range cookiesOf {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := open(t).a
			fields := []string{name, stamp(a.Now().Add(inviteLife)), "one", "two", "three"}
			if name == inviteCookie {
				fields = append(fields, "")
			}
			r := httptest.NewRequest("GET", "/", nil)
			r.AddCookie(&http.Cookie{Name: name, Value: flash.Seal(a.SecretKey, strings.Join(fields, "\x00"))})
			if got, ok := of.read(a, r); ok {
				t.Errorf("C2 it is read, as %q", got)
			}
		})
	}
}

// anAnswer is a button on the page of an invite of Acme, pressed by whom it is for or by
// somebody else, while there is an invite of Harbour to spare.
type anAnswer struct {
	button      string
	signedIn    string // "" for nobody
	here, there string // who is invited to Acme, and to Harbour
	typed       url.Values
	members     string // of Acme, once it did what it says
	invited     string
}

var answersOf = []anAnswer{
	{"Join", "jon", "jon", "jon", nil, "ada jon mia", ""},
	{"No, thanks", "jon", "jon", "jon", nil, "ada mia", ""},
	{"Create account and join", "", "ivy", "eve", filledIn(), "ada ivy mia", ""},
	{useTheOther, "mia", "jon", "jon", nil, "ada mia", "jon"},
}

// opens is a browser with the page of the invite of Acme open, and the secrets of both.
func (one anAnswer) opens(t *testing.T) (x *tabs, page, acme, harbour string) {
	t.Helper()
	x = newTabs(t)
	if one.here == "jon" {
		x.account("jon@people.example")
	}
	if one.signedIn != "" {
		u, err := x.main.GetUserByUsername(one.signedIn + "@people.example")
		x.must(err)
		x.become(u)
	}
	acme, harbour = x.link(x.id, one.here+"@people.example"), x.link(x.other, one.there+"@people.example")
	page = x.sees(acme)
	return x, page, strings.TrimPrefix(acme, "/invite/"), strings.TrimPrefix(harbour, "/invite/")
}

// presses sends the form of the page with what is typed beside it.
func (one anAnswer) presses(x *tabs, page string) (code int, answer string) {
	x.t.Helper()
	path, form := x.form(page, one.button)
	for name, values := range one.typed {
		form[name] = values
	}
	return x.ask("POST", path, form)
}

func (x *tabs) idOf(secret string) string {
	x.t.Helper()
	i, err := x.main.LookAtInvite(secret)
	x.must(err)
	return i.ID
}

// TestALinkThatNamesAnInviteOfItsOwn: what stands in a link behind its secret is no part of
// what the browser keeps, so each button does what its page showed.
func TestALinkThatNamesAnInviteOfItsOwn(t *testing.T) { // C2, C1, ORG-AC34
	t.Parallel()
	for _, one := range answersOf {
		for what, behind := range map[string]string{"another field": "%s%%00%s%%00x", "fields in pairs": "%s%%00%s", "a line": "%s%%0A%s", "a whole other one": "%[1]s%%00%[2]s%%00%[1]s%%00%[2]s%%00x"} {
			t.Run(one.button+", "+what, func(t *testing.T) {
				t.Parallel()
				x, page, acme, harbour := one.opens(t)
				x.ask("GET", "/invite/"+fmt.Sprintf(behind, harbour, x.idOf(acme)), nil)
				code, answer := one.presses(x, page)
				if code != http.StatusSeeOther {
					t.Errorf("C2 it answers %d: %s", code, mainOf.FindString(answer))
				}
				x.are("of the page, Acme", x.id, one.members, one.invited)
				x.are("of the link, Harbour", x.other, "ben", one.there)
				if one.button == useTheOther && x.signedInNow() {
					t.Error("C1 the session goes on")
				}
				if one.typed != nil {
					x.passwordOf(one.here+"@people.example", true)
					x.passwordOf(one.there+"@people.example", false)
				}
			})
		}
	}
}

// TestAnInviteUnderTheIDOfAnotherIsNotActedOn: whatever a browser keeps, the invite found is
// the one that the form named.
func TestAnInviteUnderTheIDOfAnotherIsNotActedOn(t *testing.T) { // C2
	t.Parallel()
	for _, one := range answersOf {
		t.Run(one.button, func(t *testing.T) {
			t.Parallel()
			x, page, acme, harbour := one.opens(t)
			w := httptest.NewRecorder()
			x.a.keepInvites(w, []keptInvite{{secret: harbour, id: x.idOf(acme)}})
			x.jar[inviteCookie] = w.Result().Cookies()[0].Value
			code, answer := one.presses(x, page)
			if code != http.StatusOK {
				t.Errorf("C2 it answers %d, want a page and nothing done", code)
			}
			if strings.Contains(answer, password) {
				t.Error("C2 what was typed stands on the page")
			}
			x.are("that the form named, Acme", x.id, "ada mia", one.here)
			x.are("that the browser keeps, Harbour", x.other, "ben", one.there)
			if x.signedInNow() != (one.signedIn != "") {
				t.Errorf("C2 somebody is signed in: %v", x.signedInNow())
			}
			if one.typed != nil {
				x.passwordOf(one.here+"@people.example", false)
				x.passwordOf(one.there+"@people.example", false)
			}
		})
	}
}

// otherShapes are secrets that the service never made, beside one that it did.
func otherShapes(secret string) map[string]string {
	return map[string]string{
		"a field behind it":     secret + "\x00x",
		"a field before it":     "x\x00" + secret,
		"a zero byte behind it": secret + "\x00",
		"in capitals":           strings.ToUpper(secret),
		"a letter short":        secret[1:],
		"a letter long":         secret + "0",
		"a letter that is none": secret[1:] + "g",
		"a blank before it":     " " + secret,
		"a line end":            secret + "\n",
		"another alphabet":      secret[2:] + "é",
		"one letter":            "x",
		"endless":               strings.Repeat("a", 5000),
	}
}

// TestALinkOfAnotherShapeIsNoLink, though its hash were kept: it is answered as any that
// works no more, before anything is looked up or kept.
func TestALinkOfAnotherShapeIsNoLink(t *testing.T) { // C2, ORG-AC34
	t.Parallel()
	const tooOld = "This link is too old"
	newPassword := url.Values{"new_password": {"another passphrase"}, "confirm_password": {"another passphrase"}}
	for kind, of := range map[string]struct {
		table string
		ready func(x *tabs) // before the first link
		link  func(x *tabs) string
		works string     // on the page of the link as it was made
		none  string     // on that of one that is none
		sends url.Values // by the button of the page, or nil where that has another address
	}{
		"invite": {"invites", func(*tabs) {}, func(x *tabs) string { return x.link(x.id, "ivy@people.example") }, "Join Acme", "This invite no longer works", nil},
		"verify": {"email_links", func(x *tabs) {
			x.then("/signup", url.Values{"email": {"ivy@people.example"}, "password": {password}, "terms": {"on"}}, 302)
		}, func(x *tabs) string { return x.aLink(service.VerifyEmail, "ivy@people.example", "ivy@people.example") }, "Confirm your email", tooOld, nothing},
		"reset":   {"email_links", func(*tabs) {}, func(x *tabs) string { return x.aLink(service.ResetPassword, x.mia.Username, x.mia.Username) }, "Save password", tooOld, newPassword},
		"address": {"email_links", func(x *tabs) { x.become(x.mia) }, func(x *tabs) string { return x.aLink(service.ChangeEmail, x.mia.Username, "mia2@people.example") }, "Use this address from now on?", tooOld, nothing},
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			x := newTabs(t)
			of.ready(x)
			if page := seen(x.sees(of.link(x))); !strings.Contains(page, of.works) {
				t.Fatalf("C2 the link as it was made does not say %q: %s", of.works, page)
			}
			x.sees(x.link(x.other, "eve@people.example")) // is kept, and stays
			kept := x.jar[inviteCookie]
			for what := range otherShapes(ofTheShape) {
				link := of.link(x)
				secret := link[strings.LastIndex(link, "/")+1:]
				other := otherShapes(secret)[what]
				_, err := x.main.DB().Exec("UPDATE "+of.table+" SET link_hash = ? WHERE link_hash = ?", access.LinkHash(other), access.LinkHash(secret))
				x.must(err)
				methods := []string{"GET"}
				if of.sends != nil {
					methods = append(methods, "POST")
				}
				for _, method := range methods {
					w := x.sends("203.0.113.1", method, strings.TrimSuffix(link, secret)+url.PathEscape(other), of.sends)
					if page := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(page, of.none) {
						t.Errorf("C2 %s with %s answers %d to %q, want the page of one that works no more: %.300s", method, what, w.Code, w.Header().Get("Location"), mainOf.FindString(page))
					}
					for _, c := range w.Result().Cookies() {
						t.Errorf("C2 %s with %s has the browser keep %s", method, what, c.Name)
					}
				}
				var left int
				x.must(x.main.DB().QueryRow("SELECT count(*) FROM "+of.table+" WHERE link_hash = ?", access.LinkHash(other)).Scan(&left))
				if left != 1 {
					t.Errorf("C2 %s used the link up", what)
				}
			}
			if x.jar[inviteCookie] != kept {
				t.Error("C2 the browser keeps another invite")
			}
		})
	}
}

// aLink is the path of a link to an address, for the account of an email.
func (x *tabs) aLink(what service.LinkFor, of, to string) string {
	x.t.Helper()
	u, err := x.main.GetUserByUsername(of)
	x.must(err)
	raw, err := x.main.CreateLink(service.Link{UserID: u.ID, For: what, Email: to, Until: x.now().Add(inviteLife)})
	x.must(err)
	return map[service.LinkFor]string{service.VerifyEmail: "/verify/", service.ResetPassword: "/reset/", service.ChangeEmail: "/address/"}[what] + raw
}

// TestANewLinkSaysWhereItWent: the page of an old link names no address, and by the time its
// button is pressed the browser can have signed up another.
func TestANewLinkSaysWhereItWent(t *testing.T) { // C1, ORG-AC3
	t.Parallel()
	o := newTeam(t)
	o.jar = map[string]string{}
	signsUp := func(email string) {
		o.then("/signup", url.Values{"email": {email}, "password": {password}, "terms": {"on"}}, 302)
	}
	signsUp("ivy@people.example")
	page := o.sees("/verify/" + ofTheShape)
	if email := anEmail.FindString(page); email != "" {
		t.Errorf("C1 the page of an old link names %s", email)
	}
	signsUp("eve@people.example")
	had := len(o.mail.all)
	o.presses(page, "Send a new link", nil, 302)
	after := seen(o.sees("/verify"))
	if new := o.mail.all[had:]; len(new) != 1 || new[0].to != "eve@people.example" {
		t.Errorf("C1 it sent %d emails, want one to eve", len(new))
	}
	if !strings.Contains(after, "eve@people.example") || strings.Contains(after, "ivy@people.example") {
		t.Errorf("C1 it went to eve, and the page after it says %q", after)
	}
}
