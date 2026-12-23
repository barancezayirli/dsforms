package service

import "time"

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
func (m *Main) CreateLink(l Link) (raw string, err error) { panic("todo") }

// LookAtLink gives a link that still works, and doesn't use it up.
func (m *Main) LookAtLink(raw string, what LinkFor) (Link, error) { panic("todo") }

// UseLink gives a link that still works, once.
func (m *Main) UseLink(raw string, what LinkFor) (Link, error) { panic("todo") }
