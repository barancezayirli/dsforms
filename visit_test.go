package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// site is where the visits happen: https, so that a browser sends the cookies.
const site = "https://example.com"

// visitor is one browser: it keeps its cookies, and follows no redirect until
// it is told to.
type visitor struct {
	t   *testing.T
	r   http.Handler
	jar *cookiejar.Jar
}

// answer is what a page answered, read as a browser reads it.
type answer struct {
	path     string
	status   int
	to       string // where it sends the browser
	body     string
	elements []element
	words    string
}

func newVisitor(t *testing.T, r http.Handler) *visitor {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &visitor{t: t, r: r, jar: jar}
}

func (v *visitor) send(req *http.Request) answer {
	v.t.Helper()
	at := &url.URL{Scheme: "https", Host: "example.com", Path: "/"}
	for _, c := range v.jar.Cookies(at) {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	v.r.ServeHTTP(w, req)
	v.jar.SetCookies(at, w.Result().Cookies())
	a := answer{path: req.URL.RequestURI(), status: w.Code, to: w.Header().Get("Location"), body: w.Body.String()}
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || strings.HasPrefix(strings.TrimSpace(a.body), "<!DOCTYPE") {
		a.elements, a.words = readHTML(a.body)
	}
	return a
}

func (v *visitor) get(path string) answer {
	v.t.Helper()
	return v.send(httptest.NewRequest("GET", site+path, nil))
}

func (v *visitor) post(path string, form url.Values) answer {
	v.t.Helper()
	req := httptest.NewRequest("POST", site+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return v.send(req)
}

// signIn fills in the sign-in page as it was given, with what it carries along,
// and presses the button.
func (v *visitor) signIn(page answer, username, password string) answer {
	v.t.Helper()
	form := url.Values{"username": {username}, "password": {password}}
	for _, el := range page.elements {
		if el.name == "input" && el.attr("type") == "hidden" {
			form.Set(el.attr("name"), el.attr("value"))
		}
	}
	return v.post("/admin/login", form)
}

func (v *visitor) cookie(name string) string {
	for _, c := range v.jar.Cookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func (v *visitor) hold(name, value string) {
	v.jar.SetCookies(&url.URL{Scheme: "https", Host: "example.com"}, []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}

// admin is a browser signed in as the first person of the install.
func admin(t *testing.T, r http.Handler) *visitor {
	t.Helper()
	v := newVisitor(t, r)
	if a := v.signIn(v.get("/admin/login"), "admin", "admin"); a.status != http.StatusFound || a.to != "/admin/forms" {
		t.Fatalf("the sign-in answered %d, to %q", a.status, a.to)
	}
	return v
}

// must fails the test when an answer does not have the status it should.
func must(t *testing.T, a answer, status int) answer {
	t.Helper()
	if a.status != status {
		t.Fatalf("%s answered %d, to %q, want %d: %.300s", a.path, a.status, a.to, status, a.body)
	}
	return a
}

// fill puts something on every page, through the pages themselves: more
// messages than fit on one page, held ones, a waitlist with an email sent to
// it, a rule, a token, a second person and an app that is connected.
func fill(t *testing.T, v *visitor, s *store.Store) {
	t.Helper()
	id := func(a answer, pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(a.to)
		if m == nil {
			t.Fatalf("%s sent the browser to %q", a.path, a.to)
		}
		return m[1]
	}
	form := id(must(t, v.post("/admin/forms/new", url.Values{"name": {"Contact"}}), 302), `^/admin/forms/([^/]+)/edit$`)
	must(t, v.post("/admin/forms/new", url.Values{"name": {"Quiet"}}), 302)
	stranger := newVisitor(t, v.r)
	write := func(n int, message string) {
		req := httptest.NewRequest("POST", site+"/f/"+form, strings.NewReader(url.Values{
			"name": {"Jane Doe"}, "email": {fmt.Sprintf("jane%d@example.com", n)}, "message": {message}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8::%x", n+1))
		must(t, stranger.send(req), 302)
	}
	for n := range 27 {
		write(n, fmt.Sprintf("Please call me about order %d", n))
	}
	for n := range 2 {
		write(100+n, `<a href="http://example.com/offer">look</a>`)
	}
	list := id(must(t, v.post("/admin/waitlists/new", url.Values{"name": {"Launch"}}), 302), `^/admin/waitlists/([^/]+)/edit$`)
	must(t, stranger.post("/w/"+list, url.Values{"email": {"signup@example.com"}}), 302)
	must(t, v.post("/admin/waitlists/"+list+"/broadcast", url.Values{"subject": {"News"}, "body": {"We open soon."}}), 302)
	must(t, v.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"blocked@example.com"}}), 303)
	must(t, v.post("/admin/tokens", url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"all"}}), 200)
	if err := s.CreateUser("jonas", "a long password"); err != nil {
		t.Fatal(err)
	}
	v.get("/admin") // The notice of the last action is shown here, and is gone.
}

// later is what no page may show yet (GRD-R15).
var later = regexp.MustCompile(`(?i)\b(?:tags?|what happened next|plans?|organi[sz]ations?|agent skills?|forgot your password|create an account|made with)\b`)

// menuPlaces are the places of the menu, in its order (GRD-AC39).
var menuPlaces = []string{"Home /admin", "Forms /admin/forms", "Waitlists /admin/waitlists", "Quarantine /admin/quarantine",
	"Filter rules /admin/rules", "Users /admin/users", "API tokens /admin/tokens", "Backups /admin/backups"}

// menu returns the places in the first <nav> of a page as "name address", and
// the number beside each that has one, by its name.
func menu(a answer) (places []string, counts map[string]string) {
	counts = map[string]string{}
	_, nav, _ := strings.Cut(a.body, "<nav")
	nav, _, _ = strings.Cut(nav, "</nav>")
	for _, link := range strings.Split("<nav"+nav, "<a ")[1:] {
		link, _, _ = strings.Cut("<a "+link, "</a>")
		els, words := readHTML(link)
		name := strings.TrimSpace(strings.TrimRight(words, "0123456789 "))
		if n := strings.TrimSpace(strings.TrimPrefix(words, name)); n != "" {
			counts[name] = n
		}
		places = append(places, name+" "+els[0].attr("href"))
	}
	return places, counts
}

// TestEveryLinkOnEveryPageLeadsSomewhere walks the whole app from the first
// page, as a person who follows every link there is.
func TestEveryLinkOnEveryPageLeadsSomewhere(t *testing.T) {
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	fill(t, v, s)

	opened := map[string]bool{} // the routes that were
	from := map[string]string{"/admin": "the start", "/admin/login": "the start", "/success": "the start"}
	next := slices.Sorted(func(yield func(string) bool) {
		for p := range from {
			if !yield(p) {
				return
			}
		}
	})
	const most = 500
	var pages int
	for ; len(next) > 0; pages++ {
		if pages == most {
			t.Fatalf("%d addresses opened and there are more: %v", most, next[:min(5, len(next))])
		}
		path := next[0]
		next = next[1:]
		at, err := url.Parse(path)
		if err != nil {
			t.Errorf("GRD-R15 %q, on %s: %v", path, from[path], err)
			continue
		}
		a := v.get(path)
		if a.status >= 400 {
			t.Errorf("GRD-R15 %s, linked from %s, answers %d", path, from[path], a.status)
			continue
		}
		rctx := chi.NewRouteContext()
		if !r.Match(rctx, "GET", at.Path) {
			t.Errorf("GRD-R15 %s, linked from %s, is no page", path, from[path])
		}
		opened[rctx.RoutePattern()] = true
		follow := func(to string) {
			u, err := at.Parse(to)
			if err != nil {
				t.Errorf("GRD-R15 %s links to %q: %v", path, to, err)
				return
			}
			if u.Host != "" || u.Scheme != "" {
				return // another website, or a mail address
			}
			u.Fragment = ""
			if _, seen := from[u.String()]; !seen {
				from[u.String()] = path
				next = append(next, u.String())
			}
		}
		if a.to != "" {
			follow(a.to)
			continue
		}
		for _, el := range a.elements {
			switch {
			case el.name == "a" && el.attr("href") != "":
				follow(el.attr("href"))
			case el.name == "link":
				follow(el.attr("href"))
			case (el.name == "script" || el.name == "img") && el.attr("src") != "":
				follow(el.attr("src"))
			case el.name == "form" && strings.EqualFold(el.attr("method"), "post"):
				to, err := at.Parse(el.attr("action"))
				if err != nil || !r.Match(chi.NewRouteContext(), "POST", to.Path) {
					t.Errorf("GRD-R15 a button on %s sends to %q, which is nowhere", path, el.attr("action"))
				}
			case el.name == "form":
				follow(el.attr("action"))
			}
		}
		if a.elements == nil || strings.HasPrefix(path, "/static/") {
			continue
		}

		shown := a.words
		for _, el := range a.elements {
			for _, name := range []string{"title", "aria-label", "placeholder", "alt"} {
				shown += "\n" + el.attr(name)
			}
			if el.name == "title" {
				shown += "\n" + el.text
			}
		}
		for _, word := range later.FindAllString(shown, -1) {
			t.Errorf("GRD-R15 %s says %q, which is not built yet", path, word)
		}
		if strings.HasPrefix(path, "/admin") && !strings.HasPrefix(path, "/admin/login") {
			if places, _ := menu(a); !slices.Equal(places, menuPlaces) {
				t.Errorf("GRD-AC39 the menu of %s is %q\nwant %q", path, places, menuPlaces)
			}
		}
	}

	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == "GET" && (strings.HasPrefix(route, "/admin") || route == "/success") && !opened[route] {
			t.Errorf("GRD-R15 no link leads to %s, so it was not looked at", route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("opened %d addresses", pages)
}

// TestTheMenu is GRD-AC39 and GRD-AC16.
func TestTheMenu(t *testing.T) {
	t.Parallel()

	t.Run("GRD-AC39: any person has the same menu, with agents switched off too", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t) // no agents
		if err := s.CreateUser("jonas", "a long password"); err != nil {
			t.Fatal(err)
		}
		v := newVisitor(t, r)
		must(t, v.signIn(v.get("/admin/login"), "jonas", "a long password"), 302)
		if places, _ := menu(must(t, v.get("/admin"), 200)); !slices.Equal(places, menuPlaces) {
			t.Errorf("GRD-AC39 the menu is %q\nwant %q", places, menuPlaces)
		}
	})
	t.Run("GRD-AC16: numbers at Forms and Quarantine only when something waits", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		v := admin(t, r)
		if _, counts := menu(must(t, v.get("/admin/users"), 200)); len(counts) != 0 {
			t.Errorf("GRD-AC16 with nothing waiting the menu shows %v", counts)
		}
		fill(t, v, s)
		if _, counts := menu(must(t, v.get("/admin/users"), 200)); counts["Forms"] != "27" || counts["Quarantine"] != "2" {
			t.Errorf("GRD-AC16 with 27 unread and 2 held the menu shows %v", counts)
		}
	})
}

// TestANoticeIsShownOnce is GRD-AC16.
func TestANoticeIsShownOnce(t *testing.T) {
	t.Parallel()
	r, _ := testRouter(t)
	v := admin(t, r)
	a := must(t, v.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"a@example.com"}}), 303)
	if page := must(t, v.get(a.to), 200); !strings.Contains(page.words, "Rule added.") {
		t.Errorf("GRD-AC16 the page after the action does not say what happened")
	}
	for _, path := range []string{"/admin/forms", a.to} {
		if page := must(t, v.get(path), 200); strings.Contains(page.words, "Rule added.") {
			t.Errorf("GRD-AC16 %s, opened later, still says it", path)
		}
	}
}

