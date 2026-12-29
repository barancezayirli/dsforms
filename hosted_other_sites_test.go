package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// The service takes a post from its own pages alone, as the browser says where it comes from
// (http.CrossOriginProtection): one rule at the door, for every post there is. Open are only
// those of fromAnywhere, each with why; and an install takes one as before.

// What a browser says of where a post comes from.
var (
	fromElsewhere = map[string]map[string]string{
		"another site":                       {"Sec-Fetch-Site": "cross-site", "Origin": "https://shop.example"},
		"another address of the same site":   {"Sec-Fetch-Site": "same-site", "Origin": "https://shop.example.com"},
		"another site, in an older browser":  {"Origin": "https://shop.example"},
		"a page that hides where it is from": {"Origin": "null"},
		"another site, through a proxy":      {"Origin": "https://shop.example", "Host": behind},
		"the host behind the proxy":          {"Origin": "http://" + behind, "Host": "forms.example"},
	}
	fromHere = map[string]map[string]string{
		"its own page":                      {"Sec-Fetch-Site": "same-origin", "Origin": site},
		"its own page, in an older browser": {"Origin": site},
		"the address bar":                   {"Sec-Fetch-Site": "none"},
		"a browser that says nothing":       {},
		// A proxy may name another host than the browser did: the address in the settings counts.
		"its own page, through a proxy": {"Origin": site, "Host": behind},
	}
)

// behind is what a proxy calls the program.
const behind = "10.0.0.5:8080"

// fromAnywhere are the posts that are made to come from other sites or from programs.
var fromAnywhere = map[string]string{
	"/f/{formID}":     "the forms of other websites",
	"/w/{waitlistID}": "the waitlists of other websites",
	leaveAddress:      "the button of a mail program, which has the key of its person and no cookie",
	"/mcp":            "agents, which have a token and no cookie",
	"/oauth/register": "apps, before anybody has let them in",
	"/oauth/token":    "apps, which show a code or a token and no cookie",
	newsAt:            "Stripe, which proves each of its news and has no cookie",
}

// postSaying is a post with these headers.
func (v *visitor) postSaying(says map[string]string, path string, form url.Values) answer {
	v.t.Helper()
	req := asBrowser("POST", path)
	req.Body = httptest.NewRequest("POST", site, strings.NewReader(form.Encode())).Body
	for name, value := range says {
		if name == "Host" {
			req.Host = value
			continue
		}
		req.Header.Set(name, value)
	}
	return v.send(req)
}

// ownPosts are the posts of the service itself, by their route: the page each is sent from,
// its button and what is typed.
var ownPosts = map[string]func(h *hosted, box *postbox.Box) (v *visitor, page answer, button string, what typing){
	"/signup": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		v := h.browser()
		return v, v.get("/signup"), "Create account", typing{"Email": "new@people.example", "Password": theirs, terms: "on"}
	},
	"/forgot": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		v := h.browser()
		return v, v.get("/forgot"), "Send the link", typing{"Email": known}
	},
	"/verify/again": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v, _ := h.waiting(box, "new@people.example", hers)
		h.later(2 * time.Minute)
		return v, v.get("/verify"), "Send it again", nil
	},
	"/verify/{secret}": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v, link := h.aLink(box, service.VerifyEmail)
		return v, v.get(link), "Confirm", nil
	},
	"/notify/end/{key}": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		v := h.browser()
		return v, v.get(h.hasEndLink(h.acme, stranger)), endThem, nil
	},
	"/reset/{secret}": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v, link := h.aLink(box, service.ResetPassword)
		return v, v.get(link), "Save password", typing{"New password": hers, "The same password again": hers}
	},
	"/address/{secret}": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v, link := h.aLink(box, service.ChangeEmail)
		return v, v.get(link), "Use the new address", nil
	},
	"/invite": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v := h.browser()
		return v, v.opens(h.invited(box, h.as(h.ada, h.acme), "eve@people.example", "member")), "Create account and join", typing{"Password": hers, terms: "on"}
	},
	"/admin/login": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) { return signingInAt(h, "") },
	"/o/{org}/admin/login": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		return signingInAt(h, rootOf(h.acme))
	},
	"/admin/logout": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		v := h.as(h.jon, h.acme) // who is in none
		return v, v.get("/admin"), "Sign out", nil
	},
	"/o/{org}/admin/logout": func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		v := h.as(h.ada, h.acme)
		return v, v.get(v.root + "/admin"), "Sign out", nil
	},
	approving: func(h *hosted, _ *postbox.Box) (*visitor, answer, string, typing) {
		v := h.as(h.ada, h.acme)
		return v, v.get(h.app("Assistant").question), "Allow", nil
	},
}

