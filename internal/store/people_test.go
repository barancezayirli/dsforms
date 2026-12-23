package store

import (
	"errors"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// newUser creates a second user, so the owner-scoping tests have someone to be
// scoped away from.
func newUser(t *testing.T, s *Store, username string) access.User {
	t.Helper()
	if err := s.CreateUser(username, "hunter2hunter2"); err != nil {
		t.Fatalf("CreateUser(%q) error = %v", username, err)
	}
	u, err := s.GetUserByUsername(username)
	if err != nil {
		t.Fatalf("GetUserByUsername(%q) error = %v", username, err)
	}
	return u
}

// admin returns the seeded default user.
func admin(t *testing.T, s *Store) access.User {
	t.Helper()
	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername(admin) error = %v", err)
	}
	return u
}

func newClient(t *testing.T, s *Store) access.OAuthClient {
	t.Helper()
	c, err := s.CreateOAuthClient("Claude", []string{"https://claude.example/cb"}, []string{"authorization_code", "refresh_token"})
	if err != nil {
		t.Fatalf("CreateOAuthClient: %v", err)
	}
	return c
}

func newCode(t *testing.T, s *Store, c access.OAuthClient, userID string, formIDs []string) string {
	t.Helper()
	raw, err := s.CreateAuthCode(access.AuthCode{
		ClientID:      c.ID,
		UserID:        userID,
		RedirectURI:   c.RedirectURIs[0],
		CodeChallenge: "challenge",
		Resource:      "https://forms.example.com/mcp",
		Scopes:        []string{"read", "write"},
		FormIDs:       formIDs,
	})
	if err != nil {
		t.Fatalf("CreateAuthCode: %v", err)
	}
	return raw
}

func acceptAll(access.AuthCode) bool { return true }

// issue walks the code path end to end and returns the pair.
func issue(t *testing.T, s *Store, c access.OAuthClient, userID string) access.TokenPair {
	t.Helper()
	pair, err := s.ExchangeAuthCode(newCode(t, s, c, userID, nil), acceptAll)
	if err != nil {
		t.Fatalf("ExchangeAuthCode: %v", err)
	}
	return pair
}

func mustBeLive(t *testing.T, s *Store, raw, what string) access.APIToken {
	t.Helper()
	tok, err := s.GetAPIToken(raw)
	if err != nil {
		t.Fatalf("%s: GetAPIToken error = %v, want a live token", what, err)
	}
	return tok
}

func mustBeDead(t *testing.T, s *Store, raw, what string) {
	t.Helper()
	if _, err := s.GetAPIToken(raw); !errors.Is(err, ErrNotFound) {
		t.Errorf("%s: GetAPIToken error = %v, want ErrNotFound", what, err)
	}
}
