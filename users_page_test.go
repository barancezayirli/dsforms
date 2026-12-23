package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// Who can sign in, and changing one's own password (T13).

const (
	noUserName = "Type a user name."
	nameTaken  = "There is already a user with this name."
	tooShort   = "Too short. Use at least 12 characters."
	tooLong    = "Password is too long. Use at most 72 characters; accented letters and emoji count as more than one."
	notTheSame = "Passwords do not match."
	notCurrent = "This is not your current password."
)

// usersOn are the names a page of users lists, from top to bottom.
func usersOn(a answer) (names []string, rows map[string]answer) {
	rows = map[string]answer{}
	_, text, _ := strings.Cut(a.body, "<tbody")
	text, _, _ = strings.Cut(text, "</tbody>")
	for _, row := range strings.Split(text, "<tr")[1:] {
		one := piece(a, "a row", "<tr"+row)
		names = append(names, sender(one))
		rows[sender(one)] = one
	}
	return names, rows
}

func TestNobodyIsOfferedToRemoveThemselves(t *testing.T) { // GRD-AC28, settings.users
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	const odd = `omar "the" <b>one</b>`
	for _, name := range []string{"", odd, "mina"} { // only you, and then others
		if name != "" {
			if err := s.CreateUser(name, "a long password"); err != nil {
				t.Fatal(err)
			}
		}
		a := must(t, v.get("/admin/users"), 200)
		names, rows := usersOn(a)
		people, err := s.ListUsers()
		if err != nil {
			t.Fatal(err)
		}
		if len(names) != len(people) {
			t.Fatalf("GRD-AC28 the page lists %q, want %d people", names, len(people))
		}
		for _, one := range people {
			row, asks := rows[one.Username], "/admin/users/"+one.ID+"/delete"
			removes := len(buttonsOf(row)) > 0 || strings.Contains(row.body, asks) || strings.Contains(row.words, "Remove")
			if you := one.Username == "admin"; removes == you || regexp.MustCompile(`\byou\b`).MatchString(row.words) != you {
				t.Errorf("GRD-AC28 the row of %q has \"Remove\": %v; it says %q", one.Username, removes, row.words)
			}
			if !strings.Contains(row.words, "Owner") || strings.Contains(row.words, "everything") { // U5
				t.Errorf("U5 the row of %q says %q, want what they are: Owner", one.Username, row.words)
			}
			if one.Username == "admin" {
				continue
			}
			title, text := questionBefore(row, asks)
			if title != "Remove "+one.Username+"?" || text != "They are signed out at once and can't sign in again." {
				t.Errorf("GRD-AC28 before %q is removed it is asked %q, %q", one.Username, title, text)
			}
			if b := buttonsOf(row); len(b) != 1 || b[0] != "Remove "+one.Username {
				t.Errorf("GRD-AC28 the button in the row of %q is called %q, want who it removes", one.Username, b)
			}
		}
	}
}

func TestARemovedUserIsGoneAndSignedOut(t *testing.T) { // GRD-AC28, settings.users, remove
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateUser("omar", "a long password"); err != nil {
		t.Fatal(err)
	}
	omar, err := s.GetUserByUsername("omar")
	if err != nil {
		t.Fatal(err)
	}
	me, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	v, his := admin(t, r), newVisitor(t, r)
	must(t, his.signIn(his.get("/admin/login"), "omar", "a long password"), 302)
	must(t, his.get("/admin/users"), 200)

	if a := must(t, said(t, v, v.post("/admin/users/"+me.ID+"/delete", nil)), 200); !strings.Contains(a.body, "notice-error") {
		t.Error("GRD-AC28 nobody removes themselves, and the page does not say so")
	}
	must(t, v.get("/admin/users"), 200)
	a := must(t, said(t, v, v.post("/admin/users/"+omar.ID+"/delete", nil)), 200)
	if names, _ := usersOn(a); !slices.Equal(names, []string{"admin"}) || strings.Contains(a.body, "notice-error") {
		t.Errorf("GRD-AC28 after it the page lists %q", names)
	}
	if out := his.get("/admin/users"); out.status != 302 || !strings.HasPrefix(out.to, "/admin/login") {
		t.Errorf("GRD-AC28 the removed person is still signed in: %d", out.status)
	}
	for _, id := range []string{omar.ID, "never-was", "%3Cb%3Ex%3C%2Fb%3E"} { // again, by another window
		inTheLook(t, "GRD-AC28 removing "+id, v.post("/admin/users/"+id+"/delete", nil), 404, "Page not found")
	}
}

