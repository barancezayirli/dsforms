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
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Who gets into an organization, and what everybody else is told (design E1, E2).

// neverWas is what no organization is called, in the letters of one.
const neverWas = "Zk3Wq9TnBx"

// noOrganization are ids with characters that no organization has, as an address writes them.
var noOrganization = []string{"a%20b", "..", "%2e%2e", "a%2fb", "..%2fservice", "a%00", "a%0a", "a.db", "caf%c3%a9", "%3Cscript%3E", strings.Repeat("a", 65), "a;b", "%ff"}

// sameAnswer says in what two answers differ, or "".
func sameAnswer(a, b answer) string {
	header := func(a answer) string {
		h := a.header.Clone()
		h.Del("Date")
		return fmt.Sprint(h)
	}
	switch {
	case a.status != b.status:
		return fmt.Sprintf("%d and %d", a.status, b.status)
	case a.to != b.to:
		return fmt.Sprintf("to %q and to %q", a.to, b.to)
	case header(a) != header(b):
		return fmt.Sprintf("the headers %s and %s", header(a), header(b))
	case a.body != b.body:
		return fmt.Sprintf("the words %.300q and %.300q", a.body, b.body)
	}
	return ""
}

// waysToAsk are the kinds of request that are made to a page.
var waysToAsk = map[string]func(path string) *http.Request{
	"opened":       func(path string) *http.Request { return asBrowser("GET", path) },
	"as a piece":   func(path string) *http.Request { return aPiece("GET", path) },
	"asked about":  func(path string) *http.Request { return asBrowser("HEAD", path) },
	"sent to":      func(path string) *http.Request { return asBrowser("POST", path) },
	"by a program": func(path string) *http.Request { return asBrowser("DELETE", path) },
	"with a cookie": func(path string) *http.Request {
		r := asBrowser("GET", path)
		r.Header.Set("Cookie", "org="+path)
		return r
	},
}

// TestNobodyIsToldWhatOrganizationsThereAre: to somebody who is signed in, one they are not
// in, one that never was and one that never could be are one page, and none was opened.
func TestNobodyIsToldWhatOrganizationsThereAre(t *testing.T) { // ORG-AC9, E1
	t.Parallel()
	h := theService(t, nil)
	stranger, member := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	pages := []string{"/admin", "/admin/forms", "/admin/forms/zz-box-f", "/admin/forms/zz-box-f/submissions/zz-box-1", "/admin/quarantine",
		"/admin/quarantine/empty", "/admin/nothing", "/admin/", "", "/", "/f/zz-box-f", "/admin/forms?next=/o/x"}
	ask := func(when string) {
		for way, request := range waysToAsk {
			for _, page := range pages {
				never := stranger.send(request(rootOf(neverWas) + page))
				if never.status != http.StatusNotFound || way == "opened" && !strings.Contains(never.words, "Page not found") {
					t.Errorf("ORG-AC9 %s, %q of one that never was, %s: %d %.200q, want the page for an address that is not there", when, page, way, never.status, never.words)
				}
				if strings.Contains(never.body, neverWas) || len(never.cookies) > 0 {
					t.Errorf("ORG-AC9 %s, %q %s: the page names the organization or keeps a cookie: %v", when, page, way, never.cookies)
				}
				for _, id := range append([]string{h.box}, noOrganization...) {
					if is := sameAnswer(stranger.send(request(rootOf(id)+page)), never); is != "" {
						t.Errorf("ORG-AC9 %s, %q of %.20q and of one that never was, %s: %s", when, page, id, way, is)
					}
				}
			}
		}
	}
	if n := h.opens(func() { ask("closed") }); n != 0 {
		t.Errorf("ORG-AC9 for a stranger %d databases were opened, so the time tells something", n)
	}
	before := h.holds(h.box)
	must(t, member.get(member.root+"/admin/forms/zz-box-f"), http.StatusOK)
	ask("open") // for its member
	if after := h.holds(h.box); after != before {
		t.Errorf("ORG-AC9 a stranger changed it from %s to %s", before, after)
	}
}

