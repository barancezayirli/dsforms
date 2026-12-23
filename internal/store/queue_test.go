package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
)

// The queue of writers itself is tested in dbconn. Here is what the store makes of it:
// whatever is written to a file goes through one pool, and that has one queue.

// aRushedStore is one whose writes wait only a moment for their turn.
func aRushedStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "queue.db")
	dataFile(t, path, "f")
	dbfail.WatchFile(t, path).Wait(50)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// stoodInLine says whether a write gave up in the queue: it never asked SQLite, so there is
// no code of it in the error. One that went round the queue has met SQLite's own lock.
func stoodInLine(err error) bool {
	var coded interface{ Code() int }
	return dbconn.Busy(err) && !errors.As(err, &coded)
}

// TestPeopleAndMessagesStandInOneQueue: a file has one queue of writers, whoever writes.
// With one for people beside it, a sign-in in a rush of messages would ask SQLite at the
// same moment as a message, and luck would say who is refused.
func TestPeopleAndMessagesStandInOneQueue(t *testing.T) { // ORG-AC29
	t.Parallel()
	s := aRushedStore(t)
	u, err := s.CheckPassword("admin", "admin")
	if err != nil {
		t.Fatal(err)
	}
	writes := []struct {
		what  string
		write func() error
	}{
		{"a message", func() error {
			return second(s.TakeSubmission(Submission{ID: "m", FormID: "f", RawData: `{}`}, NoLimit()))
		}},
		{"a sign-in", func() error { return second(s.CreateSession(u, time.Hour)) }},
		{"a token", func() error { return third(s.CreateAPIToken(u.ID, "phone", []string{"read"}, nil, 0)) }},
		{"an app", func() error {
			return second(s.CreateOAuthClient("Assistant", []string{"https://app.example/back"}, []string{"authorization_code"}))
		}},
		{"a person", func() error { return s.CreateUser("ada", "a long password") }},
		{"a new password", func() error { return s.UpdatePassword(u.ID, "a long password") }}, // in a transaction
	}
	first, err := s.DB().Begin() // a write of the program itself is the first in the queue
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback() //nolint:errcheck // it is rolled back below
	for _, w := range writes {
		if err := w.write(); !stoodInLine(err) {
			t.Errorf("ORG-AC29 %s, while the program writes, answers %v; want that it stood in the queue", w.what, err)
		}
	}
	if err := first.Rollback(); err != nil {
		t.Fatal(err)
	}
	for _, w := range writes {
		if err := w.write(); err != nil {
			t.Errorf("ORG-AC29 %s, when it is its turn: %v", w.what, err)
		}
	}

	// The use of a token tells nobody how it went. But it takes a connection of the pool,
	// and where there is one alone and somebody has it, the pool counts who waits for it.
	s.DB().SetMaxOpenConns(1)
	only, err := s.DB().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer only.Close()
	before := s.DB().Stats().WaitCount
	s.TouchAPITokenLater("laptop")
	for deadline := time.Now().Add(20 * time.Second); s.DB().Stats().WaitCount == before; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("ORG-AC29 after 20 seconds the use of a token has not asked the store's pool for a connection")
		}
	}
}

// TestAMessageIsRestoredInItsTurn is F3: it is a write that gives its row back, and
// stands in the queue like any other.
func TestAMessageIsRestoredInItsTurn(t *testing.T) {
	t.Parallel()
	s := aRushedStore(t)
	if _, err := s.TakeHeldSubmission(Submission{ID: "held", FormID: "f", RawData: `{}`}, 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}
	first, err := s.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback() //nolint:errcheck // it is rolled back below
	if _, err := s.ReleaseHeld([]string{"held"}, NoLimit()); !stoodInLine(err) {
		t.Errorf("F3 while another write has the turn it answers %v; want that it stood in the queue", err)
	}
	if err := first.Rollback(); err != nil {
		t.Fatal(err)
	}
	got, err := s.ReleaseHeld([]string{"held"}, NoLimit())
	if err != nil {
		t.Fatalf("F3 when it is its turn: %v", err)
	}
	if len(got.In) != 1 || got.In[0].ID != "held" || got.In[0].FormID != "f" || got.In[0].IsHeld {
		t.Errorf("F3 it gives back %+v", got)
	}
	if again, err := s.ReleaseHeld([]string{"held"}, NoLimit()); err != nil || len(again.In) != 0 {
		t.Errorf("F3 restored a second time it gives back %+v, %v; want nothing", again, err)
	}
	if _, err := s.GetHeldSubmission("held"); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrSubmissionGone) {
		t.Errorf("F3 asked for as a held one it says %v", err)
	}
}
