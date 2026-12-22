package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func mustNew(t *testing.T) *Store {
	t.Helper()
	s, err := New(":memory:")
	if err != nil {
		t.Fatalf("New(:memory:) failed: %v", err)
	}
	return s
}

func TestNew(t *testing.T) {
	t.Parallel()
	s, err := New(":memory:")
	if err != nil {
		t.Fatalf("New(:memory:) error = %v", err)
	}
	if s == nil {
		t.Fatal("New(:memory:) returned nil Store")
	}
}

func TestMigrationsIdempotent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/test.db"
	s1, err := New(path)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	_ = s1
	s2, err := New(path)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	_ = s2
}

func TestDefaultUserSeeded(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername(admin) error = %v", err)
	}
	if u.Username != "admin" {
		t.Errorf("Username = %q, want %q", u.Username, "admin")
	}
	if !u.IsDefaultPassword {
		t.Error("IsDefaultPassword = false, want true")
	}
}

func TestDefaultUserNotReseeded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/test.db"
	s1, err := New(path)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	u, _ := s1.GetUserByUsername("admin")
	_ = s1.UpdatePassword(u.ID, "newpassphrase")

	s2, err := New(path)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	u2, _ := s2.GetUserByUsername("admin")
	err = bcrypt.CompareHashAndPassword([]byte(u2.passwordHash), []byte("newpassphrase"))
	if err != nil {
		t.Error("admin password was re-seeded, expected it to remain changed")
	}
}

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
var passwordChanges = map[string]func(s *Store, u User, password string) error{
	"by command": func(s *Store, u User, password string) error { return s.UpdatePassword(u.ID, password) },
	"on the page": func(s *Store, u User, password string) error {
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

func newPasswordEndsSessions(t *testing.T, change func(s *Store, u User, password string) error) {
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

func refusedPasswordChangesNothing(t *testing.T, change func(s *Store, u User, password string) error) {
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

func newSession(t *testing.T, s *Store, u User) string {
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

func TestHasDefaultPassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, _ := s.GetUserByUsername("admin")

	has, err := s.HasDefaultPassword(admin.ID)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if !has {
		t.Error("HasDefaultPassword = false, want true on fresh DB")
	}

	_ = s.UpdatePassword(admin.ID, "newpassphrase")
	has, _ = s.HasDefaultPassword(admin.ID)
	if has {
		t.Error("HasDefaultPassword = true, want false after password update")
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

func TestCreateFormGetFormRoundTrip(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{
		ID:      "form-1",
		Name:    "Contact",
		EmailTo: "me@example.com",
	}
	if err := s.CreateForm(f); err != nil {
		t.Fatalf("CreateForm error = %v", err)
	}
	got, err := s.GetForm("form-1")
	if err != nil {
		t.Fatalf("GetForm error = %v", err)
	}
	if got.Name != "Contact" {
		t.Errorf("Name = %q, want %q", got.Name, "Contact")
	}
	if got.EmailTo != "me@example.com" {
		t.Errorf("EmailTo = %q, want %q", got.EmailTo, "me@example.com")
	}
}

func TestListFormsWithUnreadCount(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-1", Name: "Contact", EmailTo: "me@example.com"}
	_ = s.CreateForm(f)
	_ = s.CreateSubmission(Submission{ID: "sub-1", FormID: "form-1", RawData: `{"name":"Alice"}`})
	_ = s.CreateSubmission(Submission{ID: "sub-2", FormID: "form-1", RawData: `{"name":"Bob"}`})
	_ = s.MarkRead("sub-1")

	forms, err := s.ListForms(AllForms())
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(forms) != 1 {
		t.Fatalf("len = %d, want 1", len(forms))
	}
	if forms[0].UnreadCount != 1 {
		t.Errorf("UnreadCount = %d, want 1", forms[0].UnreadCount)
	}
}

func TestUpdateForm(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-1", Name: "Old", EmailTo: "old@example.com"}
	_ = s.CreateForm(f)
	f.Name = "New"
	f.EmailTo = "new@example.com"
	f.Redirect = "https://example.com/thanks"
	if err := s.UpdateForm(f); err != nil {
		t.Fatalf("error = %v", err)
	}
	got, _ := s.GetForm("form-1")
	if got.Name != "New" {
		t.Errorf("Name = %q, want %q", got.Name, "New")
	}
	if got.Redirect != "https://example.com/thanks" {
		t.Errorf("Redirect = %q, want %q", got.Redirect, "https://example.com/thanks")
	}
}

func TestDeleteFormCascades(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-1", Name: "Contact", EmailTo: "me@example.com"}
	_ = s.CreateForm(f)
	_ = s.CreateSubmission(Submission{ID: "sub-1", FormID: "form-1", RawData: `{"a":"b"}`})
	if err := s.DeleteForm("form-1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("form-1")
	if len(subs) != 0 {
		t.Errorf("submissions len = %d, want 0 after cascade delete", len(subs))
	}
}

func TestCreateSubmissionListSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	sub := Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice","email":"a@b.com"}`, IP: "1.2.3.4"}
	if err := s.CreateSubmission(sub); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(subs) != 1 {
		t.Fatalf("len = %d, want 1", len(subs))
	}
	if subs[0].Data["name"] != "Alice" {
		t.Errorf("Data[name] = %q, want %q", subs[0].Data["name"], "Alice")
	}
	if subs[0].IP != "1.2.3.4" {
		t.Errorf("IP = %q, want %q", subs[0].IP, "1.2.3.4")
	}
	if subs[0].Read {
		t.Error("Read = true, want false for new submission")
	}
}

// TestCreateSubmissionPersistsCreatedAt pins that a caller-supplied CreatedAt is
// the value written to the row, so the timestamp the notification email reports
// is the same one the admin UI shows.
func TestCreateSubmissionPersistsCreatedAt(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	want := time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC)
	if err := s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`, CreatedAt: want}); err != nil {
		t.Fatalf("error = %v", err)
	}
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if !sub.CreatedAt.Equal(want) {
		t.Errorf("CreatedAt = %v, want %v", sub.CreatedAt, want)
	}
}

// TestCreateSubmissionZeroCreatedAtDefaultsToNow keeps callers that leave
// CreatedAt unset (tests, future call sites) from writing year 0001 rows.
func TestCreateSubmissionZeroCreatedAtDefaultsToNow(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	before := time.Now().UTC().Add(-2 * time.Second)
	if err := s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}); err != nil {
		t.Fatalf("error = %v", err)
	}
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if sub.CreatedAt.Before(before) {
		t.Errorf("CreatedAt = %v, want a time at or after %v", sub.CreatedAt, before)
	}
}

func TestMarkRead(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	if err := s.MarkRead("s1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if !subs[0].Read {
		t.Error("Read = false, want true after MarkRead")
	}
}

func TestMarkAllRead(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`})
	if err := s.MarkAllRead("f1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	for _, sub := range subs {
		if !sub.Read {
			t.Errorf("submission %s Read = false, want true", sub.ID)
		}
	}
}

func TestDeleteSubmission(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	if err := s.DeleteSubmission("s1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 0 {
		t.Errorf("len = %d, want 0", len(subs))
	}
}

func TestDeleteSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s3", FormID: "f1", RawData: `{}`})
	if _, err := s.DeleteSubmissions("f1", []string{"s1", "s3"}); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 || subs[0].ID != "s2" {
		t.Errorf("subs = %+v, want only s2 remaining", subs)
	}
}

func TestDeleteSubmissionsScopedToForm(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateForm(Form{ID: "f2", Name: "D", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s2", FormID: "f2", RawData: `{}`})
	// Requesting s2's ID under f1's scope must not delete it.
	if _, err := s.DeleteSubmissions("f1", []string{"s1", "s2"}); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f2")
	if len(subs) != 1 {
		t.Errorf("f2 subs = %d, want 1 (cross-form delete must not happen)", len(subs))
	}
}

func TestDeleteSubmissionsEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	if _, err := s.DeleteSubmissions("f1", nil); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 {
		t.Errorf("subs = %d, want 1 (empty ids must delete nothing)", len(subs))
	}
}

func TestUnreadCount(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s3", FormID: "f1", RawData: `{}`})

	count, err := s.UnreadCount("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 3 {
		t.Errorf("UnreadCount = %d, want 3", count)
	}

	_ = s.MarkRead("s1")
	count, _ = s.UnreadCount("f1")
	if count != 2 {
		t.Errorf("UnreadCount after read = %d, want 2", count)
	}

	_ = s.DeleteSubmission("s2")
	count, _ = s.UnreadCount("f1")
	if count != 1 {
		t.Errorf("UnreadCount after delete = %d, want 1", count)
	}
}

func TestListSubmissionsEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(subs) != 0 {
		t.Errorf("len = %d, want 0", len(subs))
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

func TestGetFormNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetForm("nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent form ID, got nil")
	}
}

func TestCreateSubmissionInvalidFormID(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	err := s.CreateSubmission(Submission{ID: "s1", FormID: "nonexistent", RawData: `{}`})
	if err == nil {
		t.Fatal("expected foreign key error for nonexistent form_id, got nil")
	}
}

func TestCountAllSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`})
	count, err := s.CountAllSubmissions(AllForms())
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
}

func TestGetSubmission(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice"}`, IP: "1.2.3.4"})
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if sub.Data["name"] != "Alice" {
		t.Errorf("Data[name] = %q, want Alice", sub.Data["name"])
	}
	if sub.IP != "1.2.3.4" {
		t.Errorf("IP = %q, want 1.2.3.4", sub.IP)
	}
}

func TestGetSubmissionNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetSubmission("nonexistent")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestListSubmissionsPaged(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	for i := 1; i <= 5; i++ {
		_ = s.CreateSubmission(Submission{
			ID:      fmt.Sprintf("s%d", i),
			FormID:  "f1",
			RawData: fmt.Sprintf(`{"n":"%d"}`, i),
		})
	}

	tests := []struct {
		name   string
		limit  int
		offset int
		want   int
	}{
		{"first page of 3", 3, 0, 3},
		{"second page of 3", 3, 3, 2},
		{"page beyond end", 3, 10, 0},
		{"full page", 5, 0, 5},
		{"limit 1", 1, 0, 1},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			subs, err := s.ListSubmissionsPaged("f1", tt.limit, tt.offset)
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if len(subs) != tt.want {
				t.Errorf("len = %d, want %d", len(subs), tt.want)
			}
		})
	}
}

func TestListSubmissionsPagedEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	subs, err := s.ListSubmissionsPaged("f1", 20, 0)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(subs) != 0 {
		t.Errorf("len = %d, want 0", len(subs))
	}
}

func TestCountSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})

	count, err := s.CountSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0", count)
	}

	_ = s.CreateSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`})
	_ = s.CreateSubmission(Submission{ID: "s3", FormID: "f1", RawData: `{}`})

	count, err = s.CountSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 3 {
		t.Errorf("count = %d, want 3", count)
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

func TestDB(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if s.DB() == nil {
		t.Fatal("DB() returned nil")
	}
}

func TestReopen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pathA := dir + "/a.db"
	pathB := dir + "/b.db"

	sA, err := New(pathA)
	if err != nil {
		t.Fatalf("New(pathA) error: %v", err)
	}
	_ = sA.CreateForm(Form{ID: "f1", Name: "Test", EmailTo: "a@b.com"})

	// Create a second DB at path B (fresh, no forms)
	sB, err := New(pathB)
	if err != nil {
		t.Fatalf("New(pathB) error: %v", err)
	}
	sB.Close()

	// Reopen store A at path B — old data should be gone
	if err := sA.Reopen(pathB); err != nil {
		t.Fatalf("Reopen error: %v", err)
	}

	forms, _ := sA.ListForms(AllForms())
	if len(forms) != 0 {
		t.Errorf("forms = %d after reopen to fresh DB, want 0", len(forms))
	}
}

func TestReopenRunsMigrations(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pathA := dir + "/a.db"
	pathB := dir + "/b.db"

	sA, _ := New(pathA)

	sB, _ := New(pathB)
	sB.Close()

	if err := sA.Reopen(pathB); err != nil {
		t.Fatalf("Reopen error: %v", err)
	}

	// Should be able to create users (migrations ran)
	if err := sA.CreateUser("test", "longenoughpassphrase"); err != nil {
		t.Errorf("CreateUser after reopen failed: %v", err)
	}
}

func TestCreateFormWithWebhook(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{
		ID:            "form-wh",
		Name:          "Webhook Form",
		EmailTo:       "me@example.com",
		WebhookURL:    "https://hooks.slack.com/services/T00/B00/xxx",
		WebhookFormat: "slack",
	}
	if err := s.CreateForm(f); err != nil {
		t.Fatalf("CreateForm error = %v", err)
	}
	got, err := s.GetForm("form-wh")
	if err != nil {
		t.Fatalf("GetForm error = %v", err)
	}
	if got.WebhookURL != "https://hooks.slack.com/services/T00/B00/xxx" {
		t.Errorf("WebhookURL = %q, want webhook URL", got.WebhookURL)
	}
	if got.WebhookFormat != "slack" {
		t.Errorf("WebhookFormat = %q, want slack", got.WebhookFormat)
	}
}

func TestUpdateFormWebhookFields(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-wh2", Name: "Test", EmailTo: "a@b.com"}
	_ = s.CreateForm(f)
	f.WebhookURL = "https://discord.com/api/webhooks/123/abc"
	f.WebhookFormat = "discord"
	if err := s.UpdateForm(f); err != nil {
		t.Fatalf("UpdateForm error = %v", err)
	}
	got, _ := s.GetForm("form-wh2")
	if got.WebhookURL != "https://discord.com/api/webhooks/123/abc" {
		t.Errorf("WebhookURL = %q, want discord URL", got.WebhookURL)
	}
	if got.WebhookFormat != "discord" {
		t.Errorf("WebhookFormat = %q, want discord", got.WebhookFormat)
	}
}

func TestGetFormDefaultWebhookEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-no-wh", Name: "NoWH", EmailTo: "a@b.com"}
	_ = s.CreateForm(f)
	got, _ := s.GetForm("form-no-wh")
	if got.WebhookURL != "" {
		t.Errorf("WebhookURL = %q, want empty", got.WebhookURL)
	}
	if got.WebhookFormat != "" {
		t.Errorf("WebhookFormat = %q, want empty", got.WebhookFormat)
	}
}

func TestWaitlistCRUD(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	wl := Waitlist{
		ID:             "wl-1",
		Name:           "Launch List",
		Redirect:       "https://site.com/joined",
		ConfirmSubject: "You're in!",
		ConfirmBody:    "Hi {{email}}, you are #{{position}}.",
	}
	if err := s.CreateWaitlist(wl); err != nil {
		t.Fatalf("CreateWaitlist error = %v", err)
	}

	got, err := s.GetWaitlist("wl-1")
	if err != nil {
		t.Fatalf("GetWaitlist error = %v", err)
	}
	if got.Name != "Launch List" || got.Redirect != "https://site.com/joined" ||
		got.ConfirmSubject != "You're in!" || got.ConfirmBody != "Hi {{email}}, you are #{{position}}." {
		t.Errorf("GetWaitlist = %+v, want all fields round-tripped", got)
	}

	wl.Name = "Renamed"
	if err := s.UpdateWaitlist(wl); err != nil {
		t.Fatalf("UpdateWaitlist error = %v", err)
	}
	got, _ = s.GetWaitlist("wl-1")
	if got.Name != "Renamed" {
		t.Errorf("after update Name = %q, want Renamed", got.Name)
	}

	list, err := s.ListWaitlists()
	if err != nil {
		t.Fatalf("ListWaitlists error = %v", err)
	}
	if len(list) != 1 || list[0].EntryCount != 0 {
		t.Errorf("ListWaitlists = %+v, want 1 item with EntryCount 0", list)
	}

	if err := s.DeleteWaitlist("wl-1"); err != nil {
		t.Fatalf("DeleteWaitlist error = %v", err)
	}
	if _, err := s.GetWaitlist("wl-1"); err == nil {
		t.Error("GetWaitlist after delete: want error, got nil")
	}
}

func TestDeleteWaitlistNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	err := s.DeleteWaitlist("missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteWaitlist(missing) error = %v, want ErrNotFound", err)
	}
}

func TestUpdateWaitlistNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	err := s.UpdateWaitlist(Waitlist{ID: "missing", Name: "X"})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateWaitlist(missing) error = %v, want ErrNotFound", err)
	}
}

func seedWaitlist(t *testing.T, s *Store, people ...string) {
	t.Helper()
	if err := s.CreateWaitlist(Waitlist{ID: "wl", Name: "WL"}); err != nil {
		t.Fatalf("seed waitlist: %v", err)
	}
	for _, email := range people {
		if _, _, err := s.CreateEntry(WaitlistEntry{ID: "of-" + email, WaitlistID: "wl", Email: email, RawData: `{}`}); err != nil {
			t.Fatalf("seed %s: %v", email, err)
		}
	}
}

func TestCreateEntryDedupAndPosition(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)

	pos, already, err := s.CreateEntry(WaitlistEntry{
		ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{"name":"Al"}`, IP: "1.1.1.1",
	})
	if err != nil {
		t.Fatalf("CreateEntry e1 error = %v", err)
	}
	if pos != 1 || already {
		t.Errorf("first entry: pos=%d already=%v, want 1/false", pos, already)
	}

	pos2, already2, err := s.CreateEntry(WaitlistEntry{
		ID: "e2", WaitlistID: "wl", Email: "b@x.com", RawData: `{}`,
	})
	if err != nil {
		t.Fatalf("CreateEntry e2 error = %v", err)
	}
	if pos2 != 2 || already2 {
		t.Errorf("second entry: pos=%d already=%v, want 2/false", pos2, already2)
	}

	// Duplicate email → no new row, alreadyJoined true, original position returned.
	posDup, alreadyDup, err := s.CreateEntry(WaitlistEntry{
		ID: "e3", WaitlistID: "wl", Email: "a@x.com", RawData: `{"name":"changed"}`,
	})
	if err != nil {
		t.Fatalf("CreateEntry dup error = %v", err)
	}
	if posDup != 1 || !alreadyDup {
		t.Errorf("dup entry: pos=%d already=%v, want 1/true", posDup, alreadyDup)
	}

	n, err := s.CountEntries("wl")
	if err != nil {
		t.Fatalf("CountEntries error = %v", err)
	}
	if n != 2 {
		t.Errorf("CountEntries = %d, want 2", n)
	}
}

