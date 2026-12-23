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
		_, err := tx.Exec("INSERT INTO terms_accepted (user_id, version, accepted_at) VALUES (?, ?, ?)", id, terms, dbconn.Timestamp(now))
		return err
	})
	if err != nil {
		return access.User{}, failed("create account", err)
	}
	return u, nil
}

// GetUserByUsername is the account of the mailbox that an email names.
func (m *Main) GetUserByUsername(email string) (access.User, error) {
	// What is no email is read as "", which no account has.
	address, _ := readEmail(email)
	return m.Accounts.GetUserByUsername(address)
}

// CheckPassword is who signs in with this email and password. For the right password of an
// account that waits it gives the account too, beside ErrNotVerified.
func (m *Main) CheckPassword(email, password string) (access.User, error) {
	address, _ := readEmail(email) // as above: the answer, and its cost, of an unknown one
	return m.Accounts.CheckPassword(address, password)
}

// DeleteUser deletes an account, with all that is its alone. The last owner of an
// organization stays: ErrLastOwner.
func (m *Main) DeleteUser(id string) error {
	if err := m.Accounts.DeleteUser(id); err != nil {
		return failed("delete account", err)
	}
	return nil
}

// AcceptedTerms is what an account accepted when it was made.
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
