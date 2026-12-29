package main

import (
	"errors"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/leadsto"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// Where a browser is sent on by an address that came with a request or from a setting,
// and what a public address says when something is wrong. The addresses, and what a
// browser makes of a Location header, are in internal/leadsto.

// TestSigningInLeadsOnlyToAPlainAddressOfTheApp is about next, on an install and in an
// organization.
func TestSigningInLeadsOnlyToAPlainAddressOfTheApp(t *testing.T) { // ORG-AC10, ORG-AC29
	t.Parallel()
	front, plain, _ := organizations(t, nil)
	refused := slices.Concat(leadsto.Elsewhere, leadsto.Unplain)
	for what, app := range map[string]struct {
		at               http.Handler
		root             string
		refused, allowed []string
	}{
		"an install":      {plain, "", refused, leadsto.Onsite},
		"an organization": {front, acme, slices.Concat(refused, leadsto.Outside), leadsto.Inside},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			in := func(next string) (page, straight string) {
				v := newVisitor(t, app.at)
				v.root = app.root
				page = v.signIn(must(t, v.get(app.root+"/admin/login?next="+url.QueryEscape(next)), 200), "admin", "admin").to
				return page, v.post(app.root+"/admin/login", url.Values{"username": {"admin"}, "password": {"admin"}, "next": {next}}).to
			}
			for _, next := range app.refused {
				page, straight := in(next)
				if want := app.root + "/admin/forms"; page != want || straight != want {
					t.Errorf("ORG-AC10 next=%q at %q leads to %q from the page and to %q without it, want %q", next, app.root, page, straight, want)
				}
			}
			for _, next := range app.allowed {
				page, straight := in(next)
				if want := leadsto.Header(next); page != want || straight != want {
					t.Errorf("ORG-AC10 next=%q at %q leads to %q from the page and to %q without it, want %q", next, app.root, page, straight, want)
				}
			}
		})
	}
}

