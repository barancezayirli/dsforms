package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/google/uuid"
)

// Organization is what owns forms, messages, waitlists and rules.
type Organization struct {
	ID     string // random, and one plain part of an address
	Name   string
	Plan   string // the plan's id
	MadeBy string // an account's id
	MadeAt time.Time
}

const organizationColumns = "id, name, plan, made_by, made_at"

func scanOrganization(sc dbconn.RowScanner) (o Organization, err error) {
	err = sc.Scan(&o.ID, &o.Name, &o.Plan, &o.MadeBy, &o.MadeAt)
	return o, err
}

// CreateOrganization makes one on the first plan, with whoever makes it as its owner. That is
// ErrNotOpen without such a plan, and ErrOneOnFirstPlan for whoever has a free one already:
// one they made that is on the first plan, or that was made there and got no other plan since,
// also when another plan is the first one by now. It counts for whoever made it, not for who
// owns it, and also after they left it.
// The name is as ReadName gives it, or refused as it says.
func (m *Main) CreateOrganization(name, userID string) (Organization, error) {
	name, err := ReadName(name)
	if err != nil {
		return Organization{}, fmt.Errorf("create organization: %w", err)
	}
	o := Organization{ID: uuid.New().String(), Name: name, MadeBy: userID, MadeAt: m.now()}
	err = m.write(func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT id FROM plans WHERE first = 1").Scan(&o.Plan)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotOpen
		}
		if err != nil {
			return err
		}
		made := dbconn.Timestamp(o.MadeAt)
		if _, err := tx.Exec("INSERT INTO organizations ("+organizationColumns+") VALUES (?, ?, ?, ?, ?)",
			o.ID, o.Name, o.Plan, o.MadeBy, made); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO members (organization_id, user_id, role, since) VALUES (?, ?, ?, ?)", o.ID, userID, Owner, made)
		return err
	})
	if err != nil {
		return Organization{}, failed("create organization", err)
	}
	return o, nil
}

// Organization is one by its id.
func (m *Main) Organization(id string) (Organization, error) {
	o, err := scanOrganization(m.db.QueryRow("SELECT "+organizationColumns+" FROM organizations WHERE id = ?", id))
	if err != nil {
		return Organization{}, fmt.Errorf("get organization: %w", err)
	}
	return o, nil
}

// Organizations is every one, the oldest first.
func (m *Main) Organizations() ([]Organization, error) {
	out, err := all(m.db, scanOrganization, "SELECT "+organizationColumns+" FROM organizations ORDER BY made_at, id")
	if err != nil {
		return nil, fmt.Errorf("list organizations: %w", err)
	}
	return out, nil
}

// RenameOrganization gives one another name, as ReadName reads it. Two can have the same.
func (m *Main) RenameOrganization(id, name string) error {
	name, err := ReadName(name)
	if err != nil {
		return fmt.Errorf("rename organization: %w", err)
	}
	res, err := m.db.Exec("UPDATE organizations SET name = ? WHERE id = ?", name, id)
	if err := changed(res, err, noOrganization(id)); err != nil {
		return fmt.Errorf("rename organization: %w", err)
	}
	return nil
}

// PutOnPlan gives an organization another plan. Its exception stays. Putting it on the first
// one is ErrOneOnFirstPlan when whoever made it has another free one.
func (m *Main) PutOnPlan(organization, plan string) error {
	err := m.write(func(tx *sql.Tx) error {
		var there, known bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM organizations WHERE id = ?), EXISTS (SELECT 1 FROM plans WHERE id = ?)",
			organization, plan).Scan(&there, &known); err != nil {
			return err
		}
		if !there {
			return noOrganization(organization)
		}
		if !known {
			return missing(fmt.Sprintf("no plan %q", plan))
		}
		_, err := tx.Exec("UPDATE organizations SET plan = ? WHERE id = ?", plan, organization)
		return err
	})
	if err != nil {
		return failed("put on plan", err)
	}
	return nil
}
