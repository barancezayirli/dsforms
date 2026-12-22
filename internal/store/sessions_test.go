package store

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// sessionsOf counts a person's sessions, whether or not the person is there.
func sessionsOf(t *testing.T, s *Store, userID string) int {
	t.Helper()
	var n int
	if err := s.DB().QueryRow("SELECT COUNT(*) FROM sessions WHERE user_id = ?", userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestASessionIsMadeForThePasswordThatIsStored is F2-R1: a password is checked,
// something happens, and then the session is asked for.
func TestASessionIsMadeForThePasswordThatIsStored(t *testing.T) {
	t.Parallel()
	const first, second, third = "the first passphrase", "the second passphrase", "the third passphrase"
	change := func(t *testing.T, s *Store, u User, password string) {
		t.Helper()
		if err := s.UpdatePassword(u.ID, password); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(t *testing.T, s *Store, u User) {
		t.Helper()
		if err := s.DeleteUser(u.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		between func(t *testing.T, s *Store, ada User)
		made    bool
	}{
		{"nothing happens", func(*testing.T, *Store, User) {}, true},
		{"another person's password is changed", func(t *testing.T, s *Store, _ User) {
			admin, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			change(t, s, admin, second)
		}, true},
		{"another person is deleted", func(t *testing.T, s *Store, _ User) {
			admin, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			remove(t, s, admin)
		}, true},
		{"the password is changed", func(t *testing.T, s *Store, ada User) {
			change(t, s, ada, second)
		}, false},
		{"the password is changed twice", func(t *testing.T, s *Store, ada User) {
			change(t, s, ada, second)
			change(t, s, ada, third)
		}, false},
		{"the password is changed, and changed back", func(t *testing.T, s *Store, ada User) {
			change(t, s, ada, second)
			change(t, s, ada, first)
		}, false},
		{"the person is deleted", remove, false},
		{"the person is deleted, and another gets the name and the password", func(t *testing.T, s *Store, ada User) {
			remove(t, s, ada)
			if err := s.CreateUser("ada", first); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			if err := s.CreateUser("ada", first); err != nil {
				t.Fatal(err)
			}
			checked, err := s.CheckPassword("ada", first)
			if err != nil {
				t.Fatal(err)
			}

			tc.between(t, s, checked)
			token, err := s.CreateSession(checked, time.Hour)

			if tc.made {
				if err != nil {
					t.Fatalf("no session: %v", err)
				}
				if got, err := s.GetSession(token); err != nil || got != checked.ID {
					t.Errorf("the session is of %q, %v, want it signed in as %q", got, err, checked.ID)
				}
				return
			}
			if !errors.Is(err, ErrWrongPassword) || token != "" {
				t.Errorf("the answer is a session: %v, and %v; want no session and ErrWrongPassword", token != "", err)
			}
			var all int
			if err := s.DB().QueryRow("SELECT COUNT(*) FROM sessions").Scan(&all); err != nil {
				t.Fatal(err)
			}
			if all != 0 {
				t.Errorf("%d sessions are stored, want none", all)
			}
		})
	}
}

// TestTheNewPasswordMakesASession is F2-R1 the other way round: the change comes
// first, and what is checked after it counts.
func TestTheNewPasswordMakesASession(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	before, err := s.CheckPassword("admin", "admin")
	if err != nil {
		t.Fatal(err)
	}
	early := newSession(t, s, before)
	if err := s.UpdatePassword(before.ID, "newpassphrase"); err != nil {
		t.Fatal(err)
	}
	after, err := s.CheckPassword("admin", "newpassphrase")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetSession(newSession(t, s, after)); err != nil || got != before.ID {
		t.Errorf("F2-R1 the session of the new password: %q, %v, want it signed in", got, err)
	}
	if _, err := s.GetSession(early); err == nil {
		t.Error("F2-R1 the session made before the change is still signed in")
	}
}

// TestASessionNeedsACheckedPassword is F2-R1: a user nobody checked a password
// of, put together from an id, is not signed in.
func TestASessionNeedsACheckedPassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSession(User{ID: admin.ID, Username: "admin"}, time.Hour); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("F2-R1 a session for an id alone: %v, want ErrWrongPassword", err)
	}
	if n := sessionsOf(t, s, admin.ID); n != 0 {
		t.Errorf("F2-R1 %d sessions are stored, want none", n)
	}
}

// TestASessionThatCannotBeStoredIsNoWrongPassword is F2-R2: the reason is told.
func TestASessionThatCannotBeStoredIsNoWrongPassword(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reason string
		fail         func(s *Store) error
	}{
		{"the row is refused", "no room", func(s *Store) error {
			_, err := s.DB().Exec("CREATE TRIGGER refuse BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'no room'); END")
			return err
		}},
		{"the database is closed", "database is closed", (*Store).Close},
	} {
		t.Run("F2-R2 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			checked, err := s.CheckPassword("admin", "admin")
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.fail(s); err != nil {
				t.Fatal(err)
			}
			token, err := s.CreateSession(checked, time.Hour)
			if token != "" || err == nil || errors.Is(err, ErrWrongPassword) || !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("a session: %v, and %v; want none, and the database's own reason %q", token != "", err, tc.reason)
			}
		})
	}
}

