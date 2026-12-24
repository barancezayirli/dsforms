package access

import (
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestCreateUserBcryptsPassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	// One name for the password, used by all three assertions. Spelling it out
	// three times is how the "stored as plain text" check ends up comparing
	// against a string that is no longer the password, and passing for that
	// reason rather than because the value was hashed.
	const password = "longenoughplaintext"
	err := s.CreateUser("alice", password)
	if err != nil {
		t.Fatalf("CreateUser error = %v", err)
	}
	u, _ := s.GetUserByUsername("alice")
	if u.passwordHash == password {
		t.Error("password stored as plain text, expected bcrypt hash")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.passwordHash), []byte(password)); err != nil {
		t.Errorf("bcrypt verify failed: %v", err)
	}
}

// TestAPasswordIsCheapToHashInsideAGoTest is T1-AC1: hashing at full strength
// is what made the suite take a quarter of an hour. 4 is the least the library
// takes. That the shipped program still hashes at 12 cannot be seen from in
// here; password_strength_test.go, beside main.go, checks the built program.
func TestAPasswordIsCheapToHashInsideAGoTest(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	cheap := func(whose, username string) {
		t.Helper()
		u, err := s.GetUserByUsername(username)
		if err != nil {
			t.Fatal(err)
		}
		if strength, err := bcrypt.Cost([]byte(u.passwordHash)); err != nil || strength != 4 {
			t.Errorf("%s is hashed at strength %d (%v), want 4", whose, strength, err)
		}
	}

	cheap("the first admin", "admin")

	if err := s.CreateUser("alice", "longenoughplaintext"); err != nil {
		t.Fatal(err)
	}
	cheap("a new user", "alice")

	// The first admin again, so a change that stored nothing is not read as cheap.
	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePassword(admin.ID, "anotherlongpassphrase"); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.GetUserByUsername("admin"); after.passwordHash == admin.passwordHash {
		t.Error("the changed password was not stored")
	}
	cheap("a changed password", "admin")
}

func TestGetUserByUsername(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if u.Username != "admin" {
		t.Errorf("Username = %q, want %q", u.Username, "admin")
	}
	if u.ID == "" {
		t.Error("ID is empty")
	}
}

func TestGetUserByID(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	u, err := s.GetUserByID(admin.ID)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if u.Username != "admin" {
		t.Errorf("Username = %q, want %q", u.Username, "admin")
	}
}

func TestListUsers(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateUser("alice", "longenoughpassphrase")
	users, err := s.ListUsers()
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(users) != 2 {
		t.Errorf("len = %d, want 2", len(users))
	}
}

func TestUpdatePassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	err := s.UpdatePassword(admin.ID, "newpassphrase")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	updated, _ := s.GetUserByUsername("admin")
	if updated.IsDefaultPassword {
		t.Error("IsDefaultPassword = true, want false after update")
	}
}

// TestAPasswordChangedOnThePageIsNoLongerTheDefault is F2-R1: what is stored
// and what is returned say so alike.
func TestAPasswordChangedOnThePageIsNoLongerTheDefault(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	changed, err := s.ChangePassword(mustCheck(t, s, "admin", "admin"), "newpassphrase")
	if err != nil {
		t.Fatalf("F2-R1 the password is not changed: %v", err)
	}
	if stored := mustCheck(t, s, "admin", "newpassphrase"); stored.IsDefaultPassword || changed.IsDefaultPassword {
		t.Errorf("F2-R1 it is still marked as the default: stored %v, returned %v", stored.IsDefaultPassword, changed.IsDefaultPassword)
	}
}

// passwordChanges are the two ways a password is changed: by command, whatever
// the stored one is, and on the page, for the one that was checked.
var passwordChanges = map[string]func(s *Accounts, u User, password string) error{
	"by command": func(s *Accounts, u User, password string) error { return s.UpdatePassword(u.ID, password) },
	"on the page": func(s *Accounts, u User, password string) error {
		_, err := s.ChangePassword(u, password)
		return err
	},
}

