package handler

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// steps is a store where something happens right after one of its calls
// succeeds: what another browser, or a command, does between two steps of a
// request. checked is for each time a password was right, in order, and changed
// for when a new one was stored; what has happened is no longer there.
type steps struct {
	*store.Store
	before  func() // right before the first password is checked
	checked []func()
	changed func()
}

func (s *steps) CheckPassword(username, password string) (access.User, error) {
	if s.before != nil {
		next := s.before
		s.before = nil
		next()
	}
	u, err := s.Store.CheckPassword(username, password)
	if err == nil && len(s.checked) > 0 {
		next := s.checked[0]
		s.checked = s.checked[1:]
		next()
	}
	return u, err
}

func (s *steps) ChangePassword(u access.User, newPassword string) (access.User, error) {
	changed, err := s.Store.ChangePassword(u, newPassword)
	if err == nil && s.changed != nil {
		next := s.changed
		s.changed = nil
		next()
	}
	return changed, err
}

// exec runs one statement a test needs, straight on the database.
func exec(t *testing.T, s *store.Store, statement string) {
	t.Helper()
	if _, err := s.DB().Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func countSessions(t *testing.T, s *store.Store) int {
	t.Helper()
	var n int
	if err := s.DB().QueryRow("SELECT COUNT(*) FROM sessions").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAPasswordChangedWhileSigningInIsAWrongOne is F2-R1: it was right when it
// was checked, and by the time the session is asked for it is not the stored
// one. The answer is a wrong password's, and it counts as one.
func TestAPasswordChangedWhileSigningInIsAWrongOne(t *testing.T) {
	t.Parallel()
	const old, second, third = "the first passphrase", "the second passphrase", "the third passphrase"
	change := func(t *testing.T, s *store.Store, id, password string) {
		t.Helper()
		if err := s.UpdatePassword(id, password); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		between func(t *testing.T, s *store.Store, id string)
	}{
		{"changed", func(t *testing.T, s *store.Store, id string) { change(t, s, id, second) }},
		{"changed twice", func(t *testing.T, s *store.Store, id string) {
			change(t, s, id, second)
			change(t, s, id, third)
		}},
		{"the person is deleted", func(t *testing.T, s *store.Store, id string) {
			t.Helper()
			if err := s.DeleteUser(id); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
			between := &steps{}
			s, r := setupAuthWith(t, &now, func(s *store.Store) AuthStore {
				between.Store = s
				return between
			})
			if err := s.CreateUser("ada", old); err != nil {
				t.Fatal(err)
			}
			ada, err := s.GetUserByUsername("ada")
			if err != nil {
				t.Fatal(err)
			}
			for range 4 {
				trySignIn(t, r, "ada", "wrong")
			}
			between.checked = []func(){func() { tc.between(t, s, ada.ID) }}

			w := sendSignIn(t, r, url.Values{"username": {"ada"}, "password": {old}, "next": {"/admin/tokens"}})

			if len(between.checked) != 0 {
				t.Fatal("the password was not checked, so nothing happened after it")
			}
			const refused = "/admin/login?error=1&next=%2Fadmin%2Ftokens"
			if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != refused || signedIn(w) {
				t.Errorf("the answer is %d to %q, signed in %v; want 302 to %q and nobody", w.Code, got, signedIn(w), refused)
			}
			if n := countSessions(t, s); n != 0 {
				t.Errorf("%d sessions are stored, want none", n)
			}
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after four wrong tries and this one the answer is %d, want 429: it counts as the fifth", w.Code)
			}
		})
	}
}

// troubles are the two places where the database can fail a sign-in, with how
// it comes back. The reason is the database's own.
var troubles = []struct{ name, breaks, mends, reason string }{
	{"the password cannot be checked", "ALTER TABLE users RENAME TO away", "ALTER TABLE away RENAME TO users", "no such table"},
	{"the session cannot be stored", "CREATE TRIGGER refuse BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'no room'); END",
		"DROP TRIGGER refuse", "no room"},
}

const somethingWentWrong = "Something went wrong. Try again."

// typedIn is what a page has in one of its fields, and whether it has the field.
func typedIn(page, name string) (string, bool) {
	m := regexp.MustCompile(`<input\b[^>]*\bname="` + name + `"[^>]*\bvalue="([^"]*)"`).FindStringSubmatch(page)
	if m == nil {
		return "", false
	}
	return html.UnescapeString(m[1]), true
}

// TestASignInTheDatabaseFailsSaysSo is F2-R2: the page says that something went
// wrong and keeps what was typed but the password, the reason is logged with
// neither, and pressing the button again once the database is back signs in.
func TestASignInTheDatabaseFailsSaysSo(t *testing.T) {
	// Not parallel: it swaps the global log output.
	const username, password = `zzgrete" onfocus="x"><b>`, "zztyped passphrase"
	const request = "/oauth/authorize?client_id=c&state=a%26b"
	for _, tc := range troubles {
		for _, on := range []struct{ name, next, kept string }{
			{"on the way to an app's request", request, request}, {"on the way to nowhere", "", ""}, {"on the way to another website", "//evil.example/", ""},
		} {
			t.Run("F2-R2 "+tc.name+", "+on.name, func(t *testing.T) {
				s, r := setupAuth(t)
				if err := s.CreateUser(username, password); err != nil {
					t.Fatal(err)
				}
				exec(t, s, tc.breaks)
				logged := ownprocess.LogOf(t)

				w := sendSignIn(t, r, url.Values{"username": {username}, "password": {password}, "next": {on.next}})

				body := w.Body.String()
				if got := w.Header().Get("Content-Type"); w.Code != http.StatusInternalServerError || !strings.HasPrefix(got, "text/html") || signedIn(w) {
					t.Errorf("the answer is %d, %q, signed in %v; want 500, a page and nobody", w.Code, got, signedIn(w))
				}
				page := shownText(body)
				above, _, _ := strings.Cut(page, "Username")
				if !strings.Contains(above, somethingWentWrong) {
					t.Errorf("the page does not say %q above the fields: %.300q", somethingWentWrong, page)
				}
				for _, never := range []string{"Invalid username or password.", "Too many failed attempts", tc.reason} {
					if strings.Contains(page, never) {
						t.Errorf("the page says %q", never)
					}
				}
				if got, _ := typedIn(body, "username"); got != username {
					t.Errorf("the name in the field is %q, want %q as it was typed", got, username)
				}
				if got, _ := typedIn(body, "next"); got != on.kept {
					t.Errorf("the page carries %q along, want %q", got, on.kept)
				}
				for _, where := range []struct{ name, text string }{{"the page", body}, {"the address", w.Header().Get("Location")}, {"the log", logged.String()}} {
					if strings.Contains(where.text, password) || strings.Contains(where.text, url.QueryEscape(password)) {
						t.Errorf("the password is in %s", where.name)
					}
				}
				if strings.Contains(logged.String(), "zzgrete") {
					t.Errorf("the name is in the log:\n%s", logged.String())
				}
				if !strings.Contains(logged.String(), tc.reason) {
					t.Errorf("the reason %q is not logged:\n%s", tc.reason, logged.String())
				}

				exec(t, s, tc.mends)
				if n := countSessions(t, s); n != 0 {
					t.Errorf("%d sessions are stored, want none", n)
				}
				again := url.Values{"password": {password}}
				for _, field := range []string{"username", "next"} {
					if typed, there := typedIn(body, field); there {
						again.Set(field, typed)
					}
				}
				to := on.kept
				if to == "" {
					to = "/admin/forms"
				}
				if w := sendSignIn(t, r, again); w.Header().Get("Location") != to || !signedIn(w) {
					t.Errorf("the button pressed again: %d to %q, signed in %v; want signed in and on to %q", w.Code, w.Header().Get("Location"), signedIn(w), to)
				}
			})
		}
	}
}

// TestATroubleWithTheDatabaseIsNoWrongTry is F2-R2: it neither counts toward the
// 15 minutes nor lets anybody out of them.
func TestATroubleWithTheDatabaseIsNoWrongTry(t *testing.T) {
	t.Parallel()
	for _, tc := range troubles {
		t.Run("F2-R2 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			for range 4 {
				trySignIn(t, r, "admin", "wrong")
			}
			exec(t, s, tc.breaks)
			for n := range 6 {
				if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusInternalServerError {
					t.Fatalf("try %d while the database fails: %d, want 500", n+1, w.Code)
				}
			}
			exec(t, s, tc.mends)
			if w := trySignIn(t, r, "admin", "admin"); !signedIn(w) {
				t.Fatalf("the right password after four wrong tries and the trouble: %d, want signed in", w.Code)
			}

			for range 5 {
				trySignIn(t, r, "admin", "wrong")
			}
			exec(t, s, tc.breaks)
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after five wrong tries, while the database fails: %d, want 429", w.Code)
			}
			exec(t, s, tc.mends)
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after five wrong tries, when the database is back: %d, want 429", w.Code)
			}
		})
	}

	for _, tc := range troubles {
		t.Run("F2-R2 wrong tries still count after it: "+tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			for range 4 {
				trySignIn(t, r, "admin", "wrong")
			}
			exec(t, s, tc.breaks)
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusInternalServerError {
				t.Errorf("while the database fails: %d, want 500", w.Code)
			}
			exec(t, s, tc.mends)
			trySignIn(t, r, "admin", "wrong")
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after the fifth wrong try: %d, want 429", w.Code)
			}
		})
	}
}

