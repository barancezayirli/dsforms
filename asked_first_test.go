package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/store"
)

// Before the script of a page sends JSON to another site, its browser asks there whether it may
// (T49 of phase 5). What is expected comes from TAG-R10 and E19 of the design, and from how a
// browser reads the answer (the Fetch standard, "CORS-preflight fetch"). That each answer to a
// post can be read is in publicHeaders, which every test of those answers calls.

const allowedOrigin = "Access-Control-Allow-Origin"

// asksFirst is what a browser asks for a page of origin that wants to send something with method
// and with a Content-Type of its own.
func (v *visitor) asksFirst(path, origin, method string) answer {
	v.t.Helper()
	req := httptest.NewRequest(http.MethodOptions, site+path, nil)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Origin", origin)
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if method != "" {
		req.Header.Set("Access-Control-Request-Method", method)
		req.Header.Set("Access-Control-Request-Headers", "content-type")
	}
	return v.send(req)
}

// isYes fails unless a browser lets any page send JSON after this answer, without cookies, and
// nothing but a post.
func isYes(t *testing.T, where string, a answer) {
	t.Helper()
	listed := func(name string) (all []string) {
		for one := range strings.SplitSeq(strings.Join(a.header.Values(name), ","), ",") {
			if one = strings.TrimSpace(one); one != "" {
				all = append(all, one)
			}
		}
		return all
	}
	if a.status < 200 || a.status > 299 || a.to != "" || a.body != "" {
		t.Errorf("%s: %d, to %q, %.100q; want a yes, and nothing more", where, a.status, a.to, a.body)
	}
	if to := a.header.Values(allowedOrigin); !slices.Equal(to, []string{"*"}) {
		t.Errorf(`%s: %s is %q, want "*"`, where, allowedOrigin, to)
	}
	if methods := listed("Access-Control-Allow-Methods"); !slices.Equal(methods, []string{"POST"}) {
		t.Errorf("%s: the methods are %q, want POST alone", where, methods)
	}
	if !slices.ContainsFunc(listed("Access-Control-Allow-Headers"), func(h string) bool { return h == "*" || strings.EqualFold(h, "Content-Type") }) {
		t.Errorf("%s: a page may send the headers %q, want Content-Type among them", where, a.header.Values("Access-Control-Allow-Headers"))
	}
	if with := a.header.Values("Access-Control-Allow-Credentials"); len(with) > 0 || len(a.cookies) > 0 {
		t.Errorf("%s: cookies are allowed: %q, and set: %v", where, with, a.cookies)
	}
}

// isNoYes fails when a browser is told anything of other sites.
func isNoYes(t *testing.T, where string, a answer) {
	t.Helper()
	for name := range a.header {
		if strings.HasPrefix(name, "Access-Control-") {
			t.Errorf("%s: the answer has %s: %q, want nothing for other sites", where, name, a.header.Values(name))
		}
	}
}

// formsAndLists are addresses of one form and one waitlist, of those that are gone, and of what never was.
func formsAndLists(form, list string) []string {
	return []string{"/f/" + form, "/w/" + list, "/f/zz-never", "/w/zz-never", "/f/" + list, "/w/" + form, "/f/" + form + "?_redirect=/x",
		"/f/zz-%3Cscript%3E", "/f/" + strings.Repeat("a", 3000), "/w/a%2fb", "/w/%ff%00"}
}