func TestListEntriesPagedWithPosition(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	for i, email := range []string{"a@x.com", "b@x.com", "c@x.com"} {
		if _, _, err := s.CreateEntry(WaitlistEntry{
			ID: fmt.Sprintf("e%d", i), WaitlistID: "wl", Email: email, RawData: `{}`,
		}); err != nil {
			t.Fatalf("seed entry %s: %v", email, err)
		}
	}

	entries, err := s.ListEntriesPaged("wl", 10, 0)
	if err != nil {
		t.Fatalf("ListEntriesPaged error = %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	// In the order of their position.
	if entries[0].Email != "a@x.com" || entries[0].Position != 1 {
		t.Errorf("entries[0] = %s pos %d, want a@x.com pos 1", entries[0].Email, entries[0].Position)
	}
	if entries[0].Data == nil {
		t.Error("Data should be a non-nil map")
	}
}

func TestDeleteEntry(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	if _, _, err := s.CreateEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`}); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	if err := s.DeleteEntry("wl", "e1"); err != nil {
		t.Fatalf("DeleteEntry error = %v", err)
	}
	n, _ := s.CountEntries("wl")
	if n != 0 {
		t.Errorf("CountEntries after delete = %d, want 0", n)
	}
}

func TestDeleteEntryWrongWaitlist(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	if _, _, err := s.CreateEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Deleting under the wrong waitlist must not delete and must report ErrNoRows.
	if err := s.DeleteEntry("other", "e1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteEntry wrong waitlist err = %v, want ErrNotFound", err)
	}
	if n, _ := s.CountEntries("wl"); n != 1 {
		t.Errorf("entry should remain; count = %d, want 1", n)
	}
}

func TestListEntriesAll(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	for i, email := range []string{"a@x.com", "b@x.com"} {
		if _, _, err := s.CreateEntry(WaitlistEntry{
			ID: fmt.Sprintf("le%d", i), WaitlistID: "wl", Email: email, RawData: `{}`,
		}); err != nil {
			t.Fatalf("seed entry %s: %v", email, err)
		}
	}
	entries, err := s.ListEntries("wl")
	if err != nil {
		t.Fatalf("ListEntries error = %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("ListEntries returned %d, want 2", len(entries))
	}
	// Newest first, with positions.
	if entries[0].Email != "b@x.com" || entries[0].Position != 2 {
		t.Errorf("entries[0] = %s pos %d, want b@x.com pos 2", entries[0].Email, entries[0].Position)
	}
}

func TestBroadcastAndDeliveries(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s, "a@x.com", "b@x.com")

	b := Broadcast{ID: "b1", WaitlistID: "wl", Subject: "Launch", Body: "We are live"}
	if n, err := s.BroadcastToWaitlist(b, nil); err != nil || n != 2 {
		t.Fatalf("BroadcastToWaitlist = %d, %v, want 2 people", n, err)
	}

	got, err := s.GetBroadcast("b1")
	if err != nil {
		t.Fatalf("GetBroadcast error = %v", err)
	}
	if got.Status != "sending" || got.Subject != "Launch" {
		t.Errorf("GetBroadcast = %+v, want status sending subject Launch", got)
	}

	pending, err := s.NextPendingDeliveries(10)
	if err != nil {
		t.Fatalf("NextPendingDeliveries error = %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("pending = %d, want 2", len(pending))
	}

	if err := s.MarkDeliverySent(pending[0].ID); err != nil {
		t.Fatalf("MarkDeliverySent error = %v", err)
	}
	if err := s.MarkDeliveryFailed(pending[1].ID, "smtp 550", 3); err != nil {
		t.Fatalf("MarkDeliveryFailed error = %v", err)
	}

	hasPending, _ := s.HasPendingDeliveries("b1")
	if !hasPending {
		t.Error("HasPendingDeliveries = false, want true (failed-but-under-cap stays pending)")
	}

	again, _ := s.NextPendingDeliveries(10)
	_ = s.MarkDeliveryFailed(again[0].ID, "smtp 550", 3) // attempts 2
	last, _ := s.NextPendingDeliveries(10)
	_ = s.MarkDeliveryFailed(last[0].ID, "smtp 550", 3) // attempts 3 → failed
	hasPending, _ = s.HasPendingDeliveries("b1")
	if hasPending {
		t.Error("HasPendingDeliveries = true, want false after reaching attempt cap")
	}

	sum, err := s.GetBroadcastSummary("b1")
	if err != nil {
		t.Fatalf("GetBroadcastSummary error = %v", err)
	}
	if sum.Total != 2 || sum.Sent != 1 || sum.Failed != 1 || sum.Pending != 0 {
		t.Errorf("summary = %+v, want total2 sent1 failed1 pending0", sum)
	}

	if err := s.MarkBroadcastDone("b1"); err != nil {
		t.Fatalf("MarkBroadcastDone error = %v", err)
	}
	sending, _ := s.ListSendingBroadcasts()
	if len(sending) != 0 {
		t.Errorf("ListSendingBroadcasts = %v, want empty", sending)
	}
}

func TestListBroadcasts(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s, "a@x.com")
	if _, err := s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "wl", Subject: "S", Body: "B"}, nil); err != nil {
		t.Fatalf("BroadcastToWaitlist error = %v", err)
	}
	list, err := s.ListBroadcasts("wl")
	if err != nil {
		t.Fatalf("ListBroadcasts error = %v", err)
	}
	if len(list) != 1 || list[0].Subject != "S" || list[0].Total != 1 || list[0].Pending != 1 {
		t.Errorf("ListBroadcasts = %+v, want one summary total1 pending1", list)
	}
}

func TestCreateEntryRejectsEmptyEmail(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	_, _, err := s.CreateEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "", RawData: `{}`})
	if err == nil {
		t.Error("CreateEntry with empty email: want error, got nil")
	}
}

func TestListWaitlistsCountsEntries(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	for i, e := range []string{"a@x.com", "b@x.com"} {
		if _, _, err := s.CreateEntry(WaitlistEntry{ID: fmt.Sprintf("e%d", i), WaitlistID: "wl", Email: e, RawData: `{}`}); err != nil {
			t.Fatalf("seed %s: %v", e, err)
		}
	}
	list, err := s.ListWaitlists()
	if err != nil {
		t.Fatalf("ListWaitlists: %v", err)
	}
	if len(list) != 1 || list[0].EntryCount != 2 {
		t.Errorf("EntryCount = %+v, want 2", list)
	}
}

func TestDeleteWaitlistCascades(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	if _, _, err := s.CreateEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`}); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	if _, err := s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "wl", Subject: "S", Body: "B"}, nil); err != nil {
		t.Fatalf("seed broadcast: %v", err)
	}
	if err := s.DeleteWaitlist("wl"); err != nil {
		t.Fatalf("DeleteWaitlist: %v", err)
	}
	if n, _ := s.CountEntries("wl"); n != 0 {
		t.Errorf("entries after cascade = %d, want 0", n)
	}
	if list, _ := s.ListBroadcasts("wl"); len(list) != 0 {
		t.Errorf("broadcasts after cascade = %d, want 0", len(list))
	}
}

