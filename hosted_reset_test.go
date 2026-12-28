package main

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// Signing in, and choosing a new password by email (ORG-R3, ORG-R4; auth.login, auth.forgot and
// auth.reset as they are drawn), and what every link in an email has in common.

func TestTheSignInPageOfTheService(t *testing.T) { // ORG-AC5, ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	for _, root := range []string{"", rootOf(h.box), rootOf(neverWas)} {
		page := must(t, h.browser().get(root+"/admin/login"), http.StatusOK)
		f := page.buttonOf("Sign in")
		if f == nil || f.fields["Email"] == "" || f.fields["Password"] == "" || f.fields["Username"] != "" {
			t.Errorf("ORG-AC5 the page at %q does not ask for an email and a password: %+v", root, f)
		}
		for words, to := range map[string]string{"Forgot your password?": "/forgot", "Create an account": "/signup"} {
			if is := page.link(t, words); is != to {
				t.Errorf("ORG-AC5 %q at %q leads to %q, want %q", words, root, is, to)
			}
		}
		page.saysNone(t, "ORG-AC29", "self-hosted", "Username")
	}
}

func TestSigningInWithAnEmail(t *testing.T) { // ORG-AC5
	t.Parallel()
	h := theService(t, nil)
	for _, email := range []string{h.jon.Username, "  " + h.jon.Username + "\t", strings.ToUpper(h.jon.Username), "Jon@People.Example"} {
		if !h.getsIn(email, theirPassphrase) {
			t.Errorf("ORG-AC5 %q does not sign in", email)
		}
	}
	// A wrong password and an email without an account are one page.
	refused := func(email, password string) answer {
		v := h.browser()
		return v.lands(v.signsIn(email, password))
	}
	wrong, none := refused("jon@people.example", theirs), refused("nob@people.example", theirs)
	wrong.saysAll(t, "ORG-AC5", "Sign in", wrongOne, justSignedUp)
	h.browser().get("/admin/login").saysNone(t, "ORG-AC5 with nothing typed yet", wrongOne, justSignedUp)
	if is := sameAnswer(told(wrong, "jon@people.example"), told(none, "nob@people.example")); is != "" {
		t.Errorf("ORG-AC5 a wrong password and an email without an account differ: %s", is)
	}
	for _, password := range []string{" " + theirPassphrase, strings.ToUpper(theirPassphrase), "", strings.Repeat("a", 5000)} {
		if h.getsIn(h.jon.Username, password) {
			t.Errorf("ORG-AC5 the password %.30q signs in", password)
		}
	}

	// The session is a new one, whatever the browser held before.
	v := h.browser()
	v.hold(auth.CookieName, "planted-by-somebody-else")
	v.signsIn(h.jon.Username, theirPassphrase)
	first := v.cookie(auth.CookieName)
	if first == "" || first == "planted-by-somebody-else" {
		t.Errorf("ORG-R3 signed in, the browser has the session %q", first)
	}
	if err := func() error { _, err := h.main.GetSession("planted-by-somebody-else"); return err }(); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ORG-R3 a session that somebody else chose works: %v", err)
	}
	// Nobody is sent to another site after it.
	for _, next := range []string{"//evil.example/a", "https://evil.example/", `/\evil.example`} {
		v := h.browser()
		if a := v.post("/admin/login", url.Values{"username": {h.ben.Username}, "password": {theirPassphrase}, "next": {next}}); a.status != http.StatusFound || strings.Contains(a.to, "evil") {
			t.Errorf("ORG-R3 with next=%q it answers %d to %q", next, a.status, a.to)
		}
	}
}

