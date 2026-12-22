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
	// Each is what happens while the write waits for its turn.
	whiles := map[string]func(s *Store, path string) error{
		"the pool is closed": func(s *Store, _ string) error { return s.DB().Close() },
		"what waits is dropped": func(s *Store, _ string) error {
			conn, err := s.DB().Conn(context.Background())
			if err != nil {
				return err
			}
			defer conn.Close()
			return conn.Raw(func(c any) error { c.(interface{ DropWaiting() }).DropWaiting(); return nil })
		},
		"the file is removed": func(_ *Store, path string) error { return os.Remove(path) },
	}
	for why, meanwhile := range whiles {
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
				pool := s.DB()
				ended := make(chan error, 1)
				go func() { ended <- write(s) }()
				for deadline := time.Now().Add(20 * time.Second); pool.Stats().InUse == 0; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("after 20 seconds the write has no connection")
					}
				}
				if err := meanwhile(s, path); err != nil {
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