// TestTheDefaultPasswordWarning is GRD-AC16, shell.nav.8.
func TestTheDefaultPasswordWarning(t *testing.T) {
	t.Parallel()
	const warning, link = "The default password is still in use.", "Change it now"
	r, _ := testRouter(t)
	v := admin(t, r)
	every := func(want bool) {
		t.Helper()
		for _, place := range menuPlaces {
			_, path, _ := strings.Cut(place, " /")
			page := must(t, v.get("/"+path), 200)
			if got := strings.Contains(page.words, warning); got != want {
				t.Errorf("GRD-AC16 /%s warns: %v, want %v", path, got, want)
			}
			if got := strings.Contains(page.words, link); got != want {
				t.Errorf("GRD-AC16 /%s says %q: %v, want %v", path, link, got, want)
			}
		}
	}
	every(true)
	must(t, v.post("/admin/account/password", url.Values{
		"current_password": {"admin"}, "new_password": {"a long password"}, "confirm_password": {"a long password"}}), 302)
	must(t, v.signIn(v.get("/admin/login"), "admin", "a long password"), 302)
	every(false)
}

// TestABrowserFromBeforeTheNewNameSignsInOnceMore is GRD-D5.
func TestABrowserFromBeforeTheNewNameSignsInOnceMore(t *testing.T) {
	t.Parallel()
	r, s := testRouter(t)
	owner := admin(t, r)
	fill(t, owner, s)
	message := regexp.MustCompile(`/admin/forms/[^/"]+/submissions/[0-9a-f-]{36}`).
		FindString(must(t, owner.get("/admin/search?q=order+13"), 200).body)
	if message == "" {
		t.Fatal("no message to open")
	}
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.CreateSession(person.ID, 24*time.Hour) // still good on the server
	if err != nil {
		t.Fatal(err)
	}

	v := newVisitor(t, r)
	v.hold(oldname.SessionCookie, old)
	sent := httptest.NewRecorder()
	flash.Set(sent, strings.Repeat("a", 32), "success", "From before the upgrade.")
	v.hold(oldname.FlashCookie, sent.Result().Cookies()[0].Value)

	asked := v.get(message)
	if asked.status != http.StatusFound || !strings.HasPrefix(asked.to, "/admin/login") {
		t.Fatalf("GRD-D5 with the old cookie the message answers %d, to %q; want the sign-in page", asked.status, asked.to)
	}
	in := v.signIn(must(t, v.get(asked.to), 200), "admin", "admin")
	if in.status != http.StatusFound || in.to != message {
		t.Fatalf("GRD-D5 after signing in: %d, to %q, want the message it asked for, %s", in.status, in.to, message)
	}
	page := must(t, v.get(in.to), 200)
	if !strings.Contains(page.words, "Please call me about order 13") {
		t.Errorf("GRD-D5 the page after signing in is not the message")
	}
	if strings.Contains(page.words, "From before the upgrade.") {
		t.Errorf("GRD-D5 a notice kept under the old name is shown")
	}
	session := v.cookie("formward_session")
	if session == "" {
		t.Fatal("GRD-D5 no cookie named formward_session after signing in")
	}

	if out := v.post("/admin/logout", nil); out.status != http.StatusFound || out.to != "/admin/login" {
		t.Errorf("GRD-D5 signing out answers %d, to %q", out.status, out.to)
	}
	if v.cookie(oldname.SessionCookie) != old {
		t.Fatal("the old cookie is gone, so the next page proves nothing")
	}
	if next := v.get("/admin"); next.status != http.StatusFound || !strings.HasPrefix(next.to, "/admin/login") {
		t.Errorf("GRD-D5 after signing out the next page answers %d, to %q; want the sign-in page", next.status, next.to)
	}
	if _, err := s.GetSession(session); err == nil {
		t.Error("GRD-D5 the session still works on the server after signing out")
	}
}