func TestBroadcastIsSending(t *testing.T) {
	t.Parallel()
	if !(Broadcast{Status: BroadcastStatusSending}).IsSending() {
		t.Error("IsSending should be true for sending status")
	}
	if (Broadcast{Status: BroadcastStatusDone}).IsSending() {
		t.Error("IsSending should be false for done status")
	}
}

// TestInMemoryStoreIsOneDatabase guards a trap that made the whole test suite
// quietly fragile: database/sql pools connections, and each new connection to
// an in-memory database gets its own private, empty one. Any concurrent access
// could therefore hit "no such table", and nothing noticed until a handler
// under test started a goroutine.
func TestInMemoryStoreIsOneDatabase(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	// Hammer it from several goroutines; a second connection would surface as
	// a missing table rather than as a race.
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() {
			_, err := s.GetForm("f1")
			errs <- err
		}()
	}
	for i := 0; i < 16; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent read hit a different database: %v", err)
		}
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
	add := func(s *Store, u User, password string) error { return s.CreateUser("new", password) }
	stores := map[string]func(s *Store, u User, password string) error{"a new user": add}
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

// TestCreateSubmissionStoresTheScoreOnEveryReadPath covers the two columns
// CreateSubmission started writing, beside the code that writes them.
//
// Until this branch, spam_score and held_threshold were written only by
// CreateHeldSubmission, and every read-path test builds its row with
// CreateHeldSubmission + RestoreSubmission. So the accepted-path write was
// guarded only from internal/handler, two layers up — a refactor there would
// have taken the guard with it.
//
// Each read is checked because they share heldColumns by invariant
// (TestEverySubmissionReadUsesTheSharedColumnList) rather than by construction,
// and the drawer that reported this bug uses GetSubmission while the list page
// uses ListSubmissionsPaged.
func TestCreateSubmissionStoresTheScoreOnEveryReadPath(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	const (
		wantScore     = 3
		wantThreshold = 6
	)
	if err := s.CreateSubmission(Submission{
		ID: "s1", FormID: "f1", RawData: `{"name":"Ana"}`,
		SpamScore: wantScore, HeldThreshold: wantThreshold,
	}); err != nil {
		t.Fatalf("CreateSubmission: %v", err)
	}

	check := func(t *testing.T, where string, got Submission) {
		t.Helper()
		if got.SpamScore != wantScore {
			t.Errorf("%s: SpamScore = %d, want %d", where, got.SpamScore, wantScore)
		}
		if got.HeldThreshold != wantThreshold {
			t.Errorf("%s: HeldThreshold = %d, want %d", where, got.HeldThreshold, wantThreshold)
		}
		if got.IsHeld {
			t.Errorf("%s: IsHeld = true; a scored submission is not a held one, and "+
				"the reader uses this to decide which screen it belongs on", where)
		}
	}

	one, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	check(t, "GetSubmission", one)

	list, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListSubmissions returned %d rows, want 1", len(list))
	}
	check(t, "ListSubmissions", list[0])

	paged, err := s.ListSubmissionsPaged("f1", 10, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsPaged: %v", err)
	}
	if len(paged) != 1 {
		t.Fatalf("ListSubmissionsPaged returned %d rows, want 1", len(paged))
	}
	check(t, "ListSubmissionsPaged", paged[0])

	// A scored submission that was never held still has no breakdown. The
	// reader branches on that to tell "passed" from "was held, then restored".
	signals, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 0 {
		t.Errorf("SubmissionSignals returned %d rows for an accepted submission, want 0", len(signals))
	}
}

