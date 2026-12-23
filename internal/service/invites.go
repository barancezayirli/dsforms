package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/google/uuid"
)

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

const inviteColumns = "id, organization_id, email, role, invited_by, sent_at, until"

func scanInvite(sc dbconn.RowScanner) (i Invite, err error) {
	err = sc.Scan(&i.ID, &i.Organization, &i.Email, &i.Role, &i.By, &i.SentAt, &i.Until)
	return i, err
}

// CreateInvite invites an email address and gives the secret part of the link, of which only
// the hash is kept. ID and SentAt are made here. Who sends it has to be a member who may, at
// that moment: an owner, or an admin for any role but owner. It ends an earlier one to the
// same address.
func (m *Main) CreateInvite(i Invite) (raw string, made Invite, err error) {
	if i.Until.IsZero() {
		return "", Invite{}, errors.New("create invite: it has no end")
	}
	if i.Email, err = readEmail(i.Email); err != nil {
		return "", Invite{}, fmt.Errorf("create invite: %w", err)
	}
	raw, hash, err := access.NewLink()
	if err != nil {
		return "", Invite{}, fmt.Errorf("create invite: %w", err)
	}
	i.ID, i.SentAt, i.Until = uuid.New().String(), m.now(), i.Until.UTC().Truncate(time.Second)
	// Who may, and whether the address is a member's, the database judges as it writes.
	_, err = m.db.Exec("INSERT INTO invites ("+inviteColumns+", link_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?) "+
		"ON CONFLICT (organization_id, email) DO UPDATE SET id = excluded.id, email = excluded.email, role = excluded.role, "+
		"invited_by = excluded.invited_by, sent_at = excluded.sent_at, until = excluded.until, link_hash = excluded.link_hash",
		i.ID, i.Organization, i.Email, i.Role, i.By, dbconn.Timestamp(i.SentAt), dbconn.Timestamp(i.Until), hash)
	if err != nil {
		return "", Invite{}, failed("create invite", err)
	}
	return raw, i, nil
}

// Invites is those of an organization that still wait, the oldest first.
func (m *Main) Invites(organization string) ([]Invite, error) {
	out, err := all(m.db, scanInvite, "SELECT "+inviteColumns+" FROM invites WHERE organization_id = ? AND until > ? ORDER BY sent_at, id",
		organization, dbconn.Timestamp(m.now()))
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	return out, nil
}

// LookAtInvite gives an invite that still waits, and doesn't use it up.
func (m *Main) LookAtInvite(raw string) (Invite, error) {
	i, err := scanInvite(m.db.QueryRow("SELECT "+inviteColumns+" FROM invites WHERE link_hash = ? AND until > ?",
		access.LinkHash(raw), dbconn.Timestamp(m.now())))
	if err != nil {
		return Invite{}, fmt.Errorf("look at invite: %w", err)
	}
	return i, nil
}

// TakeBackInvite ends one of an organization's, and says whether there was one. by is the
// account that asks: an owner, or an admin for what no owner sent (ErrOwnersInvite). For
// anybody else it is ErrMayNotInvite.
func (m *Main) TakeBackInvite(organization, id, by string) (taken bool, err error) {
	err = m.write(func(tx *sql.Tx) error {
		var role Role
		err := tx.QueryRow("SELECT role FROM members WHERE organization_id = ? AND user_id = ?", organization, by).Scan(&role)
		switch {
		case errors.Is(err, sql.ErrNoRows) || err == nil && role != Owner && role != Admin:
			return ErrMayNotInvite
		case err != nil:
			return err
		}
		var owners bool
		err = tx.QueryRow("SELECT "+ownersInvite+" FROM invites i WHERE i.organization_id = ? AND i.id = ?",
			dbconn.Timestamp(m.now()), organization, id).Scan(&owners)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		case owners && role != Owner:
			return ErrOwnersInvite
		}
		_, err = tx.Exec("DELETE FROM invites WHERE organization_id = ? AND id = ?", organization, id)
		taken = err == nil
		return err
	})
	if err != nil {
		return false, fmt.Errorf("take back invite: %w", err)
	}
	return taken, nil
}

// Join makes an account a member by an invite, which works once and for its address alone:
// ErrForSomebodyElse leaves it as it was.
func (m *Main) Join(raw, userID string) (Membership, error) {
	joined := Membership{UserID: userID, Since: m.now()}
	err := m.write(func(tx *sql.Tx) error {
		var id string
		var theirs bool
		if err := tx.QueryRow(
			"SELECT i.id, i.organization_id, i.role, u.username, u.username = i.email COLLATE NOCASE FROM invites i, users u "+
				"WHERE i.link_hash = ? AND i.until > ? AND u.id = ?",
			access.LinkHash(raw), dbconn.Timestamp(joined.Since), userID,
		).Scan(&id, &joined.Organization, &joined.Role, &joined.Email, &theirs); err != nil {
			return err
		}
		if !theirs {
			return ErrForSomebodyElse
		}
		if _, err := tx.Exec("INSERT INTO members (organization_id, user_id, role, since) VALUES (?, ?, ?, ?)",
			joined.Organization, userID, joined.Role, dbconn.Timestamp(joined.Since)); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM invites WHERE id = ?", id)
		return err
	})
	if err != nil {
		return Membership{}, failed("join", err)
	}
	return joined, nil
}

// InvitesTo is those that wait for somebody's verified email, the oldest first.
func (m *Main) InvitesTo(userID string) ([]Invite, error) { panic("todo") }

// JoinInvited is Join for an invite that is asked for by its id: ErrNotFound for whoever it
// was not sent to, as for one that never was.
func (m *Main) JoinInvited(id, userID string) (Membership, error) { panic("todo") }

// DeclineInvite ends an invite that was sent to somebody, who says no.
func (m *Main) DeclineInvite(id, userID string) error { panic("todo") }

// JoinAnew makes an account for the address an invite was sent to, verified as the link
// shows whose mailbox it is, and a member, in one write. An account that waits there makes
// room; one that is verified stays as it is: ErrEmailTaken.
func (m *Main) JoinAnew(raw, password, terms string) (access.User, Membership, error) {
	panic("todo")
}