// TestSigningIn is GRD-AC17, through the real routes.
func TestSigningIn(t *testing.T) {
	t.Parallel()

	t.Run("an app that asks for access gets its answer after a wrong password", func(t *testing.T) {
		t.Parallel()
		r, _ := oauthRouter(t, site, true)
		v := newVisitor(t, r)
		reg := v.send(httptest.NewRequest("POST", site+"/oauth/register",
			strings.NewReader(`{"client_name":"Assistant","redirect_uris":["http://127.0.0.1:9/callback"]}`)))
		must(t, reg, http.StatusCreated)
		var app struct {
			ID string `json:"client_id"`
		}
		if err := json.Unmarshal([]byte(reg.body), &app); err != nil {
			t.Fatal(err)
		}
		request := "/oauth/authorize?" + url.Values{"response_type": {"code"}, "client_id": {app.ID}, "state": {"a&b"},
			"redirect_uri": {"http://127.0.0.1:9/callback"}, "code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}}.Encode()

		wrong := v.signIn(must(t, v.get(must(t, v.get(request), 302).to), 200), "admin", "wrong")
		again := must(t, v.get(must(t, wrong, 302).to), 200)
		if !strings.Contains(again.words, "Invalid username or password.") {
			t.Errorf("GRD-AC17 the page after a wrong password does not say so")
		}
		in := must(t, v.signIn(again, "admin", "admin"), 302)
		if in.to != request {
			t.Fatalf("GRD-AC17 after signing in the browser goes to %q\nwant the app's request %q", in.to, request)
		}
		if page := must(t, v.get(in.to), 200); !strings.Contains(page.words, "Assistant") {
			t.Errorf("GRD-AC17 the page is not the app's request: %.200s", page.words)
		}
	})

	for name, next := range map[string]string{
		"another website":                 "https://evil.example/admin",
		"another website, no scheme":      "//evil.example/",
		"another website, by a backslash": `/\evil.example`,
		"another website, by two":         `\\evil.example`,
		"another website, coded":          "/%5cevil.example",
		"another website, after a tab":    "/\t/evil.example",
		"another website, by a script":    "javascript:alert(1)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _ := testRouter(t)
			v := newVisitor(t, r)
			page := must(t, v.get("/admin/login?next="+url.QueryEscape(next)), 200)
			if strings.Contains(page.body, "evil.example") || strings.Contains(page.body, "alert(1)") {
				t.Errorf("GRD-AC17 the sign-in page carries %q along", next)
			}
			if in := v.signIn(page, "admin", "admin"); in.to != "/admin/forms" {
				t.Errorf("GRD-AC17 after signing in the browser goes to %q, want /admin/forms", in.to)
			}
		})
	}
}

