package access

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// sessionsOf counts a person's sessions, whether or not the person is there.
func sessionsOf(t *testing.T, s *Accounts, userID string) int {
	t.Helper()
	var n int
	if err := s.DB().QueryRow("SELECT COUNT(*) FROM sessions WHERE user_id = ?", userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const firstPassword, secondPassword, thirdPassword = "the first passphrase", "the second passphrase", "the third passphrase"

// overtaken is what can happen between the check of ada's first password and
// what is asked for with it. stands is whether that is still the stored one,
// and works the password that signs ada in afterwards, if one does.
var overtaken = []struct {
	name   string
	happen func(t *testing.T, s *Accounts, ada User)
	stands bool
	works  string
}{
	{"nothing happens", func(*testing.T, *Accounts, User) {}, true, firstPassword},
	{"another person's password is changed", func(t *testing.T, s *Accounts, _ User) {
		setPassword(t, s, adminOf(t, s), secondPassword)
	}, true, firstPassword},
	{"another person is deleted", func(t *testing.T, s *Accounts, _ User) {
		remove(t, s, adminOf(t, s))
	}, true, firstPassword},
	{"the password is changed", func(t *testing.T, s *Accounts, ada User) {
		setPassword(t, s, ada, secondPassword)
	}, false, secondPassword},
	{"the password is changed twice", func(t *testing.T, s *Accounts, ada User) {
		setPassword(t, s, ada, secondPassword)
		setPassword(t, s, ada, thirdPassword)
	}, false, thirdPassword},
	{"the password is changed, and changed back", func(t *testing.T, s *Accounts, ada User) {
		setPassword(t, s, ada, secondPassword)
		setPassword(t, s, ada, firstPassword)
	}, false, firstPassword},
	{"the person is deleted", func(t *testing.T, s *Accounts, ada User) { remove(t, s, ada) }, false, ""},
	{"the person is deleted, and another gets the name and the password", func(t *testing.T, s *Accounts, ada User) {
		remove(t, s, ada)
		if err := s.CreateUser("ada", firstPassword); err != nil {
			t.Fatal(err)
		}
	}, false, firstPassword},
}

func adminOf(t *testing.T, s *Accounts) User {
	t.Helper()
	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	return admin
}

func setPassword(t *testing.T, s *Accounts, u User, password string) {
	t.Helper()
	if err := s.UpdatePassword(u.ID, password); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, s *Accounts, u User) {
	t.Helper()
	if err := s.DeleteUser(u.ID); err != nil {
		t.Fatal(err)
	}
}

// mustCheck is the user a right password gives.
func mustCheck(t *testing.T, s *Accounts, username, password string) User {
	t.Helper()
	u, err := s.CheckPassword(username, password)
	if err != nil {
		t.Fatalf("%s with %q: %v", username, password, err)
	}
	return u
}

// TestASessionIsMadeForThePasswordThatIsStored is F2-R1: a password is checked,
// something happens, and then the session is asked for.
func TestASessionIsMadeForThePasswordThatIsStored(t *testing.T) {
	t.Parallel()
	for _, tc := range overtaken {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			if err := s.CreateUser("ada", firstPassword); err != nil {
				t.Fatal(err)
			}
			checked := mustCheck(t, s, "ada", firstPassword)

			tc.happen(t, s, checked)
			token, err := s.CreateSession(checked, time.Hour)

			if tc.stands {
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

// TestAPasswordIsChangedForTheOneThatIsStored is F2-R1: a password is checked,
// something happens, and then the new one is to be stored. Whoever was first
// keeps their password, and the sessions they opened with it.
func TestAPasswordIsChangedForTheOneThatIsStored(t *testing.T) {
	t.Parallel()
	const mine = "my own new passphrase"
	for _, tc := range overtaken {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			if err := s.CreateUser("ada", firstPassword); err != nil {
				t.Fatal(err)
			}
			checked := mustCheck(t, s, "ada", firstPassword)

			tc.happen(t, s, checked)
			var open string
			if tc.works != "" {
				open = newSession(t, s, mustCheck(t, s, "ada", tc.works))
			}
			changed, err := s.ChangePassword(checked, mine)

			if tc.stands {
				if err != nil {
					t.Fatalf("the password is not changed: %v", err)
				}
				if changed.ID != checked.ID || changed.Username != "ada" || changed.IsDefaultPassword {
					t.Errorf("the answer is %+v, want ada", changed)
				}
				if _, err := s.GetSession(open); err == nil {
					t.Error("the session from before the change is still signed in")
				}
				// What it returns stands for the new password, with no second check.
				if got, err := s.GetSession(newSession(t, s, changed)); err != nil || got != checked.ID {
					t.Errorf("a session for the answer is of %q, %v, want it signed in as %q", got, err, checked.ID)
				}
				if again := mustCheck(t, s, "ada", mine); again != changed {
					t.Errorf("the answer is %+v, and the stored person %+v", changed, again)
				}
				if _, err := s.CheckPassword("ada", firstPassword); !errors.Is(err, ErrWrongPassword) {
					t.Errorf("the password from before the change: %v, want ErrWrongPassword", err)
				}
				return
			}
			if !errors.Is(err, ErrWrongPassword) || changed != (User{}) {
				t.Errorf("the answer is %+v and %v, want nobody and ErrWrongPassword", changed, err)
			}
			if _, err := s.CheckPassword("ada", mine); !errors.Is(err, ErrWrongPassword) {
				t.Errorf("the refused password signs in: %v", err)
			}
			if tc.works == "" {
				return
			}
			now := mustCheck(t, s, "ada", tc.works)
			if got, err := s.GetSession(open); err != nil || got != now.ID {
				t.Errorf("the session opened in between: %q, %v, want it signed in as %q", got, err, now.ID)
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
// of, put together from an id, is not signed in and gets no new password.
func TestASessionNeedsACheckedPassword(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	alone := User{ID: admin.ID, Username: "admin"}
	if _, err := s.CreateSession(alone, time.Hour); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("F2-R1 a session for an id alone: %v, want ErrWrongPassword", err)
	}
	if _, err := s.ChangePassword(alone, "newpassphrase"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("F2-R1 a new password for an id alone: %v, want ErrWrongPassword", err)
	}
	mustCheck(t, s, "admin", "admin")
	if n := sessionsOf(t, s, admin.ID); n != 0 {
		t.Errorf("F2-R1 %d sessions are stored, want none", n)
	}
}

// TestASessionThatCannotBeStoredIsNoWrongPassword is F2-R2: the reason is told.
func TestASessionThatCannotBeStoredIsNoWrongPassword(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reason string
		fail         func(s *Accounts) error
	}{
		{"the row is refused", "no room", func(s *Accounts) error {
			_, err := s.DB().Exec("CREATE TRIGGER refuse BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'no room'); END")
			return err
		}},
		{"the database is closed", "database is closed", (*Accounts).Close},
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

// twoConnections are the server and a command, on one database file.
func twoConnections(t *testing.T) (server, command *Accounts) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beside.db")
	var stores [2]*Accounts
	for i := range stores {
		s, err := New(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		stores[i] = s
	}
	return stores[0], stores[1]
}

// TestTheOtherChangeStandsBesideThePage is F2-R1 for every order the database
// can find: browsers that checked one password each ask for a new one, while a
// command, through another connection, sets one of its own or deletes the
// person. The command asks nothing, so what it did is what is left; and of the
// browsers, at most the first is told that its password was stored.
func TestTheOtherChangeStandsBesideThePage(t *testing.T) {
	t.Parallel()
	const rounds, browsers = 15, 3
	const limit = time.Minute
	const theirs = "the passphrase of the command"
	for _, tc := range []struct {
		name  string
		other func(s *Accounts, userID string) error
		works bool
	}{
		{"the command sets a password", func(s *Accounts, userID string) error { return s.UpdatePassword(userID, theirs) }, true},
		{"the command deletes the person", (*Accounts).DeleteUser, false},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			server, command := twoConnections(t)
			deadline := time.Now().Add(limit)
			for round := range rounds {
				name := "ada" + strings.Repeat("a", round)
				if err := server.CreateUser(name, firstPassword); err != nil {
					t.Fatal(err)
				}
				checked := mustCheck(t, server, name, firstPassword)

				var stored atomic.Int64
				var all sync.WaitGroup
				start := make(chan struct{})
				for n := range browsers {
					all.Go(func() {
						<-start
						changed, err := server.ChangePassword(checked, fmt.Sprintf("the passphrase of browser %d", n))
						for dbconn.Busy(err) && time.Now().Before(deadline) {
							changed, err = server.ChangePassword(checked, fmt.Sprintf("the passphrase of browser %d", n))
						}
						if err == nil {
							stored.Add(1)
							_, err = server.CreateSession(changed, time.Hour)
							for dbconn.Busy(err) && time.Now().Before(deadline) {
								_, err = server.CreateSession(changed, time.Hour)
							}
						}
						if err != nil && !errors.Is(err, ErrWrongPassword) {
							t.Errorf("browser %d: %v, want it done or ErrWrongPassword", n, err)
						}
					})
				}
				all.Go(func() {
					<-start
					err := tc.other(command, checked.ID)
					for dbconn.Busy(err) && time.Now().Before(deadline) {
						err = tc.other(command, checked.ID)
					}
					if err != nil {
						t.Errorf("the command: %v", err)
					}
				})
				close(start)
				all.Wait()

				if n := stored.Load(); n > 1 {
					t.Errorf("round %d: %d browsers were told that their password was stored, want one at most", round, n)
				}
				if _, err := server.CheckPassword(name, theirs); (err == nil) != tc.works {
					t.Errorf("round %d: the password of the command: %v, want it to sign in: %v", round, err, tc.works)
				}
				if n := sessionsOf(t, server, checked.ID); n != 0 {
					t.Errorf("round %d: %d sessions are left, want none", round, n)
				}
				if t.Failed() {
					return
				}
			}
		})
	}
}

// TestNoSessionOutlivesAChangeBesideIt is F2-R1 for every order the database
// can find: browsers that checked the old password ask for sessions while the
// password is changed through another connection, as a command does, or while
// the person is deleted. When all are done, no session is left.
//
// The change waits for the first session, and each browser goes on until one of
// its tries began after the change was stored, so there is always one on each
// side of it. The rounds are what makes one fall in the middle.
func TestNoSessionOutlivesAChangeBesideIt(t *testing.T) {
	t.Parallel()
	const rounds, browsers = 5, 3
	const limit = time.Minute
	for _, tc := range []struct {
		name   string
		change func(s *Accounts, userID string) error
	}{
		{"the password is changed", func(s *Accounts, userID string) error { return s.UpdatePassword(userID, "the second passphrase") }},
		{"the person is deleted", (*Accounts).DeleteUser},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			server, command := twoConnections(t)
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
				first := make(chan struct{})
				isFirst := sync.OnceFunc(func() { close(first) })
				for range browsers {
					all.Go(func() {
						for {
							last := changed.Load()
							_, err := server.CreateSession(checked, time.Hour)
							switch {
							case dbconn.Busy(err): // It never began, so it is tried again.
								last = false
							case err == nil && last:
								t.Error("a session was made after the change was stored")
							case err == nil:
								made.Add(1)
								isFirst()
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
					select {
					case <-first:
					case <-time.After(time.Until(deadline)):
						t.Errorf("waited %s for the first session, and none was made", limit)
						return
					}
					err := tc.change(command, checked.ID)
					for dbconn.Busy(err) && time.Now().Before(deadline) {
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