// TestANewPasswordEndsEverySessionOfThatPerson is F1-R2, for both ways.
func TestANewPasswordEndsEverySessionOfThatPerson(t *testing.T) {
	t.Parallel()
	for name, change := range passwordChanges {
		t.Run("F1-R2 "+name, func(t *testing.T) {
			t.Parallel()
			newPasswordEndsSessions(t, change)
		})
	}
}

func newPasswordEndsSessions(t *testing.T, change func(s *Accounts, u User, password string) error) {
	t.Helper()
	s := mustNew(t)
	if err := s.CreateUser("alice", "longenoughpassphrase"); err != nil {
		t.Fatal(err)
	}
	admin, _ := s.GetUserByUsername("admin")
	alice, _ := s.GetUserByUsername("alice")
	laptop, phone, hers := newSession(t, s, admin), newSession(t, s, admin), newSession(t, s, alice)
	token, _, err := s.CreateAPIToken(admin.ID, "laptop", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	client := newClient(t, s)
	app := issue(t, s, client, admin.ID)

	if err := change(s, admin, "newpassphrase"); err != nil {
		t.Fatal(err)
	}

	for name, session := range map[string]string{"first": laptop, "second": phone} {
		if _, err := s.GetSession(session); err == nil {
			t.Errorf("the person's %s session is still signed in", name)
		}
	}
	if got, err := s.GetSession(hers); err != nil || got != alice.ID {
		t.Errorf("another person's session: %q, %v, want it still signed in as %q", got, err, alice.ID)
	}
	mustBeLive(t, s, token, "the person's API token")
	mustBeLive(t, s, app.Access, "the person's connected app")
	if _, err := s.RefreshGrant(app.Refresh, client.ID); err != nil {
		t.Errorf("the connected app cannot renew its access: %v", err)
	}
}

// TestAPasswordThatCannotBeStoredChangesNothing is F1-R2: the password, the
// mark of a default password and the sessions change together or not at all,
// for both ways.
func TestAPasswordThatCannotBeStoredChangesNothing(t *testing.T) {
	t.Parallel()
	for way, change := range passwordChanges {
		t.Run("F1-R2 "+way, func(t *testing.T) {
			t.Parallel()
			refusedPasswordChangesNothing(t, change)
		})
	}
}

func refusedPasswordChangesNothing(t *testing.T, change func(s *Accounts, u User, password string) error) {
	t.Helper()
	for _, tc := range []struct {
		name     string
		refuse   string // a trigger that makes the database refuse one write
		user     string // empty is the admin
		password string
		reason   string // in the error
	}{
		{name: "too short", password: "elevenchars", reason: "at least 12 characters"},
		{name: "longer than bcrypt takes", password: strings.Repeat("a", 73), reason: "72 bytes"},
		{name: "a person who does not exist", user: "nobody", password: "newpassphrase"},
		{name: "the password is refused", password: "newpassphrase", reason: "refused",
			refuse: "CREATE TRIGGER refuse BEFORE UPDATE ON users BEGIN SELECT RAISE(ABORT, 'refused'); END"},
		{name: "ending the sessions is refused", password: "newpassphrase", reason: "refused",
			refuse: "CREATE TRIGGER refuse BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'refused'); END"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			admin, _ := s.GetUserByUsername("admin")
			session := newSession(t, s, admin)
			if tc.refuse != "" {
				if _, err := s.DB().Exec(tc.refuse); err != nil {
					t.Fatal(err)
				}
			}
			u := admin
			if tc.user != "" {
				u.ID = tc.user
			}

			err := change(s, u, tc.password)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("the answer is %v, want an error with %q", err, tc.reason)
			}
			if tc.reason != "" && errors.Is(err, ErrWrongPassword) {
				t.Errorf("the answer is a wrong password: %v", err)
			}

			after, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			if after.passwordHash != admin.passwordHash {
				t.Error("the stored password changed")
			}
			if !after.IsDefaultPassword {
				t.Error("the default password is no longer marked as one")
			}
			if got, err := s.GetSession(session); err != nil || got != admin.ID {
				t.Errorf("the session: %q, %v, want it still signed in", got, err)
			}
		})
	}
}

