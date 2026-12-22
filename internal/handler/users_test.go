package handler

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

func setupUsers(t *testing.T) (*store.Store, *chi.Mux) {
	t.Helper()
	return setupUsersWith(t, func(s *store.Store) UsersStore { return s })
}

// setupUsersWith is setupUsers with what the pages see of the store.
func setupUsersWith(t *testing.T, seen func(*store.Store) UsersStore) (*store.Store, *chi.Mux) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}

	// Inline test templates
	funcMap := TemplateFuncs()

	templates := make(map[string]*template.Template)

	// users.html
	baseTmpl := template.Must(template.New("base").Funcs(funcMap).Parse(`{{define "base"}}{{template "content" .}}{{end}}`))
	usersTmpl, _ := baseTmpl.Clone()
	template.Must(usersTmpl.New("content").Parse(
		`{{range .Users}}<span class="user">{{.Username}}</span>{{if .IsYou}}<span class="you">(you)</span>{{end}}{{end}}` +
			`{{if .Error}}<p class="error">{{.Error}}</p>{{end}}`))
	templates["users.html"] = usersTmpl

	// users_new.html
	newTmpl, _ := baseTmpl.Clone()
	template.Must(newTmpl.New("content").Parse(
		`{{if .Error}}<p class="error">{{.Error}}</p>{{end}}<form>new user</form>`))
	templates["users_new.html"] = newTmpl

	// account.html
	acctTmpl, _ := baseTmpl.Clone()
	template.Must(acctTmpl.New("content").Parse(
		`{{if .Error}}<p class="error">{{.Error}}</p>{{end}}` +
			`<span class="username">{{.CurrentUser.Username}}</span>` +
			`{{if .CurrentUser.IsDefaultPassword}}<span class="default-pw">default</span>{{end}}`))
	templates["account.html"] = acctTmpl

	// For warning banner tests, we need a template that renders the base with the banner
	// The real base.html checks .CurrentUser.IsDefaultPassword
	// For tests, create a special dashboard-like template that shows the banner
	dashTmpl, _ := baseTmpl.Clone()
	template.Must(dashTmpl.New("content").Parse(
		`{{if .CurrentUser.IsDefaultPassword}}<div class="warn-banner">Default password</div>{{end}}<p>dashboard</p>`))
	templates["dashboard.html"] = dashTmpl

	uh := &UsersHandler{
		Store: seen(s),
		Base: Base{
			Nav:       s,
			SecretKey: "test-secret-key-32-chars-long!!",
			BaseURL:   "https://example.com",
			Templates: templates,
		},
	}

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(s))
		r.Get("/admin/users", uh.ListUsers)
		r.Get("/admin/users/new", uh.NewUserPage)
		r.Post("/admin/users/new", uh.CreateUser)
		r.Post("/admin/users/{id}/delete", uh.DeleteUser)
		r.Get("/admin/account", uh.AccountPage)
		r.Post("/admin/account/password", uh.UpdatePassword)
	})

	return s, r
}

