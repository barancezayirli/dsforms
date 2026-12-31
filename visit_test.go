package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html/template"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/roles"
	accounts "github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/internal/website"
)

// site is where the visits happen: https, so that a browser sends the cookies.
const site = "https://example.com"

// visitor is one browser: it keeps its cookies, and follows no redirect until
// it is told to.
type visitor struct {
	t    *testing.T
	r    http.Handler
	jar  *cookiejar.Jar
	root string // of the organization whose app they open, or "" (root_test.go)
}

// answer is what a page answered, read as a browser reads it.
type answer struct {
	path     string
	status   int
	to       string // where it sends the browser
	header   http.Header
	cookies  []*http.Cookie
	body     string
	elements []element
	words    string
	posted   bool // it answers a form that was sent
}

func newVisitor(t *testing.T, r http.Handler) *visitor {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &visitor{t: t, r: r, jar: jar}
}

// lostBreak is where a page has a <wbr> that is no element, or "": written out for people to read,
// or in an attribute. It goes by the few places that have one, as every page of every test is
// looked at: one expression over the whole page takes most of a test's time with the race detector.
func lostBreak(page string) string {
	for from := 0; ; {
		i := strings.Index(page[from:], "wbr")
		if i < 0 {
			return ""
		}
		i += from
		from = i + len("wbr")
		for _, less := range []string{"&lt;", "&#60;", "&amp;lt;"} {
			if strings.HasSuffix(page[:i], less) {
				return page[i-len(less) : from]
			}
		}
		if !strings.HasSuffix(page[:i], "<") || !strings.HasPrefix(page[from:], ">") {
			continue
		}
		// In an attribute, where a tag is still open and so is what its last quote began.
		tag := strings.LastIndexAny(page[:i-1], "<>")
		if tag < 0 || page[tag] != '<' || page[tag+1] < 'a' || page[tag+1] > 'z' {
			continue
		}
		if quote := strings.LastIndexByte(page[tag:i], '"'); quote > 2 && page[tag+quote-1] == '=' {
			return page[tag : from+1]
		}
	}
}

// TestALostBreakIsSeenWhereverItStands: as one expression says it, which is what it stands for, on
// pages made of whatever could stand around one.
func TestALostBreakIsSeenWhereverItStands(t *testing.T) { // GRD-AC32
	t.Parallel()
	says := regexp.MustCompile(`&(?:lt|#60|amp;lt);wbr|<[a-z][^<>]*="[^"<>]*<wbr>`)
	pieces := []string{"&lt;", "&#60;", "&amp;lt;", "&amp;", "wbr", "wbr>", "<wbr>", "<wbr/>", "</wbr>", "<", ">", "<a ", "<A ", "</a", "a", " href=", "=", `"`, `="`, "word "}
	random, lost := rand.New(rand.NewPCG(1, 2)), 0
	const pages = 50_000
	for range pages {
		var page strings.Builder
		for range 2 + random.IntN(9) {
			page.WriteString(pieces[random.IntN(len(pieces))])
		}
		got, want := lostBreak(page.String()) != "", says.MatchString(page.String())
		if got != want {
			t.Fatalf("GRD-AC32 a lost break is seen in %q: %v, want %v", page.String(), got, want)
		}
		if got {
			lost++
		}
	}
	if lost < pages/20 || lost > pages/2 {
		t.Errorf("%d of %d pages have one, so this tests little", lost, pages)
	}
}

