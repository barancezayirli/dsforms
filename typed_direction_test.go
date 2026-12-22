package main

import (
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// rtl begins everything that a person typed in the test below: words that are
// read from right to left. What follows it says what it is.
const rtl = "שלום "

var typedWord = regexp.MustCompile(rtl + `(\w+)`)

// withItsDirection reads a page and says which typed texts take the direction of
// the page instead of their own, and which it shows.
//
// A text has its own when the nearest element around it that says anything about
// direction says "auto" (a <bdi> does by itself), and when the first letter in
// that element is the text's own: a browser goes by the first letter. What stands
// in an element with a direction of its own does not count for the one around it.
func withItsDirection(t *testing.T, a answer) (wrong []string, shown map[string]bool) {
	t.Helper()
	source := regexp.MustCompile(`(?s)<!--.*?-->|<script\b.*?</script>|<!DOCTYPE[^>]*>`).ReplaceAllString(a.body, "")
	if !strings.Contains(source, "<body") { // a piece of a page
		source = "<html><body>" + source + "</body></html>"
	}
	page, err := postbox.Parse(source)
	if err != nil {
		t.Fatalf("%s: %v", a.path, err)
	}
	shown = map[string]bool{}
	directed := func(el *postbox.Page) bool { _, has := el.Attrs["dir"]; return has || el.Name == "bdi" }
	auto := func(el *postbox.Page) bool {
		dir, has := el.Attrs["dir"]
		return dir == "auto" || !has && el.Name == "bdi"
	}
	var firstLetter func(el *postbox.Page) rune
	firstLetter = func(el *postbox.Page) rune {
		for _, r := range el.Data {
			if unicode.IsLetter(r) {
				return r
			}
		}
		for _, kid := range el.Kids {
			if !directed(kid) {
				if r := firstLetter(kid); r != 0 {
					return r
				}
			}
		}
		return 0
	}
	var walk func(el, around *postbox.Page)
	walk = func(el, around *postbox.Page) {
		if el.Name == "title" { // the browser's own line, not the page's
			return
		}
		if directed(el) {
			around = el
		}
		text := el.Data
		if el.Name == "input" && !slices.Contains([]string{"hidden", "checkbox", "radio"}, el.Attrs["type"]) {
			text = el.Attrs["value"]
		}
		for _, m := range typedWord.FindAllStringSubmatch(text, -1) {
			shown[m[1]] = true
			ok := around != nil && auto(around)
			if ok && el.Name != "input" {
				ok = unicode.Is(unicode.Hebrew, firstLetter(around))
			}
			if !ok {
				wrong = append(wrong, m[1]+", in "+strings.Join(strings.Fields(text), " "))
			}
		}
		for _, kid := range el.Kids {
			walk(kid, around)
		}
	}
	walk(page, nil)
	return wrong, shown
}

func TestWhatPeopleTypedHasItsOwnDirectionOnEveryAdminPage(t *testing.T) { // GRD-AC27, GRD-AC28, decided for T13
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	form := newID(t, v.post("/admin/forms/new", url.Values{"name": {rtl + "form"}}), `^/admin/forms/([^/]+)/edit$`)
	list := newID(t, v.post("/admin/waitlists/new", url.Values{"name": {rtl + "waitlist"}, "confirm_subject": {rtl + "confirmation"}, "confirm_body": {rtl + "text"}}), `^/admin/waitlists/([^/]+)/edit$`)
	stranger := newVisitor(t, r)
	for _, message := range []string{rtl + "message", rtl + `held <a href="http://example.com/offer">look</a>`} {
		req := httptest.NewRequest("POST", site+"/f/"+form, strings.NewReader(url.Values{
			"name": {rtl + "sender"}, "email": {"dana@example.com"}, "message": {message}, rtl + "field": {rtl + "value"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		must(t, stranger.send(req), 302)
	}
	must(t, stranger.post("/w/"+list, url.Values{"email": {"dana@example.com"}, "name": {rtl + "joined"}}), 302)
	must(t, v.post("/admin/waitlists/"+list+"/broadcast", url.Values{"subject": {rtl + "subject"}, "body": {rtl + "letter"}}), 302)
	must(t, v.post("/admin/rules", url.Values{"kind": {"allow"}, "type": {"email"}, "value": {"dana@example.org"}, "note": {rtl + "note"}}), 303)
	must(t, v.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"keyword"}, "value": {rtl + "keyword"}}), 303)
	must(t, v.post("/admin/tokens", url.Values{"name": {rtl + "token"}, "scopes": {"read"}, "reach": {"listed"}, "form_ids": {form}}), 200)
	if err := s.CreateUser(rtl+"user", "a long password"); err != nil {
		t.Fatal(err)
	}
	app, err := s.CreateOAuthClient(rtl+"app", []string{"http://127.0.0.1:9/callback"}, []string{"authorization_code", "refresh_token"})
	if err != nil {
		t.Fatal(err)
	}
	code, err := s.CreateAuthCode(store.AuthCode{ClientID: app.ID, UserID: theAdmin(t, s).ID, RedirectURI: "http://127.0.0.1:9/callback", CodeChallenge: "x", Scopes: []string{"read"}, FormIDs: []string{form}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExchangeAuthCode(code, func(store.AuthCode) bool { return true }); err != nil {
		t.Fatal(err)
	}

	said, all := map[string]bool{}, map[string]bool{}
	look := func(where string, a answer) {
		wrong, shown := withItsDirection(t, a)
		for kind := range shown {
			all[kind] = true
		}
		for _, one := range wrong {
			if at := regexp.MustCompile(`[0-9a-f-]{36}|\?.*`).ReplaceAllString(where, "") + one; !said[at] { // each place once, not once for every row
				said[at] = true
				t.Errorf("%s: typed text takes the direction of the page: %s", where, one)
			}
		}
	}
	message := regexp.MustCompile(`/(?:submissions|quarantine)/[0-9a-f-]{36}$`)
	eachPage(t, v, func(path, _ string, a answer) {
		if !strings.Contains(a.body, "</html>") {
			return // a file
		}
		look(path, a)
		if message.MatchString(path) {
			look(path+" beside its list", opened(v, path))
		}
	})
	look("the search", must(t, v.get("/admin/search?q="+url.QueryEscape(rtl+"message")), 200))
	asks := strings.Replace(askForAccess(t, v), "client_id=", "client_id="+app.ID+"&was=", 1)
	look("letting an app in", must(t, v.get(asks), 200))
	// And typed again, after a mistake.
	bad := url.Values{"redirect": {"nowhere"}}
	look("a new waitlist with a mistake", v.post("/admin/waitlists/new", merged(bad, url.Values{"name": {rtl + "again"}, "confirm_subject": {rtl + "again"}, "confirm_body": {rtl + "again"}})))
	look("a form's settings with a mistake", v.post("/admin/forms/"+form+"/edit", merged(bad, url.Values{"name": {rtl + "again"}})))
	look("an email with a mistake", v.post("/admin/waitlists/"+list+"/broadcast", url.Values{"subject": {rtl + "again"}, "body": {""}}))
	look("a new user with a mistake", v.post("/admin/users/new", url.Values{"username": {rtl + "again"}, "password": {"short"}, "confirm_password": {"short"}}))
	look("a new token with a mistake", v.post("/admin/tokens", url.Values{"name": {rtl + "again"}, "reach": {"all"}}))

	for _, kind := range []string{"form", "waitlist", "confirmation", "text", "message", "held", "sender", "field", "value", "subject", "letter", "note", "keyword", "token", "user", "app", "again"} {
		if !all[kind] {
			t.Errorf("no page showed what was typed as %q: this test looks past it", kind)
		}
	}
}

// newID is the id in the address that an answer leads to.
func newID(t *testing.T, a answer, pattern string) string {
	t.Helper()
	m := regexp.MustCompile(pattern).FindStringSubmatch(must(t, a, 302).to)
	if m == nil {
		t.Fatalf("%s leads to %q", a.path, a.to)
	}
	return m[1]
}

func merged(a, b url.Values) url.Values {
	out := url.Values{}
	for _, from := range []url.Values{a, b} {
		for name, values := range from {
			out[name] = values
		}
	}
	return out
}

// The test above is only as good as its reader, so here is what it must and must
// not let through.
func TestTheReaderOfDirectionsKnowsWhoseATextIs(t *testing.T) {
	t.Parallel()
	for markup, ok := range map[string]bool{
		`<p dir="auto">שלום x</p>`:                                   true,
		`<p><bdi>שלום x</bdi></p>`:                                   true,
		`<p>Form <bdi>שלום x</bdi> it is</p>`:                        true,
		`<p dir="auto"><b>1</b> <span>שלום x</span></p>`:             true,
		`<p dir="auto"><span dir="ltr">New</span> <b>שלום x</b></p>`: true,
		`<input type="text" dir="auto" value="שלום x">`:              true,
		`<textarea dir="auto">שלום x</textarea>`:                     true,
		`<input type="hidden" value="שלום x"><title>שלום x</title>`:  true,
		`<p>שלום x</p>`:                                              false,
		`<p dir="auto">Form שלום x</p>`:                              false,
		`<p dir="auto"><b>Form</b> <span>שלום x</span></p>`:          false,
		`<p dir="auto"><span dir="ltr">שלום x</span></p>`:            false,
		`<p dir="rtl">שלום x</p>`:                                    false,
		`<p dir="auto"><b>שלום x</b></p><i>שלום x</i>`:               false,
		`<input type="text" value="שלום x">`:                         false,
	} {
		if wrong, _ := withItsDirection(t, answer{body: markup}); (len(wrong) == 0) != ok {
			t.Errorf("%s: right is %v, and it finds %q", markup, ok, wrong)
		}
	}
}
