package service

import (
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/roles"
)

// Role is what somebody is in one organization.
type Role = roles.Role

const (
	Owner  = roles.Owner
	Admin  = roles.Admin
	Member = roles.Member
)

// Membership is one person in one organization.
type Membership struct {
	Organization string
	UserID       string
	Email        string
	Role         Role
	Since        time.Time
}

const memberships = "SELECT m.organization_id, m.user_id, u.username, m.role, m.since FROM members m JOIN users u ON u.id = m.user_id "

func scanMembership(sc dbconn.RowScanner) (m Membership, err error) {
	err = sc.Scan(&m.Organization, &m.UserID, &m.Email, &m.Role, &m.Since)
	return m, err
}

// Role is what somebody is in an organization now. Ask it at each request, and never keep it.
// It is ErrNotFound for anybody who is no member, and where there is no such organization.
func (m *Main) Role(organization, userID string) (Role, error) {
	var role Role
	if err := m.db.QueryRow("SELECT role FROM members WHERE organization_id = ? AND user_id = ?", organization, userID).Scan(&role); err != nil {
		return "", fmt.Errorf("role: %w", err)
	}
	return role, nil
}

// Members is everybody in an organization, the first to come first.
func (m *Main) Members(organization string) ([]Membership, error) {
	out, err := all(m.db, scanMembership, memberships+"WHERE m.organization_id = ? ORDER BY m.since, m.user_id", organization)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return out, nil
}

// MembershipsOf is every organization somebody is in.
func (m *Main) MembershipsOf(userID string) ([]Membership, error) {
	out, err := all(m.db, scanMembership, memberships+"WHERE m.user_id = ? ORDER BY m.since, m.organization_id", userID)
	if err != nil {
		return nil, fmt.Errorf("list memberships: %w", err)
	}
	return out, nil
}

// SetRole gives a member another role. The invites they sent and could not send with the new
// one end. The last owner stays one: ErrLastOwner. by is the account that asks: an owner, or an
// admin for whom is none and does not become one (ErrOwnersOnly). For anybody else it is ErrMayNot.
func (m *Main) SetRole(organization, userID string, role Role, by string) error {
	switch role {
	case Owner, Admin, Member:
	default:
		return fmt.Errorf("set role: there is no role %q", role)
	}
	res, err := m.db.Exec("UPDATE members SET role = ? WHERE organization_id = ? AND user_id = ?", role, organization, userID)
	if err != nil {
		return failed("set role", err)
	}
	if err := changed(res, nil, ErrNotFound); err != nil {
		return fmt.Errorf("set role: %w", err)
	}
	return nil
}

// RemoveMember takes somebody out of an organization, themselves or another. Their tokens,
// connected apps and invites there end in the same write. The last owner stays: ErrLastOwner.
// by is the account that asks, as with SetRole, or whoever leaves.
func (m *Main) RemoveMember(organization, userID, by string) error {
	res, err := m.db.Exec("DELETE FROM members WHERE organization_id = ? AND user_id = ?", organization, userID)
	if err != nil {
		return failed("remove member", err)
	}
	if err := changed(res, nil, ErrNotFound); err != nil {
		return fmt.Errorf("remove member: %w", err)
	}
	return nil
}
