package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// An account that waits has waits = 1. It is one for as long as a link of it
// works; when none does, its email is free and it is found by nobody, whether or not
// DropUnverified has run since.

// noLinkWorks is true of a user who has no link that works at the moment bound to it.
const noLinkWorks = "NOT EXISTS (SELECT 1 FROM email_links l WHERE l.user_id = users.id AND l.until > ?)"

// waiting says whether an account waits for its email, and if so whether it is gone.
func (m *Main) waiting(userID string) (waits, gone bool, err error) {
	err = m.db.QueryRow("SELECT "+noLinkWorks+" FROM users WHERE id = ? AND waits = 1", dbconn.Timestamp(m.now()), userID).Scan(&gone)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, false, nil
	case err != nil:
		return false, false, fmt.Errorf("is the account verified: %w", err)
	}
	return true, gone, nil
}

// makesRoom deletes the account that waits with an email, but for the one of keep: whoever
// shows that the address is theirs, or asks anew, takes its place.
func makesRoom(tx *sql.Tx, email, keep string) error {
	_, err := tx.Exec("DELETE FROM users WHERE username = ? COLLATE NOCASE AND id <> ? AND waits = 1", email, keep)
	return err
}

// SignUp makes an account that waits: it can't be used until its email is verified, by the
// link it gives, or by a new password through a link. All of it is made or nothing. An
// account that waits with this email already is replaced, with everything of it; one that is
// verified stays as it is: ErrEmailTaken. One that is never verified lives as long as a
// link that was sent for it, and then its email is free, as if nobody had signed up. as has
// what is known of whoever signs up for the count of use, one or none, kept in the same write.
func (m *Main) SignUp(email, password, terms string, until time.Time, as ...Counted) (u access.User, link string, err error) {
	if sender.TrimBlank(terms) == "" {
		return access.User{}, "", ErrNoTerms
	}
	if until.IsZero() {
		return access.User{}, "", errors.New("sign up: the link has no end")
	}
	email, err = readEmail(email)
	if err != nil {
		return access.User{}, "", fmt.Errorf("sign up: %w", err)
	}
	now := m.now()
	// The password is hashed before the email is looked at, so that it costs the same for
	// one that is taken.
	u, err = access.NewUser(email, password, now)
	if err != nil {
		return access.User{}, "", fmt.Errorf("sign up: %w", err)
	}
	taken := false
	err = m.write(func(tx *sql.Tx) error {
		if err := makesRoom(tx, email, ""); err != nil {
			return err
		}
		var err error
		if taken, err = emailTaken(tx, email); err != nil {
			return err
		}
		if err := acceptTerms(tx, u.ID, terms, now); err != nil {
			return err
		}
		// A refusal is a write too, so that it is answered no sooner than a sign-up is.
		if taken {
			_, err := tx.Exec("DELETE FROM terms_accepted WHERE user_id = ?", u.ID)
			return err
		}
		if err := access.InsertUser(tx, u); err != nil {
			return err
		}
		if err := keepCounted(tx, u.ID, as); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE users SET waits = 1 WHERE id = ?", u.ID); err != nil {
			return err
		}
		link, err = storeLink(tx.Exec, Link{UserID: u.ID, For: VerifyEmail, Email: email, Until: until})
		return err
	})
	if err == nil && taken {
		err = ErrEmailTaken
	}
	if err != nil {
		return access.User{}, "", failed("sign up", err)
	}
	return u, link, nil
}

// Waits says whether an account waits for its email to be verified. There is no account:
// false.
func (m *Main) Waits(userID string) (bool, error) {
	waits, _, err := m.waiting(userID)
	return waits, err
}

// useLink does, in one write, what a link that still works is for. do ends the link.
func (m *Main) useLink(raw string, what LinkFor, do func(tx *sql.Tx, l Link) error) error {
	return m.write(func(tx *sql.Tx) error {
		l, err := m.liveLink(tx.QueryRow, raw, what)
		if err != nil {
			return err
		}
		return do(tx, l)
	})
}