// subFixture is an accepted submission for the listing tests below.
func subFixture(id, formID string, at time.Time) Submission {
	return Submission{
		ID:        id,
		FormID:    formID,
		Data:      map[string]string{"message": id},
		RawData:   `{"message":"` + id + `"}`,
		CreatedAt: at,
	}
}

// TestMarkUnreadIsTheInverseOfMarkRead. Without it the MCP surface can only ever
// move a message one way, and "mark it back, I hadn't dealt with it" is the
// obvious next request.
func TestMarkUnreadIsTheInverseOfMarkRead(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	if err := s.CreateSubmission(subFixture("s1", "f1", time.Now())); err != nil {
		t.Fatalf("CreateSubmission: %v", err)
	}
	if err := s.MarkRead("s1"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}

	if err := s.MarkUnread("s1"); err != nil {
		t.Fatalf("MarkUnread: %v", err)
	}
	got, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	if got.Read {
		t.Error("Read = true after MarkUnread")
	}

	n, err := s.UnreadCount("f1")
	if err != nil {
		t.Fatalf("UnreadCount: %v", err)
	}
	if n != 1 {
		t.Errorf("UnreadCount = %d, want 1 — the badge must agree with the row", n)
	}
}

// TestListSubmissionsFiltered covers the cross-form unread listing the MCP
// client asks for, which no existing method provides: ListSubmissionsPaged is
// scoped to one form and does not filter on read.
func TestListSubmissionsFiltered(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	for _, id := range []string{"f1", "f2"} {
		if err := s.CreateForm(Form{ID: id, Name: id}); err != nil {
			t.Fatalf("CreateForm(%s): %v", id, err)
		}
	}
	base := time.Now().UTC().Truncate(time.Second)
	// Deliberately out of insertion order, so an ORDER BY that does nothing
	// would be visible.
	for i, sub := range []Submission{
		subFixture("a", "f1", base.Add(-3*time.Hour)),
		subFixture("b", "f1", base.Add(-1*time.Hour)),
		subFixture("c", "f2", base.Add(-2*time.Hour)),
	} {
		if err := s.CreateSubmission(sub); err != nil {
			t.Fatalf("CreateSubmission #%d: %v", i, err)
		}
	}
	if err := s.MarkRead("b"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	// A held submission must never appear: quarantine is not the inbox.
	if err := s.CreateHeldSubmission(
		Submission{ID: "held", FormID: "f1", RawData: `{}`, CreatedAt: base}, 9, 6, nil,
	); err != nil {
		t.Fatalf("CreateHeldSubmission: %v", err)
	}

	tests := []struct {
		name          string
		formID        string
		read          ReadFilter
		limit, offset int
		want          []string
	}{
		{"every form, newest first", "", ReadAny, 10, 0, []string{"b", "c", "a"}},
		{"unread across every form", "", ReadUnread, 10, 0, []string{"c", "a"}},
		{"read across every form", "", ReadRead, 10, 0, []string{"b"}},
		{"one form", "f1", ReadAny, 10, 0, []string{"b", "a"}},
		{"one form, unread only", "f1", ReadUnread, 10, 0, []string{"a"}},
		{"one form, read only", "f1", ReadRead, 10, 0, []string{"b"}},
		{"paged", "", ReadAny, 2, 0, []string{"b", "c"}},
		{"paged, second page", "", ReadAny, 2, 2, []string{"a"}},
		{"past the end", "", ReadAny, 10, 99, nil},
		{"unknown form", "nope", ReadAny, 10, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := s.ListSubmissionsFiltered(tt.formID, tt.read, AllForms(), tt.limit, tt.offset)
			if err != nil {
				t.Fatalf("ListSubmissionsFiltered: %v", err)
			}
			if !slices.Equal(subIDs(got), tt.want) {
				t.Errorf("ids = %v, want %v", subIDs(got), tt.want)
			}
			for _, sub := range got {
				if sub.IsHeld {
					t.Errorf("submission %s is held; quarantine must not leak into the inbox listing", sub.ID)
				}
			}
		})
	}
}

