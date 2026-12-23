package service

import "time"

// Role is what somebody is in one organization.
type Role string

const (
	Owner  Role = "owner"
	Admin  Role = "admin"
	Member Role = "member"
)

// Membership is one person in one organization.
type Membership struct {
	Organization string
	UserID       string
	Email        string
	Role         Role
	Since        time.Time
}

// Role is what somebody is in an organization now. Ask it at each request, and never keep it.
// It is ErrNotFound for anybody who is no member, and where there is no such organization.
func (m *Main) Role(organization, userID string) (Role, error) { panic("todo") }

// Members is everybody in an organization, the first to come first.
func (m *Main) Members(organization string) ([]Membership, error) { panic("todo") }

// MembershipsOf is every organization somebody is in.
func (m *Main) MembershipsOf(userID string) ([]Membership, error) { panic("todo") }

// SetRole gives a member another role. The invites they sent and could not send with the new
// one end. The last owner stays one: ErrLastOwner. Who may do this is asked elsewhere.
func (m *Main) SetRole(organization, userID string, role Role) error { panic("todo") }

// RemoveMember takes somebody out of an organization, themselves or another. Their tokens,
// connected apps and invites there end in the same write. The last owner stays: ErrLastOwner.
func (m *Main) RemoveMember(organization, userID string) error { panic("todo") }
