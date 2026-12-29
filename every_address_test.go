package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// What holds for every address of a kind. Each test finds the addresses itself,
// on the pages, so that one that comes later is looked at too.

// asked asks for an address as the page's script does, which wants the piece for
// its panel and not a whole page.
func (v *visitor) asked(path string) answer {
	v.t.Helper()
	req := httptest.NewRequest("GET", site+withoutPlace(path), nil)
	req.Header.Set("X-Fragment", "1")
	return v.send(req)
}

// TestAPieceIsNeverKeptInPlaceOfItsPage is T11's U1. A piece has the address of
// its page, so a browser that kept it would show it alone after Back.
func TestAPieceIsNeverKeptInPlaceOfItsPage(t *testing.T) { // GRD-AC48, GRD-AC25
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	fill(t, v, s)

	pieces := map[string][]string{} // by route, the addresses that answer with a piece
	eachPage(t, v, func(path, _ string, a answer) {
		if a.to != "" || strings.HasPrefix(path, "/static/") {
			return
		}
		if route := routeOf(r, "GET", path); v.asked(path).body != "" && !strings.Contains(v.asked(path).body, "</html>") && strings.Contains(a.body, "</html>") {
			pieces[route] = append(pieces[route], path)
		}
	})
	if len(pieces) < 3 {
		t.Fatalf("only %q answer with a piece", slices.Sorted(maps.Keys(pieces)))
	}

	look := func(when string) {
		t.Helper()
		for route, paths := range pieces {
			for _, path := range paths {
				page, piece := v.get(path), v.asked(path)
				if whole := strings.Contains(piece.body, "</html>"); !whole && !says(piece.header, "Cache-Control", "no-store") {
					t.Errorf("T11 U1 %s%s: the piece may be kept: Cache-Control %q, want no-store", route, when, piece.header.Values("Cache-Control"))
				} else if whole && page.body == piece.body {
					continue // no piece now
				}
				for name, a := range map[string]answer{"the page": page, "the piece": piece} {
					if !says(a.header, "Vary", "X-Fragment") {
						t.Errorf("T11 U1 %s%s: %s does not say that it depends on X-Fragment: Vary %q", route, when, name, a.header.Values("Vary"))
					}
				}
				break // one address of each route says it
			}
		}
	}
	look("")
	if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
		t.Fatal(err)
	}
	look(", when the message is gone")
}

// says reports whether one of the words of a header is this one.
func says(h http.Header, name, word string) bool {
	return slices.ContainsFunc(strings.Split(strings.Join(h.Values(name), ","), ","), func(one string) bool {
		return strings.EqualFold(strings.TrimSpace(one), word)
	})
}

