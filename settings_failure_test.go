package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// What the pages of waitlists, users, tokens and backups say when something can't
// be read or saved, and what all of them have (T13).

// settingsPages are the pages of this task, on an install that every one of them
// has something of: the waitlist w1 with 5 people and an email, omar, a token and
// an app. The names are the states of the pictures.
func settingsPages(t *testing.T, v *visitor, s *store.Store) map[string]string {
	t.Helper()
	aWaitlist(t, s, "w1", "Launch", 5)
	aWaitlist(t, s, "w0", "Later", 0)
	aForm(t, s, "f1", "Contact")
	sentTo(t, s, "b1", "News", 3, 2, 0)
	if err := s.CreateUser("omar", "a long password"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "Morning summary", []string{"read"}, nil, 0); err != nil {
		t.Fatal(err)
	}
	anApp(t, v)
	return map[string]string{
		"waitlist.list": "/admin/waitlists", "waitlist.new": "/admin/waitlists/new", "waitlist.settings": "/admin/waitlists/w1/edit",
		"waitlist.people": "/admin/waitlists/w1", "waitlist.people, none": "/admin/waitlists/w0", "waitlist.write": "/admin/waitlists/w1/broadcast",
		"waitlist.sent": "/admin/waitlists/w1/broadcasts/b1", "settings.users": "/admin/users", "settings.newuser": "/admin/users/new",
		"settings.account": "/admin/account", "settings.tokens": "/admin/tokens", "settings.newtoken": "/admin/tokens/new",
		"settings.backups": "/admin/backups", "settings.approve": askForAccess(t, v),
	}
}

func TestEveryPageOfTheSettingsHasOneHeadingAndNamesItsColumns(t *testing.T) { // GRD-AC27, GRD-AC28, decided for T13
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	lists := map[string]bool{"waitlist.people": true, "waitlist.sent": true, "settings.users": true, "settings.tokens": true}
	for state, path := range settingsPages(t, v, s) {
		a := must(t, v.get(path), 200)
		if n := mainHeadings(a); n != 1 {
			t.Errorf("%s: %d main headings, want one", state, n)
		}
		if lists[state] {
			everyColumnHasAName(t, state, a)
		}
	}
	// After a mistake as well, where the page is made in another way.
	for state, a := range map[string]answer{
		"waitlist.new, errors": v.post("/admin/waitlists/new", nil), "waitlist.settings, errors": v.post("/admin/waitlists/w1/edit", nil),
		"waitlist.write, errors": v.post(writeTo, nil), "settings.newuser, errors": v.post("/admin/users/new", nil),
		"settings.account, errors": v.post("/admin/account/password", nil), "settings.newtoken, errors": v.post(addToken, nil),
		"settings.tokens, made": said(t, v, v.post(addToken, url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"all"}})),
	} {
		if n := mainHeadings(a); n != 1 {
			t.Errorf("%s: %d main headings, want one", state, n)
		}
	}
}

// nothingThere is what these pages say when there is nothing.
var nothingThere = regexp.MustCompile(`No waitlists yet|Nobody yet|No signups yet|No agent has access|No tokens yet|No apps connected|Nothing sent yet|No forms yet|no signups to send to|\b0 (?:waitlists?|signups?|people)\b|Signups 0\b|\bIn it 0\b`)

func TestThePagesOfTheSettingsAreNeverFalseWhicheverQueryFails(t *testing.T) { // GRD-D22, GRD-AC27, GRD-AC28, design E9
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	pages := settingsPages(t, v, s)
	delete(pages, "waitlist.people, none") // where it is true
	// What each has when it could be read: a part that is missing has to be said.
	has := map[string][]string{
		"waitlist.list": {"Launch", "Later"}, "waitlist.people": {"p5@example.com", "p1@example.com"}, "waitlist.sent": {"News"},
		"settings.users": {"omar"}, "settings.tokens": {"Morning summary", "Assistant"},
	}
	unknown, q := false, watchQueries(t, s)
	for state, path := range pages {
		q.eachRefused(v, func() answer { return v.get(path) }, func(where string, a answer) {
			where = state + ": " + where
			if strings.HasPrefix(a.to, "http") {
				t.Errorf("%s: the browser is sent to %s", where, a.to)
				return
			}
			if m := nothingThere.FindString(a.words); m != "" {
				t.Errorf("GRD-D22 %s: says %q, which is not known", where, m)
			}
			if a.status != 200 {
				if state != "settings.approve" { // it has no way into the app: tokens_page_test.go
					inTheLook(t, where, a, 500, "Something went wrong")
				}
				return
			}
			missing := 0
			for _, name := range has[state] {
				if !strings.Contains(mainOf(a).words, name) {
					missing++
				}
			}
			if missing > 0 && !cantBeRead.MatchString(a.words) {
				t.Errorf("GRD-D22 %s: a list is missing, and nothing says that it could not be read: %.300q", where, mainOf(a).words)
			}
			if state == "waitlist.people" && !strings.Contains(a.words, "Signups 5") {
				unknown = true
				if !regexp.MustCompile(`(?i)Signups (?:—|unknown)`).MatchString(a.words) {
					t.Errorf("GRD-AC27 %s: the number of signups is not said to be unknown: %.300q", where, mainOf(a).words)
				}
			}
		})
	}
	if !unknown {
		t.Error("GRD-AC27 the number of signups was always there, whichever query failed: the people can still be shown")
	}
}

