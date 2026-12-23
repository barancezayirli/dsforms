// Package service holds the main database of the hosted service: who belongs to which
// organization, what each of them may use and how much of it is used. It never holds a
// message, nor a word, a sender or an address of a visitor (decision record 0004).
//
// What must never break is kept by the database itself, whoever writes to it: an
// organization has an owner, a link works once, an email has one account, one plan at most
// is the first one, and a person has one free organization (CreateOrganization).
package service

import (
	"database/sql"
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// ErrNotFound is the answer to an id, a link or an invite that is not there, and to one
// that no longer works. It is the same for another organization's.
var ErrNotFound = access.ErrNotFound

var (
	ErrNoTerms         = errors.New("no version of the terms was accepted")
	ErrEmailTaken      = errors.New("there is an account with this email")
	ErrNotOpen         = errors.New("there is no plan for new organizations yet")
	ErrOneOnFirstPlan  = errors.New("whoever made this organization has another free one, from the first plan")
	ErrLastOwner       = errors.New("an organization always has an owner")
	ErrMayNotInvite    = errors.New("this person may not invite somebody with this role")
	ErrAlreadyMember   = errors.New("this person is a member already")
	ErrForSomebodyElse = errors.New("this invite was sent to another address")
	ErrAddressTaken    = errors.New("this address belongs to a form or a waitlist already")
)

// Main is the main database.
type Main struct {
	// Accounts is the people and their sessions. The email is the user name, and its
	// capitals, A to Z, make no difference. Tokens and connected apps belong to one
	// organization: make and list them through For.
	*access.Accounts

	// Now is the clock. Set it before use; nil is time.Now.
	Now func() time.Time

	db *sql.DB
}

// Open opens the main database in the folder of the hosted service, service.db, and makes
// it when the service is new. Where it is missing or empty and organizations have databases
// (orgs/<id>.db), or it can't be seen whether they do, that is an error and nothing is made.
func Open(dir string) (*Main, error) { panic("todo") }

// Close closes the database.
func (m *Main) Close() error { panic("todo") }

// DB is for a backup of it.
func (m *Main) DB() *sql.DB { panic("todo") }
