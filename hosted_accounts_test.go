package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// The accounts are those of the whole service, and nothing in an organization leads to them;
// and what only the owner of an install may do is not there.

// people is every account, with what lets somebody in.
func (h *hosted) people() string {
	h.t.Helper()
	rows, err := h.main.DB().Query("SELECT id, username, password FROM users ORDER BY id")
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var out strings.Builder
	for rows.Next() {
		var id, name, kept string
		if err := rows.Scan(&id, &name, &kept); err != nil {
			h.t.Fatal(err)
		}
		fmt.Fprintln(&out, id, name, kept)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return out.String()
}

// TestNoPageOfAnOrganizationLeadsToTheAccounts: every address of the app, as an install has
// it, with the id of another person at every place for one, and every field that a page of
// people has.
func TestNoPageOfAnOrganizationLeadsToTheAccounts(t *testing.T) { // ORG-AC9, ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	before := h.people()
	sessions := map[string]*visitor{"ada": h.as(h.ada, h.acme), "mia": h.as(h.mia, h.acme)}
	for _, other := range []access.User{h.ada, h.mia, h.ben} { // of another organization, of this one, and oneself
		fields := url.Values{"id": {other.ID}, "user_id": {other.ID}, "ids": {other.ID}, "username": {"zz-new@people.example"}, "email": {"zz-new@people.example"}, "name": {"zz-new"},
			"password": {"another long passphrase"}, "new_password": {"another long passphrase"}, "confirm_password": {"another long passphrase"},
			"current_password": {theirPassphrase}, "role": {"owner"}}
		everyAddress(t, func(method, route string) {
			if strings.HasSuffix(route, "/logout") || strings.HasPrefix(route, "/admin/account") {
				return // it ends his own session, or changes his own account: see hosted_reset_test.go
			}
			ben := h.as(h.ben, h.box)
			for _, id := range []string{other.ID, other.Username} {
				req := httptest.NewRequest(method, site+ben.root+inBraces.ReplaceAllString(route, url.PathEscape(id)), strings.NewReader(fields.Encode()))
				req.Header.Set("Content-Type", urlencoded)
				a := ben.send(req)
				if a.to != "" && strings.HasPrefix(a.to, "/") {
					a.body += ben.get(a.to).body // what was done is said there
				}
				for _, one := range []access.User{h.ada, h.jon} {
					if strings.Contains(a.body, one.Username) && other.ID != one.ID {
						t.Errorf("ORG-AC9 %s %s shows the account %s", method, route, one.Username)
					}
				}
				if !strings.Contains(route, "{") {
					break
				}
			}
		})
	}
	if after := h.people(); after != before {
		t.Errorf("ORG-AC9 from an organization the accounts were changed from\n%s\nto\n%s", before, after)
	}
	for who, v := range sessions {
		if a := v.get(v.root + "/admin/forms"); a.status != http.StatusOK {
			t.Errorf("ORG-AC9 from another organization %s was signed out: %d", who, a.status)
		}
	}
}

// TestWhatBelongsToAnInstallIsNotThere: a copy of the database would hold every message that
// waits, one put back would undo the limits, and Users are the whole service's.
func TestWhatBelongsToAnInstallIsNotThere(t *testing.T) { // ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	ben := h.as(h.ben, h.box)
	before := h.holds(h.box)
	seen := map[string]int{}
	everyAddress(t, func(method, route string) {
		for _, of := range []string{"/admin/backups", "/admin/users"} {
			if route != of && !strings.HasPrefix(route, of+"/") {
				continue
			}
			seen[of]++
			path := ben.root + inBraces.ReplaceAllString(route, h.mia.ID)
			if is := sameAnswer(ben.send(asBrowser(method, path)), ben.send(asBrowser(method, ben.root+"/admin/nothing"))); is != "" {
				t.Errorf("ORG-AC29 an owner gets another answer for %s %s than for what is not there: %s", method, route, is)
			}
		}
	})
	if len(seen) != 2 {
		t.Errorf("an install has the addresses %v, so this looks for the wrong ones", seen)
	}
	// A copy that somebody has, sent back.
	kind, body := uploadOf(t, []byte("SQLite format 3\x00"))
	req := httptest.NewRequest("POST", site+ben.root+"/admin/backups/import", body)
	req.Header.Set("Content-Type", kind)
	must(t, ben.send(req), http.StatusNotFound)
	if after := h.holds(h.box); after != before {
		t.Errorf("ORG-AC29 it holds %s, and held %s", after, before)
	}
}

// TestTheOverviewSaysNothingOfARestart: an organization is closed when nobody uses it, and
// what its limits remember begins anew then, with no restart. An install keeps its words.
func TestTheOverviewSaysNothingOfARestart(t *testing.T) { // ORG-AC29, E12
	t.Parallel()
	h := theService(t, nil)
	r, s := testRouter(t)
	aForm(t, s, "zz-box-f", "Contact")
	for _, tc := range []struct {
		what    string
		overed  *visitor
		visitor *visitor
		card    string // over who sent lately
		none    string // when nobody did
	}{
		{"an organization", h.as(h.ben, h.box), newVisitor(t, h), "Recent activity per IP address", "No recent form submissions."},
		{"an install", admin(t, r), newVisitor(t, r), "Per-IP activity since the last restart", "No form submissions since the last restart."},
	} {
		says := func(when string, want, not []string) {
			t.Helper()
			body := must(t, tc.overed.get(tc.overed.root+"/admin"), http.StatusOK).body
			for _, one := range want {
				if !strings.Contains(body, ">"+one+"<") {
					t.Errorf("ORG-AC29 %s, %s: its overview does not say %q", tc.what, when, one)
				}
			}
			for _, one := range not {
				if strings.Contains(body, one) {
					t.Errorf("ORG-AC29 %s, %s: its overview says %q", tc.what, when, one)
				}
			}
		}
		not := []string{"Recent activity per IP", "No recent form"}
		if tc.what == "an organization" {
			not = []string{"restart", "Per-IP"}
		}
		says("before anybody sent", []string{tc.card, tc.none}, not)
		must(t, tc.visitor.post("/f/zz-box-f", url.Values{"message": {"hello"}}), http.StatusFound)
		says("after somebody sent", []string{tc.card}, append(not, tc.none))
	}
}

// TestAnInstallHasNothingOfTheService: no address with an organization, no page to make an
// account or to ask for a new password, and people sign in with a user name.
func TestAnInstallHasNothingOfTheService(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, _ := testRouter(t)
	v := admin(t, r)
	nothing := must(t, v.get("/nothing"), http.StatusNotFound)
	for _, path := range []string{"/o", "/o/", "/o/acme", "/o/acme/admin", "/o/acme/admin/login", "/signup", "/sign-up", "/forgot", "/reset", "/reset/abc", "/verify", "/verify/abc", "/address", "/address/abc",
		"/admin/signup", "/admin/forgot", "/admin/account/email", "/admin/organizations", "/admin/organization", "/admin/members", "/admin/plan", "/invite", "/invite/abc"} {
		if is := sameAnswer(v.get(path), nothing); is != "" {
			t.Errorf("ORG-AC29 an install answers %s otherwise than for what is not there: %s", path, is)
		}
		if a := v.post(path, url.Values{"email": {"new@people.example"}, "password": {theirPassphrase}, "terms": {"on"}}); a.status != http.StatusNotFound || len(a.cookies) > 0 {
			t.Errorf("ORG-AC29 an install answers %d to what is sent to %s, with the cookies %v", a.status, path, a.cookies)
		}
	}
	login := must(t, newVisitor(t, r).get("/admin/login"), http.StatusOK)
	login.saysAll(t, "ORG-AC29", "Username", "self-hosted")
	login.saysNone(t, "ORG-AC29", "Forgot your password?", "Create an account", "Email")
	typo := newVisitor(t, r)
	refused := typo.lands(typo.signIn(login, "admin", "not the password"))
	refused.saysAll(t, "ORG-AC29", "Invalid username or password.")
	refused.saysNone(t, "ORG-AC29", "signed up", "email")
	must(t, v.get("/admin/account"), http.StatusOK).saysNone(t, "ORG-AC29", "Change email", "Email")
}