func TestWhatIsNotDoneInTheSettingsIsNeverSaidToBeDone(t *testing.T) { // GRD-AC27, GRD-AC28: gone things, and a database that fails
	t.Parallel()
	const good = "a new long password"
	for what, try := range map[string]struct {
		path string
		sent url.Values
		keep []string // what the page still has in its fields, if it is the page and not another
	}{
		"a new waitlist":        {"/admin/waitlists/new", typedList(), []string{"name", "redirect", "confirm_subject", "confirm_body"}},
		"a waitlist's settings": {"/admin/waitlists/w1/edit", typedList(), []string{"name", "redirect", "confirm_subject", "confirm_body"}},
		"a waitlist deleted":    {"/admin/waitlists/w1/delete", nil, nil},
		"a person removed":      {"/admin/waitlists/w1/entries/w1-2/delete", nil, nil},
		"an email":              {writeTo, theLetter(), []string{"subject", "body"}},
		"a new user":            {"/admin/users/new", url.Values{"username": {"mina"}, "password": {good}, "confirm_password": {good}}, []string{"username"}},
		"a user removed":        {"omar", nil, nil}, // its id is worked out below
		"a new password":        {"/admin/account/password", url.Values{"current_password": {"admin"}, "new_password": {good}, "confirm_password": {good}}, nil},
		"a new token":           {addToken, url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"all"}}, []string{"name"}},
		"a token revoked":       {"token", nil, nil},
		"an app disconnected":   {"app", nil, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := oauthRouter(t, site, true)
			v := admin(t, r)
			settingsPages(t, v, s)
			path := try.path
			find := map[string]string{"omar": "SELECT '/admin/users/' || id || '/delete' FROM users WHERE username = 'omar'",
				"token": "SELECT '/admin/tokens/' || id || '/delete' FROM api_tokens WHERE name = 'Morning summary'", "app": "SELECT '/admin/tokens/grants/' || id || '/delete' FROM oauth_grants"}
			if ask, has := find[path]; has {
				if err := s.DB().QueryRow(ask).Scan(&path); err != nil {
					t.Fatal(err)
				}
			}
			if path == writeTo { // with the number of people that its page shows
				try.sent = merged(filled(t, must(t, v.get(path), 200), path), try.sent)
			}
			if routeOf(r, "POST", path) == "" {
				t.Fatalf("nothing answers %s", path)
			}
			// The rows, and what is in the ones that change in place.
			state := func() string {
				var inPlace string
				if err := s.DB().QueryRow("SELECT (SELECT group_concat(name || redirect || confirm_subject || confirm_body) FROM waitlists) || (SELECT group_concat(password) FROM users)").Scan(&inPlace); err != nil {
					t.Fatal(err)
				}
				return regexp.MustCompile(`sessions \d+, `).ReplaceAllString(everything(t, s), "") + inPlace
			}
			q, was, done, refused := watchQueries(t, s), state(), false, 0
			q.eachRefused(v, func() answer { return v.post(path, try.sent) }, func(where string, a answer) {
				if done { // the rest asks for something that was done
					return
				}
				if done = state() != was; done {
					// Only what comes after it was refused. That is no failure of what was asked for.
					if a.status >= 500 || strings.Contains(a.body, "notice-error") {
						t.Errorf("%s: it was done, and the answer is %d: %.200q", where, a.status, a.words)
					}
					return
				}
				refused++
				notDone(t, where, v, a)
				if a.to != "" || wentWrong(a) || !strings.Contains(a.body, "</html>") {
					return
				}
				for _, name := range try.keep {
					if got := filled(t, a, path).Get(name); got != try.sent.Get(name) {
						t.Errorf("%s: %s is %q now, want what was typed", where, name, got)
					}
				}
				if strings.Contains(a.body, good) {
					t.Errorf("%s: the page has the password in it", where)
				}
			})
			if refused == 0 {
				t.Error("it was done whichever query was refused: this test looks past it")
			}
		})
	}
}
