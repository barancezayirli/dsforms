package service

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/roles"
)

// Whose tokens and connected apps somebody may see and end in an organization is what
// package roles says of their role now: an owner everybody's, an admin their own and those
// of members, a member their own.

// TokenOf is a token, with the email of whoever made it.
type TokenOf struct {
	access.APIToken
	Email string
}

// AppOf is a connected app, with the person who let it in.
type AppOf struct {
	access.OAuthGrant
	Email string
}

// TokensFor lists the tokens and connected apps of an organization that userID may end. It is
// ErrNotFound for somebody who is not in it.
func (m *Main) TokensFor(organization, userID string) ([]TokenOf, []AppOf, error) {
	members, err := m.Members(organization)
	if err != nil {
		return nil, nil, fmt.Errorf("list tokens: %w", err)
	}
	of := map[string]Membership{}
	for _, one := range members {
		of[one.UserID] = one
	}
	asker, ok := of[userID]
	if !ok {
		return nil, nil, fmt.Errorf("list tokens: %w", ErrNotFound)
	}
	who := roles.As(asker.Role)
	may := func(owner string) (email string, ok bool) {
		return of[owner].Email, who.MayEnd(owner == userID, of[owner].Role)
	}

	all, err := access.EveryToken(m.For(organization))
	if err != nil {
		return nil, nil, fmt.Errorf("list tokens: %w", err)
	}
	var tokens []TokenOf
	for _, one := range all {
		if email, ok := may(one.UserID); ok {
			tokens = append(tokens, TokenOf{one, email})
		}
	}
	grants, err := access.EveryGrant(m.For(organization))
	if err != nil {
		return nil, nil, fmt.Errorf("list tokens: %w", err)
	}
	var apps []AppOf
	for _, one := range grants {
		if email, ok := may(one.UserID); ok {
			apps = append(apps, AppOf{one, email})
		}
	}
	return tokens, apps, nil
}

// EndToken ends a token of an organization, where by may do that now. It is ErrNotFound for
// one that by may not end, as for one that never was.
func (m *Main) EndToken(organization, id, by string) error {
	return m.end("end token", "SELECT user_id FROM api_tokens WHERE organization_id = ? AND id = ? AND grant_id = ''", organization, id, by,
		func(tx *sql.Tx) error {
			_, err := tx.Exec("DELETE FROM api_tokens WHERE organization_id = ? AND id = ?", organization, id)
			return err
		})
}

// EndApp is EndToken for a connected app, with all it was given.
func (m *Main) EndApp(organization, id, by string) error {
	return m.end("end app", "SELECT user_id FROM oauth_grants WHERE organization_id = ? AND id = ?", organization, id, by,
		func(tx *sql.Tx) error { return access.EndGrant(tx, id) })
}

// end asks whose one is and whether by may end it, and has remove do it, in one write.
func (m *Main) end(what, whose, organization, id, by string, remove func(tx *sql.Tx) error) error {
	err := m.write(func(tx *sql.Tx) error {
		// The role of somebody, "" for whoever is not in the organization.
		role := func(userID string) (r Role, err error) {
			err = tx.QueryRow("SELECT role FROM members WHERE organization_id = ? AND user_id = ?", organization, userID).Scan(&r)
			if errors.Is(err, sql.ErrNoRows) {
				return "", nil
			}
			return r, err
		}
		var owner string
		if err := tx.QueryRow(whose, organization, id).Scan(&owner); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		asker, err := role(by)
		if err != nil {
			return err
		}
		theirs, err := role(owner)
		if err != nil {
			return err
		}
		if asker == "" || !roles.As(asker).MayEnd(owner == by, theirs) {
			return ErrNotFound
		}
		return remove(tx)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
