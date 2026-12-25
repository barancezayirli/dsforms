package access

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
)

// Somebody deletes their own account (T30 of phase 3), and what a shared database says in
// trouble. What else goes with an account is in internal/service/deleting_test.go.

const herPassword = "a long passphrase"

func mustUser(t *testing.T, s *Accounts, name string) User {
	t.Helper()
	u, err := CreateUserWith(s, name, herPassword, time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func deletes(s *Accounts, u User) error {
	return dbconn.Write(s.conn(), "delete own account", func(tx *sql.Tx) error { return DeleteChecked(tx, u) })
}

// TestWhoeverDeletesTheirAccountHadThePasswordOfNow: it may be changed between the question and
// the write, by whoever took the account back. The last one of a service can go too.
func TestWhoeverDeletesTheirAccountHadThePasswordOfNow(t *testing.T) { // PAY-AC38, PAY-AC39
	t.Parallel()
	s := sharedDB(t)
	ada, ben := mustUser(t, s, "ada@people.example"), mustUser(t, s, "ben@people.example")
	checked, err := s.CheckPassword("ada@people.example", herPassword)
	if err != nil {
		t.Fatal(err)
	}
	// The same password chosen anew is another one: whoever has the old page open has an old answer.
	if err := s.UpdatePassword(ada.ID, herPassword); err != nil {
		t.Fatal(err)
	}
	if err := deletes(s, checked); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("PAY-AC38 with a password that was changed meanwhile it says %v, want that it is wrong", err)
	}
	if _, err := s.GetUserByID(ada.ID); err != nil {
		t.Errorf("PAY-AC38 it was refused, and the account is not there: %v", err)
	}
	if checked, err = s.CheckPassword("ada@people.example", herPassword); err != nil {
		t.Fatal(err)
	}
	if err := deletes(s, checked); err != nil {
		t.Fatalf("PAY-AC38 with the right password: %v", err)
	}
	if err := deletes(s, checked); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrWrongPassword) {
		t.Errorf("PAY-AC38 pressed twice, the second says %v, want that there is none", err)
	}
	if _, err := s.CheckPassword("ada@people.example", herPassword); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("PAY-AC39 afterwards signing in says %v, as for one that never was", err)
	}
	if people, err := s.ListUsers(); err != nil || len(people) != 1 || people[0].ID != ben.ID {
		t.Errorf("PAY-AC38 there are %v, %v; want ben alone", people, err)
	}
	if err := deletes(s, ben); err != nil {
		t.Errorf("PAY-AC38 the last account of a service: %v", err)
	}
	again := mustUser(t, s, "ada@people.example")
	if again.ID == ada.ID {
		t.Error("PAY-AC39 somebody who signs up with that address again is given the old account")
	}
}

// TestTheMarkOfAnAccountIsOfItsPasswordOfNow: a page that was signed for one is good for no
// other account and for no later password, and the password itself is not told.
func TestTheMarkOfAnAccountIsOfItsPasswordOfNow(t *testing.T) { // PAY-AC38
	t.Parallel()
	s := sharedDB(t)
	ada, ben := mustUser(t, s, "ada@people.example"), mustUser(t, s, "ben@people.example")
	mark := func(id string) string {
		t.Helper()
		u, err := s.GetUserByID(id)
		if err != nil {
			t.Fatal(err)
		}
		return u.Marked(func(text string) string {
			if strings.Contains(text, herPassword) {
				t.Errorf("PAY-AC38 the password itself is given to be signed: %q", text)
			}
			return "signed:" + text
		})
	}
	first := mark(ada.ID)
	if !strings.HasPrefix(first, "signed:") {
		t.Errorf("PAY-AC38 what comes out was not signed: %q", first)
	}
	if again := mark(ada.ID); again != first {
		t.Errorf("PAY-AC38 it is %q and then %q, with nothing changed", first, again)
	}
	if mark(ben.ID) == first {
		t.Error("PAY-AC38 two people have one mark")
	}
	if err := s.UpdatePassword(ada.ID, herPassword); err != nil {
		t.Fatal(err)
	}
	if mark(ada.ID) == first {
		t.Error("PAY-AC38 the same password chosen anew has the mark of the old one")
	}
}