func newSession(t *testing.T, s *Accounts, u User) string {
	t.Helper()
	token, err := s.CreateSession(u, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestDeleteUserNonLast(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateUser("alice", "longenoughpassphrase")
	alice, _ := s.GetUserByUsername("alice")
	err := s.DeleteUser(alice.ID)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	_, err = s.GetUserByUsername("alice")
	if err == nil {
		t.Error("expected error for deleted user, got nil")
	}
}

func TestDeleteUserLastFails(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	err := s.DeleteUser(admin.ID)
	if err == nil {
		t.Fatal("expected error deleting last user, got nil")
	}
}

func TestANewPasswordIsNoLongerTheDefaultOne(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")

	got, err := s.GetUserByID(admin.ID)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if !got.IsDefaultPassword {
		t.Error("IsDefaultPassword = false, want true on fresh DB")
	}

	if err := s.UpdatePassword(admin.ID, "newpassphrase"); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetUserByID(admin.ID); err != nil {
		t.Fatal(err)
	}
	if got.IsDefaultPassword {
		t.Error("IsDefaultPassword = true, want false after password update")
	}
}

func TestCreateUserDuplicate(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	// Long enough to reach the uniqueness check. This test used a 10-character
	// password and asserted only "some error", so when MinPasswordLength rose it
	// kept passing while actually receiving ErrPasswordTooShort — green, and
	// testing nothing about duplicate usernames. Asserting which error it is, is
	// what makes that impossible.
	err := s.CreateUser("admin", strings.Repeat("a", MinPasswordLength))
	if err == nil {
		t.Fatal("expected error creating duplicate username, got nil")
	}
	if errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("CreateUser rejected the password (%v) instead of reaching the "+
			"uniqueness check; this test is no longer about duplicates", err)
	}
}

func TestGetUserByUsernameNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetUserByUsername("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent username, got nil")
	}
}

func TestGetUserByIDNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetUserByID("nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent user ID, got nil")
	}
}

func TestCheckPassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	// Default admin/admin should work
	u, err := s.CheckPassword("admin", "admin")
	if err != nil {
		t.Fatalf("CheckPassword error = %v", err)
	}
	if u.Username != "admin" {
		t.Errorf("Username = %q, want admin", u.Username)
	}

	// Wrong password should fail
	_, err = s.CheckPassword("admin", "wrongpass")
	if err == nil {
		t.Fatal("expected error for wrong password, got nil")
	}

	// Wrong username should fail
	_, err = s.CheckPassword("nonexistent", "admin")
	if err == nil {
		t.Fatal("expected error for nonexistent user, got nil")
	}
}

// TestAnUnknownUsernameAndAWrongPasswordGetTheSameAnswer is F1-R3. That both
// take the same work is in signin_test.go, beside main.go: it is a matter of
// the strength the built program uses.
func TestAnUnknownUsernameAndAWrongPasswordGetTheSameAnswer(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	for name, password := range map[string]string{
		"an ordinary password":            "wrongpassphrase",
		"no password":                     "",
		"a password longer than is taken": strings.Repeat("a", 100),
	} {
		known, wrong := s.CheckPassword("admin", password)
		nobody, unknown := s.CheckPassword("nobody", password)
		if wrong == nil || unknown == nil {
			t.Fatalf("F1-R3 %s: wrong password %v, unknown username %v, want both refused", name, wrong, unknown)
		}
		if unknown.Error() != wrong.Error() {
			t.Errorf("F1-R3 %s: an unknown username says %q, a wrong password %q", name, unknown, wrong)
		}
		if !errors.Is(wrong, ErrWrongPassword) || !errors.Is(unknown, ErrWrongPassword) {
			t.Errorf("F1-R3 %s: a wrong password is %v, an unknown username %v, want both ErrWrongPassword", name, wrong, unknown)
		}
		if known != (User{}) || nobody != (User{}) {
			t.Errorf("F1-R3 %s: a refused sign-in returned a user: %+v, %+v", name, known, nobody)
		}
	}
}

