package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// LinkFor is what a link in an email does.
type LinkFor string

const (
	VerifyEmail   LinkFor = "verify"
	ResetPassword LinkFor = "reset"
	ChangeEmail   LinkFor = "change"
)

// Link is one that was sent to an account's owner.
type Link struct {
	UserID string
	For    LinkFor
	Email  string // where it was sent to
	Until  time.Time
}

// CreateLink makes a link and gives its secret part, of which only the hash is kept. It ends
// the earlier ones of this account for the same thing.
func (m *Main) CreateLink(l Link) (raw string, err error) {
	if l.Until.IsZero() {
		return "", errors.New("create link: it has no end")
	}
	email, err := readEmail(l.Email)
	if err != nil {
		return "", fmt.Errorf("create link: %w", err)
	}
	raw, hash, err := access.NewLink()
	if err != nil {
		return "", fmt.Errorf("create link: %w", err)
	}
	_, err = m.db.Exec("INSERT INTO email_links (link_hash, user_id, purpose, email, until) VALUES (?, ?, ?, ?, ?) "+
		"ON CONFLICT (user_id, purpose) DO UPDATE SET link_hash = excluded.link_hash, email = excluded.email, until = excluded.until",
		hash, l.UserID, l.For, email, dbconn.Timestamp(l.Until))
	if err != nil {
		return "", failed("create link", err)
	}
	return raw, nil
}

// liveLink reads a link that still works.
func (m *Main) liveLink(row func(query string, args ...any) *sql.Row, raw string, what LinkFor) (l Link, err error) {
	err = row("SELECT user_id, purpose, email, until FROM email_links WHERE link_hash = ? AND purpose = ? AND until > ?",
		access.LinkHash(raw), what, dbconn.Timestamp(m.now())).Scan(&l.UserID, &l.For, &l.Email, &l.Until)
	return l, err
}

// LookAtLink gives a link that still works, and doesn't use it up.
func (m *Main) LookAtLink(raw string, what LinkFor) (Link, error) {
	l, err := m.liveLink(m.db.QueryRow, raw, what)
	if err != nil {
		return Link{}, fmt.Errorf("look at link: %w", err)
	}
	return l, nil
}

// UseLink gives a link that still works, once.
func (m *Main) UseLink(raw string, what LinkFor) (Link, error) {
	var l Link
	err := m.write(func(tx *sql.Tx) (err error) {
		if l, err = m.liveLink(tx.QueryRow, raw, what); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM email_links WHERE link_hash = ?", access.LinkHash(raw))
		return err
	})
	if err != nil {
		return Link{}, fmt.Errorf("use link: %w", err)
	}
	return l, nil
}