func TestEverySiteMaySendJSONWhetherTheFormIsThereOrNot(t *testing.T) { // TAG-R10, E19
	t.Parallel()
	install, _, _ := public(t, nil)
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w1", Name: "Launch"})
	signedIn, member := admin(t, install), h.as(h.ada, h.acme)
	h.closesAll()

	first := newVisitor(t, install).asksFirst("/f/f1", "https://shop.example", http.MethodPost)
	isYes(t, "TAG-R10 a form", first)
	opened := h.opens(func() {
		for _, path := range formsAndLists("f1", "w1") {
			for _, origin := range []string{"https://shop.example", "http://localhost:3000", "null", site} {
				for who, v := range map[string]*visitor{
					"an install": newVisitor(t, install), "an install, signed in there": signedIn,
					"the service": newVisitor(t, h), "the service, signed in there": member,
				} {
					want := first
					if strings.HasPrefix(who, "the service") {
						want = asTheServiceGives(first)
					}
					if is := sameAnswer(v.asksFirst(path, origin, http.MethodPost), want); is != "" {
						t.Errorf("TAG-R10 %.40s of %s, asked from %s, answers in another way than a form that is there: %s", path, who, origin, is)
					}
				}
			}
		}
	})
	if opened != 0 {
		t.Errorf("TAG-R10, E12 of phase 2: a question opened %d databases", opened)
	}
}

func TestThereIsNoYesToAnythingButAPost(t *testing.T) { // TAG-R10, E19
	t.Parallel()
	install, _, _ := public(t, nil)
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w1", Name: "Launch"})
	for what, r := range map[string]http.Handler{"an install": install, "the service": h} {
		for _, path := range formsAndLists("f1", "w1") {
			for _, method := range []string{"", "GET", "HEAD", "PUT", "PATCH", "DELETE", "post-and-more", "PUT, POST"} {
				where := fmt.Sprintf("TAG-R10 %.40s of %s, asked for %q", path, what, method)
				a := newVisitor(t, r).asksFirst(path, "https://shop.example", method)
				isNoYes(t, where, a)
				if a.status != http.StatusMethodNotAllowed {
					t.Errorf("%s: %d, want 405 as before", where, a.status)
				}
			}
		}
		// The yes is for the post alone: the page that says so can't be read.
		isNoYes(t, "TAG-R10 the address of a form of "+what+", opened", newVisitor(t, r).get("/f/f1"))
	}
}

// opensToApps are the addresses that say yes to other sites for apps that sign in, as before.
var opensToApps = []string{"/oauth/register", "/oauth/token", "/.well-known/oauth-authorization-server",
	"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"}

