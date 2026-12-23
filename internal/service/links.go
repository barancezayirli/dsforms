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
// the earlier ones of this account for the same thing. A link to change to an email that a
// verified account has is not made: ErrEmailTaken.
func (m *Main) CreateLink(l Link) (raw string, err error) {
	if l.Until.IsZero() {
		return "", errors.New("create link: it has no end")
	}
	email, err := readEmail(l.Email)
	if err != nil {
		return "", fmt.Errorf("create link: %w", err)
	}
	l.Email = email
	err = m.write(func(tx *sql.Tx) error {
		// A link to an address that is another's by now would be of no use.
		if l.For == ChangeEmail {
			var taken bool
			if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM users WHERE username = ? COLLATE NOCASE AND id <> ? AND waits = 0)",
				l.Email, l.UserID).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return ErrEmailTaken
			}
		}
		raw, err = storeLink(tx.Exec, l)
		return err
	})
	if err != nil {
		return "", failed("create link", err)
	}
	return raw, nil
}

// storeLink keeps a link with a new secret part, which it gives, in place of an earlier one
// of the account for the same thing.
func storeLink(exec func(query string, args ...any) (sql.Result, error), l Link) (raw string, err error) {
	raw, hash, err := access.NewLink()
	if err != nil {
		return "", err
	}
	if _, err := exec("INSERT INTO email_links (link_hash, user_id, purpose, email, until) VALUES (?, ?, ?, ?, ?) "+
		"ON CONFLICT (user_id, purpose) DO UPDATE SET link_hash = excluded.link_hash, email = excluded.email, until = excluded.until",
		hash, l.UserID, l.For, l.Email, dbconn.Timestamp(l.Until)); err != nil {
		return "", err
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
