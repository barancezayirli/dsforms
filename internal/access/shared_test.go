package access

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
)

// sharedDB is a database where the people of many organizations are. Who is a member of
// which is judged by internal/service, which keeps that.
func sharedDB(t *testing.T) *Accounts {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shared.db")
	if err := dbconn.Create(path); err != nil {
		t.Fatal(err)
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// Whoever holds it and asks for a second is found at once.
	dbfail.OneConnection(t, db)
	for range 2 { // every start migrates
		if err := MigrateShared(db); err != nil {
			t.Fatal(err)
		}
	}
	return Shared(db)
}

func TestInASharedDatabaseAnAppAndATokenBelongToOneOrganization(t *testing.T) {
	t.Parallel()
	s := sharedDB(t)
	ada, err := CreateUserWith(s, "Ada@x.example", "a long passphrase", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if u, err := s.CheckPassword("ada@X.example", "a long passphrase"); err != nil || u.ID != ada.ID {
		t.Errorf("an email in other capitals signs in as %q, %v", u.ID, err)
	}
	client := newClient(t, s)
	one, other := Of(s, "one"), Of(s, "other")

	raw, made, err := one.CreateAPIToken(ada.ID, "Laptop", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var pairs []TokenPair
	for _, of := range []*Accounts{one, other} {
		pair, err := s.ExchangeAuthCode(newCode(t, of, client, ada.ID, nil), acceptAll)
		if err != nil {
			t.Fatal(err)
		}
		pairs = append(pairs, pair)
	}
	renewed, err := s.RefreshGrant(pairs[0].Refresh, client.ID)
	if err != nil {
		t.Fatal(err)
	}
	for token, want := range map[string]string{raw: "one", pairs[0].Access: "one", renewed.Access: "one", pairs[1].Access: "other"} {
		if at, _, err := TokenAndOrganization(s, token); err != nil || at != want {
			t.Errorf("a token is of %q, %v; want %q", at, err, want)
		}
	}
	if _, _, err := TokenAndOrganization(s, "made-up"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a made up token: %v", err)
	}

	for name, tc := range map[string]struct {
		in            *Accounts
		tokens, apps  int
		findsTheToken bool
	}{"its own": {one, 1, 1, true}, "another": {other, 0, 1, false}, "nobody's": {s, 0, 0, false}, "one with no name": {Of(s, ""), 0, 0, false}} {
		tokens, err := tc.in.ListAPITokens(ada.ID)
		if err != nil {
			t.Fatal(err)
		}
		grants, err := tc.in.ListOAuthGrants(ada.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tc.in.GetAPIToken(raw)
		if len(tokens) != tc.tokens || len(grants) != tc.apps || (err == nil) != tc.findsTheToken {
			t.Errorf("%s: %d tokens, %d apps and %v", name, len(tokens), len(grants), err)
		}
	}
	if gone, err := other.DeleteAPIToken(ada.ID, made.ID); gone || err != nil {
		t.Errorf("another organization ends the token: %v, %v", gone, err)
	}
	if gone, err := other.RevokeOAuthGrant(ada.ID, pairs[0].GrantID); gone || err != nil {
		t.Errorf("another organization ends the app: %v, %v", gone, err)
	}
	if _, err := other.RefreshGrant(renewed.Refresh, client.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another organization renews the app: %v", err)
	}
	if _, err := other.ExchangeAuthCode(newCode(t, one, client, ada.ID, nil), acceptAll); !errors.Is(err, ErrNotFound) {
		t.Errorf("another organization exchanges the code: %v", err)
	}
}

func TestAUserIsMadeWithWhatGoesWithThemOrNotAtAll(t *testing.T) {
	t.Parallel()
	s := sharedDB(t)
	broken := errors.New("no")
	_, err := CreateUserWith(s, "ada@x.example", "a long passphrase", time.Now(), func(tx *sql.Tx, id string) error { return broken })
	if !errors.Is(err, broken) {
		t.Errorf("it answers %v", err)
	}
	if people, err := s.ListUsers(); err != nil || len(people) != 0 {
		t.Errorf("there are %v, %v", people, err)
	}
}

func TestTheSecretOfALinkIsKeptAsAHash(t *testing.T) {
	t.Parallel()
	raw, hash, err := NewLink()
	if err != nil || len(raw) != 2*secretBytes || hash == raw || LinkHash(raw) != hash {
		t.Errorf("a link is %q, kept as %q, %v", raw, hash, err)
	}
}