func doUserRequest(t *testing.T, s *store.Store, r *chi.Mux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	cookie := auth.CreateSessionCookie(token, "https://example.com")
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestListUsersReturns200(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	w := doUserRequest(t, s, r, "GET", "/admin/users", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "admin") {
		t.Error("admin not listed")
	}
}

func TestListUsersCurrentUserTag(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	w := doUserRequest(t, s, r, "GET", "/admin/users", "")
	if !strings.Contains(w.Body.String(), "(you)") {
		t.Error("(you) tag not shown")
	}
}

func TestNewUserPage(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	w := doUserRequest(t, s, r, "GET", "/admin/users/new", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestCreateUserValid(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	form := url.Values{"username": {"alice"}, "password": {"longenoughsecret"}, "confirm_password": {"longenoughsecret"}}
	w := doUserRequest(t, s, r, "POST", "/admin/users/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	users, _ := s.ListUsers()
	if len(users) != 2 {
		t.Errorf("users = %d, want 2", len(users))
	}
}

func TestCreateUserDuplicate(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Long enough to reach the duplicate check. With a 4-character password the
	// length guard fired first, so this test asserted "an error appeared" while
	// never exercising the duplicate path it is named for.
	pw := strings.Repeat("a", store.MinPasswordLength)
	form := url.Values{"username": {"admin"}, "password": {pw}, "confirm_password": {pw}}
	w := doUserRequest(t, s, r, "POST", "/admin/users/new", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render)", w.Code)
	}
	// The specific sentence, not merely "an error". The stub template renders
	// class="error" for every failure, so matching that proved only that
	// something went wrong — a mismatched-password error would have satisfied it
	// just as well as the duplicate this test is named for.
	if body := w.Body.String(); !strings.Contains(body, "Username already exists") {
		t.Errorf("page did not report a duplicate username; got:\n%s", body)
	}
}

func TestCreateUserMismatchedPasswords(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Both long enough to clear the length guard. With 5-character values this
	// passed only because the mismatch check happens to sit above the length
	// check; reorder them and it would have gone green while testing the wrong
	// branch — the defect that made two other tests here hollow.
	pw := strings.Repeat("a", store.MinPasswordLength)
	form := url.Values{"username": {"alice"}, "password": {pw + "1"}, "confirm_password": {pw + "2"}}
	w := doUserRequest(t, s, r, "POST", "/admin/users/new", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, "Passwords do not match") {
		t.Errorf("page did not report mismatched passwords; got:\n%s", body)
	}
}

func TestCreateUserEmptyUsername(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Valid length, so the empty-username branch is what is being exercised.
	pw := strings.Repeat("a", store.MinPasswordLength)
	form := url.Values{"username": {""}, "password": {pw}, "confirm_password": {pw}}
	w := doUserRequest(t, s, r, "POST", "/admin/users/new", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestDeleteUser(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	_ = s.CreateUser("alice", "longenoughpassphrase")
	alice, _ := s.GetUserByUsername("alice")
	w := doUserRequest(t, s, r, "POST", "/admin/users/"+alice.ID+"/delete", "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	_, err := s.GetUserByUsername("alice")
	if err == nil {
		t.Error("alice still exists")
	}
}

func TestDeleteUserSelf(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	admin, _ := s.GetUserByUsername("admin")
	w := doUserRequest(t, s, r, "POST", "/admin/users/"+admin.ID+"/delete", "")
	// Should redirect with error, user still exists
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	_, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Error("admin was deleted (should not be)")
	}
}

func TestDeleteUserLast(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Only admin exists — cannot delete
	admin, _ := s.GetUserByUsername("admin")
	// Create a second user, login as them, then try to delete admin (the last-user check is in store)
	// Actually: admin IS the only user, trying to delete admin hits both self-check and last-user check
	// Let's create alice, then delete admin (not self, but last-user check still applies to store)
	_ = s.CreateUser("alice", "longenoughpassphrase")
	// Delete alice first
	alice, _ := s.GetUserByUsername("alice")
	doUserRequest(t, s, r, "POST", "/admin/users/"+alice.ID+"/delete", "")
	// Now try to delete admin (only user left) — self-check catches it first
	// This test is tricky. Let's just verify the store-level guard works
	err := s.DeleteUser(admin.ID)
	if err == nil {
		t.Error("should not be able to delete last user")
	}
}

func TestDeleteUserNotFound(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	w := doUserRequest(t, s, r, "POST", "/admin/users/nonexistent/delete", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestAccountPage(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	w := doUserRequest(t, s, r, "GET", "/admin/account", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "admin") {
		t.Error("username not shown")
	}
}

func TestUpdatePasswordValid(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}
	w := doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	// Verify new password works
	_, err := s.CheckPassword("admin", "newpassphrase")
	if err != nil {
		t.Errorf("new password doesn't work: %v", err)
	}
}

func TestUpdatePasswordWrongCurrent(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	form := url.Values{"current_password": {"wrong"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}
	w := doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Current password is incorrect.") {
		t.Error("the page does not say what is wrong")
	}
}

func TestUpdatePasswordMismatch(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Long enough that the length guard is not what rejects these.
	pw := strings.Repeat("a", store.MinPasswordLength)
	form := url.Values{"current_password": {"admin"}, "new_password": {pw + "1"}, "confirm_password": {pw + "2"}}
	w := doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, "do not match") {
		t.Errorf("page did not report mismatched passwords; got:\n%s", body)
	}
}

func TestUpdatePasswordClearsDefault(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Admin has IsDefaultPassword=true initially
	admin, _ := s.GetUserByUsername("admin")
	has, _ := s.HasDefaultPassword(admin.ID)
	if !has {
		t.Fatal("admin should have default password initially")
	}
	form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}
	doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())
	has, _ = s.HasDefaultPassword(admin.ID)
	if has {
		t.Error("IsDefaultPassword still true after update")
	}
}

func TestUpdatePasswordInvalidatesSessions(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	admin, _ := s.GetUserByUsername("admin")
	// Create a session (simulating another device)
	otherToken, _ := s.CreateSession(admin, 30*24*time.Hour)
	// Change password
	form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}
	doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())
	// Other session should be invalid
	_, err := s.GetSession(otherToken)
	if err == nil {
		t.Error("other session still valid after password change")
	}
}

// TestTheBrowserThatChangedThePasswordStaysSignedIn is F1-R2: with a new
// session, since the one it asked with ends like the others.
func TestTheBrowserThatChangedThePasswordStaysSignedIn(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	admin, _ := s.GetUserByUsername("admin")
	asked := loginCookie(t, s)
	form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}

	w := doAdminRequestAs(t, asked, r, "POST", "/admin/account/password", form.Encode())

	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != "/admin/account" {
		t.Fatalf("answer = %d to %q, want 302 to /admin/account", w.Code, got)
	}
	next := httptest.NewRequest("GET", "/admin/account", nil)
	for _, c := range w.Result().Cookies() {
		next.AddCookie(c)
	}
	token, ok := auth.GetSessionToken(next)
	if !ok {
		t.Fatal("F1-R2 the browser was given no new session")
	}
	if got, err := s.GetSession(token); err != nil || got != admin.ID {
		t.Errorf("F1-R2 the new session: %q, %v, want it signed in as %q", got, err, admin.ID)
	}
	if _, err := s.GetSession(asked.Value); err == nil {
		t.Error("F1-R2 the session the browser asked with is still signed in")
	}
}

