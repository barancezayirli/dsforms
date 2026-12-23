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

// stillTheirs is true of a link to what, for a user, that may go to an email and be used: a
// change of email goes to a new one; a password is chosen through the email of the account,
// and only one that waits is verified, through its own.
const stillTheirs = "(?1 = 'change' OR EXISTS (SELECT 1 FROM users u WHERE u.id = ?2 AND u.username = ?3 COLLATE NOCASE AND (?1 <> 'verify' OR u.waits = 1)))"

// CreateLink makes a link and gives its secret part, of which only the hash is kept. It ends
// the earlier ones of this account for the same thing. A link to verify or to choose a
// password for an email the account doesn't have is not made: ErrNotFound. A change to an
// email that a verified account has ends the earlier link too, and gives none:
// ErrEmailTaken.
func (m *Main) CreateLink(l Link) (raw string, err error) {
	if l.Until.IsZero() {
		return "", errors.New("create link: it has no end")
	}
	email, err := readEmail(l.Email)
	if err != nil {
		return "", fmt.Errorf("create link: %w", err)
	}
	l.Email = email
	taken := false
	err = m.write(func(tx *sql.Tx) error {
		var theirs bool
		if err := tx.QueryRow("SELECT "+stillTheirs, l.For, l.UserID, l.Email).Scan(&theirs); err != nil {
			return err
		}
		if !theirs {
			return ErrNotFound
		}
		if l.For == ChangeEmail {
			if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM users WHERE username = ? COLLATE NOCASE AND id <> ? AND waits = 0)",
				l.Email, l.UserID).Scan(&taken); err != nil {
				return err
			}
		}
		// For a taken address too, though nobody learns its secret: whoever asks for two
		// addresses learns nothing of the second from what became of the link to the first.
		raw, err = storeLink(tx.Exec, l)
		return err
	})
	if err == nil && taken {
		err = ErrEmailTaken
	}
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
	if err != nil {
		return l, err
	}
	// Asked again at each use: the account may have another email by now.
	var theirs bool
	if err := row("SELECT "+stillTheirs, l.For, l.UserID, l.Email).Scan(&theirs); err != nil {
		return Link{}, err
	}
	if !theirs {
		return Link{}, ErrNotFound
	}
	return l, nil
}

// LookAtLink gives a link that still works, and doesn't use it up.
func (m *Main) LookAtLink(raw string, what LinkFor) (Link, error) {
	l, err := m.liveLink(m.db.QueryRow, raw, what)
	if err != nil {
		return Link{}, fmt.Errorf("look at link: %w", err)
	}
	return l, nil
}
