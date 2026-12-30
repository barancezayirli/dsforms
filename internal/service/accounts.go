package service

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// Terms is what somebody accepted.
type Terms struct {
	Version string
	At      time.Time
}

// CreateAccount makes an account with the version of the terms that was accepted, all of it
// or nothing. Its user name is the email as readEmail gives it, which has to be known to be
// theirs, as by an invite that was sent there: it counts as verified. Whoever only says so
// goes through SignUp.
// Exported for the tests of other packages: of the program, only what fills a folder for them calls it.
func (m *Main) CreateAccount(email, password, terms string) (access.User, error) {
	if sender.TrimBlank(terms) == "" {
		return access.User{}, ErrNoTerms
	}
	email, err := readEmail(email)
	if err != nil {
		return access.User{}, fmt.Errorf("create account: %w", err)
	}
	now := m.now()
	u, err := access.CreateUserWith(m.Accounts, email, password, now, func(tx *sql.Tx, id string) error {
		if err := makesRoom(tx, email, id); err != nil {
			return err
		}
		if err := m.addToDay(tx, now, daySignUp, "", 0, 1); err != nil {
			return err
		}
		return acceptTerms(tx, id, terms, now)
	})
	if err != nil {
		return access.User{}, failed("create account", err)
	}
	return u, nil
}

// GetUserByUsername is the account of the mailbox that an email names. One that waits and
// is gone is not there.
func (m *Main) GetUserByUsername(email string) (access.User, error) {
	// What is no email is read as "", which no account has.
	address, _ := readEmail(email)
	u, err := m.Accounts.GetUserByUsername(address)
	if err != nil {
		return access.User{}, err
	}
	_, gone, err := m.waiting(u.ID)
	if err != nil {
		return access.User{}, err
	}
	if gone {
		return access.User{}, fmt.Errorf("user not found: %w", ErrNotFound)
	}
	return u, nil
}

// CheckPassword is who signs in with this email and password. For the right password of an
// account that waits it gives the account too, beside ErrNotVerified.
func (m *Main) CheckPassword(email, password string) (access.User, error) {
	address, _ := readEmail(email) // as above: the answer, and its cost, of an unknown one
	u, err := m.Accounts.CheckPassword(address, password)
	if err != nil {
		return access.User{}, err
	}
	waits, gone, err := m.waiting(u.ID)
	switch {
	case err != nil:
		return access.User{}, err
	case gone:
		return access.User{}, fmt.Errorf("check password: %w", access.ErrWrongPassword)
	case waits:
		return u, fmt.Errorf("check password: %w", ErrNotVerified)
	}
	return u, nil
}

// DeleteUser deletes an account, with all that is its alone. The last owner of an
// organization stays: ErrLastOwner.
func (m *Main) DeleteUser(id string) error {
	if err := m.Accounts.DeleteUser(id); err != nil {
		return failed("delete account", err)
	}
	return nil
}

// emailTaken says whether an account signs in with this email, however it is typed.
func emailTaken(tx *sql.Tx, email string) (taken bool, err error) {
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM users WHERE username = ? COLLATE NOCASE)", email).Scan(&taken)
	return taken, err
}

// acceptTerms notes which version of the terms an account accepted, in the write that makes it.
func acceptTerms(tx *sql.Tx, userID, version string, now time.Time) error {
	_, err := tx.Exec("INSERT INTO terms_accepted (user_id, version, accepted_at) VALUES (?, ?, ?)", userID, version, dbconn.Timestamp(now))
	return err
}

// AcceptedTerms is what an account accepted when it was made.
// Exported for the tests of other packages: the program calls it nowhere.
func (m *Main) AcceptedTerms(userID string) (Terms, error) {
	var t Terms
	if err := m.db.QueryRow("SELECT version, accepted_at FROM terms_accepted WHERE user_id = ?", userID).Scan(&t.Version, &t.At); err != nil {
		return Terms{}, fmt.Errorf("accepted terms: %w", err)
	}
	return t, nil
}

// For is the accounts as the pages and agents of one organization ask them. A token, a code
// and a connected app made there belong to it, and only its own are found, listed or ended.
// Only a member can have one, and it ends as they stop being one.
func (m *Main) For(organization string) *access.Accounts {
	return access.Of(m.Accounts, organization)
}

// OrganizationOfToken is the token for a raw value, as GetAPIToken gives it, and whose it is.
func (m *Main) OrganizationOfToken(raw string) (organization string, token access.APIToken, err error) {
	return access.TokenAndOrganization(m.Accounts, raw)
}