// TestAnAddressThatDoesNotExist is GRD-AC25.
func TestAnAddressThatDoesNotExist(t *testing.T) {
	t.Parallel()
	r, _ := testRouter(t)
	for who, v := range map[string]*visitor{"a visitor": newVisitor(t, r), "a person signed in": admin(t, r)} {
		for _, path := range []string{
			"/zz-marker",
			"/admin/zz-marker",
			"/zz-marker%3Cscript%3Ealert(1)%3C%2Fscript%3E",
			"/zz-marker?q=%22%3E%3Cimg%20src=x%20onerror=alert(1)%3E",
			"/zz-marker/<b>bold</b>",
		} {
			req := httptest.NewRequest("GET", site+"/", nil)
			req.URL.Path, _ = url.PathUnescape(strings.SplitN(path, "?", 2)[0])
			_, req.URL.RawQuery, _ = strings.Cut(path, "?")
			req.RequestURI = path
			a := v.send(req)
			if a.status != http.StatusNotFound || !strings.Contains(a.words, "Page not found") {
				t.Errorf("GRD-AC25 %s at %s: %d %.120q, want 404 and \"Page not found\"", who, path, a.status, a.words)
			}
			for _, bit := range []string{"zz-marker", "alert(1)", "bold"} {
				if strings.Contains(a.body, bit) {
					t.Errorf("GRD-AC25 %s at %s: the page has %q of the address", who, path, bit)
				}
			}
			if !slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "a" && el.attr("href") == "/admin" }) {
				t.Errorf("GRD-AC25 %s at %s: no way back to the app", who, path)
			}
		}
	}
}

// TestTheThankYouPageIsTheVisitorsOwn is GRD-AC29 (GRD-D9): no name of the
// product on it, or in what it is made of.
func TestTheThankYouPageIsTheVisitorsOwn(t *testing.T) {
	t.Parallel()
	r, _ := testRouter(t)
	page := must(t, newVisitor(t, r).get("/success"), 200)
	if !strings.Contains(strings.ToLower(page.words), "came through") {
		t.Errorf("GRD-AC29 the page does not say that the message came through: %q", page.words)
	}
	if strings.Contains(strings.ToLower(page.body), "formward") {
		t.Errorf("GRD-AC29 the page has the name Formward, in its title: %v", strings.Contains(strings.ToLower(page.body[:strings.Index(page.body, "</title>")]), "formward"))
	}
	for _, el := range page.elements {
		if el.name == "a" {
			t.Errorf("GRD-AC29 the page sends the visitor to %q", el.attr("href"))
		}
	}
}
