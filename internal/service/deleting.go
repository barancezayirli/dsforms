package service

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// theirsAlone is of an organization o that has nobody but the person ?1 as an owner.
const theirsAlone = "EXISTS (SELECT 1 FROM members WHERE organization_id = o.id AND user_id = ?1 AND role = 'owner') " +
	"AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = o.id AND user_id <> ?1 AND role = 'owner')"

// OnlyOwnerOf are the organizations that have nobody but this person as an owner, by name:
// while there is one, their account stays.
func (m *Main) OnlyOwnerOf(userID string) ([]Organization, error) {
	out, err := dbconn.All(m.db, scanOrganization, "SELECT "+organizationColumns+
		" FROM organizations o WHERE "+theirsAlone+" ORDER BY name COLLATE NOCASE, id", userID)
	if err != nil {
		return nil, fmt.Errorf("list whose only owner this is: %w", err)
	}
	return out, nil
}

// DeleteAccount deletes the account of u with all that is theirs alone, in one write: they
// leave every organization as RemoveMember has them leave one, and no address outside of an
// organization that is theirs says yes to messages any more. It is the last account too.
//
// u is as CheckPassword gave it: where the password is another by now it is ErrWrongPassword.
// The only owner of an organization stays: ErrLastOwner. One that is gone is ErrNotFound.
func (m *Main) DeleteAccount(u access.User) error {
	err := m.write(func(tx *sql.Tx) error {
		// Whoever goes by their own hand is written to no more.
		if _, err := tx.Exec("DELETE FROM deletion_letters WHERE user_id = ?", u.ID); err != nil {
			return err
		}
		return deleteAccount(tx, u)
	})
	if err != nil {
		return failed("delete account", err)
	}
	return nil
}

// deleteAccount is DeleteAccount in the write it is given.
func deleteAccount(tx *sql.Tx, u access.User) error {
	// In their own organizations the database ends what a yes of theirs stands for, as it
	// does for whoever leaves. One that another organization has ends here. A former
	// address that is somebody else's account by now is theirs.
	if _, err := tx.Exec(`DELETE FROM notice_addresses WHERE email IN (SELECT username FROM users WHERE id = ?1
    UNION SELECT email FROM former_emails WHERE user_id = ?1
        AND email NOT IN (SELECT username FROM users WHERE id <> ?1))`, u.ID); err != nil {
		return err
	}
	for _, of := range []string{"oauth_looks", "owner_looks"} {
		if _, err := tx.Exec("DELETE FROM "+of+" WHERE user_id = ?", u.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE deletions_asked SET reason = '' WHERE about = ?", u.ID); err != nil {
		return err
	}
	// The rules of the database take them out of each organization first, and refuse
	// that for an only owner (schema.go).
	return access.DeleteChecked(tx, u)
}