// asIfAt is an answer with ID in the place of an id.
func asIfAt(a answer, id string) answer {
	put := func(text string) string { return strings.ReplaceAll(text, id, "ID") }
	a.path, a.to, a.body, a.words = put(a.path), put(a.to), put(a.body), put(a.words)
	h := http.Header{}
	for name, values := range a.header {
		for _, one := range values {
			h.Add(name, put(one))
		}
	}
	a.header = h
	return a
}

// TestWhoeverIsSignedOutIsAskedToSignIn, for one that is there and for one that never was,
// in the words of an install.
func TestWhoeverIsSignedOutIsAskedToSignIn(t *testing.T) { // ORG-AC9
	t.Parallel()
	h := theService(t, nil)
	install, _ := testRouter(t)
	opened := h.opens(func() {
		for way, request := range waysToAsk {
			for _, page := range []string{"/admin", "/admin/forms/zz-box-f?page=2", "/admin/forms/zz-box-f/submissions/zz-box-1", "/admin/nothing", "/admin/login", "/admin/login?error=1"} {
				if way == "sent to" && strings.HasPrefix(page, "/admin/login") {
					continue // below, with a password
				}
				there := asIfAt(newVisitor(t, h).send(request(rootOf(h.box)+page)), h.box)
				if is := sameAnswer(there, asIfAt(newVisitor(t, h).send(request(rootOf(neverWas)+page)), neverWas)); is != "" {
					t.Errorf("ORG-AC9 signed out, %q of one that is there and of one that never was, %s: %s", page, way, is)
				}
				if page == "/admin/nothing" {
					if there.status == http.StatusOK {
						t.Errorf("ORG-AC9 signed out, %q %s is a page", page, way)
					}
					continue // whether an address is one of the app is no secret
				}
				today := newVisitor(t, install).send(request(page))
				if today.status == http.StatusMethodNotAllowed {
					continue // the same for both is all there is to ask
				}
				if want := strings.ReplaceAll(today.to, "%2Fadmin", "%2Fo%2FID%2Fadmin"); there.status != today.status || want != "" && there.to != "/o/ID"+want {
					t.Errorf("ORG-AC9 signed out, %q %s answers %d to %q, and an install %d to %q", page, way, there.status, there.to, today.status, today.to)
				}
			}
		}
		// A password that is wrong tells no more.
		for _, who := range []string{h.ben.Username, "nobody@people.example"} {
			tries := map[string]answer{}
			for _, id := range []string{h.box, neverWas} {
				v := newVisitor(t, h)
				v.root = rootOf(id)
				tries[id] = asIfAt(v.signIn(v.get(v.root+"/admin/login?next="+url.QueryEscape(v.root+"/admin/forms")), who, "wrong"), id)
			}
			if is := sameAnswer(tries[h.box], tries[neverWas]); is != "" || !strings.HasPrefix(tries[h.box].to, "/o/ID/admin/login?error=1") {
				t.Errorf("ORG-AC9 a wrong password at one that is there and at one that never was: %s; to %q", is, tries[h.box].to)
			}
		}
		for _, id := range noOrganization {
			if a := newVisitor(t, h).get(rootOf(id) + "/admin"); a.status != http.StatusNotFound && a.status != http.StatusFound || strings.Contains(a.to, "//") {
				t.Errorf("ORG-AC9 signed out, %.20q answers %d to %q", id, a.status, a.to)
			}
		}
	})
	if opened != 0 {
		t.Errorf("ORG-AC9 for whoever is signed out %d databases were opened", opened)
	}
}

