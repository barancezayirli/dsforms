package access

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// T15-AC2: what the data can't give is an error, never an empty list or a zero, and a
// write that fails is not there at all. That is asked of every method about people, a new
// one too, without knowing which queries it makes.

// world is a database with something in every table, and what is needed to ask for it.
type world struct {
	*Accounts
	ada, omar               User
	session, token, tokenID string
	client, grant           string
	code, spent             string // a code to exchange, and one that was exchanged
	refresh, rotated        string // of that grant, a refresh token to use and one that was used
}

func aWorld(t *testing.T) *world {
	t.Helper()
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	w := &world{Accounts: s, ada: newUser(t, s, "ada"), omar: newUser(t, s, "omar")}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w.session = newSession(t, s, w.ada)
	_, err = s.CreateSession(w.omar, -time.Hour)
	must(err)
	var token APIToken
	w.token, token, err = s.CreateAPIToken(w.ada.ID, "Laptop", []string{"read"}, []string{"f1"}, 0)
	must(err)
	w.tokenID = token.ID
	client := newClient(t, s)
	w.client = client.ID
	_, err = s.CreateOAuthClient("Never used", []string{"https://other.example/back"}, []string{"authorization_code"})
	must(err)
	w.spent = newCode(t, s, client, w.ada.ID, []string{"f1"})
	pair, err := s.ExchangeAuthCode(w.spent, acceptAll)
	must(err)
	w.grant, w.rotated = pair.GrantID, pair.Refresh
	pair, err = s.RefreshGrant(w.rotated, client.ID)
	must(err)
	w.refresh = pair.Refresh
	w.code = newCode(t, s, client, w.ada.ID, []string{"f1"})
	// One of everything that a sweep takes.
	for _, old := range []string{
		"INSERT INTO oauth_auth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, resource, scopes, form_ids, expires_at) SELECT 'old', client_id, user_id, redirect_uri, code_challenge, resource, scopes, form_ids, '2020-01-01 00:00:00' FROM oauth_auth_codes LIMIT 1",
		"INSERT INTO oauth_refresh_tokens (token_hash, grant_id, expires_at) VALUES ('old', '" + w.grant + "', '2020-01-01 00:00:00')",
	} {
		_, err := s.DB().Exec(old)
		must(err)
	}
	return w
}

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }

func methods() map[string]dbfail.Method[*world] {
	yes := acceptAll
	reads := map[string]func(w *world) error{
		"GetAPIToken":       func(w *world) error { return second(w.GetAPIToken(w.token)) },
		"EndedToken":        func(w *world) error { return second(w.EndedToken(w.ada.ID, w.token)) },
		"ListAPITokens":     func(w *world) error { return second(w.ListAPITokens(w.ada.ID)) },
		"GetOAuthClient":    func(w *world) error { return second(w.GetOAuthClient(w.client)) },
		"ListOAuthGrants":   func(w *world) error { return second(w.ListOAuthGrants(w.ada.ID)) },
		"GetSession":        func(w *world) error { return second(w.GetSession(w.session)) },
		"GetUserByUsername": func(w *world) error { return second(w.GetUserByUsername("ada")) },
		"GetUserByID":       func(w *world) error { return second(w.GetUserByID(w.ada.ID)) },
		"ListUsers":         func(w *world) error { return second(w.ListUsers()) },
		"CheckPassword":     func(w *world) error { return second(w.CheckPassword("ada", "hunter2hunter2")) },
	}
	writes := map[string]func(w *world) error{
		"CreateAPIToken": func(w *world) error { return third(w.CreateAPIToken(w.ada.ID, "Phone", []string{"read"}, nil, 0)) },
		"DeleteAPIToken": func(w *world) error { return second(w.DeleteAPIToken(w.ada.ID, w.tokenID)) },
		"TouchAPIToken":  func(w *world) error { return w.TouchAPIToken(w.tokenID) },
		"CreateOAuthClient": func(w *world) error {
			return second(w.CreateOAuthClient("New", []string{"https://new.example/"}, []string{"authorization_code"}))
		},
		"CreateAuthCode": func(w *world) error {
			return second(w.CreateAuthCode(AuthCode{ClientID: w.client, UserID: w.omar.ID}))
		},
		"ExchangeAuthCode":     func(w *world) error { return second(w.ExchangeAuthCode(w.code, yes)) },
		"RefreshGrant":         func(w *world) error { return second(w.RefreshGrant(w.refresh, w.client)) },
		"RevokeOAuthGrant":     func(w *world) error { return second(w.RevokeOAuthGrant(w.ada.ID, w.grant)) },
		"CreateSession":        func(w *world) error { return second(w.CreateSession(w.ada, time.Hour)) },
		"DeleteSession":        func(w *world) error { return w.DeleteSession(w.session) },
		"CleanExpiredSessions": func(w *world) error { return w.CleanExpiredSessions() },
		"CreateUser":           func(w *world) error { return w.CreateUser("eve", "a long password") },
		"UpdatePassword":       func(w *world) error { return w.UpdatePassword(w.ada.ID, "another password") },
		"ChangePassword":       func(w *world) error { return second(w.ChangePassword(w.ada, "another password")) },
		"DeleteUser":           func(w *world) error { return w.DeleteUser(w.ada.ID) },
	}
	out := map[string]dbfail.Method[*world]{
		// Asked again: something was seen before.
		"ExchangeAuthCode, seen before": {Ask: func(w *world) error { return second(w.ExchangeAuthCode(w.spent, yes)) }, Writes: true, Says: ErrCodeReused},
		"RefreshGrant, seen before":     {Ask: func(w *world) error { return second(w.RefreshGrant(w.rotated, w.client)) }, Writes: true, Says: ErrRefreshReused},
		"ExchangeAuthCode, not accepted": {Ask: func(w *world) error {
			return second(w.ExchangeAuthCode(w.code, func(AuthCode) bool { return false }))
		}, Writes: true, Says: ErrCodeRejected},
		// Room for one, so that the client that was never used goes.
		"MakeRoomForOAuthClient": {Ask: func(w *world) error { return second(w.MakeRoomForOAuthClient(1)) }, Writes: true},
		"CleanExpiredOAuth":      {Ask: func(w *world) error { return w.CleanExpiredOAuth() }, Writes: true, Parts: true},
	}
	for name, ask := range reads {
		out[name] = dbfail.Method[*world]{Ask: ask}
	}
	for name, ask := range writes {
		out[name] = dbfail.Method[*world]{Ask: ask, Writes: true}
	}
	return out
}