func TestANewPasswordIsChosenThroughAnEmail(t *testing.T) { // ORG-AC4, ORG-D16
	t.Parallel()
	box := postbox.Open(t)
	h := theService(t, func(d *hostedDeps) {
		d.cfg.MCPEnabled = true
		d.sendsTo(box)
	})
	const newOne = "twelve chars"
	laptop, phone, ben := h.as(h.ada, h.acme), h.as(h.ada, h.acme), h.as(h.ben, h.box)
	token := h.token(h.ada, h.acme)
	works := h.calls("203.0.113.9", token).Code

	v := h.browser()
	page := must(t, v.get("/forgot"), http.StatusOK)
	page.saysAll(t, "ORG-AC4", "Forgot your password?", "Type your email and we send a link to choose a new one.")
	if to := page.link(t, "Back to sign in"); to != "/admin/login" {
		t.Errorf("ORG-AC4 \"Back to sign in\" leads to %q", to)
	}
	v.lands(v.press(page, "Send the link", typing{"Email": "no address"})).saysAll(t, "ORG-AC4", "This is not an email address.")
	sent := v.asksForReset(" " + strings.ToUpper(h.ada.Username))
	sent.saysAll(t, "ORG-AC4", checkMail, "If there is an account with ", "a link is on its way. It works for 1 hour.")
	sent.link(t, "Back to sign in")

	e := mailTo(t, box, h.ada.Username, 1)
	if e.Subject != "Choose a new password" {
		t.Errorf("ORG-AC32 the email is called %q", e.Subject)
	}
	e.Says(t, "Choose a new password", "Someone asked for a new password for "+h.ada.Username+". The link works for 1 hour.", "Choose a password",
		"It was not you? Then do nothing. Your password stays the same.")
	link := linkIn(t, e)
	if !reachesApp(laptop) || !h.getsIn(h.ada.Username, theirPassphrase) {
		t.Error("ORG-AC4 before the link was used something ended")
	}

	page = must(t, v.get(link), http.StatusOK)
	page.saysAll(t, "ORG-AC4", "Choose a new password", "At least 12 characters.", "This signs you out on every device.")
	for _, tc := range []struct{ one, two, says string }{
		{"elevenchars", "elevenchars", "Too short. Use at least 12 characters."},
		{"", "", "Too short. Use at least 12 characters."},
		{newOne, "twelve charz", "The two passwords are not the same."},
		{strings.Repeat("a", 73), strings.Repeat("a", 73), "Password is too long."},
	} {
		again := v.lands(v.press(page, "Save password", typing{"New password": tc.one, "The same password again": tc.two}))
		again.saysAll(t, "ORG-AC4", tc.says)
		if again.buttonOf("Save password") == nil || tc.one != "" && strings.Contains(again.body, tc.one) {
			t.Errorf("ORG-AC4 after %q the page can't be used again, or has the password in it", tc.says)
		}
	}
	done := v.resets(link, newOne)
	done.saysAll(t, "ORG-AC4", "Password saved", "You are signed out everywhere. Sign in with the new password.")
	if !strings.Contains(strings.ToLower(done.reads()), "agent") {
		t.Errorf("ORG-D16 the page does not say that connected agents stay: %q", done.reads())
	}
	if to := done.link(t, "Sign in"); to != "/admin/login" {
		t.Errorf("ORG-AC4 \"Sign in\" leads to %q", to)
	}
	if reachesApp(laptop) || reachesApp(phone) || reachesApp(v) {
		t.Error("ORG-AC4 after the new password a browser is still signed in")
	}
	if !reachesApp(ben) {
		t.Error("ORG-AC4 somebody else was signed out")
	}
	if !h.getsIn(h.ada.Username, newOne) || h.getsIn(h.ada.Username, theirPassphrase) || !h.getsIn(h.ben.Username, theirPassphrase) {
		t.Error("ORG-AC4 the new password is not the one that signs in, or not for her alone")
	}
	if code := h.calls("203.0.113.9", token).Code; code != works {
		t.Errorf("ORG-D16 her agent is answered %d, and was %d", code, works)
	}
	h.settled()
	if n := len(lettersTo(box, h.ada.Username)); n != 1 {
		t.Errorf("ORG-AC4 %d emails went out, want 1", n)
	}
}

// TestWhoeverNeverVerifiedChoosesANewPassword: the link went to the address, so that is
// verified by it as well.
func TestWhoeverNeverVerifiedChoosesANewPassword(t *testing.T) { // ORG-AC4
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	h.waiting(box, new, theirs)
	v := h.browser()
	v.asksForReset(new)
	v.resets(linkIn(t, mailTo(t, box, new, 2)), hers).saysAll(t, "ORG-AC4", "Password saved")
	if !h.getsIn(new, hers) || h.getsIn(new, theirs) {
		t.Error("ORG-AC4 whoever was not verified does not sign in with the new password")
	}
	// Nobody writes to an address without an account.
	h.browser().asksForReset("nob@people.example").saysAll(t, "ORG-AC4", checkMail)
	h.settled()
	if n := len(lettersTo(box, "nob@people.example")); n != 0 {
		t.Errorf("ORG-AC4 an address without an account got %d emails", n)
	}
}

