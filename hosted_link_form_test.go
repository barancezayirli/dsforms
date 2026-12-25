package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// The pages of a link name nobody more than the address of the service, and their forms are
// taken from every browser: also from one that says where it is by its Origin alone, which is
// every browser over plain http.

// addressAlone is what the pages of a link say of themselves to whatever they lead to: the
// address of the service, and never the path, which holds the secret.
const addressAlone = "strict-origin"

// originOf is what a browser says in Origin when a page of the service with this policy sends
// a form to it (the Fetch standard, "append a request Origin header").
func originOf(t *testing.T, policy, service string) string {
	t.Helper()
	switch policy {
	case "no-referrer":
		return "null"
	case "", "same-origin", "strict-origin", "strict-origin-when-cross-origin":
		return service
	}
	t.Fatalf("a page has the policy %q, which this test doesn't know", policy)
	return ""
}

// formOfALink is a form that a page of a link shows.
type formOfALink struct {
	page   answer
	button string
	what   typing
	then   string // what the page after it says
}

// formsOfLinks are the ways to such a form: each browser it may be opened in, and each page
// that shows it again.
var formsOfLinks = map[string]func(h *hosted, box *postbox.Box) (*visitor, formOfALink){
	"an email, where somebody signed up": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v, link := h.aLink(box, service.VerifyEmail)
		return v, formOfALink{v.get(link), "Confirm", nil, doneWith[service.VerifyEmail]}
	},
	"an email, elsewhere": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		_, link := h.aLink(box, service.VerifyEmail)
		v := h.browser()
		return v, formOfALink{v.get(link), "Confirm", typing{"Password": hers}, doneWith[service.VerifyEmail]}
	},
	"an email, after a wrong password": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		_, link := h.aLink(box, service.VerifyEmail)
		v := h.browser()
		return v, formOfALink{v.press(v.get(link), "Confirm", typing{"Password": theirs}), "Confirm", typing{"Password": hers}, doneWith[service.VerifyEmail]}
	},
	"an email, too late, where somebody signed up": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v, _ := h.aLink(box, service.VerifyEmail)
		return v, formOfALink{v.get("/verify/"), "Send a new link", nil, checkMail}
	},
	"an email, too late, elsewhere": func(h *hosted, _ *postbox.Box) (*visitor, formOfALink) {
		v := h.browser()
		return v, formOfALink{v.get("/verify/" + strings.Repeat("0123456789abcdef", 4)), "Send a new link", nil, "Create your account"}
	},
	"a new password": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v, link := h.aLink(box, service.ResetPassword)
		return v, formOfALink{v.get(link), "Save password", twice(hers), doneWith[service.ResetPassword]}
	},
	"a new password, after two that differ": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v, link := h.aLink(box, service.ResetPassword)
		again := v.press(v.get(link), "Save password", typing{"New password": hers, "The same password again": theirs})
		return v, formOfALink{again, "Save password", twice(hers), doneWith[service.ResetPassword]}
	},
	"a new password, pressed again": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v, link := h.aLink(box, service.ResetPassword)
		page := v.get(link)
		v.press(page, "Save password", twice(hers))
		return v, formOfALink{page, "Save password", twice(hers), doneWith[service.ResetPassword]}
	},
	"another email, signed in": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v, link := h.aLink(box, service.ChangeEmail)
		return v, formOfALink{v.get(link), "Use the new address", nil, doneWith[service.ChangeEmail]}
	},
	"another email, elsewhere": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		_, link := h.aLink(box, service.ChangeEmail)
		v := h.browser()
		return v, formOfALink{v.get(link), "Use the new address", typing{"Password": theirPassphrase}, doneWith[service.ChangeEmail]}
	},
	"another email, after a wrong password": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		_, link := h.aLink(box, service.ChangeEmail)
		v := h.browser()
		return v, formOfALink{v.press(v.get(link), "Use the new address", typing{"Password": theirs}), "Use the new address", typing{"Password": theirPassphrase}, doneWith[service.ChangeEmail]}
	},
	"an invite, signed in": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v := h.as(h.jon, h.acme)
		return v, formOfALink{v.opens(h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")), "Join", nil, "zz-acme"}
	},
	"an invite, for somebody new": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v := h.browser()
		return v, formOfALink{v.opens(h.invited(box, h.as(h.ada, h.acme), "eve@people.example", "member")), "Create account and join", typing{"Password": hers, terms: "on"}, "zz-acme"}
	},
	"an invite, after a password that is too short": func(h *hosted, box *postbox.Box) (*visitor, formOfALink) {
		v := h.browser()
		again := v.press(v.opens(h.invited(box, h.as(h.ada, h.acme), "eve@people.example", "member")), "Create account and join", typing{"Password": "short", terms: "on"})
		return v, formOfALink{again, "Create account and join", typing{"Password": hers, terms: "on"}, "zz-acme"}
	},
}

func twice(password string) typing {
	return typing{"New password": password, "The same password again": password}
}

func TestTheFormOfALinkIsTakenFromEveryBrowser(t *testing.T) { // ORG-AC34, ORG-AC3, ORG-AC4, ORG-AC6
	t.Parallel()
	plain := "http" + strings.TrimPrefix(site, "https")
	for browser, one := range map[string]struct{ at, says string }{
		"one that says from which site": {site, "same-origin"},
		"an older one":                  {site, ""},
		"any over plain http":           {plain, ""},
	} {
		for what, comes := range formsOfLinks {
			t.Run(what+"; "+browser, func(t *testing.T) {
				t.Parallel()
				h, box := withMailAt(t, one.at)
				v, f := comes(h, box)
				must(t, f.page, http.StatusOK)
				to, form := v.fills(f.page, f.button, f.what)
				policy := f.page.header.Get("Referrer-Policy")
				if policy != addressAlone {
					t.Errorf("ORG-AC34 the page of a link says %q of where it is, want %q", policy, addressAlone)
				}
				// The rule for posts is as strict as it was.
				if a := v.postAt(one.at, map[string]string{"Origin": "null"}, to, form); a.status != http.StatusForbidden {
					t.Errorf("ORG-AC34 a post that hides where it is from is answered %d, want 403", a.status)
				}
				says := map[string]string{"Origin": originOf(t, policy, one.at)}
				if one.says != "" {
					says["Sec-Fetch-Site"] = one.says
				}
				a := v.postAt(one.at, says, to, form)
				if a.status >= 400 {
					t.Fatalf("ORG-AC34 its form, sent with %v, is answered %d: %.200s", says, a.status, a.reads())
				}
				end := v.lands(a)
				end.saysAll(t, "ORG-AC34", f.then)
				if strings.HasSuffix(end.path, "/done") && end.header.Get("Referrer-Policy") != addressAlone {
					t.Errorf("ORG-AC34 %s says %q of where it is, want %q", end.path, end.header.Get("Referrer-Policy"), addressAlone)
				}
			})
		}
	}
}

// postAt is postSaying to a service at another address than site.
func (v *visitor) postAt(at string, says map[string]string, path string, form url.Values) answer {
	v.t.Helper()
	if at == site {
		return v.postSaying(says, path, form)
	}
	over := *v
	over.r = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.TLS = nil
		r.URL.Scheme, _, _ = strings.Cut(at, ":")
		v.r.ServeHTTP(w, r)
	})
	return over.postSaying(says, path, form)
}