// TestNoSessionOutlivesAChangeBesideIt is F2-R1 for every order the database
// can find: browsers that checked the old password ask for sessions while the
// password is changed through another connection, as a command does, or while
// the person is deleted. When all are done, no session is left.
//
// Each browser goes on until one of its tries began after the change was
// stored, so there is always one on each side of it. The rounds are what
// makes one fall in the middle.
func TestNoSessionOutlivesAChangeBesideIt(t *testing.T) {
	t.Parallel()
	const rounds, browsers = 5, 3
	const limit = time.Minute
	for _, tc := range []struct {
		name   string
		change func(s *Store, userID string) error
	}{
		{"the password is changed", func(s *Store, userID string) error { return s.UpdatePassword(userID, "the second passphrase") }},
		{"the person is deleted", (*Store).DeleteUser},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "beside.db")
			var stores [2]*Store
			for i := range stores {
				s, err := New(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { s.Close() })
				stores[i] = s
			}
			server, command := stores[0], stores[1]
			deadline := time.Now().Add(limit)

			for round := range rounds {
				name := "ada" + strings.Repeat("a", round)
				if err := server.CreateUser(name, "the first passphrase"); err != nil {
					t.Fatal(err)
				}
				checked, err := server.CheckPassword(name, "the first passphrase")
				if err != nil {
					t.Fatal(err)
				}

				var made atomic.Int64
				var changed atomic.Bool
				var all sync.WaitGroup
				for range browsers {
					all.Go(func() {
						for {
							last := changed.Load()
							_, err := server.CreateSession(checked, time.Hour)
							switch {
							case isBusy(err): // It never began, so it is tried again.
								last = false
							case err == nil && last:
								t.Error("a session was made after the change was stored")
							case err == nil:
								made.Add(1)
							case !errors.Is(err, ErrWrongPassword):
								t.Errorf("a session was refused with %v, want ErrWrongPassword", err)
							}
							if last || t.Failed() {
								return
							}
							if time.Now().After(deadline) {
								t.Errorf("waited %s for the change to be stored: %d sessions made", limit, made.Load())
								return
							}
						}
					})
				}
				all.Go(func() {
					defer changed.Store(true)
					err := tc.change(command, checked.ID)
					for isBusy(err) && time.Now().Before(deadline) {
						err = tc.change(command, checked.ID)
					}
					if err != nil {
						t.Errorf("the change: %v", err)
					}
				})
				all.Wait()

				if n := sessionsOf(t, server, checked.ID); n != 0 {
					t.Errorf("round %d: %d sessions of the old password are left, want none", round, n)
				}
				if t.Failed() {
					return
				}
			}
		})
	}
}