// notChanged is what the password page says when the database failed and the old
// password is still the one.
const notChanged = "Something went wrong and your password was not changed."

// TestAPasswordPageThatCannotStoreThePasswordKeepsTheOldOne is F1-R2 and F2-R2:
// a change that could not be stored is an error on the page, and nothing
// changed. One that was stored is never shown as an error: see
// TestAChangedPasswordWithNoNewSessionLeadsToSigningIn.
func TestAPasswordPageThatCannotStoreThePasswordKeepsTheOldOne(t *testing.T) {
	// Not parallel: it swaps the global log output.
	for name, refuse := range map[string]string{
		"the password is refused":        "CREATE TRIGGER refuse BEFORE UPDATE ON users BEGIN SELECT RAISE(ABORT, 'no room'); END",
		"ending the sessions is refused": "CREATE TRIGGER refuse BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'no room'); END",
	} {
		t.Run("F2-R2 "+name, func(t *testing.T) {
			s, r := setupUsers(t)
			asked := loginCookie(t, s)
			exec(t, s, refuse)
			var logged bytes.Buffer
			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}

			w := doAdminRequestAs(t, asked, r, "POST", "/admin/account/password", form.Encode())

			if w.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", w.Code)
			}
			// The name is on the account page, and on no bare error.
			if page := w.Body.String(); !strings.Contains(page, notChanged) || !strings.Contains(page, `<span class="username">admin</span>`) {
				t.Errorf("F2-R2 the answer is %q, want the account page with %q", page, notChanged)
			}
			if !strings.Contains(logged.String(), "no room") || strings.Contains(logged.String(), "newpassphrase") {
				t.Errorf("F2-R2 the log has not the reason alone:\n%s", logged.String())
			}
			if _, err := s.CheckPassword("admin", "admin"); err != nil {
				t.Errorf("F1-R2 the old password no longer works: %v", err)
			}
			if _, err := s.CheckPassword("admin", "newpassphrase"); err == nil {
				t.Error("F1-R2 the new password works, and the page said it failed")
			}
			if _, err := s.GetSession(asked.Value); err != nil || signedIn(w) {
				t.Errorf("F1-R2 the browser is no longer signed in as it was: %v", err)
			}
		})
	}
}

