package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// What somebody gets who filled in a form on a website of an owner, when their
// message or sign-up is not taken. They have never heard of Formward. T14-1 to
// T14-6 are what the lead decided for this task, in its brief.

// What browsers and programs send as Accept.
const (
	chrome  = "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7"
	firefox = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	asJSON  = "application/json"
)

const urlencoded = "application/x-www-form-urlencoded"

// sends is a post to a public address, from a page of another site. An Accept of
// "none" sends no such header.
func (v *visitor) sends(path, accept, kind, body string) answer {
	v.t.Helper()
	return v.sendsFrom("", path, accept, kind, strings.NewReader(body))
}

// sendsFrom is sends from the computer with this address.
func (v *visitor) sendsFrom(ip, path, accept, kind string, body io.Reader) answer {
	v.t.Helper()
	req := httptest.NewRequest("POST", site+path, body)
	if f, made := body.(*feed); made {
		req.ContentLength = f.length
	}
	if ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Origin", "https://shop.example")
	req.Header.Set("Referer", "https://shop.example/zz-page")
	if accept != "none" {
		req.Header.Set("Accept", accept)
	}
	return v.send(req)
}

// place is a public address that takes something, and what is said of it.
type place struct {
	what, path string
	noun       string // what the page calls what they sent
}

// public is the program with a form and a waitlist that take what they are sent.
func public(t *testing.T, change func(*serverDeps)) (http.Handler, *store.Store, []place) {
	t.Helper()
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.cfg.RateBurst = 100000
		if change != nil {
			change(d)
		}
	})
	aForm(t, s, "f1", "Contact")
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	return r, s, []place{{"a form", "/f/f1", "message"}, {"a waitlist", "/w/w1", "sign-?up"}}
}

// filledIn is what a visitor typed, with marks that no page may show.
func filledIn(n int) string {
	return url.Values{"name": {"zz-typed <script>alert(1)</script>"}, "email": {fmt.Sprintf("zz-typed%d@example.com", n)},
		"message": {"zz-typed please call"}, "zz-typed-field": {"x"}, "_redirect": {"https://example.com/zz-typed-after"}}.Encode()
}

// notSent is how a page says that what they sent did not arrive.
func notSent(noun string) string { return `(?i)\b` + noun + ` (was not sent|did not arrive)\b` }

const (
	isGone   = `(?i)\bno longer\b`
	tryAgain = `(?i)\btry again\b`
	wayBack  = `\bGo back to the form\b`
	tellThem = `If this happens again, tell the owner of the website\.`
)

// why is what is no business of a visitor.
var why = regexp.MustCompile(`(?i)\b(data ?base|sqlite|sql|server|restor\w*|deleted|endpoint|admin|log ?in|sign ?in|internal|bad request)\b`)

// overPromised is what a page can't know: that there is a page behind this one, or that
// what they typed is still in the form.
func overPromised(words string) string {
	words = strings.ReplaceAll(words, "What you typed may still be in the form", "")
	return regexp.MustCompile(`(?i)\bbrowser\b|\bback button\b|\bwhat you typed\b|\bstill\b|\breturns?\b|\bkept\b`).FindString(words)
}

// ownPage fails unless the answer is a page that can stand in for the website the
// visitor came from: in the look, without a name, a link or anything of another
// host, and with nothing of what they sent.
func ownPage(t *testing.T, where string, a answer, status int, says ...string) {
	t.Helper()
	if a.status != status || a.to != "" {
		t.Errorf("%s: status %d, to %q, want %d and no other place", where, a.status, a.to, status)
	}
	if kind := a.header.Get("Content-Type"); kind != "text/html; charset=utf-8" || !strings.Contains(a.body, "</html>") {
		t.Errorf("%s: %q %.80q is no page", where, kind, a.body)
		return
	}
	for _, pattern := range says {
		if !regexp.MustCompile(pattern).MatchString(a.words) {
			t.Errorf("%s: the page does not say %s: %q", where, pattern, a.words)
		}
	}
	if found := why.FindString(a.words); found != "" {
		t.Errorf("%s: the page says why, with %q: %q", where, found, a.words)
	}
	if found := overPromised(a.words); found != "" {
		t.Errorf("%s: the page promises what it can't know, with %q: %q", where, found, a.words)
	}
	for _, bit := range []string{"formward", "zz-", "alert(", "example.com", "shop.example"} {
		if strings.Contains(strings.ToLower(a.body), bit) {
			t.Errorf("%s: the page has %q", where, bit)
		}
	}
	titles, headings, styled := 0, 0, false
	for _, el := range a.elements {
		switch el.name {
		case "a", "form", "button", "input", "iframe", "script", "img", "base":
			t.Errorf("%s: the page has a <%s>", where, el.name)
		case "title":
			if strings.TrimSpace(el.text) != "" {
				titles++
			}
		case "h1":
			headings++
		case "link":
			styled = styled || el.attr("rel") == "stylesheet" && strings.HasPrefix(el.attr("href"), "/static/app.css?v=")
			if strings.Contains(el.attr("rel"), "icon") && el.attr("href") != "data:," {
				t.Errorf("%s: the browser tab shows the icon %q", where, el.attr("href"))
			}
		case "meta":
			if el.attr("http-equiv") != "" {
				t.Errorf("%s: the page has a <meta http-equiv=%q>", where, el.attr("http-equiv"))
			}
		}
		for _, at := range el.attrs {
			local := strings.HasPrefix(at.value, "/static/") || strings.HasPrefix(at.value, "#") || at.value == "data:,"
			if slices.Contains([]string{"href", "src", "srcset", "action", "xlink:href"}, at.name) && !local {
				t.Errorf("%s: the page asks for %s=%q", where, at.name, at.value)
			}
		}
	}
	if titles != 1 || headings != 1 || !styled {
		t.Errorf("%s: %d titles, %d headings (want 1 and 1), in the look: %v", where, titles, headings, styled)
	}
	publicHeaders(t, where, a)
}

