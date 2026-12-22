package handler

import (
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// admits is what a page says when a part of it can't be read.
var admits = regexp.MustCompile(`could not be (?:loaded|read)|can't be (?:read|shown) right now`)

// The root package looks at what each page says then (settings_failure_test.go and
// its like). This is the rule under all of them: a page is whole, or it says that
// it is not.
func TestAPageIsWholeOrSaysThatItIsNot(t *testing.T) { // T15-AC2, GRD-D22, design E9
	t.Parallel()
	for _, page := range []string{
		"/admin", "/admin?range=7", "/admin/search?q=price", "/admin/forms", "/admin/forms/f1", "/admin/forms/f1?page=1&size=50", "/admin/forms/f2",
		"/admin/forms/f1/edit", "/admin/forms/f1/export", "/admin/forms/f1/submissions/s2", "/admin/forms/f1/submissions/was", "a piece of /admin/forms/f1/submissions/s2",
		"/admin/quarantine", "/admin/quarantine?focus=h2", "/admin/rules",
		"/admin/waitlists", "/admin/waitlists/w1", "/admin/waitlists/w1/edit", "/admin/waitlists/w1/export", "/admin/waitlists/w1/broadcast", "/admin/waitlists/w1/broadcasts/b1",
		"/admin/users", "/admin/tokens", "/admin/tokens/new",
	} {
		t.Run(page, func(t *testing.T) {
			t.Parallel()
			in, _ := newFilled(t)
			q, kept := dbfail.Watch(t, in.s.DB()), dbfail.Keep(t, in.s.DB())
			path, piece := strings.CutPrefix(page, "a piece of ")
			ask := func() (a answered) {
				q.Unwatched(kept.Back) // opening a message marks it as read
				r := httptest.NewRequest("GET", path, nil)
				if piece {
					r.Header.Set("X-Fragment", "1")
				}
				return in.do(r)
			}
			whole := ask()
			if whole.code != 200 || admits.MatchString(whole.words) {
				t.Fatalf("T15-AC2 with every query answered: %d %.300q", whole.code, whole.words)
			}
			var a answered
			failed := 0
			q.Each(t, func() { a = ask() }, func(refused string) {
				if strings.Contains(a.body, dbfail.Word) {
					t.Errorf("T15-AC2 %s: it shows the database's own words", refused)
				}
				switch {
				case a.code == 500:
					failed++
					if !strings.Contains(a.words, "Something went wrong") {
						t.Errorf("T15-AC2 %s: the page for a failure says %.200q", refused, a.words)
					}
				case a.code != 200:
					t.Errorf("T15-AC2 %s: %d %s, want the page, or 500", refused, a.code, a.to)
				case admits.MatchString(a.words):
					failed++
				default:
					if a.words != whole.words { // or a clock has gone on meanwhile
						whole = ask()
					}
					if a.words != whole.words {
						t.Errorf("T15-AC2 %s: it does not say that something is missing: %s", refused, firstDifference(whole.words, a.words))
					}
				}
			})
			if failed == 0 {
				t.Error("T15-AC2 it is whole whichever query is refused: this test looks past it")
			}
		})
	}
}

// firstDifference is where two texts part.
func firstDifference(want, got string) string {
	i := 0
	for i < len(want) && i < len(got) && want[i] == got[i] {
		i++
	}
	from := max(0, i-40)
	return "…" + got[from:min(len(got), i+80)] + "… instead of …" + want[from:min(len(want), i+80)] + "…"
}

// wentWrong says whether an answer to an action says that it failed.
func (a answered) wentWrong() bool {
	return a.code >= 500 || a.kind == "error"
}

// Whatever an owner or a visitor does is done and said to be done, or not done
// and said to have failed. The root package has the words of each.
func TestNothingIsSaidToBeDoneThatIsNot(t *testing.T) { // T15-AC2, GRD-AC27, GRD-AC28, GRD-AC49
	t.Parallel()
	const long = "a new long password"
	for name, try := range map[string]struct {
		path string
		sent url.Values
	}{
		"a new form":            {"/admin/forms/new", url.Values{"name": {"Jobs"}, "webhook_url": {"https://hooks.example/b"}}},
		"a form's settings":     {"/admin/forms/f1/edit", url.Values{"name": {"Contact us"}, "spam_threshold": {"9"}}},
		"a form deleted":        {"/admin/forms/f1/delete", nil},
		"a form marked read":    {"/admin/forms/f1/read-all", nil},
		"a message marked read": {"/admin/submissions/s2/read", nil},
		"a message deleted":     {"/admin/submissions/s2/delete", nil},
		"messages deleted":      {"/admin/forms/f1/submissions/bulk-delete", url.Values{"ids": {"s2", "s3"}}},
		"a message restored":    {"/admin/quarantine/h1/restore", nil},
		"messages restored":     {"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}},
		"held ones deleted":     {"/admin/quarantine/picked", url.Values{"do": {"delete"}, "ids": {"h1", "h2"}}},
		"a held one deleted":    {"/admin/quarantine/delete", url.Values{"ids": {"h1"}}},
		"quarantine emptied":    {"/admin/quarantine/empty", nil}, // what was shown is worked out below
		"a new rule":            {"/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"eve@example.com"}}},
		"a rule removed":        {"rule", nil},
		"a new waitlist":        {"/admin/waitlists/new", url.Values{"name": {"Autumn"}}},
		"a waitlist's settings": {"/admin/waitlists/w1/edit", url.Values{"name": {"Spring"}}},
		"a waitlist deleted":    {"/admin/waitlists/w1/delete", nil},
		"a person removed":      {"/admin/waitlists/w1/entries/bea/delete", url.Values{"page": {"2"}}},
		"an email to everyone":  {"/admin/waitlists/w1/broadcast", url.Values{"subject": {"Open"}, "body": {"Come in."}, "people": {"3"}}},
		"a new user":            {"/admin/users/new", url.Values{"username": {"mina"}, "password": {long}, "confirm_password": {long}}},
		"a user removed":        {"omar", nil},
		"a new password":        {"/admin/account/password", url.Values{"current_password": {"admin"}, "new_password": {long}, "confirm_password": {long}}},
		"a new token":           {"/admin/tokens", url.Values{"name": {"Script"}, "scopes": {"read"}, "reach": {"listed"}, "form_ids": {"f1"}}},
		"a token revoked":       {"token", nil},
		"an app disconnected":   {"app", nil},
		"a visitor's message":   {"/f/f1", url.Values{"name": {"Mina"}, "message": {"Is there parking?"}}},
		"a visitor's advert":    {"/f/f1", url.Values{"message": {"[url=https://x.example]casino[/url] [url=https://y.example]casino[/url]"}}},
		"a visitor's sign-up":   {"/w/w1", url.Values{"email": {"dora@example.com"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in, made := newFilled(t)
			path := try.path
			switch path {
			case "rule":
				path = "/admin/rules/" + made.rule + "/delete"
			case "omar":
				path = "/admin/users/" + made.omar + "/delete"
			case "token":
				path = "/admin/tokens/" + made.token + "/delete"
			case "app":
				path = "/admin/tokens/grants/" + made.app + "/delete"
			case "/admin/quarantine/empty":
				mark, err := in.s.NewestHeld()
				if err != nil {
					t.Fatal(err)
				}
				try.sent = url.Values{"shown": {itoa(mark.Count)}, "newest_since": {mark.Since}, "newest_id": {mark.ID}}
			}
			q, kept := dbfail.Watch(t, in.s.DB()), dbfail.Keep(t, in.s.DB())
			me := in.me
			var a answered
			refusals := 0
			q.Each(t, func() {
				q.Unwatched(kept.Back)
				in.me = me
				a = in.post(path, try.sent)
			}, func(refused string) {
				now := kept.Changed()
				if strings.Contains(a.body+a.told, dbfail.Word) {
					t.Errorf("T15-AC2 %s: the answer has the database's own words in it", refused)
				}
				if now == "" {
					refusals++
					if !a.wentWrong() {
						t.Errorf("T15-AC2 %s: nothing was done, and the answer is %d %s, %s %q: %.200q", refused, a.code, a.to, a.kind, a.told, a.words)
					}
				} else if a.wentWrong() {
					t.Errorf("T15-AC2 %s: it was done, and the answer is %d, %s %q: %.200q\n%s", refused, a.code, a.kind, a.told, a.words, now)
				}
			})
			// The last time nothing was refused.
			if now := kept.Changed(); now == "" || a.wentWrong() || a.code >= 400 {
				t.Errorf("T15-AC2 with every query answered: %d %s, %s %q %.300q, and changed:\n%s", a.code, a.to, a.kind, a.told, a.words, now)
			}
			if refusals == 0 {
				t.Error("T15-AC2 it is done whichever query is refused: this test looks past it")
			}
		})
	}
}