func TestANewUserThatCantBeAddedSaysAllThatIsWrong(t *testing.T) { // GRD-AC28, settings.newuser, errors
	t.Parallel()
	const good, long = "a long password", "a password that is a good deal longer than the seventy-two characters that count"
	const path = "/admin/users/new"
	r, s := testRouter(t)
	if err := s.CreateUser("omar", good); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	fresh := must(t, v.get(path), 200)
	focusOn(t, "GRD-AC28 a new user", fresh, "username")
	saysWhy(t, "GRD-AC28 a new user", fresh, nil)
	for _, tt := range []struct{ name, password, again, why, whyPassword, whyAgain string }{
		{"omar", good, good, nameTaken, "", ""},
		{"  omar ", good, good, nameTaken, "", ""},
		{"", good, good, noUserName, "", ""},
		{" \u00a0\u3000\t", good, good, noUserName, "", ""},
		{"mina", "short", "short", "", tooShort, ""},
		{"mina", "elevenchars", "elevenchars", "", tooShort, ""},
		{"mina", long, long, "", tooLong, ""},
		{"mina", good, good + "!", "", "", notTheSame},
		{"mina", good, "", "", "", notTheSame},
		{"omar", "short", "short", nameTaken, tooShort, ""},
		{"omar", good, "other", nameTaken, "", notTheSame},
		{"mina", "short", "other", "", tooShort, notTheSame},
		{"", "", "", noUserName, tooShort, ""},
		{"omar", long, "other", nameTaken, tooLong, notTheSame},
	} {
		a := v.post(path, url.Values{"username": {tt.name}, "password": {tt.password}, "confirm_password": {tt.again}})
		where := fmt.Sprintf("GRD-AC28 %q with %q and %q", tt.name, tt.password, tt.again)
		if a.to != "" || a.status != 200 {
			t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
			continue
		}
		wrong, first := map[string]string{}, ""
		for _, one := range [][2]string{{"confirm_password", tt.whyAgain}, {"password", tt.whyPassword}, {"username", tt.why}} {
			if one[1] != "" {
				wrong[one[0]], first = one[1], one[0]
			}
		}
		saysWhy(t, where, a, wrong)
		focusOn(t, where, a, first)
		fields := filled(t, a, path)
		if fields.Get("username") != strings.TrimSpace(tt.name) && strings.TrimSpace(tt.name) != "" && fields.Get("username") != tt.name {
			t.Errorf("%s: the name is %q now", where, fields.Get("username"))
		}
		if fields.Get("password")+fields.Get("confirm_password") != "" {
			t.Errorf("%s: the page has the password in it", where)
		}
		if people, err := s.ListUsers(); err != nil || len(people) != 2 {
			t.Errorf("%s: there are %d people, want the 2 from before (%v)", where, len(people), err)
		}
	}
	// And a name with characters that a page could trip over.
	must(t, v.post(path, url.Values{"username": {`mina "m" <b>`}, "password": {good}, "confirm_password": {good}}), 302)
	if names, _ := usersOn(must(t, v.get("/admin/users"), 200)); !slices.Contains(names, `mina "m" <b>`) {
		t.Errorf("GRD-AC28 the page lists %q", names)
	}
}

func TestANameTakenMeanwhileIsAMistakeAndNoFailure(t *testing.T) { // GRD-AC28: a second request at the same moment
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	other, err := s.DB().Conn(t.Context()) // open before the watching begins
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	const good = "a long password"
	taken := 0
	watchQueries(t, s).eachTime(t, func(n int) answer {
		return v.post("/admin/users/new", url.Values{"username": {fmt.Sprintf("omar%d", n)}, "password": {good}, "confirm_password": {good}})
	}, func(n int) {
		// Refused when the first was quicker, which is right too.
		other.ExecContext(t.Context(), "INSERT INTO users (id, username, password) VALUES (?, ?, 'x')", fmt.Sprintf("other-%d", n), fmt.Sprintf("omar%d", n)) //nolint:errcheck
	}, func(where string, n int, a answer) {
		var theirs int
		if err := s.DB().QueryRow("SELECT count(*) FROM users WHERE id = ?", fmt.Sprintf("other-%d", n)).Scan(&theirs); err != nil {
			t.Fatal(err)
		}
		if theirs == 0 {
			must(t, a, 302)
			return
		}
		taken++
		if a.status != 200 || strings.Count(a.words, nameTaken) != 1 {
			t.Errorf("GRD-AC28 %s: %d %.200q, want that the name is taken", where, a.status, mainOf(a).words)
		}
	})
	if taken == 0 {
		t.Error("the name was never taken in time: this test does not reach what it is about")
	}
}

