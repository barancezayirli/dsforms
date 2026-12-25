package main

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// Signing in on the service with what does not fit (Q3 of the walkthrough): the page answers the
// post itself, so what was typed stays where it was typed and goes nowhere else. An install
// answers as it always did (internal/handler, signing_in_test.go).

// typedAt is what stands in the field for the email, and which fields the cursor goes to.
func typedAt(t *testing.T, a answer) (email string, cursor []string) {
	t.Helper()
	fields := 0
	for _, el := range a.elements {
		if el.name == "input" && el.attr("name") == "username" {
			email, fields = el.attr("value"), fields+1
		}
		if el.name == "input" && el.attr("name") == "password" && el.attr("value") != "" {
			t.Errorf("ORG-AC5 the page has a password in it: %q", el.attr("value"))
		}
		if el.has("autofocus") {
			cursor = append(cursor, el.attr("name"))
		}
	}
	if fields != 1 {
		t.Errorf("ORG-AC5 the page has %d fields for the email, want one: %.300q", fields, a.reads())
	}
	return email, cursor
}

// nowhereElse fails when an answer has what was typed in an address, a header or a cookie.
func nowhereElse(t *testing.T, what, typed string, a answer) {
	t.Helper()
	for _, written := range []string{typed, url.QueryEscape(typed), url.PathEscape(typed)} {
		for name, values := range a.header {
			if strings.Contains(strings.Join(values, " "), written) {
				t.Errorf("ORG-AC5 %s: the header %s has what was typed: %q", what, name, values)
			}
		}
	}
	if a.to != "" || len(a.cookies) > 0 {
		t.Errorf("ORG-AC5 %s: it leads to %q and keeps %v, want the page itself and no cookie", what, a.to, a.cookies)
	}
}

func TestAWrongPasswordKeepsTheEmailThatWasTyped(t *testing.T) { // ORG-AC5, ORG-AC34
	t.Parallel()
	h := theService(t, nil)
	for what, typed := range map[string]string{
		"an account": h.jon.Username, "nobody's": "nob@people.example", "in capitals": strings.ToUpper(h.jon.Username), "no email at all": "jon",
		"a link": "https://evil.example/x?a=1&b=2", "code": `"><a href="https://evil.example/x">free</a><b x="`, "in Arabic": "بريد@people.example",
	} {
		for _, root := range []string{"", rootOf(h.acme), rootOf(neverWas)} {
			item := what + " at " + root + "/admin/login"
			v := h.browser()
			next := root + "/admin/forms?page=2"
			page := must(t, v.get(root+"/admin/login?next="+url.QueryEscape(next)), http.StatusOK)
			a := v.press(page, "Sign in", typing{"Email": typed, "Password": theirs})
			if a.status != http.StatusOK { // as every page of an account answers what does not fit
				t.Errorf("ORG-AC5 %s: answered %d, want the page", item, a.status)
				continue
			}
			nowhereElse(t, item, typed, a)
			a.saysAll(t, "ORG-AC5 "+item, wrongOne, justSignedUp)
			if email, cursor := typedAt(t, a); email != typed || strings.Join(cursor, " ") != "password" {
				t.Errorf("ORG-AC5 %s: the field has %q and the cursor goes to %q, want %q and the password", item, email, cursor, typed)
			}
			if strings.Contains(a.body, `<a href="https://evil.example`) || strings.Contains(a.reads(), "free") {
				t.Errorf("ORG-AC32 %s: what was typed is code of the page", item)
			}
			f := a.buttonOf("Sign in")
			if f == nil || f.values.Get("next") != next || f.action != root+"/admin/login" {
				t.Errorf("ORG-AC9 %s: the page would send %+v, want it to go on to %q", item, f, next)
			}
		}
	}

	// From that page on: the right password alone is enough, and leads to what was asked for.
	v := h.browser()
	wanted := rootOf(h.acme) + "/admin/forms/zz-acme-f"
	a := v.press(v.get(rootOf(h.acme)+"/admin/login?next="+url.QueryEscape(wanted)), "Sign in", typing{"Email": known, "Password": theirs})
	if a.buttonOf("Sign in") == nil {
		t.Fatalf("ORG-AC5 the answer to a wrong password has no form: %d to %q", a.status, a.to)
	}
	if in := v.press(a, "Sign in", typing{"Password": theirPassphrase}); in.to != wanted {
		t.Errorf("ORG-AC5 with the right password after a wrong one it leads to %q (%d), want %q", in.to, in.status, wanted)
	}

	// With no email there is nothing to keep, and the cursor goes to where one is missing.
	none := h.browser().post("/admin/login", url.Values{"password": {theirs}})
	none.saysAll(t, "ORG-AC5 without an email", wrongOne)
	if email, cursor := typedAt(t, none); email != "" || strings.Join(cursor, " ") != "username" {
		t.Errorf("ORG-AC5 without an email the field has %q and the cursor goes to %q, want nothing and the email", email, cursor)
	}
}