// publicHeaders is T14-6: what an answer of a public address carries, as before but
// for one thing. A page may stand in a frame of the website, or a visitor whose form
// is in one would see nothing.
func publicHeaders(t *testing.T, where string, a answer) {
	t.Helper()
	for name, want := range map[string]string{
		"X-Content-Type-Options": "nosniff", "Referrer-Policy": "strict-origin-when-cross-origin",
		"Content-Security-Policy": "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'",
	} {
		if got := a.header.Values(name); !slices.Equal(got, []string{want}) {
			t.Errorf("T14-6 %s: %s is %q, want %q", where, name, got, want)
		}
	}
	if strings.HasPrefix(a.header.Get("Content-Type"), "text/html") && a.to == "" {
		framed(t, where, a, true)
	}
	for name := range a.header {
		if strings.HasPrefix(name, "Access-Control-") || name == "Set-Cookie" || name == "Refresh" {
			t.Errorf("T14-6 %s: the answer has %s: %q", where, name, a.header.Values(name))
		}
	}
}

// ownJSON fails unless the answer is a short error in JSON, which it returns.
func ownJSON(t *testing.T, where string, a answer, status int) string {
	t.Helper()
	var said map[string]any
	err := json.Unmarshal([]byte(a.body), &said)
	text, _ := said["error"].(string)
	if a.status != status || a.to != "" || a.header.Get("Content-Type") != "application/json" || err != nil || len(said) != 1 || text == "" || len(text) > 80 {
		t.Errorf(`%s: %d %q %.120q, want %d and {"error": "a few words"}`, where, a.status, a.header.Get("Content-Type"), a.body, status)
	}
	if strings.Contains(a.body, "zz-") {
		t.Errorf("%s: the answer repeats what was sent: %q", where, a.body)
	}
	publicHeaders(t, where, a)
	return text
}

func TestWhoPostsToAFormThatIsGoneIsToldSo(t *testing.T) { // GRD-AC41, GRD-R17, GRD-AC42
	t.Parallel()
	r, s, places := public(t, nil)
	owner := admin(t, r)
	must(t, newVisitor(t, r).sends("/f/f1", chrome, urlencoded, filledIn(0)), http.StatusFound)
	must(t, newVisitor(t, r).sends("/w/w1", chrome, urlencoded, filledIn(0)), http.StatusFound)
	must(t, owner.post("/admin/forms/f1/delete", nil), http.StatusFound)
	must(t, owner.post("/admin/waitlists/w1/delete", nil), http.StatusFound)
	before := everything(t, s)

	for _, p := range places {
		at := p.path[:3]
		var first answer
		for _, path := range []string{
			p.path, // was there
			at + "zz-never", at + "zz-never?next=%22%3E%3Cscript%3Ealert(1)%3C/script%3E",
			at + "zz-%3Cscript%3Ealert(1)%3C%2Fscript%3E", at + "zz-%22%3E%3Cimg%20src=x%20onerror=alert(1)%3E",
			at + "zz-%7B%7B.%7D%7D%0d%0aX-Zz:%201", at + "zz-" + strings.Repeat("a", 5000), at + "zz-%ff%00",
		} {
			for what, sent := range map[string]struct{ kind, body string }{
				"filled in":           {urlencoded, filledIn(1)}, // it names a page to go to afterwards
				"by a robot":          {urlencoded, filledIn(1) + "&_honeypot=zz-typed"},
				"empty":               {urlencoded, ""},
				"that can't be read":  {urlencoded, "message=%zz"},
				"larger than allowed": {urlencoded, "message=" + strings.Repeat("a", 70<<10)},
			} {
				where := fmt.Sprintf("%.60s, %s", path, what)
				a := newVisitor(t, r).sends(path, chrome, sent.kind, sent.body)
				ownPage(t, "GRD-AC41 "+where, a, http.StatusNotFound, notSent(p.noun), isGone,
					`was not sent\. What you typed may still be in the form: go back to copy it\. If you can, tell the owner of the website\.`)
				if regexp.MustCompile(tryAgain).MatchString(a.words) {
					t.Errorf("GRD-AC41 %s: the page says to try again, which can't help: %q", where, a.words)
				}
				if first.body == "" {
					first = a
				} else if a.body != first.body {
					t.Errorf("GRD-AC41 %s: another page than for %s: %q, and %q", where, p.path, a.words, first.words)
				}
				if said := ownJSON(t, "GRD-AC42 "+where, newVisitor(t, r).sends(path, asJSON, sent.kind, sent.body), http.StatusNotFound); !strings.Contains(said, "not found") {
					t.Errorf("GRD-AC42 %s: a program is told %q, want that it is not found", where, said)
				}
			}
		}
	}
	if after := everything(t, s); after != before {
		t.Errorf("GRD-AC41 something was stored:\n%s\nbefore: %s", after, before)
	}
}

// asking is one rule for both addresses, T14-3: who asks for JSON gets it, and
// everybody else is somebody with a browser. It is the rule of 1.3.0 for a form that
// is there.
var asking = []struct {
	who, accept string
	json        bool
}{
	{"Chrome", chrome, false},
	{"Firefox and Safari", firefox, false},
	{"an old browser", "image/gif, image/jpeg, application/x-ms-application, application/xaml+xml, */*", false},
	{"fetch, curl and htmx, when they are not told", "*/*", false},
	{"a page's script that wants a piece of HTML", "text/html, */*; q=0.01", false},
	{"a program that sends no such header", "none", false},
	{"a program that wants text", "text/plain", false},
	{"one that wants JSON of another kind", "application/ld+json, application/problem+json", false},
	{"fetch, when it is told", "application/json", true},
	{"axios", "application/json, text/plain, */*", true},
	{"jQuery", "application/json, text/javascript, */*; q=0.01", true},
	{"one that lists it last", "text/html, application/xhtml+xml, application/json;q=0.5", true},
	{"one that gives a character set", "application/json; charset=utf-8", true},
}