// TestListSubmissionsFilteredPopulatesTheWholeStruct. AGENTS.md §5: a query
// selecting a subset of the columns returns a value whose other fields are
// silently zero, which shipped a screen reading score 0 beside a breakdown
// summing to 11.
func TestListSubmissionsFilteredPopulatesTheWholeStruct(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	sub := subFixture("s1", "f1", time.Now())
	sub.IP = "203.0.113.9"
	sub.SpamScore = 4
	sub.HeldThreshold = 6
	if err := s.CreateSubmission(sub); err != nil {
		t.Fatalf("CreateSubmission: %v", err)
	}

	got, err := s.ListSubmissionsFiltered("f1", ReadAny, AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsFiltered: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d submissions, want 1", len(got))
	}
	switch {
	case got[0].IP != "203.0.113.9":
		t.Errorf("IP = %q, want the stored value", got[0].IP)
	case got[0].SpamScore != 4:
		t.Errorf("SpamScore = %d, want 4", got[0].SpamScore)
	case got[0].HeldThreshold != 6:
		t.Errorf("HeldThreshold = %d, want 6", got[0].HeldThreshold)
	case !got[0].Notified:
		t.Error("Notified = false; an accepted submission defaults to notified")
	case got[0].Data["message"] != "s1":
		t.Errorf("Data = %v, want the decoded JSON", got[0].Data)
	case got[0].CreatedAt.IsZero():
		t.Error("CreatedAt is zero")
	}
}