// TestAPasswordChangedMeanwhileIsNotTheCurrentOne is F2-R1: the current password
// was right when it was checked, and by the time the new one is to be stored it
// is not the stored one. The page says what it says for a wrong one, and what
// the other change left stands, with the session opened since.
func TestAPasswordChangedMeanwhileIsNotTheCurrentOne(t *testing.T) {
	t.Parallel()
	const mine, second, third = "newpassphrase", "the second passphrase", "the third passphrase"
	change := func(t *testing.T, s *store.Store, id, password string) {
		t.Helper()
		if err := s.UpdatePassword(id, password); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		happen func(t *testing.T, s *store.Store, id string)
		works  string
	}{
		{"changed", func(t *testing.T, s *store.Store, id string) { change(t, s, id, second) }, second},
		{"changed twice", func(t *testing.T, s *store.Store, id string) {
			change(t, s, id, second)
			change(t, s, id, third)
		}, third},
		{"the person is deleted", func(t *testing.T, s *store.Store, id string) {
			t.Helper()
			if err := s.DeleteUser(id); err != nil {
				t.Fatal(err)
			}
		}, ""},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			between := &steps{}
			s, r := setupUsersWith(t, func(s *store.Store) UsersStore {
				between.Store = s
				return between
			})
			if err := s.CreateUser("ada", "somebody else's one"); err != nil { // The last person can't be deleted.
				t.Fatal(err)
			}
			asked := loginCookie(t, s)
			admin, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			since, open := "", 0
			between.checked = []func(){func() {
				tc.happen(t, s, admin.ID)
				if tc.works == "" {
					return
				}
				u, err := s.CheckPassword("admin", tc.works)
				if err != nil {
					t.Fatal(err)
				}
				if since, err = s.CreateSession(u, time.Hour); err != nil {
					t.Fatal(err)
				}
				open = 1
			}}
			form := url.Values{"current_password": {"admin"}, "new_password": {mine}, "confirm_password": {mine}}

			w := doAdminRequestAs(t, asked, r, "POST", "/admin/account/password", form.Encode())

			if len(between.checked) != 0 {
				t.Fatal("the password was not checked, so nothing happened after it")
			}
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Current password is incorrect.") {
				t.Errorf("the answer is %d to %q: %q, want the page with \"Current password is incorrect.\"", w.Code, w.Header().Get("Location"), w.Body.String())
			}
			if _, message := flashOf(t, w); message != "" || signedIn(w) {
				t.Errorf("the browser is given a session: %v, and a notice: %q", signedIn(w), message)
			}
			if _, err := s.CheckPassword("admin", mine); !errors.Is(err, store.ErrWrongPassword) {
				t.Errorf("the refused password signs in: %v", err)
			}
			if n := countSessions(t, s); n != open {
				t.Errorf("%d sessions are stored, want %d", n, open)
			}
			if tc.works == "" {
				return
			}
			if _, err := s.CheckPassword("admin", tc.works); err != nil {
				t.Errorf("the password of the other change does not sign in: %v", err)
			}
			if _, err := s.GetSession(since); err != nil {
				t.Errorf("the session opened with it was ended: %v", err)
			}
		})
	}
}

