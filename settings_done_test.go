package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestWhatWasDoneInTheSettingsIsSaidOnceAndHasTheFocus(t *testing.T) { // GRD-AC27, GRD-AC28, GRD-AC42, decided for T13: C6
	t.Parallel()
	const good = "a new long password"
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	settingsPages(t, v, s)
	idOf := func(query string) string {
		var path string
		if err := s.DB().QueryRow(query).Scan(&path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, did := range []struct {
		what, path string
		sent       url.Values
		says       string
	}{
		{"a form made", "/admin/forms/new", url.Values{"name": {"Orders"}}, `^Form created\.$`}, // M1, GRD-AC49
		{"a form deleted", "/admin/forms/f1/delete", nil, `^Form deleted\.$`},                   // M1, GRD-AC49
		{"a waitlist made", "/admin/waitlists/new", url.Values{"name": {"Spring"}}, `(?i)\b(?:made|created|added)\b`},
		{"a waitlist's settings saved", "/admin/waitlists/w1/edit", typedList(), `^Saved\.$`},
		{"a person removed", "/admin/waitlists/w1/entries/w1-2/delete", nil, `(?i)\b(?:removed|taken off)\b`},
		{"a waitlist deleted", "/admin/waitlists/w0/delete", nil, `(?i)\bdeleted\b`},
		{"a user added", "/admin/users/new", url.Values{"username": {"mina"}, "password": {good}, "confirm_password": {good}}, `(?i)\badded\b`},
		{"a user removed", idOf("SELECT '/admin/users/' || id || '/delete' FROM users WHERE username = 'omar'"), nil, `(?i)\b(?:removed|deleted)\b`},
		{"a token made", addToken, url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"all"}}, `^Token made\. Copy it now, it is shown only once\.$`},
		{"a token revoked", idOf("SELECT '/admin/tokens/' || id || '/delete' FROM api_tokens WHERE name = 'Morning summary'"), nil, `(?i)\brevoked\b`},
		{"an app disconnected", idOf("SELECT '/admin/tokens/grants/' || id || '/delete' FROM oauth_grants"), nil, `(?i)\bdisconnected\b`},
		{"the password changed", "/admin/account/password", url.Values{"current_password": {"admin"}, "new_password": {good}, "confirm_password": {good}}, `(?i)\b(?:updated|changed)\b`},
	} {
		stands := "" // what the page says whatever was done
		if did.path == "/admin/forms/new" {
			stands = "Visitors land on our thank-you page. To send them to a page of your own, set it first. Set a page" // ACT-AC1
		}
		a := must(t, said(t, v, v.post(did.path, did.sent)), 200)
		if says := strings.TrimSuffix(notices(a), " | "+stands); !regexp.MustCompile(did.says).MatchString(says) || strings.Contains(a.body, "notice-error") {
			t.Errorf("%s: %s says %q, want %s", did.what, a.path, says, did.says)
		}
		var focus []string
		for _, el := range a.elements {
			if el.has("autofocus") {
				focus = append(focus, el.name+"."+el.attr("class"))
			}
		}
		if len(focus) != 1 || !strings.Contains(focus[0], "notice") {
			t.Errorf("%s: on %s the focus is on %q, want the notice alone", did.what, a.path, focus)
		}
		if did.path == addToken {
			continue // opened again its page says something else: new_token_test.go
		}
		if says := notices(must(t, v.get(a.path), 200)); says != stands {
			t.Errorf("%s: opened again, %s says %q, want %q", did.what, a.path, says, stands)
		}
	}
}

func TestAfterASendThePageItselfSaysThatItIsUnderWay(t *testing.T) { // M1, GRD-AC49
	t.Parallel()
	r, s, _, _ := mailRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	a := must(t, said(t, v, sendsLetter(t, v, v.get(writeTo), url.Values{"subject": {"News"}, "body": {"We open soon."}})), 200)
	if says := notices(a); says != "" || !strings.Contains(mainOf(a).words, "sending") {
		t.Errorf("M1 the page of what is being sent has the line %q, want none, and says %q", says, mainOf(a).words)
	}
}

func TestAMessageForSomeoneSignedInWaitsUntilSomeoneIs(t *testing.T) { // GRD-AC28, GRD-AC42, decided for T13: N1
	t.Parallel()
	r, _ := testRouter(t)
	for _, tt := range []struct {
		what, path string
		sent       url.Values
		says       string
	}{
		{"done", "/admin/waitlists/new", url.Values{"name": {"Spring"}}, "Waitlist created."},
		{"not done", "/admin/backups/import", nil, "Failed to read uploaded file."},
	} {
		v := admin(t, r)
		must(t, v.post(tt.path, tt.sent), 302)
		must(t, v.post("/admin/logout", nil), 302)
		for _, path := range []string{"/admin/login", "/admin/login?error=1", "/admin/login?logout=incomplete", "/admin/login"} {
			if a := must(t, v.get(path), 200); strings.Contains(a.words, tt.says) {
				t.Errorf("%s: signed out, %s says %q", tt.what, path, notices(a))
			}
		}
		must(t, v.post("/admin/login", url.Values{"username": {"admin"}, "password": {"admin"}}), 302)
		if says := notices(must(t, v.get("/admin/waitlists"), 200)); says != tt.says {
			t.Errorf("%s: signed in again, the first page says %q, want %q", tt.what, says, tt.says)
		}
		if says := notices(must(t, v.get("/admin/waitlists"), 200)); says != "" {
			t.Errorf("%s: and the page after it says %q", tt.what, says)
		}
	}
}