// TestListSubmissionsFilteredAppliesReadInSQL is the regression test for a bug
// the review found: the read filter used to be applied by the caller, to the
// page LIMIT and OFFSET had already chosen.
//
// The shape that breaks is an inbox where every read submission sorts behind a
// full page of unread ones. Filtering afterwards then thins that page to
// nothing and reports "you have no read messages" — while a later offset
// returns them. Only pushing the filter into the query gets this right, and a
// single-page fixture would pass either way.
func TestListSubmissionsFilteredAppliesReadInSQL(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	base := time.Now().UTC().Truncate(time.Second)
	// One old read submission, then thirty newer unread ones on top of it.
	if err := s.CreateSubmission(subFixture("old-read", "f1", base.Add(-100*time.Hour))); err != nil {
		t.Fatalf("CreateSubmission: %v", err)
	}
	if err := s.MarkRead("old-read"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	for i := range 30 {
		id := fmt.Sprintf("unread-%02d", i)
		if err := s.CreateSubmission(subFixture(id, "f1", base.Add(-time.Duration(i)*time.Minute))); err != nil {
			t.Fatalf("CreateSubmission(%s): %v", id, err)
		}
	}

	// The default page size, which is what a client actually asks for.
	got, err := s.ListSubmissionsFiltered("f1", ReadRead, AllForms(), 25, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsFiltered: %v", err)
	}
	if len(got) != 1 || got[0].ID != "old-read" {
		t.Fatalf("read listing returned %d rows %v, want exactly old-read.\n"+
			"The read filter is being applied to a page that LIMIT already chose, "+
			"so a read submission behind a screenful of unread ones is invisible.",
			len(got), subIDs(got))
	}

	// And the complement still holds: the unread listing is unaffected by it.
	unread, err := s.ListSubmissionsFiltered("f1", ReadUnread, AllForms(), 25, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsFiltered: %v", err)
	}
	if len(unread) != 25 {
		t.Errorf("unread listing returned %d rows, want a full page of 25", len(unread))
	}
	for _, sub := range unread {
		if sub.Read {
			t.Errorf("submission %s is read but appeared in the unread listing", sub.ID)
		}
	}
}

// TestListSubmissionsFilteredRefusesAnUnknownFilter. The default branch must
// deny rather than widen: silently returning the whole inbox to a caller that
// asked for a subset is the failure this type exists to prevent.
func TestListSubmissionsFilteredRefusesAnUnknownFilter(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	if err := s.CreateSubmission(subFixture("s1", "f1", time.Now())); err != nil {
		t.Fatalf("CreateSubmission: %v", err)
	}

	for _, bad := range []ReadFilter{"", "READ", "unread ", "anything"} {
		got, err := s.ListSubmissionsFiltered("f1", bad, AllForms(), 10, 0)
		if err == nil {
			t.Errorf("ReadFilter(%q) was accepted and returned %d rows", bad, len(got))
		}
		if got != nil {
			t.Errorf("ReadFilter(%q) returned rows alongside an error", bad)
		}
	}
}

// subIDs is a helper shared by the listing tests. Named apart from search_test's
// ids, which does the same job for SearchResult.
func subIDs(subs []Submission) []string {
	out := make([]string, 0, len(subs))
	for _, s := range subs {
		out = append(out, s.ID)
	}
	return out
}
