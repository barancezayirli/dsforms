package access

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
)

// lastUses are when the token and the app of an agent were last used.
func lastUses(t *testing.T, s *Accounts, user, token string) (byToken, byApp time.Time) {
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
func touched(t *testing.T, s *Accounts, id string) {
	t.Helper()
	s.TouchAPITokenLater(id)
	until(t, "the use of the token is recorded", func() (any, bool) {
		var at any
		if err := s.DB().QueryRow("SELECT last_used_at FROM api_tokens WHERE id = ?", id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at, !dbconn.TimeValue(at).IsZero()
	})
}

// written returns when the uses that were noted are written down.
func written(t *testing.T, s *Accounts) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if left := s.Work.Wait(ctx); len(left) > 0 {
		t.Fatalf("after 20 seconds these are not done: %v", left)
	}
}

// TestAnOlderLastUseNeverReplacesANewerOne is F3: a use that waited to be recorded
// meets a later one, which another program recorded meanwhile.
func TestAnOlderLastUseNeverReplacesANewerOne(t *testing.T) {
	t.Parallel()
	for what, later := range map[string]time.Duration{"a newer one is there": time.Hour, "an older one is there": -time.Hour} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, takes := besideAnother(t)
			u := admin(t, s)
			tok := mustBeLive(t, s, issue(t, s, newClient(t, s), u.ID).Access, "access token")
			turn := takes()

			before := time.Now().UTC().Truncate(time.Second)
			s.TouchAPITokenLater(tok.ID)
			there := before.Add(later)
			for _, table := range []string{"api_tokens", "oauth_grants"} {
				if _, err := turn.Exec("UPDATE "+table+" SET last_used_at = ?", dbconn.Timestamp(there)); err != nil {
					t.Fatal(err)
				}
			}
			if err := turn.Commit(); err != nil {
				t.Fatal(err)
			}
			written(t, s)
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
	s, takes := besideAnother(t)
	turn := takes()
	s.TouchAPITokenLater("laptop")
	until(t, "the use has a connection, on which it waits", func() (any, bool) { n := s.db.Stats().InUse; return n, n == 1 })
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Errorf("F3 it did not close: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("F3 after 20 seconds it is not closed, while another writes")
	}
	if err := turn.Rollback(); err != nil {
		t.Error(err)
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

// TestOneUseOfATokenWaitsAndItIsTheLast is F3: an agent that asks again and again while a
// restore has the turn leaves one write behind, with the time of the last.
func TestOneUseOfATokenWaitsAndItIsTheLast(t *testing.T) {
	t.Parallel()
	s, takes := besideAnother(t)
	u := admin(t, s)
	var ids []string
	for _, name := range []string{"laptop", "phone"} {
		_, tok, err := s.CreateAPIToken(u.ID, name, []string{"read"}, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tok.ID)
	}
	turn := takes()
	second := func() time.Time { return time.Now().UTC().Truncate(time.Second) } // a column holds seconds
	for first := second(); !second().After(first); time.Sleep(time.Millisecond) {
		s.TouchAPITokenLater(ids[0])
	}
	last := second()
	s.TouchAPITokenLater(ids[0])
	s.TouchAPITokenLater(ids[1]) // another's is a write of its own
	over, cancel := context.WithCancel(t.Context())
	cancel()
	if left := s.Work.Wait(over); len(left) != 1 || left["token use"] != 2 {
		t.Errorf("F3 these wait: %v, want one use of each token", left)
	}
	if err := turn.Rollback(); err != nil {
		t.Fatal(err)
	}
	written(t, s)
	tokens, err := s.ListAPITokens(u.ID)
	if err != nil || len(tokens) != 2 {
		t.Fatalf("%d tokens, %v", len(tokens), err)
	}
	for _, tok := range tokens {
		if tok.LastUsedAt.Before(last) {
			t.Errorf("F3 the last use of the %s is %s, want the last there was, %s", tok.Name, tok.LastUsedAt, last)
		}
	}
}

// TestAUseThatCanNotBeWrittenIsLoggedAndTheNextIsWritten: whichever part of the write is
// refused, the log has the reason, and the token doesn't stay unused.
func TestAUseThatCanNotBeWrittenIsLoggedAndTheNextIsWritten(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	said := ownprocess.LogOf(t)
	for _, refuses := range []string{"api_tokens", "oauth_grants"} {
		s := onFile(t)
		s.Work = &underway.Work{}
		u := admin(t, s)
		raw := issue(t, s, newClient(t, s), u.ID).Access
		tok := mustBeLive(t, s, raw, "access token")
		if _, err := s.DB().Exec("CREATE TRIGGER refuses BEFORE UPDATE ON " + refuses + " BEGIN SELECT RAISE(ABORT, 'no room'); END"); err != nil {
			t.Fatal(err)
		}
		said.Reset()
		s.TouchAPITokenLater(tok.ID)
		written(t, s)
		if got := said.String(); !strings.Contains(got, "no room") || !strings.Contains(got, tok.ID) || strings.Contains(got, raw) {
			t.Errorf("T15-AC2 with no change of %s the log says %q, want the reason and which token it is, and not the token itself", refuses, got)
		}
		if byToken, byApp := lastUses(t, s, u.ID, tok.ID); !byToken.IsZero() || !byApp.IsZero() {
			t.Errorf("T15-AC2 with no change of %s the token was used at %s and the app at %s, want neither", refuses, byToken, byApp)
		}
		if _, err := s.DB().Exec("DROP TRIGGER refuses"); err != nil {
			t.Fatal(err)
		}
		touched(t, s, tok.ID)
	}
}

// TestAUseWhoseTurnDidNotComeKeepsNoneBack: it is lost, and the next one of the token is
// written: it doesn't wait behind one that is gone.
func TestAUseWhoseTurnDidNotComeKeepsNoneBack(t *testing.T) { // F3
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	s, takes := besideAnother(t)
	u := admin(t, s)
	_, tok, err := s.CreateAPIToken(u.ID, "laptop", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec("PRAGMA busy_timeout = 1"); err != nil { // of the one connection there is
		t.Fatal(err)
	}
	said := ownprocess.LogOf(t)
	turn := takes()
	s.TouchAPITokenLater(tok.ID)
	written(t, s)
	if !strings.Contains(said.String(), "busy") {
		t.Fatalf("the log says %q, and not that the turn did not come, so this tests nothing", said)
	}
	if err := turn.Rollback(); err != nil {
		t.Fatal(err)
	}
	touched(t, s, tok.ID)
}
