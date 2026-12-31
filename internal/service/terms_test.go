package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// What an account accepted is kept for each version (T65 of phase 6): the row of before stays beside that of the new terms,
// so that going back to the terms before asks nobody (LCH-R5).

// TestEachVersionThatSomebodyAcceptedHasItsRow, in a database from before too, whose rows are all there after it.
func TestEachVersionThatSomebodyAcceptedHasItsRow(t *testing.T) { // LCH-R5
	t.Parallel()
	for what, opens := range map[string]func(t *testing.T) *world{
		"a new service": func(t *testing.T) *world {
			w := newWorld(t)
			w.account("ada")
			w.account("ben")
			return w
		},
		"a service of phase 2": func(t *testing.T) *world {
			w := ofPhase2(t)
			w.Main = w.opened()
			t.Cleanup(func() { w.Close() })
			return w
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := opens(t)
			count := func(where string, args ...any) (n int) {
				t.Helper()
				w.must(w.DB().QueryRow("SELECT count(*) FROM terms_accepted WHERE "+where, args...).Scan(&n))
				return n
			}
			var people int
			w.must(w.DB().QueryRow("SELECT count(*) FROM users").Scan(&people))
			if n := count("version = '2027-01'"); n != people || n < 2 {
				t.Fatalf("LCH-R5 of %d accounts %d have what they accepted before", people, n)
			}
			var who string
			w.must(w.DB().QueryRow("SELECT id FROM users ORDER BY id LIMIT 1").Scan(&who))
			accepts := func(version string) error {
				_, err := w.DB().Exec("INSERT INTO terms_accepted (user_id, version, accepted_at) VALUES (?, ?, '2027-06-01 12:00:00')", who, version)
				return err
			}
			if err := accepts("2027-06-01"); err != nil {
				t.Fatalf("LCH-R5 a second version can't be kept beside the first: %v", err)
			}
			if err := accepts("2027-06-01"); err == nil {
				t.Error("LCH-R5 one version is kept twice for one person")
			}
			// Another start leaves it as it is.
			again, err := service.Open(w.dir)
			w.must(err)
			w.must(again.Close())
			if n := count("user_id = ?", who); n != 2 {
				t.Errorf("LCH-R5 after a start they accepted %d versions, want both", n)
			}
			// Nobody has an account without one, and nothing stays of who is gone.
			if _, err := w.DB().Exec("INSERT INTO users (id, username, password, is_default_password) VALUES ('zz', 'zz@x.example', 'x', 0)"); err == nil {
				t.Error("ORG-AC2 there is an account that accepted nothing")
			}
			if _, err := w.DB().Exec("DELETE FROM members WHERE user_id = ?", who); err == nil {
				if _, err := w.DB().Exec("DELETE FROM users WHERE id = ?", who); err == nil && count("user_id = ?", who) != 0 {
					t.Error("PAY-AC39 what somebody accepted stays after their account")
				}
			}
		})
	}
}