// TestEveryMethodAboutPeopleIsAskedWhatItSaysInTrouble holds the list above to be whole.
func TestEveryMethodAboutPeopleIsAskedWhatItSaysInTrouble(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, problem := range dbfail.Whole(reflect.TypeFor[*Accounts](), methods(), map[string]string{
		"Close": "of the tests", "DB": "of the tests", "TouchAPITokenLater": "says nothing; lastuse_test.go",
	}) {
		t.Errorf("T15-AC2 %s", problem)
	}
}

// TestWhatTheDataCanNotGiveIsAnError: whichever query is refused, the method says so with
// the reason, and never that something isn't there. A write leaves everything as it was.
func TestWhatTheDataCanNotGiveIsAnError(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	dbfail.Refused(t, w.DB(), w, methods())
}

// TestAWriteThatFailsHalfWayKeepsNothing: SQLite refuses to change one of the tables that
// a method writes to, after the method has written to another. It is an error with the
// reason, and nothing of the write is there.
func TestAWriteThatFailsHalfWayKeepsNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	if half := dbfail.Half(t, w.DB(), w, methods()); half < 15 {
		t.Errorf("there are %d second tables, so this tests little of it", half)
	}
}

// TestARowThatCanNotBeReadIsAnError: a list that left it out would be shorter without a
// word. Each column gets a text that its field can't hold, in one row of several.
func TestARowThatCanNotBeReadIsAnError(t *testing.T) { // T15-AC2
	t.Parallel()
	w := aWorld(t)
	dbfail.Unreadable(t, w.DB(), w, methods(), map[string][]string{
		"UPDATE api_tokens SET created_at = 'zz'":    {"ListAPITokens", "GetAPIToken"},
		"UPDATE oauth_clients SET created_at = 'zz'": {"GetOAuthClient"},
		"UPDATE oauth_grants SET created_at = 'zz'":  {"ListOAuthGrants"},
		"UPDATE users SET is_default_password = 'zz', created_at = 'zz' WHERE username = 'ada'": {
			"GetUserByUsername", "GetUserByID", "ListUsers", "CheckPassword"},
	})
}

// TestAStartThatCanNotReadItsPeopleIsNone: whichever query is refused as a database is
// brought up to date, that is an error with the reason. The same as it is given its first
// admin; a start that says it went has one.
func TestAStartThatCanNotReadItsPeopleIsNone(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DB().Exec("DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	people := func() int {
		t.Helper()
		all, err := s.ListUsers()
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	kept := dbfail.Keep(t, s.DB())
	q := dbfail.Watch(t, s.DB())
	q.Each(t, func() { err = Migrate(s.DB()) }, func(refused string) {
		if err == nil || !strings.Contains(err.Error(), dbfail.Word) {
			t.Errorf("T15-AC2 brought up to date, %s, it says %v; want an error with the reason", refused, err)
		}
	})
	q.Each(t, func() { err = FirstAdmin(s.DB()) }, func(refused string) {
		q.Unwatched(func() {
			if n := people(); err == nil && n != 1 || err != nil && !strings.Contains(err.Error(), dbfail.Word) {
				t.Errorf("T15-AC2 the first admin, %s: %v, and there are %d people; want one, or an error with the reason", refused, err, n)
			}
			kept.Back()
		})
	})
	q.Unwatched(func() {
		if n := people(); err != nil || n != 1 {
			t.Errorf("when all is well it says %v, and there are %d people; want one", err, n)
		}
	})
}