// TestNoOtherAddressSaysYesToAnotherSite: every route there is, so that a new one is among them by itself.
func TestNoOtherAddressSaysYesToAnotherSite(t *testing.T) { // TAG-R10, E19
	t.Parallel()
	install, s, _ := public(t, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPOAuth = true, true })
	stripe, _ := aStripe(t)
	h := theService(t, func(d *hostedDeps) {
		withApps(d)
		d.paidAt(t, stripe)
	})
	givesLink(t, s, "f1", "https://boxworks.example/guide", "The guide")
	for what, one := range map[string]struct {
		routes               chi.Routes
		form, list, org      string
		signedIn, atSomebody *visitor
	}{
		"an install":  {install.(chi.Routes), "f1", "w1", "", admin(t, install), newVisitor(t, install)},
		"the service": {h.Handler.(chi.Routes), "zz-acme-f", "zz-acme-w", h.acme, h.as(h.ada, h.acme), newVisitor(t, h)},
	} {
		at, apps, own := map[string]bool{}, 0, 0
		if err := chi.Walk(one.routes, func(_, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			switch {
			case route == "/f/{formID}" || route == "/w/{waitlistID}":
				own++
			case slices.Contains(opensToApps, route):
				apps++
			default:
				path := strings.NewReplacer("{formID}", one.form, "{waitlistID}", one.list, "{org}", one.org, "/static/*", "/static/app.css", "/*", "/zz-none").Replace(route)
				at[inAPath.ReplaceAllString(path, "zz-none")] = true
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if own == 0 || apps < len(opensToApps) || len(at) < 60 {
			t.Fatalf("TAG-R10 of %s %d routes are looked at, %d of apps and %d of forms and waitlists, so this tests little", what, len(at), apps, own)
		}
		for _, near := range []string{"/", "/f", "/f/", "/w/", "/f/" + one.form + "/", "/f/" + one.form + "/json", "/w/" + one.list + "/json", "/F/" + one.form, "//f/" + one.form,
			"/admin/f/" + one.form, "/o/f/" + one.form, "/x/f/" + one.form, "/nothing"} {
			at[near] = true
		}
		for _, path := range slices.Sorted(maps.Keys(at)) {
			where := fmt.Sprintf("TAG-R10 %s of %s", path, what)
			for who, v := range map[string]*visitor{"nobody": one.atSomebody, "somebody signed in": one.signedIn} {
				for _, method := range []string{"POST", "GET", "DELETE"} {
					isNoYes(t, where+", asked for "+method+" by "+who, v.asksFirst(path, "https://shop.example", method))
				}
			}
			for _, method := range []string{"GET", "POST"} {
				req := httptest.NewRequest(method, site, strings.NewReader("{}"))
				req.URL = &url.URL{Scheme: "https", Host: "example.com", Path: path}
				req.RequestURI = path
				req.Header.Set("Origin", "https://shop.example")
				req.Header.Set("Content-Type", asJSON)
				isNoYes(t, where+", "+method, one.atSomebody.send(req))
			}
		}
	}
}

// TestAPostWithCookiesIsAnsweredAsWithout: whoever is signed in is nobody to a form, and what
// their browser sent along lets no page read more.
func TestAPostWithCookiesIsAnsweredAsWithout(t *testing.T) { // TAG-R10, E19
	t.Parallel()
	r, _, _ := public(t, nil)
	owner := admin(t, r)
	for n, kind := range []string{urlencoded, asJSON} {
		body := map[string]string{urlencoded: "message=hello", asJSON: `{"message":"hello"}`}[kind]
		with := owner.sendsFrom(fmt.Sprint("198.51.100.", n+1), "/f/f1", asJSON, kind, strings.NewReader(body))
		without := newVisitor(t, r).sendsFrom(fmt.Sprint("198.51.100.", n+11), "/f/f1", asJSON, kind, strings.NewReader(body))
		if is := sameAnswer(with, without); is != "" || with.status != http.StatusOK {
			t.Errorf("TAG-R10 a post of %s by somebody signed in, and by nobody: %d, %s", kind, with.status, is)
		}
		publicHeaders(t, "TAG-R10 a post by somebody signed in", with)
	}
}

// TestAskingFirstTakesNothingFromSending: a page whose browser asks before each message sends as
// many as one that doesn't, and can still ask, or it could not read that it sent too many.
func TestAskingFirstTakesNothingFromSending(t *testing.T) { // TAG-R10, E19
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		install, _, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
		h := theService(t, func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
		h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
		h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Launch"})
		for what, r := range map[string]http.Handler{"an install": install, "the service": h} {
			for n, path := range []string{"/f/f1", "/w/w1", "/f/zz-never"} {
				v := newVisitor(t, r)
				asks := func(when string) {
					t.Helper()
					req := func() answer {
						ask := httptest.NewRequest(http.MethodOptions, site+path, nil)
						for name, value := range map[string]string{"Origin": "https://shop.example", "Access-Control-Request-Method": "POST",
							"Access-Control-Request-Headers": "content-type", "X-Forwarded-For": fmt.Sprint("198.51.100.", n+1)} {
							ask.Header.Set(name, value)
						}
						return v.send(ask)
					}
					for range 10 {
						isYes(t, fmt.Sprintf("TAG-R10 %s of %s, %s", path, what, when), req())
					}
				}
				sends := func() answer {
					return v.sendsFrom(fmt.Sprint("198.51.100.", n+1), path, "*/*", asJSON, strings.NewReader(`{"email":"ada@example.org"}`))
				}
				asks("before anything is sent")
				if path == "/f/zz-never" {
					continue
				}
				for range 2 {
					if a := sends(); a.status != http.StatusOK {
						t.Errorf("TAG-R10 %s of %s: after ten questions a post is answered %d %q", path, what, a.status, a.body)
					}
				}
				ownJSON(t, "TAG-R10 the third to "+path+" of "+what, sends(), http.StatusTooManyRequests)
				asks("after too many")
			}
		}
	})
}
