package access

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/barancezayirli/formward/internal/dbconn"
	"golang.org/x/crypto/bcrypt"
	"modernc.org/sqlite"
)

// New opens the data file at path as far as people need it, making it when it is not
// there.
func New(path string) (*Accounts, error) {
	if err := dbconn.Create(path); err != nil {
		return nil, err
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return nil, err
	}
	if err := Migrate(db); err != nil {
		return nil, err
	}
	if err := FirstAdmin(db); err != nil {
		return nil, err
	}
	return In(db), nil
}

func mustNew(t *testing.T) *Accounts {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // every connection to it has a memory of its own
	t.Cleanup(func() { db.Close() })
	if err := errors.Join(Migrate(db), FirstAdmin(db)); err != nil {
		t.Fatal(err)
	}
	return In(db)
}

// Close and DB are what a test asks of the database behind the people.
func (s *Accounts) Close() error { return s.db.Close() }

func (s *Accounts) DB() *sql.DB { return s.db }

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

// isBusy reports SQLITE_BUSY: the write lock was not free within busy_timeout.
// By the driver's error type and code rather than its text, through whatever
// wrapping the store added.
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == 5 // SQLITE_BUSY
}
