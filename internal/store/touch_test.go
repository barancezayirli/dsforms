package store

import (
	"path/filepath"
	"testing"
	"time"
)

// TestClosingRecordsTheLastUseThatStillWaits is F3: a token's last use is written
// later, one write at a time for each token, and Close waits for what is under way.
func TestClosingRecordsTheLastUseThatStillWaits(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := s.CreateAPIToken(person.ID, "laptop", []string{"read"}, nil, time.Hour)
	if err != nil {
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
	defer turn.Rollback() //nolint:errcheck // the second time it does nothing

	pool := s.DB()
	for range 5 {
		s.TouchAPITokenLater(token.ID)
	}
	for deadline := time.Now().Add(20 * time.Second); pool.Stats().InUse == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("after 20 seconds no write is under way")
		}
	}
	if waiting := pool.Stats().InUse; waiting != 1 {
		t.Errorf("F3 %d writes wait for one token, want 1", waiting)
	}
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	if err := turn.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute):
		t.Fatal("after a minute Close has not ended")
	}
	s.TouchAPITokenLater(token.ID) // after Close it does nothing

	tokens, err := other.ListAPITokens(person.ID)
	if err != nil || len(tokens) != 1 {
		t.Fatalf("%d tokens, %v", len(tokens), err)
	}
	if tokens[0].LastUsedAt.IsZero() {
		t.Error("F3 the last use was not recorded before Close ended")
	}
}