func TestWhoAsksForJSONGetsItAndEverybodyElseGetsAPage(t *testing.T) { // GRD-AC42, T14-3, T14-5
	t.Parallel()
	r, s, places := public(t, nil)
	if err := s.CreateForm(store.Form{ID: "f2", Name: "Shop", Redirect: "https://shop.example/thanks"}); err != nil {
		t.Fatal(err)
	}
	broken, itsStore, _ := public(t, nil)
	if err := itsStore.DB().Close(); err != nil {
		t.Fatal(err)
	}
	busy, _, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1 })

	for i, as := range asking {
		// What is there answers as before: a program with JSON, a browser with the page
		// that the form names, or its owner, and never with a page of ours.
		for n, there := range []struct{ path, body, to, json string }{
			{"/f/f1", "email=%s&message=hello", "/success", `{"success":true}`},
			{"/f/f1", "email=%s&message=hello&_redirect=/thanks", "/thanks", `{"success":true}`},
			{"/f/f2", "email=%s&message=hello", "https://shop.example/thanks", `{"success":true}`},
			{"/f/f2", "email=%s&message=hello&_redirect=https://shop.example/other", "https://shop.example/other", `{"success":true}`},
			{"/f/f1", "email=%s&message=hello&_honeypot=x", "/success", `{"success":true}`},
			{"/w/w1", "email=%s", fmt.Sprint("/success?position=", i+1), fmt.Sprintf(`{"already_joined":false,"position":%d,"success":true}`, i+1)},
			{"/w/w1", "email=%s&_honeypot=x", fmt.Sprint("/success?position=", i+2), fmt.Sprintf(`{"already_joined":false,"position":%d,"success":true}`, i+2)},
		} {
			where := fmt.Sprintf("GRD-AC42 %s, %s %s", as.who, there.path, there.body)
			a := newVisitor(t, r).sends(there.path, as.accept, urlencoded, fmt.Sprintf(there.body, fmt.Sprintf("p%d-%d@example.org", i, n)))
			if as.json {
				if a.status != 200 || a.to != "" || a.header.Get("Content-Type") != "application/json" || strings.TrimSpace(a.body) != there.json {
					t.Errorf("%s: %d, to %q, %q, want %s", where, a.status, a.to, a.body, there.json)
				}
			} else if a.status != 302 || a.to != there.to {
				t.Errorf("%s: %d, to %q, want %q", where, a.status, a.to, there.to)
			}
			publicHeaders(t, where, a)
		}

		for _, p := range places {
			for what, refused := range map[string]struct {
				by     http.Handler
				path   string
				status int
			}{
				"that is gone":     {r, p.path + "-gone", http.StatusNotFound},
				"without its data": {broken, p.path, http.StatusInternalServerError},
				"too often":        {busy, p.path, http.StatusTooManyRequests},
			} {
				where := fmt.Sprintf("GRD-AC42 %s, to %s %s", as.who, p.what, what)
				v := newVisitor(t, refused.by)
				a := v.sends(refused.path, as.accept, urlencoded, filledIn(i))
				if refused.status == http.StatusTooManyRequests {
					a = untilTooMany(v, func() answer { return v.sends(refused.path, as.accept, urlencoded, filledIn(i)) })
				}
				switch {
				case refused.by == broken && as.json:
					notStored(t, where, a, "")
				case refused.by == broken:
					notStored(t, where, a, p.noun)
				case as.json:
					ownJSON(t, where, a, refused.status)
				default:
					ownPage(t, where, a, refused.status, notSent(p.noun))
				}
			}
		}
	}
}

// untilTooMany asks until the limit is reached. A bucket is filled again as time
// goes by, so a slow computer may need one more than the bucket holds.
func untilTooMany(v *visitor, ask func() answer) answer {
	v.t.Helper()
	const most = 5000
	var a answer
	for range most {
		if a = ask(); a.status == http.StatusTooManyRequests {
			return a
		}
	}
	v.t.Fatalf("%d posts, and the last still answers %d: the limit is never reached", most, a.status)
	return a
}

// TestEveryRefusalSaysWhatToDo is T14-4: each has its own sentence, the status it
// had, and for a program the answer it had, byte for byte.
func TestEveryRefusalSaysWhatToDo(t *testing.T) { // T14-4, GRD-AC42
	t.Parallel()
	r, s, places := public(t, nil)
	form, list := places[0], places[1]
	busy, _, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1 })
	before := everything(t, s)
	large := "message=" + strings.Repeat("a", 70<<10)
	const text, inJSON = "text/plain; charset=utf-8", "application/json"

	// What each says. A mistake of the website can look like one of the visitor's, so
	// where it can, the page says whom to tell.
	var (
		nothing = []string{`(?i)\bnothing\b`, `was not sent\. Please tell the owner of the website\.$`}
		address = []string{`(?i)\bemail address\b`, wayBack, tellThem + "$"}
		long    = []string{`(?i)\btoo long\b`, wayBack}
		unread  = []string{`(?i)\bread\b`, wayBack, tellThem + "$"}
		later   = []string{tryAgain, wayBack}
	)
	told := map[string]string{} // the words of a page → what it was for
	for _, tt := range []struct {
		what            string
		to              place
		kind, body      string
		status          int
		says            []string
		type_, asBefore string // for a program that asks for JSON
	}{
		{"nothing", form, urlencoded, "", 400, nothing, text, "no form data\n"},
		{"only what is for us", form, urlencoded, "_redirect=/zz-typed&_subject=zz-typed", 400, nothing, text, "no form data\n"},
		{"an address that is none", form, urlencoded, "email=zz-typed&message=hello", 400, address, text, "invalid email\n"},
		{"the same address in two fields", form, urlencoded, "email=ada@example.org&Email=ada@example.org&message=hello", 400, address, text, "invalid email\n"},
		{"two addresses", form, urlencoded, "email=zz-typed@example.com&Email=zz-typed2@example.com", 400, address, text, "invalid email\n"},
		{"too much", form, urlencoded, large, 400, long, text, "bad request\n"},
		{"what can't be read", form, urlencoded, "message=zz-typed%zz", 400, unread, text, "bad request\n"},
		{"no address", list, urlencoded, "name=zz-typed", 400, address, text, "email is required\n"},
		{"an address in a field Email", list, urlencoded, "Email=ada@example.org", 400, address, text, "email is required\n"},
		{"an address of spaces", list, urlencoded, "email=++", 400, address, text, "email is required\n"},
		{"an address that is none", list, urlencoded, "email=zz-typed", 400, address, text, "invalid email\n"},
		{"too much", list, urlencoded, "email=zz@example.com&" + large, 400, long, text, "bad request\n"},
		{"what can't be read", list, urlencoded, "email=zz-typed%zz", 400, unread, text, "bad request\n"},
		{"too many", form, urlencoded, filledIn(1), 429, later, inJSON, `{"error":"too many requests"}` + "\n"},
		{"too many", list, urlencoded, filledIn(1), 429, later, inJSON, `{"error":"too many requests"}` + "\n"},
	} {
		where := fmt.Sprintf("T14-4 %s, to %s", tt.what, tt.to.what)
		send := func(accept string) answer {
			if tt.status == 429 {
				v := newVisitor(t, busy)
				return untilTooMany(v, func() answer { return v.sends(tt.to.path, accept, tt.kind, tt.body) })
			}
			return newVisitor(t, r).sends(tt.to.path, accept, tt.kind, tt.body)
		}
		a := send(chrome)
		ownPage(t, where, a, tt.status, append(tt.says, notSent(tt.to.noun))...)
		if regexp.MustCompile(isGone).MatchString(a.words) {
			t.Errorf("%s: the page says that it is gone: %q", where, a.words)
		}
		group := tt.to.what + ": " + tt.asBefore + tt.says[0] // the ones that may be told the same
		if other, was := told[a.words]; was && other != group {
			t.Errorf("%s: the page is the one for %q: %q", where, other, a.words)
		}
		told[a.words] = group

		a = send(asJSON)
		if a.status != tt.status || a.header.Get("Content-Type") != tt.type_ || a.body != tt.asBefore {
			t.Errorf("GRD-AC42 %s, by a program: %d %q %q, want %d %q %q as before", where, a.status, a.header.Get("Content-Type"), a.body, tt.status, tt.type_, tt.asBefore)
		}
		publicHeaders(t, where+", by a program", a)
	}
	if after := everything(t, s); after != before {
		t.Errorf("T14-4 something was stored:\n%s\nbefore: %s", after, before)
	}
}

