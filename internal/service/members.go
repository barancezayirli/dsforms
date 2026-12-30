package service

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
// suspended, where one is given, says whether the organization is.
func (m *Main) Role(organization, userID string, suspended ...*bool) (Role, error) {
	var role Role
	var shut bool
	if err := m.db.QueryRow("SELECT m.role, "+isSuspended+" FROM members m LEFT JOIN organizations o ON o.id = m.organization_id "+
		"WHERE m.organization_id = ? AND m.user_id = ?", organization, userID).Scan(&role, &shut); err != nil {
		return "", fmt.Errorf("role: %w", err)
	}
	for _, one := range suspended {
		*one = shut
	}
	return role, nil
}

// roleIn reads what somebody is in an organization: sql.ErrNoRows for who is no member.
func roleIn(queryRow func(string, ...any) *sql.Row, organization, userID string) (role Role, err error) {
	err = queryRow("SELECT role FROM members WHERE organization_id = ? AND user_id = ?", organization, userID).Scan(&role)
	return role, err
}

// Members is everybody in an organization, the first to come first.
func (m *Main) Members(organization string) ([]Membership, error) {
	out, err := dbconn.All(m.db, scanMembership, memberships+"WHERE m.organization_id = ? ORDER BY m.since, m.user_id", organization)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return out, nil
}

// MembershipsOf is every organization somebody is in.
func (m *Main) MembershipsOf(userID string) ([]Membership, error) {
	out, err := dbconn.All(m.db, scanMembership, memberships+"WHERE m.user_id = ? ORDER BY m.since, m.organization_id", userID)
	if err != nil {
		return nil, fmt.Errorf("list memberships: %w", err)
	}
	return out, nil
}

// SetRole gives a member another role. The invites they sent and could not send with the new
// one end. The last owner stays one: ErrLastOwner. by is the account that asks: an owner, or an
// admin for whom is none and does not become one (ErrOwnersOnly). For anybody else it is ErrMayNot.
func (m *Main) SetRole(organization, userID string, role Role, by string) error {
	if !slices.Contains(roles.All, role) {
		return fmt.Errorf("set role: there is no role %q", role)
	}
	err := m.write(func(tx *sql.Tx) error {
		if err := mayChange(tx, organization, userID, by, role == Owner); err != nil {
			return err
		}
		res, err := tx.Exec("UPDATE members SET role = ? WHERE organization_id = ? AND user_id = ?", role, organization, userID)
		return dbconn.Reached(res, err, ErrNotFound)
	})
	if err != nil {
		return failed("set role", err)
	}
	return nil
}

// RemoveMember takes somebody out of an organization, themselves or another. Their tokens,
// connected apps and invites there end in the same write, and their address is noted among
// the Leavers. The last owner stays: ErrLastOwner. by is the account that asks, as with
// SetRole, or whoever leaves.
func (m *Main) RemoveMember(organization, userID, by string) error {
	err := m.write(func(tx *sql.Tx) error {
		leaves, nothing := by == userID, ErrNotFound
		if leaves {
			nothing = ErrMayNot // whoever is no member has nothing to ask here
		} else if err := mayChange(tx, organization, userID, by, false); err != nil {
			return err
		}
		res, err := tx.Exec("DELETE FROM members WHERE organization_id = ? AND user_id = ?", organization, userID)
		return dbconn.Reached(res, err, nothing)
	})
	if err != nil {
		return failed("remove member", err)
	}
	return nil
}

// whoIs is what somebody may do in an organization, as a write sees it: nothing for
// whoever is no member.
func whoIs(tx *sql.Tx, organization, userID string) (roles.Who, Role, error) {
	role, err := roleIn(tx.QueryRow, organization, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return roles.Who{}, "", nil
	}
	return roles.As(role), role, err
}

// mayChange says whether by may change what userID is, in the write that does it. toOwner
// says that they would become an owner. Who may not is told that, and not whether somebody
// is there.
func mayChange(tx *sql.Tx, organization, userID, by string, toOwner bool) error {
	asks, _, err := whoIs(tx, organization, by)
	if err != nil {
		return err
	}
	if !asks.Can(roles.People) {
		return ErrMayNot
	}
	_, is, err := whoIs(tx, organization, userID)
	switch {
	case err != nil:
		return err
	case is == "":
		return ErrNotFound
	case (is == Owner || toOwner) && !asks.Can(roles.Owners):
		return ErrOwnersOnly
	}
	return nil
}
