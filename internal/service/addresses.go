package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

// AddressOf is what a visitor's request is sent to.
type AddressOf string

const (
	AForm     AddressOf = "form"
	AWaitlist AddressOf = "waitlist"
)

// AddAddress notes whose a form or a waitlist is, before that is made in the organization's
// own database. An id is for one of them: ErrAddressTaken. A plan has so many forms, and one
// more is refused with a *plan.FullError: what is in force is read in the write that adds
// the address, so of two that ask for the last place one gets it. Waitlists have no number.
func (m *Main) AddAddress(organization string, of AddressOf, id string) error {
	return m.addAddress(organization, of, id, nil)
}

// addAddress is AddAddress, with what else is done in its write once the address has its place.
func (m *Main) addAddress(organization string, of AddressOf, id string, also func(*sql.Tx) error) error {
	err := m.write(func(tx *sql.Tx) error {
		res, err := tx.Exec("INSERT INTO addresses (id, organization_id, kind, added_at) SELECT ?, id, ?, ? FROM organizations WHERE id = ? AND leaving_at IS NULL",
			id, of, dbconn.Timestamp(m.now()), organization)
		if err != nil {
			return err
		}
		if err := dbconn.Reached(res, nil, noOrganization(organization)); err != nil {
			return err
		}
		if of != AForm {
			return nil
		}
		if err := m.roomForAForm(tx, organization); err != nil || also == nil {
			return err
		}
		return also(tx)
	})
	if err != nil {
		return failed("add address", err)
	}
	return nil
}

// roomForAForm says whether the form whose address was just added is one the plan has.
func (m *Main) roomForAForm(tx *sql.Tx, organization string) error {
	may, err := m.inForce(tx.QueryRow, organization)
	if err != nil {
		return err
	}
	forms, err := formsOf(tx.QueryRow, organization)
	if err != nil {
		return err
	}
	if room := may.Room(plan.Forms, plan.Usage{Forms: forms - 1}); room.Full() {
		return &plan.FullError{Room: room}
	}
	return nil
}

// markGone notes whether an address is gone: the answer, the address and its organization.
const markGone = "UPDATE addresses SET gone = ? WHERE id = ? AND organization_id = ?"

// formsThere counts the forms of an organization that are not gone: the organization, AForm.
const formsThere = "SELECT COUNT(*) FROM addresses WHERE organization_id = ? AND kind = ? AND gone = 0"

// formsOfEach is formsThere of an organization o, as a part of a query of many: AForm.
const formsOfEach = "(SELECT COUNT(*) FROM addresses WHERE organization_id = o.id AND kind = ? AND gone = 0)"

// formsOf is how many forms an organization has, as formsThere counts them.
func formsOf(queryRow func(string, ...any) *sql.Row, organization string) (n int, err error) {
	err = queryRow(formsThere, organization, AForm).Scan(&n)
	return n, err
}

// AddressLost notes that a form or waitlist leads nowhere: it was deleted, or found so. Its id
// stays the organization's, so that a visitor gets the right page, and counts toward no limit.
// It notes that first and then has stillLost look once more, without the turn to write, which every
// organization waits for: an organization may have been put back since the first look, and
// the form that is there again keeps its address. A restore notes its addresses before it
// writes the form, so whenever it comes, it or this look has the last word. Where the look
// fails nothing is taken from the address.
func (m *Main) AddressLost(organization, id string, stillLost func() (bool, error)) error {
	res, err := m.db.Exec(markGone+" AND gone = 0", 1, id, organization)
	if err == nil {
		var noted int
		if noted, err = dbconn.Changed(res, nil); err == nil && noted == 0 {
			// It is gone already, or it is no address of the organization.
			var there int
			err = m.db.QueryRow("SELECT 1 FROM addresses WHERE id = ? AND organization_id = ?", id, organization).Scan(&there)
			if err == nil {
				return nil
			}
		}
	}
	if err != nil {
		return fmt.Errorf("address lost: %w", err)
	}
	lost, err := stillLost()
	if err == nil && lost {
		return nil
	}
	if _, back := m.db.Exec(markGone, 0, id, organization); back != nil {
		err = errors.Join(err, back)
	}
	if err != nil {
		return fmt.Errorf("address lost: %w", err)
	}
	return nil
}

// GoneAddresses is the ids of an organization's addresses that count as gone.
func (m *Main) GoneAddresses(organization string) ([]string, error) {
	out, err := dbconn.All(m.db, dbconn.Text,
		"SELECT id FROM addresses WHERE organization_id = ? AND gone = 1 ORDER BY added_at, id", organization)
	if err != nil {
		return nil, fmt.Errorf("list gone addresses: %w", err)
	}
	return out, nil
}

// AddressFound takes back that an address is gone: what it is of is there. One that is no
// longer the organization's is left as it is.
func (m *Main) AddressFound(organization, id string) error {
	if _, err := m.db.Exec(markGone, 0, id, organization); err != nil {
		return fmt.Errorf("address found: %w", err)
	}
	return nil
}

// OrganizationAt is whose a form or a waitlist is or was. suspended, where one is given, says whether that
// organization is: in the one question, so that nothing more has to be read before a visitor is answered.
func (m *Main) OrganizationAt(id string, suspended ...*bool) (organization string, err error) {
	var shut bool
	if err := m.db.QueryRow("SELECT a.organization_id, "+isSuspended+" FROM addresses a "+
		"LEFT JOIN organizations o ON o.id = a.organization_id WHERE a.id = ?", id).Scan(&organization, &shut); err != nil {
		return "", fmt.Errorf("organization at an address: %w", err)
	}
	for _, one := range suspended {
		*one = shut
	}
	return organization, nil
}

// Address is a form or a waitlist that is not gone.
type Address struct {
	ID    string
	Of    AddressOf
	Since time.Time // when it was added, which is before it is made
}

// Addresses is the forms and waitlists of an organization that are not gone, the oldest first.
func (m *Main) Addresses(organization string) ([]Address, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (a Address, err error) { return a, sc.Scan(&a.ID, &a.Of, &a.Since) },
		"SELECT id, kind, added_at FROM addresses WHERE organization_id = ? AND gone = 0 ORDER BY added_at, id", organization)
	if err != nil {
		return nil, fmt.Errorf("list addresses: %w", err)
	}
	return out, nil
}
