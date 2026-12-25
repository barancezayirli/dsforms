package access

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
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
	support.Comes(t, "the use of the token to be recorded", func() (any, bool) {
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
	support.Comes(t, "the use to have a connection, on which it waits", func() (any, bool) { n := s.db.Stats().InUse; return n, n == 1 })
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
// restore has the turn leaves one write behind, with the time of the last, and that of another token is in it too.
func TestOneUseOfATokenWaitsAndItIsTheLast(t *testing.T) { // F3, ORG-AC30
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
	s.TouchAPITokenLater(ids[1])
	over, cancel := context.WithCancel(t.Context())
	cancel()
	if left := s.Work.Wait(over); len(left) != 1 || left["token use"] != 1 {
		t.Errorf("ORG-AC30 these wait: %v, want one write for both tokens", left)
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

// TestAUseWhoseTurnDidNotComeKeepsNoneBack: the next one of the token is written, and doesn't
// wait behind it.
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

// TestATokenWhoseUseIsRefusedKeepsNoOtherOut: the uses of many are written at once, and what is
// wrong with one of them, whichever part of it is refused, is that one's alone.
func TestATokenWhoseUseIsRefusedKeepsNoOtherOut(t *testing.T) { // ORG-AC30, T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	said := ownprocess.LogOf(t)
	for refuses, when := range map[string]string{"api_tokens": "OLD.id = '%s'", "oauth_grants": "OLD.id = (SELECT grant_id FROM api_tokens WHERE id = '%s')"} {
		s, takes := besideAnother(t)
		u := admin(t, s)
		bad := mustBeLive(t, s, issue(t, s, newClient(t, s), u.ID).Access, "access token")
		var good []string
		for _, name := range []string{"laptop", "phone", "desk"} {
			_, tok, err := s.CreateAPIToken(u.ID, name, []string{"read"}, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			good = append(good, tok.ID)
		}
		if _, err := s.DB().Exec("CREATE TRIGGER refuses BEFORE UPDATE ON " + refuses + " WHEN " + fmt.Sprintf(when, bad.ID) +
			" BEGIN SELECT RAISE(ABORT, 'no room'); END"); err != nil {
			t.Fatal(err)
		}
		said.Reset()
		turn := takes()
		for _, id := range append([]string{good[0], bad.ID}, good[1:]...) {
			s.TouchAPITokenLater(id)
		}
		if err := turn.Rollback(); err != nil {
			t.Fatal(err)
		}
		written(t, s)
		for _, id := range good {
			var at any
			if err := s.DB().QueryRow("SELECT last_used_at FROM api_tokens WHERE id = ?", id).Scan(&at); err != nil || dbconn.TimeValue(at).IsZero() {
				t.Errorf("ORG-AC30 with one refused by %s the use of another token is not written: %v, %v", refuses, at, err)
			}
		}
		if byToken, byApp := lastUses(t, s, u.ID, bad.ID); !byToken.IsZero() || !byApp.IsZero() {
			t.Errorf("T15-AC2 refused by %s the token was used at %s and the app at %s, want neither", refuses, byToken, byApp)
		}
		if got := said.String(); !strings.Contains(got, "no room") || !strings.Contains(got, bad.ID) || strings.Contains(got, good[0]) {
			t.Errorf("T15-AC2 the log says %q, want the reason and that one token", got)
		}
	}
}

// TestUsesThatGotNoTurnGoWithTheNextOfAnybody: two tokens are not used again. The log says once
// that there was no turn, and at a stop what is left is tried once more.
func TestUsesThatGotNoTurnGoWithTheNextOfAnybody(t *testing.T) { // F3, ORG-AC30, E13
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	for what, next := range map[string]func(s *Accounts, another string){
		"with the use of another token": func(s *Accounts, another string) { s.TouchAPITokenLater(another) },
		"at a stop":                     func(s *Accounts, _ string) { s.Work.Stop() },
	} {
		s, takes := besideAnother(t)
		u := admin(t, s)
		var ids []string
		for _, name := range []string{"laptop", "phone", "desk"} {
			_, tok, err := s.CreateAPIToken(u.ID, name, []string{"read"}, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, tok.ID)
		}
		waits := func(ms int) { // on the one connection there is
			if _, err := s.DB().Exec(fmt.Sprint("PRAGMA busy_timeout = ", ms)); err != nil {
				t.Fatal(err)
			}
		}
		waits(1000)
		said := ownprocess.LogOf(t)
		said.Reset()
		turn := takes()
		s.TouchAPITokenLater(ids[0])
		s.TouchAPITokenLater(ids[1]) // while the first waits for its turn
		written(t, s)
		if n := strings.Count(said.String(), "\n"); n != 1 || !strings.Contains(said.String(), "busy") {
			t.Errorf("E15 no turn for two tokens is in %d lines of the log, want one:\n%s", n, said)
		}
		if err := turn.Rollback(); err != nil {
			t.Fatal(err)
		}
		waits(20000)
		next(s, ids[2])
		written(t, s)
		for n, id := range ids[:2] {
			var at any
			if err := s.DB().QueryRow("SELECT last_used_at FROM api_tokens WHERE id = ?", id).Scan(&at); err != nil {
				t.Fatal(err)
			}
			if dbconn.TimeValue(at).IsZero() {
				t.Errorf("ORG-AC30 %s the use of token %d of those that got no turn is not written", what, n+1)
			}
		}
	}
}
