package access

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// How many connected apps and tokens a person has in one organization of a shared database.

// connected gives somebody so many connected apps in an organization, "" for an install's.
func connected(t *testing.T, s *Accounts, who, organization string, n int) {
	t.Helper()
	column, value := "", ""
	if organization != "" {
		column, value = ", organization_id", ", '"+organization+"'"
	}
	if _, err := s.DB().Exec("INSERT INTO oauth_clients (id, name, redirect_uris) WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value + 1 FROM n WHERE value < ?) "+
		"SELECT ? || '-app-' || value, 'One', 'https://claude.example/cb' FROM n", n, who+organization); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec("INSERT INTO oauth_grants (id, client_id, user_id, scopes"+column+") SELECT 'grant-' || id, id, ?, 'read'"+value+
		" FROM oauth_clients WHERE id LIKE ? || '-app-%'", who, who+organization); err != nil {
		t.Fatal(err)
	}
}

// made gives somebody so many tokens in an organization, "" for an install's.
func made(t *testing.T, s *Accounts, who, organization string, n int) {
	t.Helper()
	column, value := "", ""
	if organization != "" {
		column, value = ", organization_id", ", '"+organization+"'"
	}
	if _, err := s.DB().Exec("INSERT INTO api_tokens (id, user_id, name, token_hash, scopes"+column+") WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value + 1 FROM n WHERE value < ?) "+
		"SELECT ? || '-token-' || value, ?, 'Laptop', ? || '-hash-' || value, 'read'"+value+" FROM n", n, who+organization, who, who+organization); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) (n int) {
	t.Helper()
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestSomebodyHasSoManyConnectedAppsInAnOrganization: the next one is refused as it fetches its
// access, in the write that would grant it. The same app again is no more than there were.
func TestSomebodyHasSoManyConnectedAppsInAnOrganization(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const most = 50
	connected(t, a.Accounts, "ada", "one", most)
	a.registers("203.0.113.9", "next", 10)
	code := newCode(t, Of(a.Accounts, "one"), a.client("next"), "ada", nil)
	if pair, err := a.ExchangeAuthCode(code, acceptAll); !errors.Is(err, ErrManyApps) || pair.Access != "" || pair.Refresh != "" {
		t.Errorf("E16 she has %d connected apps, and one more is answered %+v, %v; want ErrManyApps", most, pair, err)
	}
	grants := func(who, organization string) int {
		return count(t, a.DB(), "SELECT count(*) FROM oauth_grants WHERE user_id = ? AND organization_id = ?", who, organization)
	}
	if n, tokens := grants("ada", "one"), count(t, a.DB(), "SELECT count(*) FROM api_tokens"); n != most || tokens != 0 {
		t.Errorf("E16 after one that is refused she has %d apps, and there are %d tokens", n, tokens)
	}
	for what, c := range map[string]struct {
		who, organization, app string
		then                   int
	}{
		"an app she has connected, once more": {"ada", "one", "adaone-app-7", most},
		"one in another organization":         {"ada", "two", a.ids["next"], 1},
		"one of somebody else":                {"ben", "one", a.ids["next"], 1},
	} {
		issue(t, Of(a.Accounts, c.organization), OAuthClient{ID: c.app, RedirectURIs: backTo}, c.who)
		if n := grants(c.who, c.organization); n != c.then {
			t.Errorf("E16 after %s there are %d, want %d", what, n, c.then)
		}
	}
	if gone, err := Of(a.Accounts, "one").RevokeOAuthGrant("ada", "grant-adaone-app-3"); err != nil || !gone {
		t.Fatal(gone, err)
	}
	issue(t, Of(a.Accounts, "one"), a.client("next"), "ada")
	if n := grants("ada", "one"); n != most {
		t.Errorf("E16 one was disconnected and another let in, and she has %d", n)
	}
}

// TestSomebodyHasSoManyTokensInAnOrganization: one that ran out is listed, and doesn't count.
func TestSomebodyHasSoManyTokensInAnOrganization(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	a := theApps(t)
	const most = 100
	one := Of(a.Accounts, "one")
	made(t, a.Accounts, "ada", "one", most)
	// Those that her apps have are not of her making.
	a.registers("203.0.113.9", "app", 10)
	issue(t, one, a.client("app"), "ada")
	makes := func(s *Accounts, who string) error {
		_, _, err := s.CreateAPIToken(who, "Laptop", []string{"read"}, nil, 0)
		return err
	}
	kept := dbfail.Keep(t, a.DB())
	if err := makes(one, "ada"); !errors.Is(err, ErrManyTokens) {
		t.Errorf("E16 she has %d tokens, and one more is answered %v; want ErrManyTokens", most, err)
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("E16 a token is refused, and it changed\n%s", changed)
	}
	for what, err := range map[string]error{"in another organization": makes(Of(a.Accounts, "two"), "ada"), "of somebody else": makes(one, "ben")} {
		if err != nil {
			t.Errorf("E16 a token %s: %v", what, err)
		}
	}
	// She lets one run out, and ends one.
	if _, err := a.DB().Exec("UPDATE api_tokens SET expires_at = datetime('now', '-1 second') WHERE id = 'adaone-token-5'"); err != nil {
		t.Fatal(err)
	}
	if err := makes(one, "ada"); err != nil {
		t.Errorf("E16 one of her tokens ran out, and one more is answered %v", err)
	}
	if err := makes(one, "ada"); !errors.Is(err, ErrManyTokens) {
		t.Errorf("E16 she has %d tokens that work, and one more is answered %v", most, err)
	}
	if gone, err := one.DeleteAPIToken("ada", "adaone-token-6"); err != nil || !gone {
		t.Fatal(gone, err)
	}
	if err := makes(one, "ada"); err != nil {
		t.Errorf("E16 one of her tokens was revoked, and one more is answered %v", err)
	}
}

// TestTheLastOneIsGivenOnce, to whoever asks for several at the same moment.
func TestTheLastOneIsGivenOnce(t *testing.T) { // ORG-AC15, E5, E16
	t.Parallel()
	a := theApps(t)
	one := Of(a.Accounts, "one")
	connected(t, a.Accounts, "ada", "one", 49)
	made(t, a.Accounts, "ada", "one", 99)
	codes := make([]string, 8)
	for n := range codes {
		name := fmt.Sprint("app-", n)
		a.registers("203.0.113.9", name, 100)
		codes[n] = newCode(t, one, a.client(name), "ada", nil)
	}
	var all sync.WaitGroup
	var mu sync.Mutex
	done := map[string]int{}
	ask := func(what string, full error, do func() error) {
		all.Go(func() {
			err := do()
			if err != nil && !errors.Is(err, full) {
				t.Errorf("E16 %s is refused with %v, want %v", what, err, full)
			}
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				done[what]++
			}
		})
	}
	for _, code := range codes {
		ask("an app", ErrManyApps, func() error { _, err := a.ExchangeAuthCode(code, acceptAll); return err })
		ask("a token", ErrManyTokens, func() error { _, _, err := one.CreateAPIToken("ada", "Laptop", []string{"read"}, nil, 0); return err })
	}
	all.Wait()
	for _, what := range []string{"an app", "a token"} {
		if done[what] != 1 {
			t.Errorf("E5 there was room for one more, and %s is given %d times", what, done[what])
		}
	}
}

// TestAnInstallHasNoNumberForAPerson: its only limit is that of the apps nobody let in.
func TestAnInstallHasNoNumberForAPerson(t *testing.T) { // ORG-AC29
	t.Parallel()
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	u, err := CreateUserWith(s, "ada", "a long passphrase", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	connected(t, s, u.ID, "", 60)
	made(t, s, u.ID, "", 110)
	c, err := s.CreateOAuthClient("One", backTo, nil)
	if err != nil {
		t.Fatal(err)
	}
	issue(t, s, c, u.ID)
	if _, _, err := s.CreateAPIToken(u.ID, "Laptop", []string{"read"}, nil, time.Hour); err != nil {
		t.Errorf("ORG-AC29 on an install one more token is answered %v", err)
	}
}