func signingInAt(h *hosted, root string) (*visitor, answer, string, typing) {
	v := h.browser()
	return v, v.get(root + "/admin/login"), "Sign in", typing{"Email": known, "Password": theirPassphrase}
}

var inAPath = regexp.MustCompile(`\{[^}]*\}`)

// TestEveryPostOfTheServiceComesFromItsOwnPages: every route of the door that takes one, so a
// new one is among them by itself, with somebody signed in who may do everything.
func TestEveryPostOfTheServiceComesFromItsOwnPages(t *testing.T) { // ORG-AC34, ORG-AC29
	t.Parallel()
	stripe, _ := aStripe(t)
	h := theService(t, func(d *hostedDeps) {
		withApps(d)
		d.paidAt(t, stripe)
	})
	var routes []string
	open, pages := 0, 0
	if err := chi.Walk(h.Handler.(chi.Router), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		switch {
		case method != http.MethodPost, route == "/static/*": // whose files take none
		case fromAnywhere[route] != "":
			open++
		default:
			routes = append(routes, route)
			if ownPosts[route] != nil {
				pages++
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if open != len(fromAnywhere) || pages != len(ownPosts) || len(routes) < len(ownPosts)+20 {
		t.Fatalf("among the routes are %d of the %d posts from anywhere, %d of the %d of the accounts, and %d in all", open, len(fromAnywhere), pages, len(ownPosts), len(routes))
	}
	at := func(route string) string {
		return inAPath.ReplaceAllString(strings.ReplaceAll(route, "{org}", h.acme), "zz-none")
	}
	ada, nobody := h.as(h.ada, h.acme), h.browser()
	kept, holds := h.kept()+h.granted(), h.holds(h.acme)
	for _, route := range routes {
		for who, v := range map[string]*visitor{"somebody signed in": ada, "nobody": nobody} {
			for from, says := range fromElsewhere {
				if a := v.postSaying(says, at(route), url.Values{"name": {"planted"}}); a.status != http.StatusForbidden || a.to != "" || len(a.cookies) > 0 {
					t.Errorf("ORG-AC34 a post to %s by %s, from %s, is answered %d, to %q, with %v; want 403", route, who, from, a.status, a.to, a.cookies)
				}
			}
		}
	}
	h.settled()
	if h.kept()+h.granted() != kept || h.holds(h.acme) != holds || !reachesApp(ada) {
		t.Error("ORG-AC34 a post from another site did something")
	}
	for _, route := range routes {
		for from, says := range fromHere {
			// What it asks for may be refused for what it is, but not for where it is from.
			if a := h.as(h.ada, h.acme).postSaying(says, at(route), url.Values{}); a.status == http.StatusForbidden || a.status >= 500 {
				t.Errorf("ORG-AC34 a post to %s from %s is answered %d", route, from, a.status)
			}
		}
	}
}

// TestThePostsOfTheServiceComeFromItsOwnPages: with each of them somebody on another site could
// do something for whoever opens a page there.
func TestThePostsOfTheServiceComeFromItsOwnPages(t *testing.T) { // ORG-AC34
	t.Parallel()
	for route, sets := range ownPosts {
		t.Run(route, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, page, button, what := sets(h, box)
			to, form := v.fills(must(t, page, http.StatusOK), button, what)
			h.settled()
			kept, came := h.kept()+h.granted(), len(newLetters(box))
			for from, says := range fromElsewhere {
				a := v.postSaying(says, to, form)
				if a.status != http.StatusForbidden || a.to != "" {
					t.Errorf("ORG-AC34 a post from %s is answered %d, to %q, want 403", from, a.status, a.to)
				}
				if len(a.cookies) > 0 {
					t.Errorf("ORG-AC34 a post from %s gives the browser %v", from, a.cookies)
				}
				h.settled()
				if now := h.kept() + h.granted(); now != kept || len(newLetters(box)) != came {
					t.Fatalf("ORG-AC34 a post from %s sent %d emails, and changed\n%s\nto\n%s", from, len(newLetters(box))-came, kept, now)
				}
			}
			// Another site may lead somebody here all the same: an email that is read in a browser does.
			opened := asBrowser("GET", page.path)
			opened.Header.Set("Sec-Fetch-Site", "cross-site")
			if a := v.send(opened); a.status != http.StatusOK || a.buttonOf(button) == nil {
				t.Errorf("ORG-AC34 a link of another site to %s is answered %d", route, a.status)
			}
			for from, says := range fromHere {
				// By then it may be done already, or asked for too often, which its page says.
				if a := v.postSaying(says, to, form); a.status >= 400 && a.status != http.StatusTooManyRequests {
					t.Errorf("ORG-AC34 a post from %s is answered %d", from, a.status)
				}
			}
		})
	}
}

// TestWhatIsPostedToFromAnywhereStaysSo: the forms and waitlists of websites, the agents, and
// an install, which has no sign-up.
func TestWhatIsPostedToFromAnywhereStaysSo(t *testing.T) { // ORG-AC29, ORG-AC34
	t.Parallel()
	h := theService(t, withApps)
	token := h.token(h.ada, h.acme)
	install, _ := testRouter(t)
	for what, ask := range map[string]func(says map[string]string) (status int, to string){
		"a form of the service": func(says map[string]string) (int, string) {
			a := h.browser().postSaying(says, "/f/zz-acme-f", url.Values{"email": {"ann@shop.example"}, "message": {"hello there"}})
			return a.status, a.to
		},
		"a waitlist of the service": func(says map[string]string) (int, string) {
			a := h.browser().postSaying(says, "/w/zz-acme-w", url.Values{"email": {"ann@shop.example"}})
			return a.status, a.to
		},
		"an agent of the service": func(says map[string]string) (int, string) {
			req := mcpRequest(initialize, token)
			for name, value := range says {
				req.Header.Set(name, value)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			return w.Code, ""
		},
		"an app that registers": func(says map[string]string) (int, string) {
			req := httptest.NewRequest("POST", site+"/oauth/register", strings.NewReader(`{"redirect_uris":["`+callback+`"]}`))
			for name, value := range says {
				req.Header.Set(name, value)
			}
			a := h.browser().send(req)
			return a.status, a.to
		},
		"the sign-in of an install": func(says map[string]string) (int, string) {
			a := newVisitor(t, install).postSaying(says, "/admin/login", url.Values{"username": {"admin"}, "password": {"admin"}})
			return a.status, a.to
		},
		"the sign-out of an install": func(says map[string]string) (int, string) {
			a := admin(t, install).postSaying(says, "/admin/logout", nil)
			return a.status, a.to
		},
	} {
		status, to := ask(nil)
		if status >= 400 || strings.Contains(to, "error=") {
			t.Fatalf("%s answers %d, to %q", what, status, to)
		}
		for from, says := range fromElsewhere {
			if is, leads := ask(says); is != status || leads != to {
				t.Errorf("ORG-AC34 %s answers %d, to %q, when it comes from %s, and else %d, to %q", what, is, leads, from, status, to)
			}
		}
	}
}