// TestAPostLeadsToAPlainAddressOrToThePageOfItsForm is about _redirect, and about the
// address an owner gave a form or a waitlist.
func TestAPostLeadsToAPlainAddressOrToThePageOfItsForm(t *testing.T) { // ORG-AC29
	t.Parallel()
	_, r, s := organizations(t, nil)
	aForm(t, s, "f1", "Contact")
	aWaitlist(t, s, "w1", "Launch", 0)
	owner, visitor := admin(t, r), newVisitor(t, r)
	setTo := func(to string) {
		t.Helper()
		_, err := s.DB().Exec("DELETE FROM steps WHERE kind = 'page'")
		if err == nil && to != "" { // the page is checked, and the store takes any
			_, err = s.AddStep(store.Step{FormID: "f1", Kind: store.StepPage, On: true, Target: to})
		}
		if err == nil {
			_, err = s.DB().Exec("UPDATE waitlists SET redirect = ?", to)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	// leads sends to both, by each way out, and looks where the browser goes.
	leads := func(what, to string, want func(at, host, path string) bool) {
		t.Helper()
		for _, at := range []string{"/f/f1", "/w/w1"} {
			for trap, email := range map[string]string{"": "ada@example.com", "filled": "bot@example.com"} {
				form := url.Values{"email": {email}, "message": {"Hello"}, "_honeypot": {trap}}
				if what == "_redirect" {
					form.Set("_redirect", to)
				}
				a := visitor.post(at, form)
				if host, path := leadsto.Place(a.to); a.status != 302 || !want(at, host, path) {
					t.Errorf("ORG-AC29 a post to %s (trap %q), %s %q: %d, to %q", at, trap, what, to, a.status, a.to)
				}
			}
		}
	}
	thanks := func(at, host, path string) bool { return host == leadsto.Host && path == thanksAfter(at) }
	for _, to := range slices.Concat(leadsto.Elsewhere, leadsto.Unplain) {
		setTo("")
		leads("_redirect", to, thanks)
		if to == "https://evil.example/" {
			continue // an owner may have a page on any site
		}
		for path, form := range map[string]url.Values{
			"/admin/forms/f1/after/new/page": {"show": {"own"}, "target": {to}},
			"/admin/waitlists/w1/edit":       {"name": {"Launch"}, "redirect": {to}},
		} {
			if form.Has("show") && to != strings.TrimSpace(to) {
				continue // blanks at its ends are cut there, and it is another
			}
			if a := owner.post(path, form); a.status != 200 || a.to != "" {
				t.Errorf("ORG-AC29 %s takes %q: %d, to %q", path, to, a.status, a.to)
			}
		}
		setTo(to)
		leads("the form's own", to, thanks)
	}
	for _, to := range leadsto.Onsite {
		host, path := leadsto.Place(leadsto.Header(to))
		same := func(at, h, p string) bool {
			if path == thanksAfter("/w/w1") {
				return h == host && p == thanksAfter(at) // who names the old page of thanks lands on the form's own (ACT-AC41)
			}
			return h == host && strings.EqualFold(p, path) // "%c3" is "%C3"
		}
		setTo("")
		leads("_redirect", to, same)
		setTo(to)
		leads("the form's own", to, same)
	}
}

// TestAnAppIsAnsweredOnlyWhereItSaidItIs is about the redirect_uri of an app.
func TestAnAppIsAnsweredOnlyWhereItSaidItIs(t *testing.T) { // ORG-AC29
	t.Parallel()
	_, r, _ := organizations(t, nil)
	v := admin(t, r)
	asks, err := url.Parse(askForAccess(t, v))
	if err != nil {
		t.Fatal(err)
	}
	for _, to := range slices.Concat(leadsto.Elsewhere, leadsto.Unplain, leadsto.Outside, leadsto.Onsite) {
		q := asks.Query()
		q.Set("redirect_uri", to)
		if a := v.get(asks.Path + "?" + q.Encode()); a.to != "" || a.status != 400 {
			t.Errorf("ORG-AC29 an app that asks to be answered at %q: %d, to %q", to, a.status, a.to)
		}
	}
}

// TestWhatIsTypedInAnAddressIsNotSentOn asks for every address of the route table that has
// a part of its own, with something in it that names nothing.
func TestWhatIsTypedInAnAddressIsNotSentOn(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, plain, s := organizations(t, nil)
	fillWell(t, plain, s)
	part := regexp.MustCompile(`\{\w+\}`)
	there := func(route, name string) string { // what is there under that name
		switch {
		case strings.HasPrefix(route, "/admin/waitlists") && name == "{id}":
			return "w1"
		case name == "{entryID}":
			return "w1-1"
		case name == "{bid}":
			return "b1"
		case name == "{subID}":
			return "f1-1"
		}
		return "f1"
	}
	type ask struct{ method, path string }
	var asks []ask
	for _, typed := range []string{"zz%5C", "%5Czz", "zz%09", "%09zz", "zz%0A", "%0Azz", "zz%0D%0A", "%2Fzz", "zz%2F..%2F..", "%2e%2e%2Fzz", "zz%3F", "zz%23", "zz"} {
		if err := chi.Walk(plain, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			parts := part.FindAllString(route, -1)
			if len(parts) == 0 || !strings.HasPrefix(route, "/admin") {
				return nil
			}
			for i := range parts { // each part in turn, beside what is there
				n := -1
				asks = append(asks, ask{method, part.ReplaceAllStringFunc(route, func(name string) string {
					if n++; n == i {
						return typed
					}
					return there(route, name)
				})})
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(asks) < 300 {
		t.Errorf("ORG-AC10 only %d addresses are asked for", len(asks))
	}
	forms := []url.Values{nil, {"name": {"Another"}, "ids": {"f1-1"}, "subject": {"News"}, "body": {"Soon."}, "people": {"60"}}}
	for _, v := range []*visitor{admin(t, plain), adminAt(t, front, acme)} {
		for _, q := range asks {
			for _, form := range forms {
				var a answer
				if q.method == "GET" {
					a = v.get(v.root + q.path)
				} else {
					a = v.post(v.root+q.path, form)
				}
				if strings.Contains(a.to, "zz") || a.to != "" && !leadsto.Within(a.to, v.root+"/admin") {
					t.Errorf("ORG-AC10 %s %s%s (%d) is sent on to %q", q.method, v.root, q.path, a.status, a.to)
				}
			}
		}
	}
	if n := len(ids(t, s, "f1")); n != 60 {
		t.Errorf("ORG-AC10 %d messages are left of 60", n)
	}
}

// TestAnActionOnAFormThatIsNotThereSaysSoAtOnce: the answer is the page, not a way to it,
// and no notice waits for the next one.
func TestAnActionOnAFormThatIsNotThereSaysSoAtOnce(t *testing.T) { // GRD-AC21, ORG-AC10
	t.Parallel()
	front, plain, s := organizations(t, nil)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 3)
	for _, v := range []*visitor{admin(t, plain), adminAt(t, front, acme)} {
		for _, action := range []string{"/read-all", "/submissions/bulk-delete"} {
			for _, form := range []url.Values{nil, {"ids": {"f1-1", "f1-2"}}} {
				a := v.post(v.root+"/admin/forms/gone"+action, form)
				if a.status != 404 || !strings.Contains(a.words, "Page not found") || a.to != "" {
					t.Errorf("ORG-AC10 POST %s: %d, to %q, want the page \"Page not found\"", a.path, a.status, a.to)
				}
				if says := notices(must(t, v.get(v.root+"/admin"), 200)); says != "" {
					t.Errorf("ORG-AC10 after POST %s the next page says %q", a.path, says)
				}
			}
		}
	}
	if left := len(ids(t, s, "f1")); left != 3 {
		t.Errorf("ORG-AC10 %d messages of another form are left of 3", left)
	}
}

// TestWhatGoesWrongAtAPublicAddressNamesNoOrganization: the program of an organization
// answers a public address as an install does, letter for letter, also when it can't do
// what was asked. Not parallel, since a panic is logged.
func TestWhatGoesWrongAtAPublicAddressNamesNoOrganization(t *testing.T) { // ORG-AC10, ORG-AC29
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	s, path := firstInstall(t)
	aForm(t, s, "f1", "Contact")
	aWaitlist(t, s, "w1", "Launch", 1)
	public := []string{"/success/zz", "/f/f1/zz", "/w/w1/zz", "/static/zz", "/oauth/zz", "/mcp/zz", "/healthz/zz", "/zz", "/o", "/o/zz/admin", "/o/acmee/admin"}
	made := func(root string) *chi.Mux {
		r := routes(serverDeps{store: s, templates: templates, webhook: &chat{}, root: root, everyone: roles.Everything(), limits: handler.NoLimits{},
			cfg: config.Config{DBPath: path, BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 1000, RatePerMinute: 6000, MCPEnabled: true, MCPOAuth: true}})
		for _, at := range append(slices.Clone(public), root+"/admin/zz", root+"/zz") {
			if !strings.HasSuffix(at, "/zz") {
				continue
			}
			r.Get(at+"-bug", func(http.ResponseWriter, *http.Request) { panic(errors.New("a bug")) })
		}
		return r
	}
	install := admin(t, made(""))
	in := adminAt(t, made(acme), acme)
	q := watchQueries(t, s)
	app := askForAccess(t, install)

	same := func(what string, ask func(*visitor) answer) answer {
		t.Helper()
		got, want := ask(in), ask(install)
		if strings.Contains(got.body+got.to, "/o/") {
			t.Errorf("ORG-AC10 %s: %d, to %q, and the page names an organization: %q", what, got.status, got.to, strays(got.body, ""))
		}
		if got.status != want.status || got.to != want.to || got.body != want.body {
			t.Errorf("ORG-AC29 %s: %d, to %q, and on an install %d, to %q; the pages are the same: %v", what, got.status, got.to, want.status, want.to, got.body == want.body)
		}
		return got
	}
	get := func(path string) func(*visitor) answer {
		return func(v *visitor) answer { return v.send(asBrowser("GET", path)) }
	}
	post := func(path, kind, body string) func(*visitor) answer {
		return func(v *visitor) answer { return v.sends(path, "text/html", kind, body) }
	}
	broken := func(ask func(*visitor) answer, names ...string) func(*visitor) answer {
		return func(v *visitor) answer {
			whole := maps.Clone(templates)
			defer maps.Copy(templates, whole)
			for _, name := range names {
				if templates[name] == nil {
					t.Fatalf("there is no template %s", name)
				}
				templates[name] = template.Must(template.New(name).Parse(`{{define "base"}}{{index .ZzReason 9}}{{end}}{{index .ZzReason 9}}`))
			}
			return ask(v)
		}
	}
	down := func(ask func(*visitor) answer) func(*visitor) answer {
		return func(v *visitor) (a answer) {
			q.During(func(int) bool { return true }, func() { a = ask(v) })
			return a
		}
	}
	const typed = "application/x-www-form-urlencoded"

	for _, at := range public {
		if a := same("GET "+at, get(at)); a.status != 404 {
			t.Errorf("ORG-AC10 GET %s: %d, want 404", at, a.status)
		}
		if !strings.HasSuffix(at, "/zz") {
			continue
		}
		at += "-bug"
		if a := same("a bug at "+at, get(at)); a.status != 500 {
			t.Errorf("ORG-AC10 a bug at %s: %d, want 500", at, a.status)
		}
	}
	for what, tt := range map[string]struct {
		ask    func(*visitor) answer
		status int
	}{
		"a thank-you page that breaks":       {broken(get("/success"), "success.html"), 500},
		"a page not found that breaks":       {broken(get("/zz"), "404.html"), 404},
		"both pages break":                   {broken(get("/success"), "success.html", "500.html"), 500},
		"a form that is gone":                {post("/f/gone", typed, "message=hi"), 404},
		"a waitlist that is gone":            {post("/w/gone", typed, "email=a@example.com"), 404},
		"a page of a form gone that breaks":  {broken(post("/f/gone", typed, "message=hi"), "form_gone.html"), 404},
		"a post that can't be read":          {post("/f/f1", typed, "message=%zz"), 400},
		"a form that can't be read":          {down(post("/f/f1", typed, "message=hi")), 500},
		"a waitlist that can't be read":      {down(post("/w/w1", typed, "email=a@example.com")), 500},
		"an app nobody knows":                {get("/oauth/authorize?client_id=zz"), 400},
		"an app's question that breaks":      {broken(get(app), "oauth_consent.html"), 500},
		"an app, and no sign-in can be read": {down(get(app)), 503},
		"an app's answer that is empty":      {post("/oauth/authorize", typed, ""), 400},
		"an app's answer that is not a form": {post("/oauth/authorize", typed, "a=%zz"), 400},
		"no health":                          {down(get("/healthz")), 503},
		"a method that is none":              {func(v *visitor) answer { return v.send(asBrowser("DELETE", "/success")) }, 405},
	} {
		if a := same(what, tt.ask); a.status != tt.status {
			t.Errorf("ORG-AC10 %s: %d, want %d", what, a.status, tt.status)
		}
	}

	if a := in.get(app); a.status != 200 || strings.Contains(a.body, "/o/") {
		t.Errorf("ORG-AC10 an app's question: %d, want 200 and no organization on it", a.status)
	}

	// At its root and below it, the same pages lead back into the organization.
	for at, status := range map[string]int{acme + "/zz": 404, acme + "/admin/zz": 404, acme + "/zz-bug": 500, acme + "/admin/zz-bug": 500} {
		a := in.send(asBrowser("GET", at))
		if a.status != status || !slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "a" && el.attr("href") == acme+"/admin" }) {
			t.Errorf("ORG-AC10 %s: %d, want %d with a way back to %s/admin", at, a.status, status, acme)
		}
		staysIn(t, at, acme, a)
	}
}