// inShared is a shared database with something in every table, and what is asked of it beside the
// methods of an install.
func inShared(t *testing.T) (*Accounts, map[string]dbfail.Method[*Accounts]) {
	t.Helper()
	s := sharedDB(t)
	ada, ben := mustUser(t, s, "ada@people.example"), mustUser(t, s, "ben@people.example")
	acme := Of(s, "acme")
	client := newClient(t, s)
	accept := func(AuthCode) bool { return true }
	spent := newCode(t, acme, client, ada.ID, []string{"f1"})
	pair, err := acme.ExchangeAuthCode(spent, accept)
	if err != nil {
		t.Fatal(err)
	}
	code := newCode(t, acme, client, ada.ID, []string{"f1"})
	if _, err := RegisterFrom(s, "203.0.113.9", "Old", backTo, nil, 9, 9); err != nil { // nobody let it in
		t.Fatal(err)
	}
	kept := func(what string, do func(tx *sql.Tx) error) func(*Accounts) error {
		return func(*Accounts) error { return dbconn.Write(s.conn(), what, do) }
	}
	writes := map[string]func(*Accounts) error{
		"deleting one's account": func(*Accounts) error { return deletes(s, ada) },
		"making a user with more": func(*Accounts) error {
			return second(CreateUserWith(s, "eve@people.example", herPassword, time.Now(), func(tx *sql.Tx, id string) error {
				_, err := tx.Exec("INSERT INTO oauth_looks (client_id, user_id, until) VALUES (?, ?, '2027-01-01 00:00:00')", client.ID, id)
				return err
			}))
		},
		"making a token":    func(*Accounts) error { return third(acme.CreateAPIToken(ada.ID, "Phone", []string{"read"}, nil, 0)) },
		"exchanging a code": func(*Accounts) error { return second(acme.ExchangeAuthCode(code, accept)) },
		"renewing access":   func(*Accounts) error { return second(acme.RefreshGrant(pair.Refresh, client.ID)) },
		"registering an app where another makes room": func(*Accounts) error {
			return second(RegisterFrom(s, "203.0.113.9", "New", backTo, nil, 1, 9))
		},
		"registering an app where one of another place does": func(*Accounts) error {
			return second(RegisterFrom(s, "198.51.100.1", "New", backTo, nil, 9, 1))
		},
		"opening the question of an app": func(*Accounts) error {
			return LookedAt(s, client.ID, ben.ID, time.Now().Add(time.Minute))
		},
		"ending an app": func(*Accounts) error { return second(acme.RevokeOAuthGrant(ada.ID, pair.GrantID)) },
	}
	all := map[string]dbfail.Method[*Accounts]{
		"whose a token is": {Ask: func(*Accounts) error { return third(TokenAndOrganization(s, pair.Access)) }},
		"reading a user in a write": {Ask: kept("read", func(tx *sql.Tx) error {
			u, err := UserIn(tx, ben.ID)
			if err == nil && u.Username != "ben@people.example" {
				return fmt.Errorf("it is %q", u.Username)
			}
			return err
		})},
	}
	for what, ask := range writes {
		all[what] = dbfail.Method[*Accounts]{Ask: ask, Writes: true}
	}
	return s, all
}

// TestWhatASharedDatabaseCanNotGiveIsAnError: whichever query is refused, it says so with the
// reason, never that something isn't there or that a password is wrong, and nothing of the write
// is kept.
func TestWhatASharedDatabaseCanNotGiveIsAnError(t *testing.T) { // T15-AC2, PAY-AC38, ORG-AC15
	t.Parallel()
	s, all := inShared(t)
	dbfail.Refused(t, s.DB(), s, all)
}

// TestAWriteOfASharedDatabaseThatFailsHalfWayKeepsNothing: SQLite refuses to change one of its
// tables.
func TestAWriteOfASharedDatabaseThatFailsHalfWayKeepsNothing(t *testing.T) { // T15-AC2, PAY-AC38, ORG-AC15
	t.Parallel()
	s, all := inShared(t)
	if half := dbfail.Half(t, s.DB(), s, all); half < 6 {
		t.Errorf("there are %d second tables, so this tests little of it", half)
	}
}

// TestAUserThatIsNotThereIsNotReadAsOne in a write, by whoever follows an old link.
func TestAUserThatIsNotThereIsNotReadAsOne(t *testing.T) { // PAY-AC39
	t.Parallel()
	s := sharedDB(t)
	err := dbconn.Write(s.conn(), "read", func(tx *sql.Tx) error {
		u, err := UserIn(tx, "gone")
		if u != (User{}) {
			t.Errorf("PAY-AC39 it is %+v", u)
		}
		return err
	})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("PAY-AC39 of an account that is gone it says %v", err)
	}
}