// TestASignInThatCannotBeCheckedIsNoWrongPassword is F1-R3: the person typed
// nothing wrong, and the reason is told.
func TestASignInThatCannotBeCheckedIsNoWrongPassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if _, err := s.DB().Exec("UPDATE users SET password = 'not a hash'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckPassword("admin", "admin"); err == nil || errors.Is(err, ErrWrongPassword) {
		t.Errorf("F1-R3 with a stored password that cannot be read: %v, want an error that is not ErrWrongPassword", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, username := range []string{"admin", "nobody"} {
		_, err := s.CheckPassword(username, "admin")
		if err == nil || !strings.Contains(err.Error(), "database is closed") || errors.Is(err, ErrWrongPassword) {
			t.Errorf("F1-R3 %s on a closed database: %v, want the database's own reason", username, err)
		}
	}
}

func TestCreateSession(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	token, err := s.CreateSession(admin, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(token) != 64 {
		t.Errorf("token len = %d, want 64", len(token))
	}
}

func TestGetSessionValid(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	userID, err := s.GetSession(token)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if userID != admin.ID {
		t.Errorf("userID = %q, want %q", userID, admin.ID)
	}
}

func TestGetSessionExpired(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, -1*time.Hour)
	_, err := s.GetSession(token)
	if err == nil {
		t.Fatal("expected error for expired session")
	}
}

func TestGetSessionNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetSession("0000000000000000000000000000000000000000000000000000000000000000")
	if err == nil {
		t.Fatal("expected error for nonexistent token")
	}
}

func TestDeleteSession(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	if err := s.DeleteSession(token); err != nil {
		t.Fatalf("error = %v", err)
	}
	_, err := s.GetSession(token)
	if err == nil {
		t.Fatal("session still valid after delete")
	}
}

func TestCleanExpiredSessions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")
	s.CreateSession(admin, -1*time.Hour) // expired
	validToken, _ := s.CreateSession(admin, 30*24*time.Hour)
	if err := s.CleanExpiredSessions(); err != nil {
		t.Fatalf("error = %v", err)
	}
	if _, err := s.GetSession(validToken); err != nil {
		t.Fatalf("valid session gone after cleanup: %v", err)
	}
}

func TestCreateSessionEmptyUserID(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.CreateSession(User{}, 30*24*time.Hour)
	if err == nil {
		t.Fatal("expected error for empty userID")
	}
}