// TestASignInThatWasSentSaysOnlyWhatItFound is F2-R3: what the address says is
// for the page a redirect leads to. The answer to the form is about the form.
func TestASignInThatWasSentSaysOnlyWhatItFound(t *testing.T) {
	t.Parallel()
	const address = "/admin/login?error=1&logout=incomplete&password=changed"
	const locked = "Too many failed attempts. Try again in 15 minutes."
	messages := []string{locked, somethingWentWrong, "Invalid username or password.",
		"The session could not be ended on the server.", "Your password was changed."}
	form := url.Values{"username": {"admin"}, "password": {"admin"}, "next": {"/admin/tokens"}}
	only := func(t *testing.T, w *httptest.ResponseRecorder, status int, says string) {
		t.Helper()
		if w.Code != status {
			t.Errorf("the answer is %d, want %d", w.Code, status)
		}
		page := shownText(w.Body.String())
		for _, message := range messages {
			if got := strings.Contains(page, message); got != (message == says) {
				t.Errorf("the page says %q: %v", message, got)
			}
		}
		if next, _ := typedIn(w.Body.String(), "next"); next != "/admin/tokens" {
			t.Errorf("the page carries %q along, want /admin/tokens", next)
		}
	}
	for _, tc := range troubles {
		t.Run("F2-R3 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			exec(t, s, tc.breaks)
			only(t, sendSignInTo(t, r, address, form), http.StatusInternalServerError, somethingWentWrong)
		})
	}
	t.Run("F2-R3 too many wrong tries", func(t *testing.T) {
		t.Parallel()
		_, r := setupAuth(t)
		for range 5 {
			trySignIn(t, r, "admin", "wrong")
		}
		only(t, sendSignInTo(t, r, address, form), http.StatusTooManyRequests, locked)
	})
	t.Run("F2-R3 a wrong password", func(t *testing.T) {
		t.Parallel()
		_, r := setupAuth(t)
		w := sendSignInTo(t, r, address, url.Values{"username": {"admin"}, "password": {"wrong"}})
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != "/admin/login?error=1" {
			t.Errorf("the answer is %d to %q, want 302 to /admin/login?error=1", w.Code, got)
		}
	})
}

// TestADatabaseThatFailsTellsNobodyWhoHasAnAccount is F2-R2, for a stranger who
// tries names while the passwords cannot be read.
func TestADatabaseThatFailsTellsNobodyWhoHasAnAccount(t *testing.T) {
	t.Parallel()
	s, r := setupAuth(t)
	exec(t, s, troubles[0].breaks)
	pages := map[string]string{}
	for _, username := range []string{"admin", "zznobody"} {
		w := trySignIn(t, r, username, "wrong")
		if w.Code != http.StatusInternalServerError || !strings.Contains(shownText(w.Body.String()), somethingWentWrong) {
			t.Errorf("F2-R2 %s: the answer is %d without %q", username, w.Code, somethingWentWrong)
		}
		pages[username] = strings.ReplaceAll(w.Body.String(), `value="`+username+`"`, `value=""`)
	}
	if pages["admin"] != pages["zznobody"] {
		t.Error("F2-R2 the page for a name that has an account is not the one for a name that has none")
	}
}