// notStored fails unless an answer says that something could not be stored now: 500,
// or 503 with when to come back.
func notStored(t *testing.T, where string, a answer, noun string) {
	t.Helper()
	status := http.StatusInternalServerError
	if a.status == http.StatusServiceUnavailable {
		status = a.status
		if after, err := strconv.Atoi(a.header.Get("Retry-After")); err != nil || after < 1 || after > 600 {
			t.Errorf("%s: 503 with Retry-After %q, want a number of seconds", where, a.header.Get("Retry-After"))
		}
	}
	if noun == "" {
		if said := ownJSON(t, where, a, status); regexp.MustCompile(`(?i)not found|zz-|sql|` + why.String()[4:]).MatchString(strings.Replace(said, "internal error", "", 1)) {
			t.Errorf("%s: a program is told why, or that it is gone: %q", where, said)
		}
		return
	}
	ownPage(t, where, a, status, notSent(noun), tryAgain, wayBack)
	if regexp.MustCompile(isGone).MatchString(a.words) {
		t.Errorf("%s: the page says that it is gone: %q", where, a.words)
	}
}

// TestWhatCannotBeStoredIsSaidNotToBeSent refuses each query of a post in turn, and
// checks the answer against what is stored: said to be sent when it is there, and not
// sent when it is not.
func TestWhatCannotBeStoredIsSaidNotToBeSent(t *testing.T) { // GRD-AC41, T14-1
	t.Parallel()
	r, s, places := public(t, nil)
	must(t, admin(t, r).post("/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"blocked@example.com"}}), http.StatusSeeOther)
	q := watchQueries(t, s)
	rows := func() (n int) {
		t.Helper()
		if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM submissions) + (SELECT count(*) FROM waitlist_entries)").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sent := 0
	for _, what := range []struct {
		name string
		to   place
		body func() string
	}{
		{"a message", places[0], func() string { return "message=hello" }},
		{"a held message", places[0], func() string { return "email=blocked@example.com&message=hello" }},
		{"a sign-up", places[1], func() string { return filledIn(sent) }},
	} {
		for _, accept := range []string{chrome, asJSON} {
			had := rows()
			q.eachRefused(newVisitor(t, r), func() answer {
				sent++
				return newVisitor(t, r).sends(what.to.path, accept, urlencoded, what.body())
			}, func(where string, a answer) {
				where = "GRD-AC41 " + what.name + ": " + where
				stored := rows() - had
				had += stored
				if a.status == http.StatusOK || a.status == http.StatusFound {
					if stored != 1 {
						t.Errorf("%s: answered as sent (%d), and %d are stored", where, a.status, stored)
					}
					return
				}
				if stored != 0 {
					t.Errorf("%s: answered as not sent (%d), and it is stored", where, a.status)
				}
				if accept == asJSON {
					notStored(t, where, a, "")
				} else {
					notStored(t, where, a, what.to.noun)
				}
			})
		}
	}
	for _, accept := range []string{chrome, asJSON} { // T14-7: no place is told that is not known
		q.eachRefused(newVisitor(t, r), func() answer {
			return newVisitor(t, r).sends("/w/w1", accept, urlencoded, filledIn(0)+"&_honeypot=x")
		}, func(where string, a answer) {
			if (a.status == http.StatusOK || a.status == http.StatusFound) && !strings.Contains(a.to+a.body, "position") {
				t.Errorf("T14-7 %s: %d, to %q, %q, without a place", where, a.status, a.to, a.body)
			}
		})
	}
}

// A write that had no turn within its limit is worth another try, so it answers 503.
func TestABusyDatabaseSaysWhenToComeBack(t *testing.T) { // T14-1
	t.Parallel()
	r, s, places := public(t, nil)
	before := everything(t, s)
	// One connection that does not wait at all for its turn, and another that has it.
	s.DB().SetMaxOpenConns(1)
	if _, err := s.DB().Exec("PRAGMA busy_timeout = 0"); err != nil {
		t.Fatal(err)
	}
	other := another(t, s)
	if _, err := other.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	for _, p := range places {
		for _, body := range []string{"email=ada@example.org&message=hello", `email=ada@example.org&message=<a href="http://example.org/offer">look</a>`} {
			for _, accept := range []string{chrome, asJSON} {
				noun := p.noun
				if accept == asJSON {
					noun = ""
				}
				where := fmt.Sprintf("T14-1 to %s while the database is busy, Accept %.20s", p.what, accept)
				a := newVisitor(t, r).sends(p.path, accept, urlencoded, body)
				if a.status != http.StatusServiceUnavailable {
					t.Errorf("%s: %d, want 503", where, a.status)
				}
				notStored(t, where, a, noun)
			}
		}
	}
	if _, err := other.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if after := everything(t, s); after != before {
		t.Errorf("T14-1 something was stored:\n%s\nbefore: %s", after, before)
	}
	for _, p := range places {
		must(t, newVisitor(t, r).sends(p.path, chrome, urlencoded, "email=ada@example.org&message=hello"), http.StatusFound) // now
	}
}

// another is a connection of somebody else to the data of s, open already.
func another(t *testing.T, s *store.Store) *sql.Conn {
	t.Helper()
	var seq int
	var name, path string
	if err := s.DB().QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// The owner deletes it between any two queries of a post.
func TestAFormDeletedWhileAPostIsUnderWay(t *testing.T) { // GRD-AC41, T14-1
	t.Parallel()
	r, s, places := public(t, nil)
	owner := another(t, s)
	q := watchQueries(t, s)
	do := func(query string) {
		t.Helper()
		if _, err := owner.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(table string) (n int) {
		t.Helper()
		if err := owner.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i, p := range places {
		of, in := []string{"forms", "waitlists"}[i], []string{"submissions", "waitlist_entries"}[i]
		const most = 50
		late := 0
		for n := 1; ; n++ {
			if n > most {
				t.Fatalf("more than %d queries", most)
			}
			had := rows(in)
			do("CREATE TEMP TABLE kept AS SELECT * FROM main." + of)
			var a answer
			asked := q.during(func(at int) bool {
				if at == n {
					do("DELETE FROM main." + of)
				}
				return false
			}, func() { a = newVisitor(t, r).sends(p.path, chrome, urlencoded, filledIn(n)) })
			stored := rows(in) - had
			where := fmt.Sprintf("GRD-AC41 %s deleted before query %d of %d", p.what, n, asked)
			switch {
			case a.status == http.StatusFound:
				if stored != 1 {
					t.Errorf("%s: answered as sent, and %d are stored", where, stored)
				}
			case stored != 0:
				t.Errorf("%s: answered %d, and it is stored", where, a.status)
			case a.status == http.StatusNotFound:
				ownPage(t, where, a, http.StatusNotFound, notSent(p.noun), isGone)
			default:
				notStored(t, where, a, p.noun)
			}
			if n == 1 && a.status != http.StatusNotFound {
				t.Errorf("%s: %d, want 404", where, a.status)
			}
			if a.status != http.StatusFound && a.status != http.StatusNotFound {
				late++
			}
			if asked >= n {
				do("INSERT INTO main." + of + " SELECT * FROM kept")
			}
			do("DROP TABLE temp.kept")
			if asked < n {
				break
			}
		}
		if late == 0 {
			t.Errorf("GRD-AC41 %s: it was never deleted after it was looked up, so this tests nothing", p.what)
		}
	}
}

// TestTheAddressOfAFormSaysNothingOfWhetherItIsThere: opened, or asked in any other way
// than a post, it answers the same, byte for byte, for a form or a waitlist that is
// there and for one that is not.
func TestTheAddressOfAFormSaysNothingOfWhetherItIsThere(t *testing.T) { // GRD-D20, T14-6
	t.Parallel()
	r, _, places := public(t, nil)
	server := httptest.NewServer(r)
	defer server.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// A real server, since it is what leaves the body out for HEAD.
	ask := func(method, path string, accept ...string) answer {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept", strings.Join(append(accept, chrome), ", "))
		req.Header.Set("Origin", "https://shop.example")
		req.Header.Set("Access-Control-Request-Method", "POST")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Header.Del("Date")
		a := answer{path: path, status: resp.StatusCode, to: resp.Header.Get("Location"), header: resp.Header, body: bodyOf(t, resp)}
		a.elements, a.words = readHTML(a.body)
		return a
	}
	for _, method := range []string{"GET", "HEAD", "OPTIONS", "PUT", "DELETE", "PATCH", "TRACE"} {
		first := ask(method, places[0].path)
		where := "GRD-D20 " + method + " " + first.path
		if allow := first.header.Values("Allow"); first.status != http.StatusMethodNotAllowed || !slices.Equal(allow, []string{"POST"}) {
			t.Errorf("%s: %d, Allow %q, want 405 and POST alone, as before", where, first.status, allow)
		}
		if method == "GET" {
			ownPage(t, where, first, http.StatusMethodNotAllowed, `^This address only takes forms Go back to the website and fill in the form there\.$`)
		} else {
			publicHeaders(t, where, first)
			if first.body != "" {
				t.Errorf("%s: %.80q, want nothing", where, first.body)
			}
		}
		for _, p := range places {
			for _, path := range []string{p.path, p.path + "-gone", p.path[:3] + "%3Cscript%3Ealert(1)%3C%2Fscript%3E", p.path + "?zz-typed=1"} {
				a := ask(method, path)
				if a.status != first.status || a.body != first.body || !maps.EqualFunc(a.header, first.header, slices.Equal) {
					t.Errorf("GRD-D20 %s %s: another answer than %s: %d %v %.80q, and %d %v %.80q", method, path, first.path,
						a.status, a.header, a.body, first.status, first.header, first.body)
				}
			}
		}
	}
	shown, asked := ask("GET", "/f/f1"), ask("HEAD", "/f/f1")
	if a := ask("GET", "/f/f1", asJSON); a.status != shown.status || a.body != shown.body || !maps.EqualFunc(a.header, shown.header, slices.Equal) {
		t.Errorf("GRD-D20 a program that asks for JSON gets another answer: %d %v %.80q", a.status, a.header, a.body)
	}
	if !maps.EqualFunc(shown.header, asked.header, slices.Equal) {
		t.Errorf("GRD-D20 HEAD tells %v, and GET %v", asked.header, shown.header)
	}
}

// The limits of the addresses for programs are not a visitor's.
func TestAProgramThatAsksTooOftenIsToldAsBefore(t *testing.T) { // T14-4
	t.Parallel()
	r, _ := oauthRouter(t, site, true)
	v := newVisitor(t, r)
	for _, path := range []string{"/mcp", "/oauth/register", "/oauth/token"} { // one limit for all
		for accept, want := range map[string]string{chrome: "Too many requests\n", "none": "Too many requests\n", asJSON: `{"error":"too many requests"}` + "\n"} {
			a := untilTooMany(v, func() answer { return v.sends(path, accept, "application/json", "{}") })
			if a.body != want {
				t.Errorf("T14-4 %s, Accept %.20s: %.80q, want %q as before", path, accept, a.body, want)
			}
		}
	}
}

// When even that page can't be made, what is left are words that are true, not the
// page of the app.
func TestABrokenPageForVisitorsStillNamesNobody(t *testing.T) { // GRD-R17, T14-2
	t.Parallel()
	if !slices.ContainsFunc(handler.Pages, func(p handler.Page) bool { return p.File == "form_gone.html" && p.Bare }) {
		t.Fatal("form_gone.html is not one of the pages without a menu")
	}
	r, s, places := public(t, func(d *serverDeps) { delete(d.templates, "form_gone.html") })
	check := func(what string, status int, path, noun string) {
		t.Helper()
		a := newVisitor(t, r).sends(path, chrome, urlencoded, filledIn(1))
		if status == http.StatusInternalServerError && a.status == http.StatusServiceUnavailable {
			status = a.status // when waiting helps
		}
		if a.status != status || !regexp.MustCompile(notSent(noun)).MatchString(a.body) || strings.Contains(a.body, "/admin") || strings.Contains(strings.ToLower(a.body), "formward") {
			t.Errorf("GRD-R17 %s: %d %.200q, want %d and that it was not sent", what, a.status, a.body, status)
		}
		framed(t, "GRD-R17 "+what, a, true)
	}
	for _, p := range places {
		check(p.what+" that is gone", http.StatusNotFound, p.path+"-gone", p.noun)
	}
	if err := s.DB().Close(); err != nil {
		t.Fatal(err)
	}
	for _, p := range places {
		check(p.what+" without its data", http.StatusInternalServerError, p.path, p.noun)
	}
}

// TestWhatAPersonCannotSeeChangesNoAnswer: whatever is posted, the answer is the same to
// the letter with something in the field that people don't see. Only then nothing is
// stored, counted, sent or passed on. One thing differs: who is on a list already is
// answered as anybody new, so that nobody can ask for an address and leave no trace.
func TestWhatAPersonCannotSeeChangesNoAnswer(t *testing.T) { // T14-7
	t.Parallel()
	box := postbox.Open(t)
	passedOn := make(chan store.Submission, 1000)
	r, s, _ := public(t, func(d *serverDeps) {
		m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
		d.mailer, d.sendMailer, d.webhook = m, m, noted(passedOn)
	})
	for _, f := range []store.Form{{ID: "f2", Name: "Shop"}, {ID: "f3", Name: "Shop", Redirect: "https://shop.example/thanks?from=form"}} {
		f.EmailTo, f.WebhookURL = "owner@example.org", "https://chat.example/x"
		if err := s.CreateForm(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []store.Waitlist{{ID: "w2", Name: "Launch"}, {ID: "w3", Name: "Launch", Redirect: "https://shop.example/thanks?from=form"}} {
		w.ConfirmSubject, w.ConfirmBody = "Joined", "Hi"
		if err := s.CreateWaitlist(w); err != nil {
			t.Fatal(err)
		}
	}
	owner := admin(t, r)
	for kind, value := range map[string]string{"block": "blocked@example.org", "allow": "allowed@example.org"} {
		must(t, owner.post("/admin/rules", url.Values{"kind": {kind}, "type": {"email"}, "value": {value}}), http.StatusSeeOther)
	}
	// SQLite gives another number once anybody else has written anything at all: a row, or
	// how often a rule was met.
	reader := another(t, s)
	written := func() (version int) {
		t.Helper()
		if err := reader.QueryRowContext(t.Context(), "PRAGMA data_version").Scan(&version); err != nil {
			t.Fatal(err)
		}
		return version
	}

	parts, inOne := inParts(text("message", "hello"))
	_, signUp := inParts(text("email", "NEW"), text("name", "Ada"), chosen("cv", "cv.pdf", "%PDF"))
	_, wrong := inParts(text("email", "ada"), text("message", "hello"))
	n := 0
	// Who is not to be taken has an address of its own, by which it would be known later.
	from := func(ip, path, accept, kind, body string) answer {
		t.Helper()
		req := httptest.NewRequest("POST", site+path, strings.NewReader(body))
		req.Header.Set("Content-Type", kind)
		req.Header.Set("Accept", accept)
		req.Header.Set("X-Forwarded-For", ip)
		return newVisitor(t, r).send(req)
	}
	for _, tt := range []struct {
		what, path, kind, body string // NEW is an address nobody has used yet
		taken                  bool
	}{
		{"a message", "/f/f2", urlencoded, "email=NEW&message=hello", true},
		{"one with a page to go to", "/f/f2", urlencoded, "message=hello&_redirect=/other", true},
		{"one with another site to go to", "/f/f3", urlencoded, "message=hello&_redirect=https://else.example/", true},
		{"one that is held", "/f/f2", urlencoded, "message=" + url.QueryEscape(`<a href="http://example.org/offer">look</a>`), true},
		{"one of somebody blocked", "/f/f2", urlencoded, "email=blocked@example.org&message=hello", true},
		{"one of somebody let in", "/f/f3", urlencoded, "email=allowed@example.org&message=hello", true},
		{"a message with a wrong address", "/f/f2", urlencoded, "email=ada&message=hello", false},
		{"a message with two addresses", "/f/f2", urlencoded, "email=ada@example.org&Email=ada@example.org", false},
		{"no message at all", "/f/f2", urlencoded, "", false},
		{"a message with only what is for us", "/f/f2", urlencoded, "_redirect=/other&_subject=x", false},
		{"a message that can't be read", "/f/f2", urlencoded, "message=%zz", false},
		{"a message that is too long", "/f/f2", urlencoded, "message=" + strings.Repeat("a", 70<<10), false},
		{"a message as text", "/f/f2", "text/plain", "message=hello", false},
		{"a message in parts", "/f/f2", parts, inOne, true},
		{"a message in parts with a wrong address", "/f/f2", parts, wrong, false},
		{"a message in parts that breaks off", "/f/f2", parts, inOne[:len(inOne)-9], false},
		{"a message to a form that is gone", "/f/gone", urlencoded, "message=hello", false},
		{"a sign-up", "/w/w2", urlencoded, "email=NEW&name=Ada", true},
		{"one with a page to go to", "/w/w2", urlencoded, "email=NEW&_redirect=/other", true},
		{"one with another site to go to", "/w/w3", urlencoded, "email=NEW&_redirect=https://else.example/", true},
		{"a sign-up without an address", "/w/w2", urlencoded, "name=Ada", false},
		{"a sign-up with an address of spaces", "/w/w2", urlencoded, "email=++", false},
		{"a sign-up with the address in a field Email", "/w/w2", urlencoded, "Email=ada@example.org", false},
		{"a sign-up with a wrong address", "/w/w2", urlencoded, "email=ada", false},
		{"no sign-up at all", "/w/w2", urlencoded, "", false},
		{"a sign-up that can't be read", "/w/w2", urlencoded, "email=%zz", false},
		{"a sign-up that is too long", "/w/w2", urlencoded, "email=ada@example.org&name=" + strings.Repeat("a", 70<<10), false},
		{"a sign-up as text", "/w/w2", "text/plain", "email=ada@example.org", false},
		{"a sign-up in parts, with a file", "/w/w2", parts, signUp, true},
		{"a sign-up to a list that is gone", "/w/gone", urlencoded, "email=ada@example.org", false},
	} {
		// It is there and empty when a person sends the example code, and not there at all
		// when the owner left it out.
		for _, as := range []struct{ without, accept string }{{"", chrome}, {"_honeypot=", chrome}, {"", asJSON}} {
			without, accept := as.without, as.accept
			where := fmt.Sprintf("T14-7 %s, to %s, Accept %.20s", tt.what, tt.path, accept)
			send := func(who, field, query string) answer {
				t.Helper()
				n++
				body := strings.ReplaceAll(tt.body, "NEW", fmt.Sprintf("%s%d@example.org", who, n))
				switch {
				case field == "":
				case tt.kind == urlencoded:
					body = strings.TrimSuffix(field+"&"+body, "&")
				case tt.kind == parts:
					_, value, _ := strings.Cut(field, "=")
					_, first := inParts(text("_honeypot", strings.ReplaceAll(value, "+", " ")))
					body = strings.TrimSuffix(first, "--"+boundary+"--\r\n") + body
				}
				return from(fmt.Sprintf("2001:db8:%s::%x", map[string]string{"is": "1", "not": "bad"}[who], n), tt.path+query, accept, tt.kind, body)
			}
			before := written()
			filled := map[string]answer{
				"filled in":          send("not", "_honeypot=x", ""),
				"with a space in it": send("not", "_honeypot=+", ""),
				"in the address":     send("not", "", "?_honeypot=x"),
			}
			if written() != before {
				t.Fatalf("%s: with the field filled in something is kept", where)
			}
			a := send("is", without, "")
			if kept := written() != before; kept != tt.taken {
				t.Fatalf("%s: without it something is kept: %v, want %v, so this tests nothing", where, kept, tt.taken)
			}
			for how, b := range filled {
				if b.status != a.status || b.body != a.body || !maps.EqualFunc(b.header, a.header, slices.Equal) {
					t.Errorf("%s, %s: %d %v %.300q, and without it %d %v %.300q", where, how, b.status, b.header, b.body, a.status, a.header, a.body)
				}
			}
		}
	}

	// Whether an address is on the list: the first of it, one in the middle and the last.
	people := []string{"first@example.org", "middle@example.org", "last@example.org"}
	for _, list := range []struct{ id, to string }{{"w4", "/success?position=4"}, {"w5", "https://shop.example/thanks?from=form&position=4"}} {
		if err := s.CreateWaitlist(store.Waitlist{ID: list.id, Name: "Launch", ConfirmSubject: "Joined", ConfirmBody: "Hi",
			Redirect: map[string]string{"w5": "https://shop.example/thanks?from=form"}[list.id]}); err != nil {
			t.Fatal(err)
		}
		for _, email := range people {
			must(t, from("2001:db8:1::1", "/w/"+list.id, chrome, urlencoded, "email="+email), http.StatusFound)
		}
		before := written()
		for _, accept := range []string{chrome, asJSON} {
			ask := func(email, more, query string) answer {
				return from("2001:db8:bad::2", "/w/"+list.id+query, accept, urlencoded, "email="+url.QueryEscape(email)+more)
			}
			fresh := ask("nobody@example.org", "&_honeypot=x", "")
			to, body := list.to, ""
			if accept == asJSON {
				to, body = "", `{"already_joined":false,"position":4,"success":true}`+"\n"
			}
			if fresh.to != to || accept == asJSON && fresh.body != body {
				t.Errorf("T14-7 somebody new, to %s, Accept %.20s: %d, to %q, %q, want to %q, %q", list.id, accept, fresh.status, fresh.to, fresh.body, to, body)
			}
			for _, email := range people {
				name, _, _ := strings.Cut(email, "@")
				for _, typed := range []string{email, strings.ToUpper(email), name + "@Example.Org", "  " + email + " ", email + ".", "<" + email + ">", "Ada <" + email + ">", `"` + name + `"@example.org`} {
					for how, a := range map[string]answer{"": ask(typed, "&_honeypot=x", ""), "with a name": ask(typed, "&name=Ada&_honeypot=x", ""), "in the address": ask(typed, "", "?_honeypot=x")} {
						if a.status != fresh.status || a.body != fresh.body || !maps.EqualFunc(a.header, fresh.header, slices.Equal) {
							t.Errorf("T14-7 %q is on the list %s, Accept %.20s, %s: %d, to %q, %q, and somebody new %d, to %q, %q",
								typed, list.id, accept, how, a.status, a.to, a.body, fresh.status, fresh.to, fresh.body)
						}
					}
				}
			}
		}
		if written() != before {
			t.Fatalf("T14-7 on the list %s something is kept", list.id)
		}
	}

	// Too many from one computer are held: these are not among them.
	const one = "2001:db8:bad::1"
	for range 5 {
		from(one, "/f/f2", chrome, urlencoded, "message=hello&_honeypot=x")
	}
	from(one, "/f/f2", chrome, urlencoded, "message=mine")
	var held bool
	if err := s.DB().QueryRow("SELECT is_held FROM submissions WHERE ip = ?", one).Scan(&held); err != nil || held {
		t.Errorf("T14-7 the first message of one computer that is taken: held %v, %v; the ones with the field filled in were counted", held, err)
	}

	var messages, signups int
	if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM submissions WHERE is_held = 0), (SELECT count(*) FROM waitlist_entries)").Scan(&messages, &signups); err != nil {
		t.Fatal(err)
	}
	for range messages { // those that are taken were posted after the others
		select {
		case sub := <-passedOn:
			if strings.HasPrefix(sub.IP, "2001:db8:bad:") && sub.Data["message"] != "mine" {
				t.Errorf("T14-7 with the field filled in it is passed on: %+v", sub)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("T14-7 of %d messages that were taken, one was not passed on in 30 seconds", messages)
		}
	}
	for _, m := range box.Wait(t, messages+signups) {
		if e := m.Open(t); strings.HasPrefix(e.To.Address, "not") {
			t.Errorf("T14-7 an email went to %s, who was not taken", e.To.Address)
		}
	}
	if n, m := len(passedOn), len(box.Got())-messages-signups; n != 0 || m != 0 {
		t.Errorf("T14-7 %d messages more were passed on, and %d emails more were sent, than were taken", n, m)
	}
}

// noted stands for the chat service: it hands on what it is sent.
type noted chan store.Submission

func (n noted) Send(_ store.Form, sub store.Submission) error {
	n <- sub
	return nil
}

// TestASignUpThatIsNotKeptAtTheEndIsNotTaken: everything of it went well but the last
// step, which is where a full disk is noticed.
func TestASignUpThatIsNotKeptAtTheEndIsNotTaken(t *testing.T) { // T14-1, GRD-AC41
	t.Parallel()
	box := postbox.Open(t)
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.sendMailer = &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
	})
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "Joined", ConfirmBody: "Hi"}); err != nil {
		t.Fatal(err)
	}
	s.DB().SetMaxIdleConns(0) // so that nothing of a failed one is left on a connection
	do := func(query string) {
		t.Helper()
		if _, err := s.DB().Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	before := everything(t, s)
	// What it leaves is only looked at as it is committed, and is refused there.
	do(`CREATE TABLE zz_owed (form_id TEXT REFERENCES forms(id) DEFERRABLE INITIALLY DEFERRED)`)
	do(`CREATE TRIGGER zz_at_the_end AFTER INSERT ON waitlist_entries BEGIN INSERT INTO zz_owed VALUES ('nobody'); END`)
	for i, accept := range []string{chrome, asJSON, chrome} {
		noun := map[string]string{chrome: "sign-?up"}[accept]
		where := fmt.Sprintf("T14-1 not kept at the end, Accept %.20s", accept)
		a := newVisitor(t, r).sends("/w/w1", accept, urlencoded, fmt.Sprintf("email=not%d@example.org", i))
		if a.status != http.StatusInternalServerError {
			t.Errorf("%s: %d, to %q, want 500", where, a.status, a.to)
		}
		notStored(t, where, a, noun)
	}
	do(`DROP TRIGGER zz_at_the_end`)
	do(`DROP TABLE zz_owed`)
	if after := everything(t, s); after != before {
		t.Errorf("T14-1 it is there:\n%s\nbefore: %s", after, before)
	}
	a := must(t, newVisitor(t, r).sends("/w/w1", asJSON, urlencoded, "email=not0@example.org"), http.StatusOK)
	if want := `{"already_joined":false,"position":1,"success":true}`; strings.TrimSpace(a.body) != want {
		t.Errorf("T14-1 the next try is told %q, want %s", a.body, want)
	}
	for _, m := range box.Wait(t, 1) { // the last one asked for
		if e := m.Open(t); e.To.Address != "not0@example.org" {
			t.Errorf("T14-1 an email went to %s, whose sign-up was not kept", e.To.Address)
		}
	}
	if got := box.Got(); len(got) != 1 {
		t.Errorf("T14-1 %d emails were sent, want 1", len(got))
	}
}

// framed fails unless an answer may stand in a frame of another website, or may not.
func framed(t *testing.T, where string, a answer, may bool) {
	t.Helper()
	want := []string{"DENY"}
	if may {
		want = nil
	}
	if got := a.header.Values("X-Frame-Options"); !slices.Equal(got, want) {
		t.Errorf("T14-6 %s: X-Frame-Options is %q, want %q", where, got, want)
	}
}

// inAFrame is every page there is, and whether a website may show it in a frame: the
// ones for its visitors alone, which hold no session and nothing to press. A new page
// has to be put here.
var inAFrame = map[string]bool{
	"success.html": true, "form_gone.html": true,

	"home.html": false, "dashboard.html": false, "form_new.html": false, "form_edit.html": false, "form_detail.html": false,
	"submission_detail.html": false, "search.html": false, "quarantine.html": false, "rules.html": false, "waitlists.html": false,
	"waitlist_new.html": false, "waitlist_edit.html": false, "waitlist_detail.html": false, "broadcast_new.html": false,
	"broadcast_detail.html": false, "users.html": false, "users_new.html": false, "account.html": false, "tokens.html": false,
	"token_new.html": false, "backups.html": false, "login.html": false, "oauth_consent.html": false, "404.html": false, "500.html": false,
}

// TestOnlyThePagesForVisitorsMayBeFramed: the list by page is held by
// TestEveryPageThatBreaksSaysSomethingWentWrong, which opens each. Here is every
// address, for who is signed in and who is not, whatever it answers.
func TestOnlyThePagesForVisitorsMayBeFramed(t *testing.T) { // T14-6
	t.Parallel()
	r, _ := oauthRouter(t, site, true)
	owner := admin(t, r)
	forVisitors := map[string]bool{"GET /success": true, "GET /f/{formID}": true, "GET /w/{waitlistID}": true, "POST /f/{formID}": true, "POST /w/{waitlistID}": true}
	var routes []string
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	routes = append(routes, "GET /f/{formID}", "GET /w/{waitlistID}", "GET /no-such-page", "POST /f/", "GET /f/")
	looked := map[string]bool{}
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		if method != "GET" && method != "POST" || strings.HasSuffix(path, "/logout") {
			continue
		}
		path = regexp.MustCompile(`\{[^}]*\}|\*`).ReplaceAllString(path, "zz")
		for who, v := range map[string]*visitor{"the owner": owner, "a visitor": newVisitor(t, r)} {
			framed(t, route+" by "+who, v.send(asBrowser(method, path)), forVisitors[route])
		}
		looked[route] = true
	}
	for route := range forVisitors {
		if !looked[route] {
			t.Errorf("T14-6 %s is no address", route)
		}
	}
}
