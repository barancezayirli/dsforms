package service

// The files with everything of an organization: which there are, not what is in them. An
// organization has at most one that is being made or has failed, and one that is ready,
// which stays until the next is there.

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What an Export is.
const (
	ExportMaking = "making"
	ExportReady  = "ready"
	ExportFailed = "failed"
)

// Export is one such file.
type Export struct {
	ID, Organization string
	User             string // the account that asked for it
	Asked            time.Time
	State            string
	Begun            int    // how often its making was begun
	Name             string // what a browser keeps it as
	Size             int64
	Until            time.Time // its last moment, zero while it is not ready
	Mail             int       // how often the email about it may still be sent
}

// A kill can leave it unknown whether an email arrived: so it is sent once more, and no further.
const mailSends = 2

const exports = "SELECT id, organization_id, user_id, asked_at, state, begun, name, size, until, mail FROM exports "

func scanExport(row dbconn.RowScanner) (e Export, err error) {
	var until any
	err = row.Scan(&e.ID, &e.Organization, &e.User, &e.Asked, &e.State, &e.Begun, &e.Name, &e.Size, &until, &e.Mail)
	e.Until = dbconn.TimeValue(until)
	return e, err
}

// AskExport notes that somebody wants the file of an organization, and says false where one
// is being made already, which stays as it is. One that failed is gone then.
func (m *Main) AskExport(organization, userID string) (e Export, asked bool, err error) {
	err = m.write(func(tx *sql.Tx) error {
		if err := stays(tx, organization); err != nil {
			return err
		}
		var making int
		if err := tx.QueryRow("SELECT COUNT(*) FROM exports WHERE organization_id = ? AND state = ?", organization, ExportMaking).Scan(&making); err != nil {
			return err
		}
		if making > 0 {
			return nil
		}
		if _, err := tx.Exec("DELETE FROM exports WHERE organization_id = ? AND state = ?", organization, ExportFailed); err != nil {
			return err
		}
		e = Export{ID: uuid.New().String(), Organization: organization, User: userID, Asked: m.now(), State: ExportMaking}
		asked = true
		_, err := tx.Exec("INSERT INTO exports (id, organization_id, user_id, asked_at, state) VALUES (?, ?, ?, ?, ?)",
			e.ID, organization, userID, dbconn.Timestamp(e.Asked), e.State)
		return err
	})
	if err != nil {
		return Export{}, false, failed("ask for an export", err)
	}
	return e, asked, nil
}

// ofOneThatStays leaves out the exports of an organization that is being deleted: they are
// kept until their files are gone.
const ofOneThatStays = "organization_id IN (SELECT id FROM organizations WHERE leaving_at IS NULL)"

// ExportsOf is those of an organization, the newest first.
func (m *Main) ExportsOf(organization string) ([]Export, error) {
	out, err := dbconn.All(m.db, scanExport, exports+"WHERE organization_id = ? AND "+ofOneThatStays+" ORDER BY asked_at DESC, id LIMIT 10", organization)
	if err != nil {
		return nil, fmt.Errorf("list exports: %w", err)
	}
	return out, nil
}

// Exports is those of every organization, the first asked first: at most two of each.
func (m *Main) Exports() ([]Export, error) {
	out, err := dbconn.All(m.db, scanExport, exports+"ORDER BY asked_at, id")
	if err != nil {
		return nil, fmt.Errorf("list exports: %w", err)
	}
	return out, nil
}

// ExportBegun counts that the making of one begins. ErrNotFound: it is not to be made.
func (m *Main) ExportBegun(id string) error {
	res, err := m.db.Exec("UPDATE exports SET begun = begun + 1 WHERE id = ? AND state = ? AND "+ofOneThatStays, id, ExportMaking)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("begin an export: %w", err)
	}
	return nil
}

// ExportDone notes that one is ready and that its email is owed, and gives those of its organization that it takes the
// place of, whose files are nobody's from then on. ErrNotFound: it was not being made.
func (m *Main) ExportDone(id, name string, size int64, until time.Time) (replaced []string, err error) {
	err = m.write(func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE exports SET state = ?, name = ?, size = ?, until = ?, mail = ? WHERE id = ? AND state = ? AND "+ofOneThatStays,
			ExportReady, name, size, dbconn.Timestamp(until), mailSends, id, ExportMaking)
		if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
			return err
		}
		const others = " FROM exports WHERE organization_id = (SELECT organization_id FROM exports WHERE id = ?) AND state = ? AND id <> ?"
		if replaced, err = dbconn.All(tx, dbconn.Text, "SELECT id"+others, id, ExportReady, id); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE"+others, id, ExportReady, id)
		return err
	})
	if err != nil {
		return nil, failed("note that an export is ready", err)
	}
	return replaced, nil
}

// ExportStopped notes that one that was being made has failed. One that is not is left.
func (m *Main) ExportStopped(id string) error {
	if _, err := m.db.Exec("UPDATE exports SET state = ? WHERE id = ? AND state = ?", ExportFailed, id, ExportMaking); err != nil {
		return fmt.Errorf("note that an export failed: %w", err)
	}
	return nil
}

// ExportPutBack takes back that a making was begun: a stop that was asked for ended it, which
// says nothing of the file.
func (m *Main) ExportPutBack(id string) error {
	if _, err := m.db.Exec("UPDATE exports SET begun = begun - 1 WHERE id = ? AND state = ? AND begun > 0", id, ExportMaking); err != nil {
		return fmt.Errorf("take back that an export was begun: %w", err)
	}
	return nil
}

// ExportMailBegun counts that the email about one is about to be sent. ErrNotFound: none is owed.
func (m *Main) ExportMailBegun(id string) error {
	res, err := m.db.Exec("UPDATE exports SET mail = mail - 1 WHERE id = ? AND mail > 0", id)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("begin the email about an export: %w", err)
	}
	return nil
}

// ExportMailSettled notes that nothing more is to be sent about one.
func (m *Main) ExportMailSettled(id string) error {
	if _, err := m.db.Exec("UPDATE exports SET mail = 0 WHERE id = ?", id); err != nil {
		return fmt.Errorf("note that the email about an export is settled: %w", err)
	}
	return nil
}

// DropExport forgets one.
func (m *Main) DropExport(id string) error {
	if _, err := m.db.Exec("DELETE FROM exports WHERE id = ?", id); err != nil {
		return fmt.Errorf("drop an export: %w", err)
	}
	return nil
}