func (v *visitor) send(req *http.Request) answer {
	v.t.Helper()
	at := &url.URL{Scheme: "https", Host: "example.com", Path: cmp.Or(req.URL.Path, "/")}
	for _, c := range v.jar.Cookies(at) {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	v.r.ServeHTTP(w, req)
	v.jar.SetCookies(at, w.Result().Cookies())
	a := answer{path: req.URL.RequestURI(), status: w.Code, to: w.Header().Get("Location"), header: w.Header(), cookies: w.Result().Cookies(), body: w.Body.String(), posted: req.Method == http.MethodPost}
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || strings.HasPrefix(strings.TrimSpace(a.body), "<!DOCTYPE") {
		if at := lostBreak(a.body); at != "" {
			v.t.Errorf("GRD-AC32 %s shows or hides where a line may end: %.120q", a.path, at)
		}
		a.body = strings.ReplaceAll(a.body, "<wbr>", "") // where a line may end: nobody reads or copies it
		a.elements, a.words = readHTML(a.body)
	}
	astcheck.Seen(v.t, 0, a.path, a.wentWrong())
	return a
}

// wentWrong says in what an answer is not the one that somebody who takes a step waits for, or
// "": it is an error, asks for a sign-in, or says that something was not done.
func (a answer) wentWrong() string {
	for _, c := range a.cookies {
		if text, ok := flash.Unseal(strings.Repeat("a", 32), c.Value); ok && c.Name == flash.CookieName && strings.HasPrefix(text, "error:") {
			return "is told " + strings.TrimPrefix(text, "error:")
		}
	}
	at := strings.Index(a.body, `class="field-error"`)
	switch {
	case a.status >= 400:
		return "is answered " + strconv.Itoa(a.status)
	case strings.Contains(a.to, "/admin/login") && !strings.HasSuffix(a.path, "/admin/logout"):
		return "is asked to sign in"
	case at >= 0:
		_, says := readHTML("<span " + strings.SplitN(a.body[at:], "</span>", 2)[0] + "</span>")
		return "is told at a field " + says
	case a.posted && a.elements != nil && !strings.Contains(a.words, "Check your email"): // whatever else is done leads on
		return "is a page again: " + mainOf(a).words
	}
	return ""
}

func (v *visitor) get(path string) answer {
	v.t.Helper()
	return v.send(httptest.NewRequest("GET", site+withoutPlace(path), nil))
}

// withoutPlace is what a browser asks the server for: an address without the place on
// its page.
func withoutPlace(path string) string {
	path, _, _ = strings.Cut(path, "#")
	return path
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
	return v.post(v.root+"/admin/login", form)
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

// holdFromBefore gives the browser the two cookies it has from before the new
// name: a session the server still knows, which is returned, and a notice.
func (v *visitor) holdFromBefore(s *store.Store) string {
	v.t.Helper()
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		v.t.Fatal(err)
	}
	session, err := s.CreateSession(person, 24*time.Hour)
	if err != nil {
		v.t.Fatal(err)
	}
	v.hold(auth.OldCookieName, session)
	sent := httptest.NewRecorder()
	flash.Set(sent, strings.Repeat("a", 32), "", "success", "From before the upgrade.")
	v.hold(flash.OldCookieName, sent.Result().Cookies()[0].Value)
	return session
}

// admin is a browser signed in as the first person of the install.
func admin(t *testing.T, r http.Handler) *visitor {
	t.Helper()
	return adminAt(t, r, "")
}

// adminAt is admin for the app of the organization at root.
func adminAt(t *testing.T, r http.Handler, root string) *visitor {
	t.Helper()
	v := newVisitor(t, r)
	v.root = root
	if a := v.signIn(v.get(root+"/admin/login"), "admin", "admin"); a.status != http.StatusFound || a.to != root+"/admin/forms" {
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
// it, a rule, a token, a second person, an app that is connected, and a freebie
// that everybody who wrote got, by an email that failed for one of them.
func fill(t *testing.T, v *visitor, s *store.Store) {
	t.Helper()
	form := newID(t, v.post("/admin/forms/new", url.Values{"name": {"Contact"}}), `^/admin/forms/([^/]+)/connect$`)
	must(t, v.post("/admin/forms/new", url.Values{"name": {"Quiet"}}), 302)
	givesFile(t, s, form, "list.pdf", priceList)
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
	theEmailIs(t, s.DB(), "done", "")
	if n := value(t, s.DB(), "UPDATE runs SET state = 'failed', why = 'tries' WHERE kind = 'freebie' AND submission_id = (SELECT submission_id FROM gifts WHERE email = 'jane13@example.com') RETURNING 1"); n != "1" {
		t.Fatalf("%q emails failed, want one", n)
	}
	if _, err := s.AddStep(store.Step{FormID: form, Kind: store.StepWebhook, Target: "https://hooks.example/a"}); err != nil { // off: nothing is called
		t.Fatal(err)
	}
	list := newID(t, v.post("/admin/waitlists/new", url.Values{"name": {"Launch"}}), `^/admin/waitlists/([^/]+)/edit$`)
	must(t, stranger.post("/w/"+list, url.Values{"email": {"signup@example.com"}}), 302)
	must(t, sendsLetter(t, v, v.get("/admin/waitlists/"+list+"/broadcast"), url.Values{"subject": {"News"}, "body": {"We open soon."}}), 302)
	must(t, v.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"blocked@example.com"}}), 303)
	must(t, said(t, v, v.post("/admin/tokens", url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"all"}})), 200)
	if err := s.CreateUser("jonas", "a long password"); err != nil {
		t.Fatal(err)
	}
	v.get("/admin") // The notice of the last action is shown here, and is gone.
}