// everything is how many rows each table has.
func everything(t *testing.T, s *store.Store) string {
	t.Helper()
	rows, err := s.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, name := range names {
		var n int
		if err := s.DB().QueryRow("SELECT count(*) FROM " + name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s %d, ", name, n)
	}
	return out.String()
}

// TestABodyThatCannotBeReadGetsThePageForIt is T11's A6: every address of the
// admin that takes a form.
func TestABodyThatCannotBeReadGetsThePageForIt(t *testing.T) { // GRD-AC42
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	fill(t, v, s)

	type sent struct {
		on, to  string
		fields  url.Values
		aUpload bool
	}
	forms := map[string]sent{} // by route
	take := func(path string, a answer) {
		for _, el := range a.elements {
			if a.to != "" || el.name != "form" || !strings.EqualFold(el.attr("method"), "post") {
				continue
			}
			to := targetOf(path, el)
			fields := fieldsOf(a, el.form)
			if route := routeOf(r, "POST", to); strings.HasPrefix(route, "/admin") && (len(fields) > 0 || strings.Contains(a.body, ` form="`+el.attr("id")+`"`)) {
				forms[route] = sent{path, to, fields, el.attr("enctype") != ""}
			}
		}
	}
	eachPage(t, v, func(path, _ string, a answer) { take(path, a) })
	stranger := newVisitor(t, r)
	take("/admin/login", stranger.get("/admin/login"))

	if len(forms) < 12 {
		t.Fatalf("only %q take a form", slices.Sorted(maps.Keys(forms)))
	}

	before := everything(t, s)
	for _, route := range slices.Sorted(maps.Keys(forms)) {
		form := forms[route]
		filled := form.fields.Encode()
		if filled != "" {
			filled += "&"
		}
		const plain, upload = "application/x-www-form-urlencoded", "multipart/form-data; boundary=here"
		part := func(name, value string) string {
			return "--here\r\nContent-Disposition: form-data; name=" + name + "\r\n\r\n" + value
		}
		var parts string
		for name, values := range form.fields {
			for _, value := range values {
				parts += part(fmt.Sprintf("%q", name), value) + "\r\n"
			}
		}
		type sentAs struct{ kind, body string }
		bodies := map[string]sentAs{
			"too large":                          {plain, filled + "more=" + strings.Repeat("a", 70<<10)},
			"that breaks off":                    {plain, filled + "more=%"},
			"that is no field":                   {plain, filled + "more=%zz"},
			"in parts, too large":                {upload, parts + part(`"more"`, strings.Repeat("a", 70<<10)) + "\r\n--here--\r\n"},
			"in parts, with a file, too large":   {upload, parts + part(`"more"; filename="a.txt"`, strings.Repeat("a", 70<<10)) + "\r\n--here--\r\n"},
			"in parts, that breaks off":          {upload, parts + part(`"more"`, "half")},
			"in parts, with nothing in it":       {upload, ""},
			"in parts, that says not where":      {"multipart/form-data", parts + "--here--\r\n"},
			"in parts, with a head that is none": {upload, parts + "--here\r\nnothing\r\n\r\nmore\r\n--here--\r\n"},
		}
		if form.aUpload {
			bodies = map[string]sentAs{"with nothing in it": {upload, ""}, "that breaks off": {upload, "--here\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.db\"\r\n\r\nhalf"}}
		}
		for _, what := range slices.Sorted(maps.Keys(bodies)) { // the first that fails speaks for the route
			kind, body := bodies[what].kind, bodies[what].body
			who := v
			if route == "/admin/login" {
				who = stranger
			}
			where := fmt.Sprintf("GRD-AC42 POST %s with a body %s", route, what)
			req := httptest.NewRequest("POST", site+form.to, strings.NewReader(body))
			req.Header.Set("Content-Type", kind)
			a := who.send(req)
			if form.aUpload && a.to != "" { // its own page says so
				if after := must(t, who.get(a.to), 200); !strings.Contains(after.body, "notice-error") {
					t.Errorf("%s leads to %s, which does not say that it failed", where, a.to)
					break
				}
				continue
			}
			if route == "/admin/forms/{id}/freebie" { // which reads it itself, and says what became of the file
				if a.to != "" || a.status >= 500 || !regexp.MustCompile(keptNothing).MatchString(a.words) {
					t.Errorf("%s answers %d, to %q %q; want the page that says that nothing was kept", where, a.status, a.to, mainOf(a).words)
					break
				}
				continue
			}
			if a.status < 400 || a.status > 499 {
				t.Errorf("%s answers %d, to %q; want that it can't be read", where, a.status, a.to)
				break
			}
			if !strings.Contains(a.words, "Something went wrong") {
				t.Errorf("%s answers %d %.60q, want the page for it", where, a.status, a.body)
				break
			}
			inTheLook(t, where, a, a.status, "Something went wrong")
		}
	}
	if after := everything(t, s); after != before {
		t.Errorf("GRD-AC42 something was done:\n%s\nbefore: %s", after, before)
	}
	if a := v.get("/admin/forms"); a.status != 200 || !regexp.MustCompile(`\bContact\b`).MatchString(a.words) {
		t.Errorf("GRD-AC42 after it the forms answer %d", a.status)
	}
}

// TestAFormSentInPartsIsReadLikeAnyOther is T11's B3: what 1.3.0 read from a body
// of the type multipart/form-data is read as it was, as a program sends it.
func TestAFormSentInPartsIsReadLikeAnyOther(t *testing.T) { // GRD-AC42
	t.Parallel()
	inParts := func(v *visitor, path string, form url.Values) answer {
		var fields []entry
		for name, values := range form {
			for _, value := range values {
				fields = append(fields, text(name, value))
			}
		}
		kind, body := byAProgram(fields...)
		req := httptest.NewRequest("POST", site+path, strings.NewReader(body))
		req.Header.Set("Content-Type", kind)
		return v.send(req)
	}

	r, s := testRouter(t)
	v := newVisitor(t, r)
	if a := inParts(v, "/admin/login", url.Values{"username": {"admin"}, "password": {"wrong"}, "next": {"/admin/rules"}}); !strings.HasPrefix(a.to, "/admin/login") || v.cookie(auth.CookieName) != "" {
		t.Errorf("B3 the sign-in with a wrong password answers %d, to %q", a.status, a.to)
	}
	if a := inParts(v, "/admin/login", url.Values{"username": {"admin"}, "password": {"admin"}, "next": {"/admin/rules"}}); a.status != 302 || a.to != "/admin/rules" {
		t.Errorf("B3 the sign-in answers %d, to %q; want /admin/rules, where the person was going", a.status, a.to)
		v = admin(t, r)
	}
	aForm(t, s, "f1", "Contact")
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		what, path string
		form       url.Values
		stored     string // what asks for it
		want       string
	}{
		{"a new form", "/admin/forms/new", url.Values{"name": {"Größe & Co"}, "email_to": {"ada@example.com"}, "redirect": {"https://example.com/thanks"}},
			"SELECT name || ', ' || email_to || ', ' || redirect FROM forms WHERE id <> 'f1'", "Größe & Co, ada@example.com, https://example.com/thanks"},
		{"a form's settings", "/admin/forms/f1/edit", url.Values{"name": {"Sales"}, "email_to": {"kenji@example.com"}},
			"SELECT name || ', ' || email_to FROM forms WHERE id = 'f1'", "Sales, kenji@example.com"},
		{"a form's strictness", "/admin/forms/f1/spam", url.Values{"spam_threshold": {"9"}}, "SELECT spam_threshold FROM forms WHERE id = 'f1'", "9"},
		{"a form's fields", "/admin/forms/f1/fields", typedFields(acceptsList, "Straße", aRow{"Größe", "number", true}),
			"SELECT trap || ', ' || a.name || ', ' || kind || ', ' || required FROM forms JOIN form_fields a ON form_id = id", "Straße, Größe, number, 1"},
		{"what a form gives", "/admin/forms/f1/freebie", url.Values{"give": {"link"}, "link": {"https://example.com/guide"}, "link_name": {"Größe"}, "subject": {"Yours"}, "text": {"Line 1\r\nLine 2"}},
			"SELECT link || ', ' || name || ', ' || subject || ', ' || replace(body, char(13), '') FROM freebies WHERE form_id = 'f1'", "https://example.com/guide, Größe, Yours, Line 1\nLine 2"},
		{"where a form leads", "/admin/forms/f1/after/new/page", url.Values{"show": {"own"}, "target": {"https://example.com/thanks"}},
			"SELECT kind || ' ' || target FROM steps WHERE form_id = 'f1' AND kind = 'page'", "page https://example.com/thanks"},
		{"which chat a form tells", "/admin/forms/f1/after/new/slack", url.Values{"target": {"https://chat.example.com/größe"}},
			"SELECT kind || ' ' || target FROM steps WHERE form_id = 'f1' AND kind = 'slack'", "slack https://chat.example.com/größe"},
		{"a ready-made form", "/admin/forms/f1/ready", readyWords("Größe?", "Senden", "Schön", asVisitor),
			"SELECT ready_title || ', ' || ready_button || ', ' || ready_thanks || ', ' || ready_colours FROM forms WHERE id = 'f1'", "Größe?, Senden, Schön, visitor"},
		{"a new waitlist", "/admin/waitlists/new", url.Values{"name": {"Beta"}, "redirect": {"https://example.com/beta"}},
			"SELECT name || ', ' || redirect FROM waitlists WHERE id <> 'w1'", "Beta, https://example.com/beta"},
		{"a waitlist's settings", "/admin/waitlists/w1/edit", url.Values{"name": {"Spring"}, "confirm_subject": {"You are in"}, "confirm_body": {"Line 1\r\nLine 2"}},
			"SELECT name || ', ' || confirm_subject || ', ' || replace(confirm_body, char(13), '') FROM waitlists WHERE id = 'w1'", "Spring, You are in, Line 1\nLine 2"},
		{"a new user", "/admin/users/new", url.Values{"username": {"jonas"}, "password": {"a long password"}, "confirm_password": {"a long password"}},
			"SELECT username FROM users WHERE username <> 'admin'", "jonas"},
	} {
		if a := inParts(v, tt.path, tt.form); a.status != 302 && a.status != 303 {
			t.Errorf("B3 %s answers %d, want that it is saved: %.200q", tt.what, a.status, mainOf(a).words)
		}
		var got string
		if err := s.DB().QueryRow(tt.stored).Scan(&got); err != nil || got != tt.want {
			t.Errorf("B3 %s: stored is %q (%v), want %q", tt.what, got, err, tt.want)
		}
	}

	ada := newVisitor(t, r)
	if err := s.CreateUser("ada", "a long password"); err != nil {
		t.Fatal(err)
	}
	must(t, ada.signIn(ada.get("/admin/login"), "ada", "a long password"), 302)
	inParts(ada, "/admin/account/password", url.Values{"current_password": {"a long password"}, "new_password": {"quite another one"}, "confirm_password": {"quite another one"}})
	if a := newVisitor(t, r).signIn(answer{}, "ada", "quite another one"); a.status != 302 {
		t.Errorf("B3 the password was not changed: a sign-in with the new one answers %d", a.status)
	}
}
