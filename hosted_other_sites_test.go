package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// The service's own pages, its sign-in and its sign-out take a post from themselves alone, as
// the browser says where it comes from (http.CrossOriginProtection). What is made to be posted
// to from anywhere, and an install, take one as before.

// What a browser says of where a post comes from.
var (
	fromElsewhere = map[string]map[string]string{
		"another site":                       {"Sec-Fetch-Site": "cross-site", "Origin": "https://shop.example"},
		"another address of the same site":   {"Sec-Fetch-Site": "same-site", "Origin": "https://shop.example.com"},
		"another site, in an older browser":  {"Origin": "https://shop.example"},
		"a page that hides where it is from": {"Origin": "null"},
	}
	fromHere = map[string]map[string]string{
		"its own page":                      {"Sec-Fetch-Site": "same-origin", "Origin": site},
		"its own page, in an older browser": {"Origin": site},
		"the address bar":                   {"Sec-Fetch-Site": "none"},
		"a browser that says nothing":       {},
	}
)

// postSaying is a post with these headers.
func (v *visitor) postSaying(says map[string]string, path string, form url.Values) answer {
	v.t.Helper()
	req := asBrowser("POST", path)
	req.Body = httptest.NewRequest("POST", site, strings.NewReader(form.Encode())).Body
	for name, value := range says {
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
	"/reset/{secret}": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v, link := h.aLink(box, service.ResetPassword)
		return v, v.get(link), "Save password", typing{"New password": hers, "The same password again": hers}
	},
	"/address/{secret}": func(h *hosted, box *postbox.Box) (*visitor, answer, string, typing) {
		v, link := h.aLink(box, service.ChangeEmail)
		return v, v.get(link), "Use the new address", nil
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
		return v, v.get(v.root + "/admin"), "Log out", nil
	},
}

func signingInAt(h *hosted, root string) (*visitor, answer, string, typing) {
	v := h.browser()
	return v, v.get(root + "/admin/login"), "Log in", typing{"Email": known, "Password": theirPassphrase}
}

func TestThePostsOfTheServiceComeFromItsOwnPages(t *testing.T) { // ORG-AC34
	t.Parallel()
	t.Run("each of them is here", func(t *testing.T) {
		t.Parallel()
		found := 0
		if err := chi.Walk(theService(t, withAgents).Handler.(chi.Router), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			_, here := ownPosts[route]
			_, whole := ownPosts[route+"{secret}"] // the same without its end
			below := strings.TrimPrefix(route, "/o/{org}")
			switch {
			case method != http.MethodPost:
			case here:
				found++
			case whole, strings.HasPrefix(below, "/admin/"), route == "/f/{formID}", route == "/w/{waitlistID}", route == "/mcp", route == "/static/*":
				// The door lets nobody past its sign-in to the pages of an organization.
			default:
				t.Errorf("ORG-AC34 nothing says from where %s takes a post", route)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if found != len(ownPosts) {
			t.Errorf("%d of the %d posts of the service are among its routes", found, len(ownPosts))
		}
	})
	for route, sets := range ownPosts {
		t.Run(route, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, page, button, what := sets(h, box)
			to, form := v.fills(must(t, page, http.StatusOK), button, what)
			h.settled()
			kept, came := h.kept(), len(box.Got())
			for from, says := range fromElsewhere {
				a := v.postSaying(says, to, form)
				if a.status != http.StatusForbidden || a.to != "" {
					t.Errorf("ORG-AC34 a post from %s is answered %d, to %q, want 403", from, a.status, a.to)
				}
				if len(a.cookies) > 0 {
					t.Errorf("ORG-AC34 a post from %s gives the browser %v", from, a.cookies)
				}
				h.settled()
				if now := h.kept(); now != kept || len(box.Got()) != came {
					t.Fatalf("ORG-AC34 a post from %s sent %d emails, and changed\n%s\nto\n%s", from, len(box.Got())-came, kept, now)
				}
			}
			// Another site may lead somebody here all the same: an email that is read in a browser does.
			opened := asBrowser("GET", page.path)
			opened.Header.Set("Sec-Fetch-Site", "cross-site")
			if a := v.send(opened); a.status != http.StatusOK || a.buttonOf(button) == nil {
				t.Errorf("ORG-AC34 a link of another site to %s is answered %d", route, a.status)
			}
			for from, says := range fromHere {
				// By then it may be done already, which its page says.
				if a := v.postSaying(says, to, form); a.status >= 400 {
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
	h := theService(t, withAgents)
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