// askForAccess registers an app, and returns the address of the page where it
// asks the person for access.
func askForAccess(t *testing.T, v *visitor) string {
	t.Helper()
	reg := v.send(httptest.NewRequest("POST", site+"/oauth/register",
		strings.NewReader(`{"client_name":"Assistant","redirect_uris":["http://127.0.0.1:9/callback"]}`)))
	must(t, reg, http.StatusCreated)
	var app struct {
		ID string `json:"client_id"`
	}
	if err := json.Unmarshal([]byte(reg.body), &app); err != nil {
		t.Fatal(err)
	}
	return "/oauth/authorize?" + url.Values{"response_type": {"code"}, "client_id": {app.ID}, "state": {"a&b"},
		"redirect_uri": {"http://127.0.0.1:9/callback"}, "code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}}.Encode()
}

// later is what no page may show yet (GRD-R15).
var later = regexp.MustCompile(`(?i)\b(?:plans?|organi[sz]ations?|forgot your password|create an account)\b`)

// menuPlaces are the places of the menu, in its order (GRD-AC39).
var menuPlaces = []string{"Home /admin", "Forms /admin/forms", "Waitlists /admin/waitlists", "Quarantine /admin/quarantine",
	"Filter rules /admin/rules", "Users /admin/users", "API tokens /admin/tokens", "Agent skills /admin/skills", "Settings /admin/settings/branding", "Backups /admin/backups"}

// asAVisitorGetsIt are the pages that show the owner what a visitor gets, and nothing beside it: the
// page of thanks with a freebie, and its email.
var asAVisitorGetsIt = regexp.MustCompile(`^/admin/forms/[^/]+/freebie(?:\?see=1|/email)$`)

// menu returns the places in the first <nav> of a page as "name address", and
// the number beside each that has one, by its name.
func menu(a answer) (places []string, counts map[string]string) {
	counts = map[string]string{}
	_, nav, _ := strings.Cut(a.body, "<nav")
	nav, _, _ = strings.Cut(nav, "</nav>")
	for _, link := range linksIn("<nav" + nav) {
		name := strings.TrimSpace(strings.TrimRight(link.words, "0123456789 "))
		if n := strings.TrimSpace(strings.TrimPrefix(link.words, name)); n != "" {
			counts[name] = n
		}
		places = append(places, name+" "+link.attr("href"))
	}
	return places, counts
}

// linkOn is a link with the words in it.
type linkOn struct {
	element
	words string
}

// linksIn are the links of a page or a part of one, in its order.
func linksIn(text string) (all []linkOn) {
	for _, link := range strings.Split(text, "<a ")[1:] {
		link, _, _ = strings.Cut("<a "+link, "</a>")
		els, words := readHTML(link)
		all = append(all, linkOn{els[0], words})
	}
	return all
}

// eachPage opens the whole app from the first page, as a person who follows every
// link there is, and hands over each address that answered with the page that
// linked to it. It returns how many it opened.
func eachPage(t *testing.T, v *visitor, look func(path, linkedFrom string, a answer)) int {
	t.Helper()
	pages, _ := eachPageOf(t, v, func(string) bool { return true }, look)
	return pages
}

// isOfTheWebsite says that an address is one of the hosted service's website, which speaks to whoever reads it and not to
// whoever is signed in. "/" is the app's for them, and leads there.
func isOfTheWebsite(path string) bool {
	return slices.ContainsFunc(website.Pages, func(page website.Page) bool { return page.Path == withoutQuery(path) })
}

// eachPageOf is eachPage for the addresses that open wants. linked are all that some page
// it opened links to, opened or not. The website begins where the app links to it: such a
// page has to answer, and is neither handed over nor counted, nor are its links followed.
func eachPageOf(t *testing.T, v *visitor, open func(path string) bool, look func(path, linkedFrom string, a answer)) (pages int, linked []string) {
	t.Helper()
	from := map[string]string{v.root + "/admin": "the start", v.root + "/admin/login": "the start", "/success": "the start"}
	next := slices.Sorted(maps.Keys(from))
	const most = 500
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
		if a.to == "" && isOfTheWebsite(path) {
			pages--
			continue
		}
		look(path, from[path], a)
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
				if open(u.String()) {
					next = append(next, u.String())
				}
			}
		}
		if a.to != "" {
			follow(a.to)
			continue
		}
		for _, el := range a.elements {
			switch {
			case el.name == "a" && el.attr("href") != "", el.name == "link":
				follow(el.attr("href"))
			case (el.name == "script" || el.name == "img") && el.attr("src") != "":
				follow(el.attr("src"))
			case el.name == "form" && !strings.EqualFold(el.attr("method"), "post"):
				follow(el.attr("action"))
			}
		}
	}
	return pages, slices.Sorted(maps.Keys(from))
}