// TestALinkLeadsToTheAddressInTheSettings, whatever address the request says it came to: else
// anybody could have a link sent that hands them its secret.
func TestALinkLeadsToTheAddressInTheSettings(t *testing.T) { // ORG-AC4, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	for path, form := range map[string]url.Values{"/forgot": {"email": {h.ada.Username}}, "/signup": {"email": {"new@people.example"}, "password": {hers}, "terms": {"on"}}} {
		page := must(t, h.browser().get(path), http.StatusOK)
		if f := page.buttonOf(map[string]string{"/forgot": "Send the link", "/signup": "Create account"}[path]); f == nil || f.fields["Email"] != "email" {
			t.Fatalf("the form of %s has another field for the email: %+v", path, f)
		}
		req := asBrowser("POST", path)
		req.Body, req.ContentLength = io.NopCloser(strings.NewReader(form.Encode())), int64(len(form.Encode()))
		req.Host = "evil.example"
		req.Header.Set("X-Forwarded-Host", "evil.example")
		req.Header.Set("Origin", site)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if a := h.browser().send(req); a.status >= 400 {
			t.Fatalf("%s answers %d", path, a.status)
		}
		e := mailTo(t, box, form.Get("email"), 1)
		linkIn(t, e)
		e.NeverSays(t, "evil.example")
	}
}

// ---- every link ----

// aLink gives a link for one thing, ready to use, and the browser it was asked for in.
func (h *hosted) aLink(box *postbox.Box, what service.LinkFor) (v *visitor, link string) {
	h.t.Helper()
	switch what {
	case service.VerifyEmail:
		return h.waiting(box, "new@people.example", hers)
	case service.ResetPassword:
		v = h.browser()
		n := len(lettersTo(box, h.ada.Username))
		v.asksForReset(h.ada.Username)
		return v, linkAt(h.t, h.site, mailTo(h.t, box, h.ada.Username, n+1))
	default:
		v = h.as(h.ada, h.acme)
		n := len(lettersTo(box, hersNext))
		v.asksForEmail(hersNext, theirPassphrase)
		return v, linkAt(h.t, h.site, mailTo(h.t, box, hersNext, n+1))
	}
}

// uses does what a link is for, and gives the page after it.
func (v *visitor) uses(what service.LinkFor, link string) answer {
	v.t.Helper()
	if what == service.ResetPassword {
		return v.resets(link, hers)
	}
	return v.confirms(link, buttonFor[what], map[service.LinkFor]string{service.VerifyEmail: hers, service.ChangeEmail: theirPassphrase}[what])
}

// doneWith is what the page says when a link did what it is for.
var doneWith = map[service.LinkFor]string{service.VerifyEmail: "Your email is verified", service.ResetPassword: "Password saved", service.ChangeEmail: hersNext}

// TestALinkDoesNothingByBeingOpened: mail programs open every link before the person does.
func TestALinkDoesNothingByBeingOpened(t *testing.T) { // ORG-AC34, ORG-AC3, ORG-AC4, ORG-AC6
	t.Parallel()
	for what, button := range buttonFor {
		t.Run(string(what), func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, link := h.aLink(box, what)
			browsers := []*visitor{h.browser(), v, h.as(h.mia, h.box)}
			h.settled()
			before, secret := h.kept(), secretOf(t, link)
			for _, who := range browsers {
				for way, request := range waysToAsk {
					if way == "sent to" {
						continue // that is the button
					}
					if a := who.send(request(link)); a.status >= 500 {
						t.Errorf("ORG-AC34 a link %s answers %d", way, a.status)
					}
				}
				a := must(t, who.get(link), http.StatusOK)
				if a.buttonOf(button) == nil {
					t.Errorf("ORG-AC34 the page of the link has no button %q: %.300s", button, a.reads())
				}
				if a.header.Get("Referrer-Policy") != addressAlone {
					t.Errorf("ORG-AC34 what the page leads to is told %q of its address", a.header.Get("Referrer-Policy"))
				}
				if !strings.Contains(a.header.Get("Cache-Control"), "no-store") {
					t.Errorf("ORG-AC34 a browser may keep the page of a link: %q", a.header.Get("Cache-Control"))
				}
			}
			h.settled()
			if after := h.kept(); after != before {
				t.Errorf("ORG-AC34 opened alone it changed\n%s\nto\n%s", before, after)
			}

			done := v.uses(what, link)
			done.saysAll(t, "ORG-AC34", doneWith[what])
			if strings.Contains(done.path, secret) || strings.Contains(done.body, secret) {
				t.Errorf("ORG-AC34 after its use the link stands at %q or in the page", done.path)
			}
			used := v.get(link)
			used.saysAll(t, "ORG-AC3", oldLink[what]...)
			if strings.Contains(used.body, "@people.example") {
				t.Errorf("ORG-AC3 a used link names somebody: %.300s", used.reads())
			}
		})
	}
}

