package service

import "time"

// Invite is one that waits for its answer.
type Invite struct {
	ID           string
	Organization string
	Email        string
	Role         Role
	By           string // an account's id
	SentAt       time.Time
	Until        time.Time
}

// CreateInvite invites an email address and gives the secret part of the link, of which only
// the hash is kept. ID and SentAt are made here. Who sends it has to be a member who may, at
// that moment: an owner, or an admin for any role but owner. It ends an earlier one to the
// same address.
func (m *Main) CreateInvite(i Invite) (raw string, made Invite, err error) { panic("todo") }

// Invites is those of an organization that still wait, the oldest first.
func (m *Main) Invites(organization string) ([]Invite, error) { panic("todo") }

// LookAtInvite gives an invite that still waits, and doesn't use it up.
func (m *Main) LookAtInvite(raw string) (Invite, error) { panic("todo") }

// TakeBackInvite ends one of an organization's, and says whether there was one.
func (m *Main) TakeBackInvite(organization, id string) (bool, error) { panic("todo") }

// Join makes an account a member by an invite, which works once and for its address alone:
// ErrForSomebodyElse leaves it as it was.
func (m *Main) Join(raw, userID string) (Membership, error) { panic("todo") }
