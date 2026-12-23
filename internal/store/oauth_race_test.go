package store

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// fileStore is a store on a real file, as production runs: WAL and a pool of
// connections. The in-memory store serialises everything on one connection, so
// it cannot show what concurrent requests do to each other.
func fileStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// race runs fn n times at once and returns what each returned.
func race(n int, fn func() (access.TokenPair, error)) ([]access.TokenPair, []error) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var pairs []access.TokenPair
	var errs []error
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			pair, err := fn()
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				pairs = append(pairs, pair)
			} else {
				errs = append(errs, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	return pairs, errs
}

// Concurrent presentations of one code, on a real file database. Exactly one
// issues; every other one is a clean replay — never a lock error, never a
// failed revocation — and so what the winner was issued ends up revoked. Found
// in review: without a busy timeout and write transactions, the losers hit
// SQLITE_BUSY instead, revoked nothing, and raised false security alarms.
func TestConcurrentExchangesOfOneCode(t *testing.T) {
	t.Parallel()
	s := fileStore(t)
	c := newClient(t, s)
	u := admin(t, s)
	raw := newCode(t, s, c, u.ID, nil)

	const n = 8
	pairs, errs := race(n, func() (access.TokenPair, error) { return s.ExchangeAuthCode(raw, acceptAll) })
	if len(pairs) != 1 {
		t.Fatalf("%d exchanges succeeded, want exactly 1 (errors: %v)", len(pairs), errs)
	}
	for _, err := range errs {
		if !errors.Is(err, access.ErrCodeReused) || errors.Is(err, access.ErrRevokeFailed) {
			t.Errorf("a losing exchange returned %v, want a clean ErrCodeReused", err)
		}
	}
	mustBeDead(t, s, pairs[0].Access, "the winner's token after concurrent replays")
	if grants, _ := s.ListOAuthGrants(u.ID); len(grants) != 0 {
		t.Errorf("%d grants left after the replays revoked them", len(grants))
	}
}

// The same for a refresh token presented twice at once: one rotation, the
// rest are reuse, and the whole grant goes.
func TestConcurrentRefreshesOfOneToken(t *testing.T) {
	t.Parallel()
	s := fileStore(t)
	c := newClient(t, s)
	u := admin(t, s)
	first := issue(t, s, c, u.ID)

	pairs, errs := race(8, func() (access.TokenPair, error) { return s.RefreshGrant(first.Refresh, c.ID) })
	if len(pairs) != 1 {
		t.Fatalf("%d refreshes succeeded, want exactly 1 (errors: %v)", len(pairs), errs)
	}
	// The first loser detects the reuse and revokes the grant, which takes its
	// refresh tokens with it; later losers then find nothing at all. Both are
	// refusals. A lock error or a failed revocation is not.
	var reused int
	for _, err := range errs {
		switch {
		case errors.Is(err, access.ErrRevokeFailed):
			t.Errorf("a losing refresh failed to revoke: %v", err)
		case errors.Is(err, access.ErrRefreshReused):
			reused++
		case errors.Is(err, ErrNotFound):
		default:
			t.Errorf("a losing refresh returned %v, want reuse or not found", err)
		}
	}
	if reused == 0 {
		t.Error("no losing refresh was recognised as reuse")
	}
	mustBeDead(t, s, pairs[0].Access, "the rotated token after concurrent reuse")
}
