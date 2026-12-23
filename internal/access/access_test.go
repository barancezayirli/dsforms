package access

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/underway"
	"golang.org/x/crypto/bcrypt"
)

// New opens the data file at path as far as people need it, making it when it is not
// there. path can be an address with options.
func New(path string) (*Accounts, error) {
	name, _, _ := sqlfile.Parse(path)
	if err := dbconn.Create(name); err != nil {
		return nil, err
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(Migrate(db), FirstAdmin(db)); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return In(db), nil
}

// onFile are people in a real file, as production has them: WAL and a pool of
// connections. In memory everything stands in line for one connection, so that
// cannot show what concurrent requests do to each other.
func onFile(t *testing.T) *Accounts {
	t.Helper()
	s, err := New(filepath.Join(t.TempDir(), "people.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// besideAnother are people in a file, and the turn to write to it, which another program has.
func besideAnother(t *testing.T) (s *Accounts, takes func() *sql.Tx) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beside.db")
	var both [2]*Accounts
	for i := range both {
		one, err := New(path)
		if err != nil {
			t.Fatal(err)
		}
		one.Work = &underway.Work{}
		t.Cleanup(func() {
			one.Close()
			until(t, "the connections are closed", func() (any, bool) { n := one.db.Stats().OpenConnections; return n, n == 0 })
		})
		both[i] = one
	}
	return both[0], func() *sql.Tx {
		t.Helper()
		turn, err := both[1].db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = turn.Rollback() }) // after Commit it does nothing
		return turn
	}
}

// until waits for what has to come, and says what it saw last when it does not.
func until(t *testing.T, what string, is func() (saw any, ok bool)) {
	t.Helper()
	const patience = 20 * time.Second // a write waits for longer
	for deadline := time.Now().Add(patience); ; time.Sleep(time.Millisecond) {
		saw, ok := is()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("after %s it is not so that %s: %v", patience, what, saw)
		}
	}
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
