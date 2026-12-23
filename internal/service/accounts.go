package service

import (
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// Terms is what somebody accepted.
type Terms struct {
	Version string
	At      time.Time
}

// CreateAccount makes an account with the version of the terms that was accepted, all of it
// or nothing. No other way makes one.
func (m *Main) CreateAccount(email, password, terms string) (access.User, error) { panic("todo") }

// AcceptedTerms is what an account accepted when it was made.
func (m *Main) AcceptedTerms(userID string) (Terms, error) { panic("todo") }

// For is the accounts as the pages and agents of one organization ask them. A token, a code
// and a connected app made there belong to it, and only its own are found, listed or ended.
// Only a member can have one, and it ends as they stop being one.
func (m *Main) For(organization string) *access.Accounts { panic("todo") }

// OrganizationOfToken is the token for a raw value, as GetAPIToken gives it, and whose it is.
func (m *Main) OrganizationOfToken(raw string) (organization string, token access.APIToken, err error) {
	panic("todo")
}
