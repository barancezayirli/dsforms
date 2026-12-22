package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAWriteThatWaitedAcrossAReplacementIsRefused is F3, for each way a write is
// made: by itself, in a transaction, and as a statement that gives its rows back.
func TestAWriteThatWaitedAcrossAReplacementIsRefused(t *testing.T) {
	t.Parallel()
	writes := map[string]func(s *Store) error{
		"one statement": func(s *Store) error { return s.CreateForm(Form{ID: "late", Name: "Late"}) },
		"a transaction": func(s *Store) error {
			return s.CreateHeldSubmission(Submission{ID: "late", FormID: "kept", RawData: `{}`}, 8, 6, nil)
		},
		"a statement with rows": func(s *Store) error {
			_, err := s.RestoreSubmission("held")
			return err
		},
	}
	drop := func(s *Store) error {
		conn, err := s.DB().Conn(context.Background())
		if err != nil {
			return err
		}
		defer conn.Close()
		return conn.Raw(func(c any) error { c.(interface{ DropWaiting() }).DropWaiting(); return nil })
	}
	// What happens before the write begins, and while it waits for its turn.
	type happens struct {
		before, meanwhile func(s *Store, path string) error
	}
	nothing := func(*Store, string) error { return nil }
	for why, then := range map[string]happens{
		"what waits is dropped": {nothing, func(s *Store, _ string) error { return drop(s) }},
		"a restore closes the pool": {
			func(s *Store, _ string) error { return drop(s) },
			func(s *Store, _ string) error { return s.DB().Close() },
		},
		"the file is removed": {nothing, func(_ *Store, path string) error { return os.Remove(path) }},
	} {
		for what, write := range writes {
			t.Run(why+", "+what, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "own.db")
				s, err := New(path)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				if err := s.CreateForm(Form{ID: "kept", Name: "Kept"}); err != nil {
					t.Fatal(err)
				}
				if err := s.CreateHeldSubmission(Submission{ID: "held", FormID: "kept", RawData: `{}`}, 8, 6, nil); err != nil {
					t.Fatal(err)
				}
				other, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				turn, err := other.DB().Begin()
				if err != nil {
					t.Fatal(err)
				}
				defer turn.Rollback() //nolint:errcheck // the second time it does nothing
				if err := then.before(s, path); err != nil {
					t.Fatal(err)
				}
				pool := s.DB()
				ended := make(chan error, 1)
				go func() { ended <- write(s) }()
				for deadline := time.Now().Add(20 * time.Second); pool.Stats().InUse == 0; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("after 20 seconds the write has no connection")
					}
				}
				if err := then.meanwhile(s, path); err != nil {
					t.Fatal(err)
				}
				if err := turn.Rollback(); err != nil {
					t.Fatal(err)
				}
				select {
				case err = <-ended:
				case <-time.After(time.Minute):
					t.Fatal("after a minute the write has not ended")
				}
				if err == nil {
					t.Error("F3 the write was said to be done")
				}
				var late int
				if err := other.DB().QueryRow("SELECT (SELECT count(*) FROM forms WHERE id = 'late') + " +
					"(SELECT count(*) FROM submissions WHERE id = 'late' OR id = 'held' AND is_held = 0)").Scan(&late); err != nil {
					// With the file removed there is no new connection to look with.
					if why != "the file is removed" {
						t.Fatal(err)
					}
				}
				if late != 0 {
					t.Error("F3 the write is in the database all the same")
				}
			})
		}
	}
}

// TestAWriteThatBeginsAsARestoreClosesThePoolIsRefused is F3: the restore has let
// go of the turn and not yet closed the pool. A write that begins then waits for
// that, and is not committed into the file that is about to be set aside.
func TestAWriteThatBeginsAsARestoreClosesThePoolIsRefused(t *testing.T) {
	t.Parallel()
	s, err := New(filepath.Join(t.TempDir(), "own.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pool := s.DB()
	conn, err := pool.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Raw(func(c any) error { c.(interface{ DropWaiting() }).DropWaiting(); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- s.CreateForm(Form{ID: "late", Name: "Late"}) }()
	for deadline := time.Now().Add(20 * time.Second); pool.Stats().InUse == 0 && len(ended) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("after 20 seconds the write has no connection")
		}
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-ended:
	case <-time.After(time.Minute):
		t.Fatal("after a minute the write has not ended")
	}
	if err == nil {
		t.Error("F3 the write was said to be done")
	}
}