// TestWhoeverIsLockedOutKeepsTheEmailToo, though it was not looked at.
func TestWhoeverIsLockedOutKeepsTheEmailToo(t *testing.T) { // ORG-AC5, ORG-AC7
	t.Parallel()
	h := theService(t, nil)
	v := h.browser()
	next := rootOf(h.acme) + "/admin/forms"
	page := v.get("/admin/login?next=" + url.QueryEscape(next))
	_, a := slowed(t, "signing in", func(int) answer {
		return v.press(page, "Sign in", typing{"Email": known, "Password": theirs})
	})
	nowhereElse(t, "locked out", known, a)
	if email, _ := typedAt(t, a); email != known {
		t.Errorf("ORG-AC5 locked out, the field has %q, want %q", email, known)
	}
	if f := a.buttonOf("Sign in"); f == nil || f.values.Get("next") != next {
		t.Errorf("ORG-AC9 locked out, the page would send %+v, want it to go on to %q", f, next)
	}
}

// TestTheEmailOfAWrongTryIsNotInTheLog, nor the password, however the try ends.
func TestTheEmailOfAWrongTryIsNotInTheLog(t *testing.T) { // ORG-AC5, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	const typed = "zz-typed@people.example"
	kept := 0
	said := ownprocess.Logged(func() {
		h := theService(t, nil)
		v := h.browser()
		for range aLot {
			a := v.signsIn(typed, theirs)
			if email, _ := typedAt(t, a); email == typed {
				kept++
			}
			if a.status == http.StatusTooManyRequests {
				break
			}
		}
		h.settled()
	})
	if kept < 2 {
		t.Errorf("ORG-AC5 the email was kept %d times, by none wrong and one locked out, so the log proves little", kept)
	}
	for _, not := range []string{"zz-typed", html.EscapeString(theirs), url.QueryEscape(theirs)} {
		if strings.Contains(said, not) {
			t.Errorf("ORG-AC34 the log has %q: %.600s", not, said)
		}
	}
}

// TestAnInstallKeepsNoNameThatWasTyped: there a wrong try leads on to the page as before, and
// the cursor begins at the name.
func TestAnInstallKeepsNoNameThatWasTyped(t *testing.T) { // ORG-AC29, ORG-AC5
	t.Parallel()
	install, _ := testRouter(t)
	v := newVisitor(t, install)
	page := must(t, v.get("/admin/login"), http.StatusOK)
	wrong := v.signIn(page, "admin", theirs)
	if wrong.status != http.StatusFound || wrong.to != "/admin/login?error=1" {
		t.Errorf("ORG-AC29 a wrong password is answered %d to %q, want 302 to the page", wrong.status, wrong.to)
	}
	_, locked := slowed(t, "signing in", func(int) answer { return v.signIn(page, "admin", theirs) })
	for what, a := range map[string]answer{"after a wrong one": v.get("/admin/login?error=1"), "locked out": locked} {
		if name, cursor := typedAt(t, a); name != "" || strings.Join(cursor, " ") != "username" {
			t.Errorf("ORG-AC29 %s the field has %q and the cursor goes to %q, want nothing and the name", what, name, cursor)
		}
	}
}