// TestALinkThatIsNoLongerTheNewest, or no longer in time: it ends when its hour or day is over, when a
// newer one was sent, and when the account has another email or password by now.
func TestALinkThatIsNoLongerTheNewest(t *testing.T) { // ORG-AC3, ORG-AC4, ORG-AC6
	t.Parallel()
	for name, tc := range map[string]struct {
		what  service.LinkFor
		spoil func(h *hosted, box *postbox.Box)
	}{
		"to reset, after an hour": {service.ResetPassword, func(h *hosted, _ *postbox.Box) { h.later(time.Hour + time.Second) }},
		"to reset, and a newer one": {service.ResetPassword, func(h *hosted, box *postbox.Box) {
			h.later(2 * time.Minute)
			h.aLink(box, service.ResetPassword)
		}},
		"to reset, and the email changed": {service.ResetPassword, func(h *hosted, box *postbox.Box) {
			v, link := h.aLink(box, service.ChangeEmail)
			v.uses(service.ChangeEmail, link).saysAll(h.t, "ORG-AC6", doneWith[service.ChangeEmail])
		}},
		"to change, after a day": {service.ChangeEmail, func(h *hosted, _ *postbox.Box) { h.later(24*time.Hour + time.Second) }},
		"to change, and a reset": {service.ChangeEmail, func(h *hosted, box *postbox.Box) {
			v, link := h.aLink(box, service.ResetPassword)
			v.uses(service.ResetPassword, link).saysAll(h.t, "ORG-AC4", doneWith[service.ResetPassword])
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, link := h.aLink(box, tc.what)
			page := must(t, v.get(link), http.StatusOK)
			tc.spoil(h, box)
			h.settled()
			before := h.kept()
			a := v.get(link)
			a.saysAll(t, "ORG-AC3", oldLink[tc.what]...)
			if tc.what == service.ResetPassword {
				if to := a.link(t, "Ask for a new link"); to != "/forgot" {
					t.Errorf("ORG-AC4 \"Ask for a new link\" leads to %q", to)
				}
			}
			late := typing{}
			if tc.what == service.ResetPassword {
				late = typing{"New password": theirs, "The same password again": theirs}
			}
			v.lands(v.press(page, buttonFor[tc.what], late)).saysAll(t, "ORG-AC3 pressed later", tooOld)
			if after := h.kept(); after != before {
				t.Errorf("ORG-AC3 it changed\n%s\nto\n%s", before, after)
			}
		})
	}
}

// TestALinkJustBeforeItsEnd still works: what is drawn is how long.
func TestALinkJustBeforeItsEnd(t *testing.T) { // ORG-AC3, ORG-AC4, ORG-AC6
	t.Parallel()
	for what, life := range map[service.LinkFor]time.Duration{service.VerifyEmail: 24 * time.Hour, service.ResetPassword: time.Hour, service.ChangeEmail: 24 * time.Hour} {
		t.Run(string(what), func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, link := h.aLink(box, what)
			h.later(life - time.Second)
			v.uses(what, link).saysAll(t, "ORG-AC3", doneWith[what])
		})
	}
}

// both does two things at the same time, and gives both answers.
func both(one, other func() answer) (a, b answer) {
	got := make(chan answer, 1)
	go func() { got <- one() }()
	b = other()
	return <-got, b
}

