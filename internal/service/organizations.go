package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Organization is what owns forms, messages, waitlists and rules.
type Organization struct {
	ID     string // random, and one plain part of an address
	Name   string
	Plan   string // the plan's id
	MadeBy string // an account's id
	MadeAt time.Time
	// DatabaseToMake says that its database was never opened yet, so that one that is
	// missing is made. Only such a one is.
	DatabaseToMake bool
}

const organizationColumns = "id, name, plan, made_by, made_at, to_make"

func scanOrganization(sc dbconn.RowScanner) (o Organization, err error) {
	err = sc.Scan(&o.ID, &o.Name, &o.Plan, &o.MadeBy, &o.MadeAt, &o.DatabaseToMake)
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
	o := Organization{ID: uuid.New().String(), Name: name, MadeBy: userID, MadeAt: m.now(), DatabaseToMake: true}
	err = m.write(func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT id FROM plans WHERE first = 1").Scan(&o.Plan)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotOpen
		}
		if err != nil {
			return err
		}
		made := dbconn.Timestamp(o.MadeAt)
		if _, err := tx.Exec("INSERT INTO organizations ("+organizationColumns+") VALUES (?, ?, ?, ?, ?, ?)",
			o.ID, o.Name, o.Plan, o.MadeBy, made, o.DatabaseToMake); err != nil {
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

// HasFreeOne says whether somebody has a free organization, so that another is refused with
// ErrOneOnFirstPlan.
func (m *Main) HasFreeOne(userID string) (has bool, err error) {
	err = m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM organizations WHERE made_by = ? AND "+counts+")", userID).Scan(&has)
	if err != nil {
		return false, failed("whether somebody has a free organization", err)
	}
	return has, nil
}

// FreeOneOwned is the free organization that somebody made and owns still, "" for none.
func (m *Main) FreeOneOwned(userID string) (id string, err error) {
	err = m.db.QueryRow("SELECT id FROM organizations WHERE made_by = ? AND "+counts+
		" AND id IN (SELECT organization_id FROM members WHERE user_id = ? AND role = ?) ORDER BY made_at, id LIMIT 1",
		userID, userID, Owner).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", failed("whose plans a second organization leads to", err)
	}
	return id, nil
}

// DatabaseMadeLater notes that the database of an organization was opened, without holding up
// whoever opened it for the turn to write. A failure is a log line, and the next opening
// tries again. A stop waits for it.
func (m *Main) DatabaseMadeLater(organization string) {
	m.Work.Go("organization's database noted", func() {
		if _, err := m.db.Exec("UPDATE organizations SET to_make = 0 WHERE id = ?", organization); err != nil {
			log.Printf("noting that organization %s has its database: %v", organization, err)
		}
	})
}

// thereAndStays says, in SQL, whether there is an organization of the id it is bound to that is not being deleted.
const thereAndStays = "EXISTS (SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL)"

// stays is ErrNotFound for an organization that is being deleted, and for none such.
func stays(tx *sql.Tx, organization string) error {
	var there bool
	if err := tx.QueryRow("SELECT "+thereAndStays, organization).Scan(&there); err != nil {
		return err
	}
	if !there {
		return noOrganization(organization)
	}
	return nil
}

// Organization is one by its id.
func (m *Main) Organization(id string) (Organization, error) {
	o, err := scanOrganization(m.db.QueryRow("SELECT "+organizationColumns+" FROM organizations WHERE id = ? AND leaving_at IS NULL", id))
	if err != nil {
		return Organization{}, fmt.Errorf("get organization: %w", err)
	}
	return o, nil
}

// Organizations is every one, the oldest first.
func (m *Main) Organizations() ([]Organization, error) {
	out, err := dbconn.All(m.db, scanOrganization, "SELECT "+organizationColumns+" FROM organizations WHERE leaving_at IS NULL ORDER BY made_at, id")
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
	res, err := m.db.Exec("UPDATE organizations SET name = ? WHERE id = ? AND leaving_at IS NULL", name, id)
	if err := dbconn.Reached(res, err, noOrganization(id)); err != nil {
		return fmt.Errorf("rename organization: %w", err)
	}
	return nil
}

// PutOnPlan gives an organization another plan. Its exception stays. Putting it on the first
// one is ErrOneOnFirstPlan when whoever made it has another free one.
func (m *Main) PutOnPlan(organization, plan string) error {
	err := m.write(func(tx *sql.Tx) error {
		var there, known bool
		if err := tx.QueryRow("SELECT "+thereAndStays+", EXISTS (SELECT 1 FROM plans WHERE id = ?)",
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