// TestThePasswordPageIsForThePersonWhoIsSignedIn is F2-R1: the person was
// removed, and somebody else has the name, and by chance the password. The page
// is not theirs to change it from.
func TestThePasswordPageIsForThePersonWhoIsSignedIn(t *testing.T) {
	t.Parallel()
	const same, mine = "the same passphrase", "newpassphrase"
	between := &steps{}
	s, r := setupUsersWith(t, func(s *store.Store) UsersStore {
		between.Store = s
		return between
	})
	for _, name := range []string{"ada", "somebody"} { // The last person can't be deleted.
		if err := s.CreateUser(name, same); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func() (store.User, string) {
		t.Helper()
		u, err := s.CheckPassword("ada", same)
		if err != nil {
			t.Fatal(err)
		}
		token, err := s.CreateSession(u, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return u, token
	}
	first, asked := signIn()
	var second store.User
	var theirs string
	between.before = func() {
		if err := s.DeleteUser(first.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateUser("ada", same); err != nil {
			t.Fatal(err)
		}
		second, theirs = signIn()
	}
	form := url.Values{"current_password": {same}, "new_password": {mine}, "confirm_password": {mine}}

	w := doAdminRequestAs(t, auth.CreateSessionCookie(asked, "https://example.com"), r, "POST", "/admin/account/password", form.Encode())

	if between.before != nil {
		t.Fatal("no password was checked, so nobody was removed")
	}
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Current password is incorrect.") {
		t.Errorf("F2-R1 the answer is %d to %q: %q, want the page with \"Current password is incorrect.\"", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if _, message := flashOf(t, w); message != "" || signedIn(w) {
		t.Errorf("F2-R1 the browser is given a session: %v, and a notice: %q", signedIn(w), message)
	}
	if u, err := s.CheckPassword("ada", same); err != nil || u.ID != second.ID {
		t.Errorf("F2-R1 the other person's password no longer signs them in: %v", err)
	}
	if got, err := s.GetSession(theirs); err != nil || got != second.ID || countSessions(t, s) != 1 {
		t.Errorf("F2-R1 the other person's session: %q, %v, of %d; want it alone, and signed in", got, err, countSessions(t, s))
	}
}

// TestAPasswordThatIsTooLongIsSaidOnThePage is F2-R4, for a new person and for
// one's own password: a mistake of the person, told before the current password
// is looked at, as one that is too short.
func TestAPasswordThatIsTooLongIsSaidOnThePage(t *testing.T) {
	t.Parallel()
	const says = "Password is too long. Use at most 72 characters; accented letters and emoji count as more than one."
	for _, tc := range []struct {
		name, password string
		stored         bool
	}{
		{"72 letters", strings.Repeat("a", 72), true},
		{"73 letters", strings.Repeat("a", 73), false},
		{"40 letters of two bytes", strings.Repeat("\u00e9", 40), false},
	} {
		for _, page := range []struct {
			name, path, username, stored string
			form                         url.Values
		}{
			{"a new person", "/admin/users/new", "ada", "/admin/users",
				url.Values{"username": {"ada"}, "password": {tc.password}, "confirm_password": {tc.password}}},
			{"one's own", "/admin/account/password", "admin", "/admin/account",
				url.Values{"current_password": {"admin"}, "new_password": {tc.password}, "confirm_password": {tc.password}}},
			{"one's own, with a wrong one", "/admin/account/password", "admin", "",
				url.Values{"current_password": {"wrong"}, "new_password": {tc.password}, "confirm_password": {tc.password}}},
		} {
			if tc.stored && page.stored == "" {
				continue // Nothing about the length: TestUpdatePasswordWrongCurrent.
			}
			t.Run("F2-R4 "+tc.name+", "+page.name, func(t *testing.T) {
				t.Parallel()
				s, r := setupUsers(t)
				w := doUserRequest(t, s, r, "POST", page.path, page.form.Encode())
				_, err := s.CheckPassword(page.username, tc.password)
				if tc.stored {
					if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != page.stored || err != nil {
						t.Errorf("the answer is %d to %q, and the password: %v; want 302 to %q, and that it signs in", w.Code, got, err, page.stored)
					}
					return
				}
				if w.Code != http.StatusOK || !strings.Contains(html.UnescapeString(w.Body.String()), says) {
					t.Errorf("the answer is %d: %q, want the page with %q", w.Code, w.Body.String(), says)
				}
				if users, err := s.ListUsers(); err != nil || len(users) != 1 {
					t.Errorf("%d people are stored, %v, want the one from before", len(users), err)
				}
				if _, err := s.CheckPassword("admin", "admin"); err != nil {
					t.Errorf("the old password no longer works: %v", err)
				}
			})
		}
	}
}

// TestAChangedPasswordWithNoNewSessionLeadsToSigningIn is F1-R2 and F2-R3: the
// password is stored and only this browser's new session is not, so the sign-in
// page is asked to say that it changed. Nothing is left to be said again after
// signing in. F2-R1: a password that somebody changed once more is not the one
// this browser knows, so there is no new session for it either.
func TestAChangedPasswordWithNoNewSessionLeadsToSigningIn(t *testing.T) {
	t.Parallel()
	const mine, theirs = "newpassphrase", "their new passphrase"
	again := func(t *testing.T, s *store.Store) {
		t.Helper()
		admin, err := s.GetUserByUsername("admin")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.UpdatePassword(admin.ID, theirs); err != nil {
			t.Fatal(err)
		}
	}
	const away, back = "ALTER TABLE users RENAME TO away", "ALTER TABLE away RENAME TO users"
	for _, tc := range []struct {
		name    string
		happens func(t *testing.T, s *store.Store, between *steps)
		mends   string
		works   string
	}{
		{name: "F1-R2 the session is refused", works: mine, happens: func(t *testing.T, s *store.Store, _ *steps) {
			exec(t, s, "CREATE TRIGGER refuse BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'refused'); END")
		}},
		{name: "F2-R3 the database fails once the password is stored", works: mine, mends: back,
			happens: func(t *testing.T, s *store.Store, between *steps) {
				between.changed = func() { exec(t, s, away) }
			}},
		{name: "F2-R1 changed once more right after", works: theirs, happens: func(t *testing.T, s *store.Store, between *steps) {
			between.changed = func() { again(t, s) }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			between := &steps{}
			s, r := setupUsersWith(t, func(s *store.Store) UsersStore {
				between.Store = s
				return between
			})
			asked := loginCookie(t, s)
			tc.happens(t, s, between)
			form := url.Values{"current_password": {"admin"}, "new_password": {mine}, "confirm_password": {mine}}

			w := doAdminRequestAs(t, asked, r, "POST", "/admin/account/password", form.Encode())

			if between.changed != nil {
				t.Fatal("no password was stored for the one that was checked, so nothing happened after it")
			}
			if tc.mends != "" {
				exec(t, s, tc.mends)
			}
			if to := w.Header().Get("Location"); w.Code != http.StatusFound || to != "/admin/login?password=changed" {
				t.Errorf("answer = %d to %q, want 302 to /admin/login?password=changed", w.Code, to)
			}
			if signedIn(w) {
				t.Error("the browser is given a session")
			}
			if _, message := flashOf(t, w); message != "" {
				t.Errorf("%q is left to be shown after signing in", message)
			}
			if _, err := s.CheckPassword("admin", tc.works); err != nil {
				t.Errorf("the password stored last does not work: %v", err)
			}
			if n := countSessions(t, s); n != 0 {
				t.Errorf("%d sessions are stored, want none: the one the browser asked with ends too", n)
			}
		})
	}
}

// passwordsUnread is a store whose database cannot be read when a password is
// checked, and works for everything else.
type passwordsUnread struct {
	*store.Store
	closed *store.Store
}

func (p passwordsUnread) CheckPassword(username, password string) (store.User, error) {
	return p.closed.CheckPassword(username, password)
}

// TestAPasswordPageThatCannotCheckThePasswordSaysSo is F1-R2: the person did
// not type anything wrong.
func TestAPasswordPageThatCannotCheckThePasswordSaysSo(t *testing.T) {
	// Not parallel: it swaps the global log output.
	closed, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	s, r := setupUsersWith(t, func(s *store.Store) UsersStore { return passwordsUnread{s, closed} })
	asked := loginCookie(t, s)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}

	w := doAdminRequestAs(t, asked, r, "POST", "/admin/account/password", form.Encode())

	if w.Code != http.StatusInternalServerError {
		t.Errorf("F2-R2 status = %d, want 500", w.Code)
	}
	if page := w.Body.String(); !strings.Contains(page, notChanged) || strings.Contains(page, "incorrect") {
		t.Errorf("F1-R2 the page says %q, want that something went wrong and nothing about the password typed", page)
	}
	if !strings.Contains(logged.String(), "database is closed") {
		t.Errorf("F1-R2 the reason is not logged:\n%s", logged.String())
	}
	if _, err := s.CheckPassword("admin", "admin"); err != nil {
		t.Errorf("F1-R2 the old password no longer works: %v", err)
	}
	if _, err := s.GetSession(asked.Value); err != nil {
		t.Errorf("F1-R2 the browser is no longer signed in: %v", err)
	}
}

func TestWarnBannerVisibleWhenDefault(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Admin has default password — banner should show
	w := doUserRequest(t, s, r, "GET", "/admin/account", "")
	if !strings.Contains(w.Body.String(), "default") {
		t.Error("warning banner not visible with default password")
	}
}

func TestWarnBannerAbsentAfterUpdate(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	// Change password first
	form := url.Values{"current_password": {"admin"}, "new_password": {"newpassphrase"}, "confirm_password": {"newpassphrase"}}
	doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())
	// Now re-login with new password and check account page
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	cookie := auth.CreateSessionCookie(token, "https://example.com")
	req := httptest.NewRequest("GET", "/admin/account", nil)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	body := w.Body.String()
	if strings.Contains(body, "default-pw") {
		t.Error("warning banner still visible after password change")
	}
}

// TestCreateUserRejectsShortPassword and TestUpdatePasswordRejectsShortPassword
// cover the two handler-side length checks, which had no test at all.
//
// The store enforces the minimum regardless, so it is tempting to read these
// checks as belt-and-braces. They are not. If the handler check goes, the store
// returns ErrPasswordTooShort, which is not a UNIQUE-constraint error, so
// CreateUser's error branch falls through to http.Error(500) — a short password
// becomes "internal error" instead of a sentence telling the operator what to
// do. The account path has the same shape. What these pin is the message, which
// is the only reason the duplicated check exists.
func TestCreateUserRejectsShortPassword(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	short := strings.Repeat("a", store.MinPasswordLength-1)
	form := url.Values{"username": {"alice"}, "password": {short}, "confirm_password": {short}}
	w := doUserRequest(t, s, r, "POST", "/admin/users/new", form.Encode())

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render with the reason, not a 500)", w.Code)
	}
	want := fmt.Sprintf("at least %d characters", store.MinPasswordLength)
	if body := w.Body.String(); !strings.Contains(body, want) {
		t.Errorf("page did not state the minimum; want %q, got:\n%s", want, body)
	}
	if users, _ := s.ListUsers(); len(users) != 1 {
		t.Errorf("users = %d, want 1 — the account must not have been created", len(users))
	}
}

func TestUpdatePasswordRejectsShortPassword(t *testing.T) {
	t.Parallel()
	s, r := setupUsers(t)
	short := strings.Repeat("a", store.MinPasswordLength-1)
	form := url.Values{"current_password": {"admin"}, "new_password": {short}, "confirm_password": {short}}
	w := doUserRequest(t, s, r, "POST", "/admin/account/password", form.Encode())

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render with the reason, not a 500)", w.Code)
	}
	want := fmt.Sprintf("at least %d characters", store.MinPasswordLength)
	if body := w.Body.String(); !strings.Contains(body, want) {
		t.Errorf("page did not state the minimum; want %q, got:\n%s", want, body)
	}
	// The old password must still work: a rejected change that quietly took
	// effect would be worse than the 500 this guards against.
	if _, err := s.CheckPassword("admin", "admin"); err != nil {
		t.Errorf("original password stopped working after a rejected change: %v", err)
	}
}