func TestTwoTabsUseOneLinkAtOnce(t *testing.T) { // ORG-AC4
	t.Parallel()
	h, box := withMail(t)
	laptop := h.as(h.ada, h.acme)
	_, link := h.aLink(box, service.ResetPassword)
	_, change := h.aLink(box, service.ChangeEmail)
	passwords := []string{"the passphrase of one tab", "the passphrase of the other"}
	saves := func(password string) func() answer {
		v := h.browser()
		f := must(t, v.get(link), http.StatusOK).buttonOf("Save password")
		f.values.Set(f.fields["New password"], password)
		f.values.Set(f.fields["The same password again"], password)
		return func() answer { return v.lands(v.post(cmp.Or(f.action, link), f.values)) }
	}
	one, other := both(saves(passwords[0]), saves(passwords[1]))
	saved := 0
	for n, a := range []answer{one, other} {
		in := h.getsIn(h.ada.Username, passwords[n])
		if says := strings.Contains(a.reads(), "Password saved"); says != in {
			t.Errorf("ORG-AC4 the tab is told %.200q, and its password signs in: %v", a.reads(), in)
		}
		if in {
			saved++
		} else {
			a.saysAll(t, "ORG-AC4 the other tab", tooOld)
		}
	}
	if saved != 1 || h.getsIn(h.ada.Username, theirPassphrase) {
		t.Errorf("ORG-AC4 %d passwords were saved, want 1 and the old one gone", saved)
	}
	if reachesApp(laptop) {
		t.Error("ORG-AC4 a device is still signed in")
	}
	h.browser().get(change).saysAll(t, "ORG-AC4 her other link", tooOld)
}

func TestCreateAccountIsPressedTwice(t *testing.T) { // ORG-AC1
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	v := h.browser()
	f := must(t, v.get("/signup"), http.StatusOK).buttonOf("Create account")
	for label, value := range map[string]string{"Email": new, "Password": hers, terms: "on"} {
		f.values.Set(f.fields[label], value)
	}
	press := func() answer { return v.post(cmp.Or(f.action, "/signup"), f.values) }
	one, other := both(press, press)
	for _, a := range []answer{one, other} {
		if a.status >= 400 {
			t.Errorf("ORG-AC1 pressed twice it answers %d", a.status)
		}
	}
	v.lands(v.get("/verify")).saysAll(t, "ORG-AC1", checkMail)
	h.settled()
	works := 0
	for _, m := range lettersTo(box, new) {
		link := linkIn(t, m.Open(t))
		if v.get(link).buttonOf("Confirm") != nil {
			works++
			v.confirms(link, "Confirm", hers).saysAll(t, "ORG-AC1", "Your email is verified")
		}
	}
	if works != 1 || !h.getsIn(new, hers) {
		t.Errorf("ORG-AC1 of the emails %d have a link that works, want 1 that signs her in", works)
	}
}

// ---- the password, on the page of the account ----

func TestThePasswordIsChangedOnThePageOfTheAccount(t *testing.T) { // ORG-AC5
	t.Parallel()
	h := theService(t, nil)
	laptop, phone := h.as(h.mia, h.box), h.as(h.mia, h.box)
	change := func(old, one, two string) answer {
		page := must(t, laptop.get(laptop.root+"/admin/account"), http.StatusOK)
		return laptop.lands(laptop.press(page, "Save password", typing{"Current password": old, "New password": one, "The same password again": two}))
	}
	before := h.people()
	change(theirs, hers, hers).saysAll(t, "ORG-AC5", "This is not your current password.")
	change(theirPassphrase, "elevenchars", "elevenchars").saysAll(t, "ORG-AC5", "Too short. Use at least 12 characters.")
	change(theirPassphrase, hers, theirs).saysAll(t, "ORG-AC5", "The two passwords are not the same.")
	if h.people() != before {
		t.Error("ORG-AC5 a change that was refused changed an account")
	}
	change(theirPassphrase, hers, hers)
	if !reachesApp(laptop) || reachesApp(phone) {
		t.Error("ORG-AC5 the browser that changed it is signed out, or the other one is not")
	}
	if !h.getsIn(h.mia.Username, hers) || h.getsIn(h.mia.Username, theirPassphrase) {
		t.Error("ORG-AC5 the new password is not the one that signs in")
	}
	// Whose it is, the session says and nothing that is sent.
	for _, other := range []access.User{h.ben, h.ada} {
		laptop.post(laptop.root+"/admin/account/password", url.Values{"current_password": {hers}, "new_password": {hers}, "confirm_password": {hers},
			"id": {other.ID}, "user_id": {other.ID}, "username": {other.Username}, "email": {other.Username}})
		if !h.getsIn(other.Username, theirPassphrase) || h.getsIn(other.Username, hers) {
			t.Errorf("ORG-AC9 mia changed the password of %s", other.Username)
		}
	}
}