// TestSigningInLeadsToThePageThatWasAskedFor, and to that of a stranger for nobody.
func TestSigningInLeadsToThePageThatWasAskedFor(t *testing.T) { // ORG-AC9, ORG-AC8
	t.Parallel()
	h := theService(t, nil)
	for _, tc := range []struct {
		who  access.User
		id   string
		page string
		want int
	}{
		{h.ben, h.box, "/admin/forms/zz-box-f?page=1", http.StatusOK},
		{h.mia, h.acme, "/admin/forms/zz-acme-f/submissions/zz-acme-1", http.StatusOK},
		{h.ada, h.box, "/admin/forms/zz-box-f", http.StatusNotFound},
		{h.ada, neverWas, "/admin/forms/zz-box-f", http.StatusNotFound},
	} {
		v := newVisitor(t, h)
		v.root = rootOf(tc.id)
		asked := must(t, v.get(v.root+tc.page), http.StatusFound)
		in := must(t, v.signIn(must(t, v.get(asked.to), http.StatusOK), tc.who.Username, theirPassphrase), http.StatusFound)
		if in.to != v.root+tc.page {
			t.Errorf("ORG-AC8 signed in, %s goes to %q, want %q", tc.who.Username, in.to, v.root+tc.page)
		}
		must(t, v.get(v.root+tc.page), tc.want)
	}
}

// TestWrongPasswordsAreCountedForTheWholeService: whoever guesses could take another
// organization's address for every try, and each has the same people.
func TestWrongPasswordsAreCountedForTheWholeService(t *testing.T) { // ORG-AC8, E16
	t.Parallel()
	h := theService(t, nil)
	v := newVisitor(t, h)
	page := must(t, v.get(rootOf(h.box)+"/admin/login"), http.StatusOK)
	for n := range 5 {
		v.root = rootOf([]string{h.box, h.acme, fmt.Sprint(neverWas, n)}[n%3])
		must(t, v.signIn(page, h.ben.Username, "wrong"), http.StatusFound)
	}
	for _, id := range []string{h.box, h.acme, neverWas} {
		v.root = rootOf(id)
		if a := v.signIn(page, h.ben.Username, theirPassphrase); a.status != http.StatusTooManyRequests || !strings.Contains(a.words, "15 minutes") {
			t.Errorf("ORG-AC8 after five wrong ones at several organizations, %q answers %d to %q", id, a.status, a.to)
		}
	}
	at := newVisitor(t, h) // somebody else, elsewhere
	at.root = rootOf(h.box)
	req := httptest.NewRequest("POST", site+at.root+"/admin/login", strings.NewReader(url.Values{"username": {h.ben.Username}, "password": {theirPassphrase}}.Encode()))
	req.Header.Set("Content-Type", urlencoded)
	req.Header.Set("X-Forwarded-For", "203.0.113.77")
	must(t, at.send(req), http.StatusFound)
}

// TestSigningInTakesNothingOffTheCount: any stranger can have an account of their own here,
// and would sign in to it between their tries at somebody else's. On an install the owner
// makes the accounts, and whoever signs in begins anew.
func TestSigningInTakesNothingOffTheCount(t *testing.T) { // ORG-AC8, E16
	t.Parallel()
	guess := func(v *visitor, id, theirs, own, ownPassphrase string) (last answer) {
		t.Helper()
		v.root = id
		page := must(t, v.get(v.root+"/admin/login"), http.StatusOK)
		for range 4 {
			must(t, v.signIn(page, theirs, "wrong"), http.StatusFound)
		}
		if a := must(t, v.signIn(page, own, ownPassphrase), http.StatusFound); strings.Contains(a.to, "/login") {
			t.Fatalf("four wrong ones, and the right one of another account leads to %q", a.to)
		}
		must(t, v.signIn(page, theirs, "wrong"), http.StatusFound)
		return v.signIn(page, theirs, ownPassphrase)
	}
	h := theService(t, nil)
	for n, id := range []string{rootOf(h.box), "", rootOf(neverWas)} {
		v := newVisitor(t, from{fmt.Sprintf("203.0.113.%d", 20+n), h})
		if a := guess(v, id, h.ben.Username, h.jon.Username, theirPassphrase); a.status != http.StatusTooManyRequests {
			t.Errorf("ORG-AC8 five wrong ones at %q, with a right one of their own between: %d to %q, want 429", id, a.status, a.to)
		}
	}
	install, _ := testRouter(t)
	if a := guess(newVisitor(t, install), "", "ada", "admin", "admin"); a.status != http.StatusFound {
		t.Errorf("ORG-AC29 on an install, two wrong ones after a right one: %d to %q", a.status, a.to)
	}
}