// Sessions must store expires_at in the same layout as every other write.
//
// This one predates the rule and was the last place a raw time.Time reached the
// driver. It stringified as "2026-09-09 16:58:22.04 -0700 PDT m=+7200.21", which
// is compared against datetime('now') — a UTC value with no offset and no
// monotonic-clock suffix. Three things follow: date() and datetime() on the
// column return NULL, expiry is out by the host's UTC offset, and the string
// comparison in GetSession is only accidentally right.
//
// It has not bitten because both callers use a 30-day TTL, where the date
// component still differs and the comparison survives. Shorten the TTL to hours
// and every session on a negative-offset host is born expired, which is why this
// asserts the stored format rather than just "login works".
func TestCreateSessionStoresQueryableExpiry(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	user, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	token, err := s.CreateSession(user, 2*time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	var day *string
	var raw string
	if err := s.db.QueryRow("SELECT date(expires_at), expires_at FROM sessions").Scan(&day, &raw); err != nil {
		t.Fatalf("query: %v", err)
	}
	if day == nil {
		t.Fatalf("SQLite cannot parse expires_at %q — date() returned NULL", raw)
	}

	// A session with two hours left must validate on any host, whatever its
	// offset from UTC. Under the old format this failed on every negative
	// offset, because the string comparison put "…16:58" before "…21:58".
	if _, err := s.GetSession(token); err != nil {
		t.Errorf("GetSession on a session with 2h remaining: %v (stored %q)", err, raw)
	}

	// And the cleanup sweep must not take it.
	if err := s.CleanExpiredSessions(); err != nil {
		t.Fatalf("CleanExpiredSessions: %v", err)
	}
	if _, err := s.GetSession(token); err != nil {
		t.Errorf("the cleanup sweep deleted a live session: %v", err)
	}
}

// TestPasswordsHaveAMaximumLength is F2-R4: 72 bytes, whatever they spell, for
// everything that stores a password. What is refused stores nothing.
func TestPasswordsHaveAMaximumLength(t *testing.T) {
	t.Parallel()
	const old = "the first passphrase"
	add := func(s *Accounts, u User, password string) error { return s.CreateUser("new", password) }
	stores := map[string]func(s *Accounts, u User, password string) error{"a new user": add}
	for way, change := range passwordChanges {
		stores["changed "+way] = change
	}
	for _, tc := range []struct {
		name, password string
		stored         bool
	}{
		{"72 letters", strings.Repeat("a", 72), true},
		{"36 letters of two bytes", strings.Repeat("\u00e9", 36), true},
		{"73 letters", strings.Repeat("a", 73), false},
		{"40 letters of two bytes", strings.Repeat("\u00e9", 40), false},
		{"18 emoji and a letter", strings.Repeat("\U0001F600", 18) + "a", false},
	} {
		for way, store := range stores {
			t.Run("F2-R4 "+tc.name+", "+way, func(t *testing.T) {
				t.Parallel()
				s := mustNew(t)
				if err := s.CreateUser("ada", old); err != nil {
					t.Fatal(err)
				}
				name := "ada"
				if way == "a new user" {
					name = "new"
				}

				err := store(s, mustCheck(t, s, "ada", old), tc.password)

				if tc.stored {
					if err != nil {
						t.Fatalf("the password is not stored: %v", err)
					}
					mustCheck(t, s, name, tc.password)
					return
				}
				if !errors.Is(err, ErrPasswordTooLong) {
					t.Errorf("the answer is %v, want ErrPasswordTooLong", err)
				}
				mustCheck(t, s, "ada", old)
				if users, err := s.ListUsers(); err != nil || len(users) != 2 {
					t.Errorf("%d people are stored, %v, want the two from before", len(users), err)
				}
			})
		}
	}
}

// TestPasswordsHaveAMinimumLength covers a gap found by running the product
// rather than by reading it.
//
// Nothing anywhere enforced a password length. An account could be created with
// an empty password — through the admin form, through `formward user add`, or by
// changing an existing password to "" — and it would then log in normally with
// full admin rights. Verified against a running instance: username "empty",
// password "", HTTP 200 on /admin and /admin/users.
//
// Enforced in the store because that is where all four paths converge. Checking
// it in the handler would leave the CLI open, and checking it in both leaves two
// copies of a rule to drift.
//
// Deliberately NOT enforced on login: an existing short password must keep
// working, or an upgrade locks people out of their own instance.
func TestPasswordsHaveAMinimumLength(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	// The last entry is the boundary: exactly one character short, derived from
	// the constant rather than written out. It used to be the literal "1234567",
	// which stopped being the boundary the moment the minimum moved off 8 — the
	// case would still pass, while no longer testing the edge it was added for.
	tooShort := []string{"", " ", "x", strings.Repeat("a", MinPasswordLength-1)}
	for _, p := range tooShort {
		if err := s.CreateUser("u"+p, p); err == nil {
			t.Errorf("CreateUser accepted the %d-character password %q.\n"+
				"An account with no usable password logs in normally and has every "+
				"permission the admin has.", len(p), p)
		} else if !errors.Is(err, ErrPasswordTooShort) {
			t.Errorf("CreateUser(%q) returned %v, want ErrPasswordTooShort", p, err)
		}
	}

	long := strings.Repeat("a", MinPasswordLength)
	if err := s.CreateUser("valid", long); err != nil {
		t.Fatalf("CreateUser rejected a %d-character password: %v", len(long), err)
	}

	u, err := s.GetUserByUsername("valid")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	for _, p := range tooShort {
		if err := s.UpdatePassword(u.ID, p); err == nil {
			t.Errorf("UpdatePassword accepted %q; the create path is not the only "+
				"way to end up with an unusable password", p)
		}
	}

	// And an existing account still authenticates — the rule guards writes, not
	// logins.
	if _, err := s.CheckPassword("valid", long); err != nil {
		t.Errorf("CheckPassword failed for a valid account: %v", err)
	}
}