func TestANewPasswordSignsOutTheOtherDevicesAndNotThisOne(t *testing.T) { // GRD-AC28, GRD-D21, settings.account
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateUser("omar", "a long password"); err != nil {
		t.Fatal(err)
	}
	here, there, his := admin(t, r), admin(t, r), newVisitor(t, r)
	must(t, his.signIn(his.get("/admin/login"), "omar", "a long password"), 302)

	page := must(t, here.get("/admin/account"), 200)
	const says = "A new password signs you out on every other device. This one stays signed in."
	if !strings.Contains(page.words, says) || !strings.Contains(page.words, "Signed in as admin") {
		t.Errorf("GRD-D21 the page does not say %q, and who is signed in: %q", says, mainOf(page).words)
	}
	for _, path := range []string{"/admin/account", "/admin/users"} { // both say it today, and it is not so
		if a := must(t, here.get(path), 200); regexp.MustCompile(`(?i)including this one|this one too|every session on every device|on every device,`).MatchString(a.words) {
			t.Errorf("GRD-D21 %s says that this device is signed out too: %q", path, mainOf(a).words)
		}
	}
	form := filled(t, page, "/admin/account/password")
	form.Set("current_password", "admin")
	form.Set("new_password", "a new long password")
	form.Set("confirm_password", "a new long password")
	a := must(t, said(t, here, must(t, here.post("/admin/account/password", form), 302)), 200)
	if a.path != "/admin/account" || !regexp.MustCompile(`Password (?:updated|changed)\.`).MatchString(a.words) {
		t.Errorf("GRD-AC28 this device is on %s, which says %.200q; want that the password is changed", a.path, mainOf(a).words)
	}
	if out := there.get("/admin"); out.status != 302 || !strings.HasPrefix(out.to, "/admin/login") {
		t.Errorf("GRD-AC28 another device of the same person answers %d, want that it signs in again", out.status)
	}
	must(t, his.get("/admin"), 200) // someone else's
}

func TestAPasswordThatCantBeChangedSaysAllThatIsWrong(t *testing.T) { // GRD-AC28, settings.account, errors
	t.Parallel()
	const good, long, path = "a new long password", "a password that is a good deal longer than the seventy-two characters that count", "/admin/account/password"
	r, s := testRouter(t)
	v := admin(t, r)
	fresh := must(t, v.get("/admin/account"), 200)
	saysWhy(t, "GRD-AC28 the account", fresh, nil)
	for _, tt := range []struct{ current, password, again, why, whyPassword, whyAgain string }{
		{"wrong", good, good, notCurrent, "", ""},
		{"", good, good, notCurrent, "", ""},
		{"admin", "short", "short", "", tooShort, ""},
		{"admin", long, long, "", tooLong, ""},
		{"admin", good, "other", "", "", notTheSame},
		{"wrong", "short", "short", notCurrent, tooShort, ""},
		{"wrong", good, "other", notCurrent, "", notTheSame},
		{"admin", "short", "other", "", tooShort, notTheSame},
		{"", "", "", notCurrent, tooShort, ""},
		{"wrong", "short", "other", notCurrent, tooShort, notTheSame},
	} {
		a := v.post(path, url.Values{"current_password": {tt.current}, "new_password": {tt.password}, "confirm_password": {tt.again}})
		where := fmt.Sprintf("GRD-AC28 %q, then %q and %q", tt.current, tt.password, tt.again)
		if a.to != "" || a.status != 200 {
			t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
			continue
		}
		wrong, first := map[string]string{}, ""
		for _, one := range [][2]string{{"confirm_password", tt.whyAgain}, {"new_password", tt.whyPassword}, {"current_password", tt.why}} {
			if one[1] != "" {
				wrong[one[0]], first = one[1], one[0]
			}
		}
		saysWhy(t, where, a, wrong)
		focusOn(t, where, a, first)
		for name, values := range filled(t, a, path) {
			if values[0] != "" {
				t.Errorf("%s: the page has something in %s", where, name)
			}
		}
	}
	if _, err := s.CheckPassword("admin", "admin"); err != nil {
		t.Errorf("GRD-AC28 the password from before does not sign in any more: %v", err)
	}
	must(t, v.get("/admin/account"), 200) // and this device is still signed in
}

func TestTheNumberOfCharactersOnThePageIsTheOneThatCounts(t *testing.T) { // GRD-AC28
	t.Parallel()
	if access.MinPasswordLength != 12 {
		t.Fatalf("at least %d characters: the sentences here say 12", access.MinPasswordLength)
	}
	r, _ := testRouter(t)
	v := admin(t, r)
	for _, path := range []string{"/admin/users/new", "/admin/account"} {
		if a := must(t, v.get(path), 200); !strings.Contains(a.words, "At least 12 characters.") || strings.Contains(a.words, "bcrypt") {
			t.Errorf("GRD-AC28 %s says %q", path, mainOf(a).words)
		}
	}
}
