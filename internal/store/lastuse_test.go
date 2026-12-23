package store

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// lastUses are when the token and the app of an agent were last used.
func lastUses(t *testing.T, s *Store, user, token string) (byToken, byApp time.Time) {
	t.Helper()
	grants, err := s.ListOAuthGrants(user)
	if err != nil || len(grants) != 1 {
		t.Fatalf("%d apps, %v", len(grants), err)
	}
	var at any
	if err := s.DB().QueryRow("SELECT last_used_at FROM api_tokens WHERE id = ?", token).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return dbconn.TimeValue(at), grants[0].LastUsedAt
}

// touched records a use of a token, and returns when that is written.
func touched(t *testing.T, s *Store, id string) {
	t.Helper()
	s.TouchAPITokenLater(id)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		var at any
		if err := s.DB().QueryRow("SELECT last_used_at FROM api_tokens WHERE id = ?", id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		if !dbconn.TimeValue(at).IsZero() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("after 20 seconds the use of the token is not recorded: %v", at)
		}
	}
}

// TestAnOlderLastUseNeverReplacesANewerOne is F3: a use that waited to be recorded
// meets a later one, which another program recorded meanwhile.
func TestAnOlderLastUseNeverReplacesANewerOne(t *testing.T) {
	t.Parallel()
	for what, later := range map[string]time.Duration{"a newer one is there": time.Hour, "an older one is there": -time.Hour} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := fileStore(t)
			u := admin(t, s)
			tok := mustBeLive(t, s, issue(t, s, newClient(t, s), u.ID).Access, "access token")
			var seq int
			var name, path string
			if err := s.DB().QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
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
			defer turn.Rollback() //nolint:errcheck // after Commit it does nothing

			before := time.Now().UTC().Truncate(time.Second)
			s.TouchAPITokenLater(tok.ID)
			q := &queue{t: t, s: s}
			q.waits(1)
			there := before.Add(later)
			for _, table := range []string{"api_tokens", "oauth_grants"} {
				if _, err := turn.Exec("UPDATE "+table+" SET last_used_at = ?", dbconn.Timestamp(there)); err != nil {
					t.Fatal(err)
				}
			}
			behind := q.joins(q.form("behind")) // when this is done, so is the use before it
			if err := turn.Commit(); err != nil {
				t.Fatal(err)
			}
			if err := q.ends("the write behind it", behind); err != nil {
				t.Fatal(err)
			}
			for who, got := range func() map[string]time.Time {
				byToken, byApp := lastUses(t, s, u.ID, tok.ID)
				return map[string]time.Time{"token": byToken, "app": byApp}
			}() {
				if later > 0 && !got.Equal(there) {
					t.Errorf("F3 the last use of the %s is %s, want the newer %s", who, got, there)
				}
				if later < 0 && got.Before(before) {
					t.Errorf("F3 the last use of the %s is %s, want the one of now, %s", who, got, before)
				}
			}
		})
	}
}

// TestClosingDoesNotWaitForALastUse is F3: it only informs, so a program that stops
// loses the one that waits, and stops at once.
func TestClosingDoesNotWaitForALastUse(t *testing.T) {
	t.Parallel()
	q := newQueue(t, 0)
	q.s.TouchAPITokenLater("laptop")
	q.waits(1)
	if err := q.ends("closing the store, while another writes,", q.now(q.s.Close)); err != nil {
		t.Errorf("F3 the store did not close: %v", err)
	}
}

// TestTouchAPITokenRecordsLastUse. last_used_at is what lets an operator spot a
// token they forgot about, so "never used" and "used" have to be distinguishable.
func TestTouchAPITokenRecordsLastUse(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	u := admin(t, s)

	raw, tok, err := s.CreateAPIToken(u.ID, "laptop", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatalf("CreateAPIToken error = %v", err)
	}
	if !tok.LastUsedAt.IsZero() {
		t.Errorf("LastUsedAt = %v on a fresh token, want the zero time", tok.LastUsedAt)
	}

	touched(t, s, tok.ID)

	got, err := s.GetAPIToken(raw)
	if err != nil {
		t.Fatalf("GetAPIToken error = %v", err)
	}
	if got.LastUsedAt.IsZero() {
		t.Error("LastUsedAt is still zero after the token was used")
	}
}

func TestTouchAPITokenRecordsGrantUse(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	u := admin(t, s)
	pair := issue(t, s, newClient(t, s), u.ID)
	tok := mustBeLive(t, s, pair.Access, "access token")

	touched(t, s, tok.ID)
	// Access tokens rotate hourly, so their own last_used_at is lost with them;
	// the grant is what the operator sees in Connected apps.
	grants, _ := s.ListOAuthGrants(u.ID)
	if len(grants) != 1 || grants[0].LastUsedAt.IsZero() {
		t.Errorf("grant last used = %+v, want set", grants)
	}
}
