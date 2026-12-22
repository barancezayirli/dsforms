package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// hashToken returns the hex-encoded SHA-256 hash of the given token.
func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// secretBytes is the size of every bearer secret's random part, before hex
// encoding: sessions, API tokens, and the OAuth codes and refresh tokens.
const secretBytes = 32

// newSecret returns prefix followed by 256 random bits in hex. It is the one
// place a credential is generated, so all of them share one entropy floor and
// one source.
func newSecret(prefix string) (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// CreateSession creates a new session for the given user and returns the raw token.
func (s *Store) CreateSession(userID string, expiry time.Duration) (string, error) {
	if userID == "" {
		return "", fmt.Errorf("create session: userID must not be empty")
	}
	token, err := newSecret("")
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	tokenHash := hashToken(token)
	// Formatted, not bound as a time.Time. The driver stringifies one with an
	// offset ("2026-09-09T17:22:21.69-07:00"), which datetime('now') — UTC, no
	// offset — neither parses nor compares against correctly, so expires_at is
	// read as a plain string that sorts by the wrong digits.
	expiresAt := sqliteTimestamp(time.Now().Add(expiry))
	_, err = s.conn().Exec(
		"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)",
		tokenHash, userID, expiresAt,
	)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// GetSession returns the userID for the given raw token if it exists and is not expired.
func (s *Store) GetSession(token string) (string, error) {
	tokenHash := hashToken(token)
	var userID string
	err := s.conn().QueryRow(
		"SELECT user_id FROM sessions WHERE token_hash = ? AND expires_at > datetime('now')",
		tokenHash,
	).Scan(&userID)
	if err != nil {
		return "", fmt.Errorf("get session: %w", err)
	}
	return userID, nil
}

// DeleteSession removes the session with the given raw token.
func (s *Store) DeleteSession(token string) error {
	tokenHash := hashToken(token)
	_, err := s.conn().Exec("DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteUserSessions removes all sessions for the given user.
func (s *Store) DeleteUserSessions(userID string) error {
	_, err := s.conn().Exec("DELETE FROM sessions WHERE user_id = ?", userID)
	if err != nil {
		return fmt.Errorf("delete user sessions: %w", err)
	}
	return nil
}

// CleanExpiredSessions removes all expired sessions from the database.
func (s *Store) CleanExpiredSessions() error {
	_, err := s.conn().Exec("DELETE FROM sessions WHERE expires_at <= datetime('now')")
	if err != nil {
		return fmt.Errorf("clean expired sessions: %w", err)
	}
	return nil
}