// verified ends the wait for an email: whoever used a link reads the mail of the address. An account that
// waited is then one more sign-up of the day. number is that of a sign-up that is over with this, and ""
// for any other.
func (m *Main) verified(tx *sql.Tx, userID string) (number string, err error) {
	res, err := tx.Exec("UPDATE users SET waits = 0 WHERE id = ? AND waits = 1", userID)
	n, err := dbconn.Changed(res, err)
	if err != nil {
		return "", err
	}
	if n > 0 {
		if err := m.addToDay(tx, m.now(), daySignUp, "", 0, 1); err != nil {
			return "", err
		}
	}
	return signedUp(tx, userID)
}

// endLinks ends every link of an account, and the wait for its email. number is as of verified.
func (m *Main) endLinks(tx *sql.Tx, userID string) (number string, err error) {
	if number, err = m.verified(tx, userID); err != nil {
		return "", err
	}
	_, err = tx.Exec("DELETE FROM email_links WHERE user_id = ?", userID)
	return number, err
}

// Verify uses a link to verify an email. The account can be used from then on.
func (m *Main) Verify(link string) (u access.User, err error) {
	var number string
	err = m.useLink(link, VerifyEmail, func(tx *sql.Tx, l Link) (err error) {
		if number, err = m.verified(tx, l.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM email_links WHERE user_id = ? AND purpose = ?", l.UserID, VerifyEmail); err != nil {
			return err
		}
		u, err = access.UserIn(tx, l.UserID)
		return err
	})
	if err != nil {
		return access.User{}, failed("verify email", err)
	}
	m.stepped(StepSignedUp, number, "")
	return u, nil
}

// SetPasswordByLink uses a link to choose a new password. It ends every session of the
// account and every other link, and verifies its email, which got this link. A password
// that can't be stored is refused as CheckNewPassword says, and leaves the link as it was.
func (m *Main) SetPasswordByLink(link, password string) (u access.User, err error) {
	hash, err := access.HashPassword(password)
	if err != nil {
		return access.User{}, err
	}
	var number string
	err = m.useLink(link, ResetPassword, func(tx *sql.Tx, l Link) error {
		stored, err := access.StorePasswordIn(tx, l.UserID, hash, nil)
		if err != nil {
			return err
		}
		if !stored {
			return ErrNotFound
		}
		if number, err = m.endLinks(tx, l.UserID); err != nil {
			return err
		}
		u, err = access.UserIn(tx, l.UserID)
		return err
	})
	if err != nil {
		return access.User{}, failed("set password", err)
	}
	m.stepped(StepSignedUp, number, "")
	return u, nil
}

// SetEmailByLink uses a link to change an email, to the one it was sent to. It ends every
// other link of the account, and gives the email from before. ErrEmailTaken when a verified
// account has the new one by now: nothing changes then. An account that waits there makes room.
func (m *Main) SetEmailByLink(link string) (u access.User, before string, err error) {
	err = m.useLink(link, ChangeEmail, func(tx *sql.Tx, l Link) error {
		was, err := access.UserIn(tx, l.UserID)
		if err != nil {
			return err
		}
		before = was.Username
		if err := makesRoom(tx, l.Email, l.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE users SET username = ? WHERE id = ?", l.Email, l.UserID); err != nil {
			return err
		}
		// Whoever changes their email is signed in, so their sign-up is over.
		if _, err := m.endLinks(tx, l.UserID); err != nil {
			return err
		}
		u, err = access.UserIn(tx, l.UserID)
		return err
	})
	if err != nil {
		return access.User{}, "", failed("set email", err)
	}
	return u, before, nil
}

// DropUnverified deletes the accounts that were never verified and have no link that works.
func (m *Main) DropUnverified() error {
	_, err := m.db.Exec("DELETE FROM users WHERE waits = 1 AND "+noLinkWorks, dbconn.Timestamp(m.now()))
	if err != nil {
		return fmt.Errorf("drop accounts that were never verified: %w", err)
	}
	return nil
}

// CreateSession is that of access, and refuses whoever waits: ErrNotVerified. Nobody waits
// again once verified, so no write fits between the look and the session.
func (m *Main) CreateSession(u access.User, expiry time.Duration) (string, error) {
	waits, _, err := m.waiting(u.ID)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	if waits {
		return "", fmt.Errorf("create session: %w", ErrNotVerified)
	}
	return m.Accounts.CreateSession(u, expiry)
}