// from is a program that everybody reaches from one computer.
type from struct {
	ip string
	to http.Handler
}

func (f from) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Header.Set("X-Forwarded-For", f.ip)
	f.to.ServeHTTP(w, r)
}

// TestWhoeverIsRemovedIsOutAtTheNextRequest: nothing of who is in it is kept.
func TestWhoeverIsRemovedIsOutAtTheNextRequest(t *testing.T) { // ORG-AC9, ORG-AC14, E2
	t.Parallel()
	h := theService(t, nil)
	mia := h.as(h.mia, h.box)
	must(t, mia.get(mia.root+"/admin/forms"), http.StatusOK)
	if err := h.main.RemoveMember(h.box, h.mia.ID, h.ben.ID); err != nil {
		t.Fatal(err)
	}
	before := h.holds(h.box)
	stranger := h.as(h.ada, h.acme)
	for way, request := range waysToAsk {
		for _, page := range []string{"/admin/forms", "/admin/quarantine/empty", "/admin/forms/zz-box-f/delete"} {
			if is := sameAnswer(mia.send(request(rootOf(h.box)+page)), stranger.send(request(rootOf(neverWas)+page))); is != "" {
				t.Errorf("ORG-AC14 removed a moment ago, %s %s, another answer than for one that never was: %s", page, way, is)
			}
		}
	}
	if after := h.holds(h.box); after != before {
		t.Errorf("ORG-AC14 whoever was removed changed it from %s to %s", before, after)
	}
	must(t, mia.get(rootOf(h.acme)+"/admin/forms"), http.StatusOK) // where she still is
	raw, _, err := h.main.CreateInvite(service.Invite{Organization: h.box, Email: h.mia.Username, Role: service.Member, By: h.ben.ID, Until: time.Now().Add(time.Hour)})
	if err == nil {
		_, err = h.main.Join(raw, h.mia.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	must(t, mia.get(mia.root+"/admin/forms"), http.StatusOK) // invited again
}

func TestSigningOutOfOneIsSigningOutOfAll(t *testing.T) { // ORG-AC8
	t.Parallel()
	h := theService(t, nil)
	mia := h.as(h.mia, h.box)
	must(t, mia.post(mia.root+"/admin/logout", nil), http.StatusFound)
	for _, id := range []string{h.box, h.acme} {
		if a := mia.get(rootOf(id) + "/admin/forms"); a.status != http.StatusFound || !strings.HasPrefix(a.to, rootOf(id)+"/admin/login") {
			t.Errorf("ORG-AC8 signed out, %q answers %d to %q", id, a.status, a.to)
		}
	}
}

// everyAddress calls each address of the app, by its method, from the table of an install: one that
// is added later is in it by itself.
func everyAddress(t *testing.T, each func(method, route string)) {
	t.Helper()
	install, _ := testRouter(t)
	n := 0
	if err := chi.Walk(install, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/admin") {
			n++
			each(method, route)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n < 40 {
		t.Fatalf("an install has only %d addresses of its app, so this reads the wrong table", n)
	}
}

var inBraces = regexp.MustCompile(`\{(\w+)\}`)

// TestWhatIsAnothersIsNotThere: every address with an id in it, below one's own organization
// with what belongs to another, answers as it does for what never was.
func TestWhatIsAnothersIsNotThere(t *testing.T) { // ORG-AC9, E1
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme) // who owns Acme, and may do everything there
	_, invite, err := h.main.CreateInvite(service.Invite{Organization: h.box, Email: "zz-box@people.example", Role: service.Member, By: h.ben.ID, Until: h.now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	theirs := map[string]string{"form": "zz-box-f", "sub": "zz-box-1", "held": "zz-box-h1", "waitlist": "zz-box-w", "entry": "zz-box-w-1", "letter": h.letters["zz-box"], "rule": h.rules["zz-box"], "person": h.ben.ID, "invite": invite.ID}
	kindsIn := func(route, name string) []string {
		switch {
		case name == "subID":
			return []string{"sub", "held"}
		case name == "entryID":
			return []string{"entry"}
		case name == "bid":
			return []string{"letter"}
		case strings.Contains(route, "/members/invites/"):
			return []string{"invite"}
		case strings.Contains(route, "/members/"):
			return []string{"person"}
		case strings.Contains(route, "/waitlists/"):
			return []string{"waitlist"}
		case strings.Contains(route, "/submissions/{id}"), strings.Contains(route, "/quarantine/"):
			return []string{"sub", "held"}
		case strings.Contains(route, "/rules/"):
			return []string{"rule"}
		case strings.Contains(route, "/forms/"):
			return []string{"form"}
		}
		return slices.Sorted(maps.Keys(theirs))
	}
	before, own := h.holds(h.box), h.holds(h.acme)
	must(t, ada.get(ada.root+"/admin/forms"), http.StatusOK) // so that Acme is the one she used last
	h.settled()
	people := dbfail.Keep(t, h.main.DB())
	asked := 0
	// Of an install, and what an organization has beside that.
	each := func(do func(method, route string)) {
		t.Helper()
		seen := map[string]bool{}
		everyAddress(t, func(method, route string) { seen[method+route] = true; do(method, route) })
		added := 0
		for name := range asksOf(t, h.table(h.acme), rootOf(h.acme)) {
			if method, route, _ := strings.Cut(name, " "); !seen[method+route] && strings.HasPrefix(route, "/admin/") && strings.Contains(route, "{") {
				added++
				do(method, route)
			}
		}
		if added < 4 {
			t.Errorf("ORG-AC9 an organization has only %d addresses with an id that an install has not, want those of its people and invites", added)
		}
	}
	each(func(method, route string) {
		names := inBraces.FindAllStringSubmatch(route, -1)
		if len(names) == 0 {
			return
		}
		// Alone, and below what is one's own: a message of another below one's own form.
		for _, last := range kindsIn(route, names[len(names)-1][1]) {
			for _, below := range []string{"theirs", "own"} {
				if below == "own" && len(names) == 1 {
					continue
				}
				at := func(id string) string {
					path := route
					for i, name := range names {
						value := id
						if i < len(names)-1 {
							value = theirs[kindsIn(route, name[1])[0]]
							if below == "own" {
								value = strings.Replace(value, "zz-box", "zz-acme", 1)
							}
						}
						path = strings.Replace(path, name[0], value, 1)
					}
					return ada.root + path
				}
				asked++
				fields := url.Values{"name": {"zz-new"}, "subject": {"x"}, "body": {"x"}, "confirm": {"yes"}, "role": {"member"}}
				ask := func(id string) answer {
					req := httptest.NewRequest(method, site+at(id), strings.NewReader(fields.Encode()))
					req.Header.Set("Content-Type", urlencoded)
					a := asIfAt(ada.send(req), id)
					a.header.Del("Set-Cookie") // a notice is signed with the time
					return a
				}
				got, never := ask(theirs[last]), ask("zz-never")
				if is := sameAnswer(got, never); is != "" {
					t.Errorf("ORG-AC9 %s %s with the %s of another (%s): %s", method, route, last, below, is)
				}
				if strings.Contains(got.body, "zz-box") || got.status == http.StatusOK && method == "GET" {
					t.Errorf("ORG-AC9 %s %s with the %s of another (%s): %d %.300q", method, route, last, below, got.status, got.words)
				}
			}
		}
	})
	if asked < 25 {
		t.Errorf("only %d addresses with an id were asked", asked)
	}
	h.settled()
	if changed := people.Changed(); changed != "" {
		t.Errorf("ORG-AC9 it changed in the main database\n%s", changed)
	}
	if after := h.holds(h.box); after != before {
		t.Errorf("ORG-AC9 it was changed from %s to %s", before, after)
	}
	if after := h.holds(h.acme); after != own {
		t.Errorf("ORG-AC9 what was asked for changed one's own, from %s to %s", own, after)
	}
}

// TestIDsInAFormAreLookedForInItsOwnOrganization: what is ticked in a list, or picked for a
// filter, comes from the browser too.
func TestIDsInAFormAreLookedForInItsOwnOrganization(t *testing.T) { // ORG-AC9, E1
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	before := h.holds(h.box)
	// send says what the page after it says, which counts what was done.
	send := func(to string, fields url.Values, of string) string {
		t.Helper()
		of = map[string]string{"theirs": "zz-box", "nobody's": "zz-never", "one's own": "zz-acme"}[of]
		mine := url.Values{}
		for name, values := range fields {
			for _, one := range values {
				mine.Add(name, strings.ReplaceAll(one, "ID", of))
			}
		}
		a := ada.post(ada.root+to, mine)
		if a.to != "" {
			a = ada.get(a.to)
		}
		return strings.ReplaceAll(notices(a)+" "+fmt.Sprint(a.status), of, "ID")
	}
	for _, tc := range []struct {
		to     string
		fields url.Values
	}{
		{"/admin/forms/zz-acme-f/submissions/bulk-delete", url.Values{"ids": {"ID-1", "ID-2"}}},
		{"/admin/quarantine/picked", url.Values{"ids": {"ID-h1"}, "do": {"restore"}}},
		{"/admin/quarantine/picked", url.Values{"ids": {"ID-h2"}, "do": {"delete"}}},
		{"/admin/quarantine/delete", url.Values{"ids": {"ID-h3"}}},
		{"/admin/tokens", url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"listed"}, "form_ids": {"ID-f"}}},
	} {
		theirs, nobodys := send(tc.to, tc.fields, "theirs"), send(tc.to, tc.fields, "nobody's")
		if theirs != nobodys {
			t.Errorf("ORG-AC9 %s says %q of the ids of another, and %q of what never was", tc.to, theirs, nobodys)
		}
		if own := send(tc.to, tc.fields, "one's own"); own == nobodys {
			t.Errorf("%s says %q of one's own too, so this tests nothing", tc.to, own)
		}
	}
	for _, page := range []string{"/admin/quarantine?form=zz-box-f", "/admin/quarantine?sel=zz-box-h1", "/admin/search?q=zz-box", "/admin?form=zz-box-f"} {
		// The search shows again what was searched for.
		if a := ada.get(ada.root + page); strings.Contains(a.words, "Jane zz-box") || strings.Contains(a.words, "Joe zz-box") || strings.Contains(a.words, "Quotes zz-box") {
			t.Errorf("ORG-AC9 %s shows what belongs to another: %.300q", page, a.words)
		}
	}
	if after := h.holds(h.box); after != before {
		t.Errorf("ORG-AC9 it was changed from %s to %s", before, after)
	}
}

// TestOldLinksLeadToTheOrganizationUsedLast: a bookmark, or an email from before.
func TestOldLinksLeadToTheOrganizationUsedLast(t *testing.T) { // ORG-R2, ORG-AC14
	t.Parallel()
	h := theService(t, nil)
	leads := func(when string, v *visitor, id string) {
		t.Helper()
		for _, path := range []string{"/admin", "/admin/forms", "/admin/forms/f1/submissions/m1?page=2&q=a%20b", "/admin/login"} {
			a := v.get(path)
			if path == "/admin/login" && a.status == http.StatusOK {
				continue // the page to sign in is one for everybody
			}
			if a.status != http.StatusFound || a.to != rootOf(id)+path {
				t.Errorf("ORG-R2 %s, %s answers %d to %q, want %q", when, path, a.status, a.to, rootOf(id)+path)
			}
		}
		if a := v.get("/"); a.status != http.StatusFound || a.to != rootOf(id)+"/admin" && a.to != "/admin" {
			t.Errorf("ORG-R2 %s, / answers %d to %q", when, a.status, a.to)
		}
	}
	mia := h.as(h.mia, "")
	for _, id := range []string{h.box, h.acme, h.box} {
		must(t, mia.get(rootOf(id)+"/admin/forms"), http.StatusOK)
		h.usedLast(h.mia, id)
		leads("after she looked at it", mia, id)
	}
	leads("in another browser", h.as(h.mia, ""), h.box)
	h.starts(nil)
	mia.r = h
	leads("after a new start", mia, h.box)
	if err := h.main.RemoveMember(h.box, h.mia.ID, h.ben.ID); err != nil {
		t.Fatal(err)
	}
	leads("removed from it", mia, h.acme)
	leads("who has looked at none yet", h.as(h.ben, ""), h.box)

	// Whoever is in none is told that, whichever address they come by, and of nobody's.
	jon := h.as(h.jon, "")
	for _, path := range []string{"/", "/admin", "/admin/forms", "/admin/forms/zz-box-f"} {
		a := jon.lands(jon.get(path))
		inNone(t, "ORG-R2", a)
		if strings.Contains(a.body, h.box) || strings.Contains(a.body, h.acme) || strings.Contains(a.body, "zz-") {
			t.Errorf("ORG-AC9 who is in none is told of another's at %s: %.300s", path, a.body)
		}
	}
	page := jon.lands(jon.get("/admin"))
	out := "Sign out"
	if page.buttonOf(out) == nil {
		out = "Log out"
	}
	jon.press(page, out, nil)
	if a := jon.get("/admin"); !strings.HasPrefix(a.to, "/admin/login") {
		t.Errorf("ORG-R2 who is in none and signs out gets %d to %q", a.status, a.to)
	}
	// Signed out, they are asked to sign in, and then led on.
	signedOut := newVisitor(t, h)
	asked := must(t, signedOut.get("/admin/forms/zz-acme-f"), http.StatusFound)
	in := must(t, signedOut.signIn(must(t, signedOut.get(asked.to), http.StatusOK), h.mia.Username, theirPassphrase), http.StatusFound)
	for n := 0; in.to != rootOf(h.acme)+"/admin/forms/zz-acme-f"; n++ {
		if n == 3 {
			t.Fatalf("ORG-R2 after signing in on the way to an old link the browser ends at %q", in.to)
		}
		in = must(t, signedOut.get(in.to), http.StatusFound)
	}
}

// TestNothingIsDoneAtAnOldAddress: which organization it would be done in is a guess, and
// "Empty quarantine" must not guess.
func TestNothingIsDoneAtAnOldAddress(t *testing.T) { // ORG-AC10
	t.Parallel()
	h := theService(t, nil)
	mia := h.as(h.mia, "")
	must(t, mia.get(rootOf(h.box)+"/admin/quarantine"), http.StatusOK)
	h.usedLast(h.mia, h.box) // whose ids are asked for below
	box, acme := h.holds(h.box), h.holds(h.acme)
	everyAddress(t, func(method, route string) {
		if method != "POST" || route == "/admin/login" || route == "/admin/logout" {
			return
		}
		path := strings.NewReplacer("/quarantine/{id}", "/quarantine/zz-box-h1", "/submissions/{id}", "/submissions/zz-box-1",
			"/waitlists/{id}", "/waitlists/zz-box-w", "{entryID}", "zz-box-w-1", "{id}", "zz-box-f").Replace(route)
		a := mia.post(path, url.Values{"name": {"zz-new"}, "ids": {"zz-box-h1"}})
		if a.status == http.StatusTemporaryRedirect || a.status == http.StatusPermanentRedirect || a.status == http.StatusOK {
			t.Errorf("ORG-AC10 POST %s answers %d to %q, which does it somewhere", path, a.status, a.to)
		}
	})
	if h.holds(h.box) != box || h.holds(h.acme) != acme {
		t.Error("ORG-AC10 something was done at an address without an organization")
	}
}

// TestLookingAgainWritesNothing: everybody's pages would wait for one write each.
func TestLookingAgainWritesNothing(t *testing.T) { // ORG-R2, E15
	t.Parallel()
	h := theService(t, nil)
	mia := h.as(h.mia, h.box)
	must(t, mia.get(mia.root+"/admin/forms"), http.StatusOK)
	h.usedLast(h.mia, h.box)
	h.databaseNoted(h.box)
	beside := openShared(t, h.dir+"/service.db")
	version := func() (n int) {
		t.Helper()
		if err := beside.QueryRow("PRAGMA data_version").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := version()
	for range 3 {
		must(t, mia.get(mia.root+"/admin/forms"), http.StatusOK)
		must(t, opened(mia, mia.root+"/admin/forms/zz-box-f/submissions/zz-box-1"), http.StatusOK)
	}
	h.settled()
	if after := version(); after != before {
		t.Error("ORG-R2 a page of the same organization, looked at again, writes to the main database")
	}
	must(t, mia.get(rootOf(h.acme)+"/admin/forms"), http.StatusOK)
	h.usedLast(h.mia, h.acme)
	if after := version(); after == before {
		t.Error("the version stays the same through a write, so this tests nothing")
	}
}

// TestTheRulesOfASpeedAreEachOrganizationsOwn: whoever sends too fast to one is on the
// Overview of that one alone, and may send to the other.
func TestTheRulesOfASpeedAreEachOrganizationsOwn(t *testing.T) { // ORG-AC9, E16
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
	const fast = "198.51.100.23"
	send := func(form string) int {
		return newVisitor(t, h).sendsFrom(fast, "/f/"+form, chrome, urlencoded, strings.NewReader("message=hello")).status
	}
	var got []int
	for range 4 {
		got = append(got, send("zz-box-f"))
	}
	if want := []int{302, 302, 429, 429}; !slices.Equal(got, want) {
		t.Errorf("E16 four at once to one form answer %v, want %v: its limit is counted once for each organization", got, want)
	}
	if ben := h.as(h.ben, h.box); !strings.Contains(must(t, ben.get(ben.root+"/admin"), 200).words, fast) {
		t.Error("ORG-AC9 the Overview does not list who sends too fast")
	}
	ada := h.as(h.ada, h.acme)
	if a := must(t, ada.get(ada.root+"/admin"), 200); strings.Contains(a.body, fast) {
		t.Error("ORG-AC9 the Overview lists who sends too fast to another organization")
	}
	if status := send("zz-acme-f"); status != http.StatusFound {
		t.Errorf("E16 whoever sends too fast to one gets %d at another", status)
	}
}

// TestEveryPageStaysInItsOrganization, with the data of two that are open together.
func TestEveryPageStaysInItsOrganization(t *testing.T) { // ORG-AC10, ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	for id, who := range map[string]access.User{h.acme: h.ada, h.box: h.ben} {
		other := map[string]string{h.acme: "zz-box", h.box: "zz-acme"}[id]
		v := h.as(who, id)
		pages, _ := eachPageOf(t, v, func(path string) bool {
			// The sign-in leads to the pages of the service itself, which are in none.
			return strings.HasPrefix(path, v.root+"/")
		}, func(path, from string, a answer) {
			staysIn(t, path+", linked from "+from+",", v.root, a)
			for _, what := range []string{other, h.dir, "/admin/users", "/admin/backups"} {
				if strings.Contains(a.body, what) {
					t.Errorf("ORG-AC29 %s shows %q", path, what)
				}
			}
		})
		if pages < 20 {
			t.Errorf("only %d pages were opened", pages)
		}
	}
}