// routeOf is the route that answers an address, or "" when none does.
func routeOf(r chi.Routes, method, path string) string {
	rctx := chi.NewRouteContext()
	if !r.Match(rctx, method, withoutQuery(path)) {
		return ""
	}
	return rctx.RoutePattern()
}

func withoutQuery(path string) string {
	path, _, _ = strings.Cut(path, "?")
	return path
}

// targetOf is where a form on a page sends to, or "" when that can't be read.
func targetOf(path string, form element) string {
	at, err := url.Parse(path)
	if err != nil {
		return ""
	}
	to, err := at.Parse(form.attr("action"))
	if err != nil {
		return ""
	}
	return to.RequestURI()
}

// TestEveryLinkOnEveryPageLeadsSomewhere walks the whole app from the first
// page, as a person who follows every link there is.
func TestEveryLinkOnEveryPageLeadsSomewhere(t *testing.T) {
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	fill(t, v, s)
	inUse := value(t, s.DB(), "SELECT form_id FROM submissions WHERE is_held = 0 LIMIT 1")
	missedTwenty(t, s, inUse)
	agentAdds(t, s, inUse, "sales lead", "webhook "+ordersHook)
	linkWaits(t, s, inUse, newGuide)

	opened := map[string]bool{} // the routes that were
	pages := eachPage(t, v, func(path, from string, a answer) {
		route := routeOf(r, "GET", path)
		if route == "" {
			t.Errorf("GRD-R15 %s, linked from %s, is no page", path, from)
		}
		opened[route] = true
		for _, el := range a.elements {
			if a.to != "" || el.name != "form" || !strings.EqualFold(el.attr("method"), "post") {
				continue
			}
			if to := targetOf(path, el); to == "" || routeOf(r, "POST", to) == "" {
				t.Errorf("GRD-R15 a button on %s sends to %q, which is nowhere", path, el.attr("action"))
			}
		}
		if a.to != "" || a.elements == nil || strings.HasPrefix(path, "/static/") {
			return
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
			want := menuPlaces
			if asAVisitorGetsIt.MatchString(path) {
				want = nil
			}
			if places, _ := menu(a); !slices.Equal(places, want) {
				t.Errorf("GRD-AC39 the menu of %s is %q\nwant %q", path, places, want)
			}
		}
	})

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
			for _, words := range []string{"That page does not exist, or the form endpoint has been deleted.", "Back to the admin"} {
				if !strings.Contains(a.words, words) {
					t.Errorf("GRD-AC25 %s at %s: the page of an install does not say %q: %q", who, path, words, a.words)
				}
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

// TestEveryPageThatBreaksSaysSomethingWentWrong is GRD-AC25 for each page of
// handler.Pages and each piece for the side panel, through its own address: with
// its template broken half way, the whole answer is the error page, and why is
// in the log alone. Not parallel, since the log is one for the whole program.
func TestEveryPageThatBreaksSaysSomethingWentWrong(t *testing.T) {
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	r, s := oauthRouterWith(t, site, true, templates)
	v := admin(t, r)
	fill(t, v, s)
	// Nobody said what who signs in here may do, so a page that asks is not theirs.
	nothing, _ := testRouterWith(t, func(d *serverDeps) { d.templates, d.everyone = templates, roles.Who{} })
	keptOut := admin(t, nothing)
	find := func(path, pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern).FindString(must(t, v.get(path), 200).body)
		if m == "" {
			t.Fatalf("%s has no %s", path, pattern)
		}
		return m
	}
	const id = `[0-9a-f-]{36}`
	message := find("/admin/search?q=order+13", `/admin/forms/`+id+`/submissions/`+id)
	form, _, _ := strings.Cut(message, "/submissions/")
	step := find(form+"/after", form+`/after/`+id)
	held := find("/admin/quarantine", `/admin/quarantine\?sel=`+id)
	missedTwenty(t, s, strings.TrimPrefix(form, "/admin/forms/"))
	agentAdds(t, s, strings.TrimPrefix(form, "/admin/forms/"), "", "webhook "+ordersHook)
	list := find("/admin/waitlists", `/admin/waitlists/`+id)
	email := find(list+"/broadcast", list+`/broadcasts/`+id)
	onList := strings.TrimPrefix(list, "/admin/waitlists/")
	people, err := s.ListEntries(onList)
	if err != nil || len(people) == 0 {
		t.Fatalf("on the waitlist are %d people, %v", len(people), err)
	}
	leaves := leaveLink(t, s, onList, people[0].Email)

	// The pages that only the hosted service has are asked of one, by somebody there.
	// One of them has a Stripe, as the pages of paying need.
	shop := aCounter(t, time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC), func(d *hostedDeps) { d.templates = templates })
	payer := shop.owner()
	// And in one of them somebody pays, as the pages of another plan need.
	paying := aPayerAt(t, midMarch(), func(d *hostedDeps) { d.templates = templates }, "small")
	changer := paying.owner()
	// And in one a payment is missing, as the page that puts it right needs.
	failing := aCounter(t, time.Date(2027, 1, 22, 12, 0, 0, 0, time.UTC), func(d *hostedDeps) { d.templates = templates })
	failing.beginsToPay(stripetest.Good, "small")
	failing.paysNextWith(stripetest.Refused)
	failing.goesTo(time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	owes := failing.forYears(failing.ada)
	const service = "hosted:"
	theirs := theService(t, func(d *hostedDeps) { d.templates = templates; withOwner(d) })
	stranger := theirs.browser()
	link, err := theirs.main.CreateLink(accounts.Link{UserID: theirs.ada.ID, For: accounts.ResetPassword, Email: theirs.ada.Username, Until: theirs.now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	reset := "/reset/" + link
	owner := theirs.as(theirs.ada, theirs.acme)
	inNone := theirs.browser()
	inNone.signsIn(theirs.jon.Username, theirPassphrase)
	raw, _, err := theirs.main.CreateInvite(accounts.Invite{Organization: theirs.acme, Email: "ivy@people.example", Role: accounts.Member, By: theirs.ada.ID, Until: theirs.now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	invited := theirs.browser()
	invited.get("/invite/" + raw)
	theirs.suspends(theirs.box) // which nobody else asks for here
	// And in one the terms have changed.
	changed, _, _ := haveChanged(t, func(d *hostedDeps) { d.templates = templates })
	asked := changed.as(changed.ada, changed.acme)

	type ask struct {
		path  string
		form  url.Values // sent, when there is one: the page comes back with what is wrong in it
		piece bool       // for the side panel
		by    *visitor   // who asks, when not v
	}
	page := func(path string) ask { return ask{path: path} }
	piece := func(path string) ask { return ask{path: path, piece: true} }
	sent := func(path string, form url.Values) ask { return ask{path: path, form: form} }
	of := func(path string) []ask { return []ask{{path: owner.root + path, by: owner}} }
	asks := map[string][]ask{
		"home.html":              {page("/admin")},
		"dashboard.html":         {page("/admin/forms")},
		"form_new.html":          {page("/admin/forms/new"), sent("/admin/forms/new", url.Values{"name": {""}})},
		"form_edit.html":         {page(form + "/edit"), sent(form+"/edit", url.Values{"name": {""}})},
		"form_detail.html":       {page(form)},
		"form_step.html":         {page(step), sent(form+"/after/new/email", url.Values{"target": {""}})},
		"form_step_new.html":     {page(form + "/after/new")},
		"recipients.html":        {page(form + "/freebie/recipients")},
		"form_step_twenty.html":  {page(value(t, s.DB(), "SELECT '/admin/forms/' || form_id || '/after/' || id FROM steps WHERE kind = 'twenty'"))},
		"form_step_waits.html":   {page(value(t, s.DB(), "SELECT '/admin/forms/' || form_id || '/after/' || id || '/turn-on' FROM steps WHERE waits = 1"))},
		"twenty.html":            {page("/admin/twenty")},
		"submission_detail.html": {page(message), piece(message)},
		"search.html":            {page("/admin/search?q=order")},
		"quarantine.html":        {page("/admin/quarantine"), piece(held)},
		"rules.html":             {page("/admin/rules")},
		"waitlists.html":         {page("/admin/waitlists")},
		"waitlist_new.html":      {page("/admin/waitlists/new"), sent("/admin/waitlists/new", url.Values{"name": {""}})},
		"waitlist_edit.html":     {page(list + "/edit"), sent(list+"/edit", url.Values{"name": {""}})},
		"waitlist_detail.html":   {page(list)},
		"broadcast_new.html":     {page(list + "/broadcast"), sent(list+"/broadcast", url.Values{"subject": {""}})},
		"broadcast_detail.html":  {page(email)},
		"users.html":             {page("/admin/users")},
		"users_new.html":         {page("/admin/users/new"), sent("/admin/users/new", url.Values{"username": {""}})},
		"account.html":           {page("/admin/account"), sent("/admin/account/password", url.Values{"current_password": {"wrong"}})},
		"tokens.html":            {page("/admin/tokens")},
		"skills.html":            {page("/admin/skills")},
		"token_new.html":         {page("/admin/tokens/new"), piece("/admin/tokens/new"), sent("/admin/tokens", url.Values{"name": {""}})},
		"backups.html":           {page("/admin/backups")},
		"role_no.html":           {{path: "/admin/rules", by: keptOut}},
		"login.html":             {page("/admin/login")},
		"oauth_consent.html":     {page(askForAccess(t, v)), page("/oauth/authorize?client_id=unknown")},
		"service_approve.html":   {{path: theirs.appAt("/service", "Runner").question, by: theirs.as(theirs.ben, theirs.box)}},
		"service_delete.html":    {{path: theirs.asker().asksFor(anOrganization, theirs.acme, theyAsked).at(t), by: theirs.as(theirs.ben, theirs.box)}},
		"success.html":           {page("/success")},
		"thanks.html":            {page("/f/" + strings.TrimPrefix(form, "/admin/forms/") + "/thanks")},
		"public_form.html":       {page("/f/" + strings.TrimPrefix(form, "/admin/forms/") + "/form"), page("/f/gone/form")},
		"form_gone.html":         {sent("/f/gone", url.Values{"message": {"hello"}}), sent("/w/gone", url.Values{"email": {"ada@example.com"}})},
		"leave.html":             {page(leaves)},
		"signup.html":            {page(service + "/signup")},
		"terms.html":             {{path: asked.root + "/admin", by: asked}},
		"forgot.html":            {page(service + "/forgot")},
		"reset.html":             {page(service + reset)},
		"account_state.html":     {sent(service+"/forgot", url.Values{"email": {"ada@people.example"}})},
		"web_home.html":          {page(service + "/")},
		"web_selfhost.html":      {page(service + selfHosting)},
		"web_pricing.html":       {page(service + thePrices)},
		"web_legal.html":         {page(service + "/terms")},
		"web_dontcount.html":     {page(service + "/privacy/dont-count")},
		"404.html":               {page("/no-such-page")},
		"500.html":               {page("/admin")}, // with home.html broken too
		"branding.html":          {page("/admin/settings/branding")},
		"usage_data.html":        {page("/admin/settings/usage")},
		"organization.html":      of("/admin/organization"),
		"organization_new.html":  of("/admin/organizations/new"),
		"suspended_forms.html":   {{path: rootOf(theirs.box) + formsPage, by: theirs.as(theirs.ben, theirs.box)}},
		"members.html":           of("/admin/members"),
		"plan.html":              of("/admin/plan"),
		"plan_choose.html":       {{path: payer.root + "/admin/plan/choose", by: payer}},
		"plan_pay.html":          {{path: payer.root + "/admin/plan/choose/" + shop.product["big"], by: payer}},
		"plan_change.html":       {{path: changer.root + "/admin/plan/choose/" + paying.product["big"], by: changer}},
		"plan_down.html":         {{path: changer.root + "/admin/plan/choose/" + paying.product["start"], by: changer}},
		"plan_extra.html":        {{path: payer.root + "/admin/plan/extras/" + shop.product["mail"], by: payer}},
		"plan_billing.html":      {{path: changer.root + "/admin/plan/payment", by: changer}},
		"plan_fix.html":          {{path: owes.root + "/admin/plan/fix", by: owes}},
		"ask.html":               {{path: owner.root + "/admin/members/" + theirs.mia.ID + "/remove", form: url.Values{"ask": {"first"}}, by: owner}},
		"members_invite.html":    of("/admin/members/invite"),
		"organization_name.html": {{path: "/admin", by: inNone}},
		"invite.html":            {{path: "/invite", by: invited}},
	}

	logged := ownprocess.LogOf(t)
	const half = `<!DOCTYPE html><p>half a page</p>{{index .ZzReason 9}}`
	broken := func(name string) *template.Template {
		return template.Must(template.New(name).Parse(
			half + `{{define "base"}}` + half + `{{end}}{{define "drawer"}}` + half + `{{end}}{{define "held-panel"}}` + half + `{{end}}`))
	}
	for _, p := range handler.Pages {
		if len(asks[p.File]) == 0 {
			t.Errorf("GRD-AC25 %s: give this test the address that shows it", p.File)
		}
		for _, one := range asks[p.File] {
			may, listed := inAFrame[p.File]
			if !listed {
				t.Errorf("T14-6 %s: say in inAFrame whether a website may show it in a frame", p.File)
			}
			whole := maps.Clone(templates)
			templates[p.File] = broken(p.File)
			// What is left when the page for it breaks too is a few words.
			status, words := http.StatusInternalServerError, "Something went wrong"
			switch p.File {
			case "404.html":
				status, words = http.StatusNotFound, "Page not found"
			case "form_gone.html": // the page for it names the product
				status, words = http.StatusNotFound, "not sent"
			case "public_form.html": // the same, in the frame of a website
				words = notShownNow
			case "500.html":
				templates["home.html"], words = broken("home.html"), "internal error"
			}
			logged.Reset()

			method, body := "GET", ""
			if one.form != nil {
				method, body = "POST", one.form.Encode()
			}
			by, path := cmp.Or(one.by, v), one.path
			if rest, there := strings.CutPrefix(path, service); there {
				by, path = stranger, rest
			}
			ask := func() answer {
				req := httptest.NewRequest(method, site+path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if one.piece {
					req.Header.Set("X-Fragment", "1")
				}
				return by.send(req)
			}
			a := ask()
			maps.Copy(templates, whole)

			where := fmt.Sprintf("GRD-AC25 %s broken, %s %s (a piece: %v)", p.File, method, one.path, one.piece)
			framed(t, where, a, p.File == "form_gone.html" || p.File == "public_form.html") // the page for what went wrong is ours
			if a.status != status {
				t.Errorf("%s: status %d, want %d", where, a.status, status)
			}
			if !strings.Contains(a.body, words) {
				t.Errorf("%s: does not say %q: %.120q", where, words, a.body)
			}
			for _, bit := range []string{"half a page", "ZzReason"} {
				if strings.Contains(a.body, bit) {
					t.Errorf("%s: the answer has %q", where, bit)
				}
			}
			if !strings.Contains(logged.String(), "ZzReason") {
				t.Errorf("%s: the log does not say why: %q", where, logged.String())
			}
			if p.File != "500.html" { // nothing shows that one when nothing is broken
				shown := ask()
				framed(t, fmt.Sprintf("%s, %s %s", p.File, method, one.path), shown, may)
				eachIDOnce(t, fmt.Sprintf("%s, %s %s", p.File, method, one.path), shown)
			}
		}
	}
}

// eachIDOnce fails when two things on a page have the same id: a label, an icon or a link then leads to the
// first of them, whichever was meant.
func eachIDOnce(t *testing.T, where string, a answer) {
	t.Helper()
	had := map[string]string{}
	for _, el := range a.elements {
		id := el.attr("id")
		if id == "" {
			continue
		}
		if first, twice := had[id]; twice {
			t.Errorf("D9 %s: the id %q is there twice, of a %s and a %s", where, id, first, el.name)
		}
		had[id] = el.name
	}
	if a.status == http.StatusOK && len(a.elements) == 0 {
		t.Errorf("D9 %s: nothing was read, so this looks at no id", where)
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
		if el.name == "link" && strings.Contains(el.attr("rel"), "icon") && el.attr("href") != "data:," { // that one is none
			t.Errorf("GRD-AC29 the browser tab shows the icon %q", el.attr("href"))
		}
	}
}
