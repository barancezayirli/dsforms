package service

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// An organization that is suspended, and the log of what is done to the service by whoever runs it. The
// server and the command beside it are two programs, so what follows from a deed, at Stripe and by email,
// is read off the log by the server, which adds what it did at Stripe.

// By is who did something: a person, by the id of their account, or an agent of theirs, by its id. The zero
// one is the command on the server.
type By struct{ Person, Agent string }

// Suspension says since when an organization is suspended, and what its customer is told of why. The zero one
// is that of an organization that is open.
type Suspension struct {
	At  time.Time
	Why string
}

// What a line of the log is about.
const (
	DidSuspend = "suspend"
	DidRestore = "restore"
	// DidStopCharges and DidCharge are what a deed has the server do at Stripe: "waits" once where it can't be
	// done yet, and "done" once it is.
	DidStopCharges = "stop charges"
	DidCharge      = "charge again"
)

// ErrLogStays is that a line of the log was to be changed or taken away.
var ErrLogStays = errors.New("the log is only added to")

// ErrNoReason is Suspend without a reason, which its owners would be told.
var ErrNoReason = errors.New("the reason is empty")

// How something ended.
const (
	EndDone     = "done"
	EndAlready  = "already so"
	EndNotThere = "not there"
	EndRefused  = "refused"
	EndWaits    = "waits"
)

// DeedOwed begins the note of each who is to be told of the deed that the line with this id is of: their id
// follows it.
func DeedOwed(line int64) string { return "deed/" + strconv.FormatInt(line, 10) + "/" }

// LogLine is one line of the log. It has ids and no name, address or message; the reason that a customer is
// told stands with the organization. About is "" where what was asked for is not here.
type LogLine struct {
	ID              int64 // the row's own, which stays
	At              time.Time
	By              By
	Did, About, End string
}

// pausedOf says of the organization o whether what was last done at Stripe for a deed was to stop its
// charges.
const pausedOf = "COALESCE((SELECT l.did = '" + DidStopCharges + "' FROM service_log l WHERE l.about = o.id AND l.did IN ('" +
	DidStopCharges + "', '" + DidCharge + "') AND l.ended = '" + EndDone + "' ORDER BY l.rowid DESC LIMIT 1), 0)"

// Suspend has an organization take in nothing, send nothing and be charged nothing, with the reason that its
// owners are told. changed is false where it was suspended already: then the reason of before stays, and
// nobody is told again. One that isn't here, or is being deleted, is ErrNotFound. The deed and its line in the
// log are one write, and the line is what has the owners told.
func (m *Main) Suspend(organization, why string, by By) (changed bool, err error) {
	why, told := ReasonToTell(why)
	changed, err = m.deed("suspend", DidSuspend, organization, by, func(tx *sql.Tx, suspended bool) (string, error) {
		switch {
		case told != nil:
			return EndRefused, nil
		case suspended:
			return EndAlready, nil
		}
		_, err := tx.Exec("UPDATE organizations SET suspended_at = ?, suspended_why = ? WHERE id = ?",
			dbconn.Timestamp(m.now()), why, organization)
		return EndDone, err
	})
	// Which of the refusals it was, for whoever wrote the reason.
	if errors.Is(err, ErrNoReason) {
		err = told
	}
	return changed, err
}

// Restore opens it again, in the same way.
func (m *Main) Restore(organization string, by By) (changed bool, err error) {
	return m.deed("restore", DidRestore, organization, by, func(tx *sql.Tx, suspended bool) (string, error) {
		if !suspended {
			return EndAlready, nil
		}
		_, err := tx.Exec("UPDATE organizations SET suspended_at = NULL WHERE id = ?", organization)
		return EndDone, err
	})
}

// deed does one with its line in the log, which also says of one that came to nothing how it ended.
func (m *Main) deed(doing, did, organization string, by By, do func(tx *sql.Tx, suspended bool) (string, error)) (changed bool, err error) {
	var end string
	err = m.write(func(tx *sql.Tx) error {
		var suspended, leaving bool
		about := organization
		err := tx.QueryRow("SELECT suspended_at IS NOT NULL, leaving_at IS NOT NULL FROM organizations WHERE id = ?",
			organization).Scan(&suspended, &leaving)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			about, end = "", EndNotThere
		case err != nil:
			return err
		case leaving:
			end = EndNotThere
		default:
			if end, err = do(tx, suspended); err != nil {
				return err
			}
		}
		line, err := tx.Exec("INSERT INTO service_log (at, person, agent, did, about, ended) VALUES (?, ?, ?, ?, ?, ?)",
			dbconn.Timestamp(m.now()), by.Person, by.Agent, did, about, end)
		if err != nil || end != EndDone {
			return err
		}
		// Who is told is settled in the write of the deed: whoever owns it at this moment. Each is a note
		// beside those of who was told (DeedOwed).
		id, err := line.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO stripe_warnings (trouble, told_at) SELECT ? || user_id, ? FROM members "+
			"WHERE organization_id = ? AND role = ?", DeedOwed(id), dbconn.Timestamp(m.now()), about, Owner)
		return err
	})
	switch {
	case err != nil:
		return false, failed(doing, err)
	case end == EndNotThere:
		return false, noOrganization(organization)
	case end == EndRefused:
		return false, fmt.Errorf("%s: %w", doing, ErrNoReason)
	}
	return end == EndDone, nil
}

// LogCharges adds what the server did at Stripe for the last deed on an organization, DidStopCharges or
// DidCharge, and how that ended. Told the same again of the same deed it adds nothing.
func (m *Main) LogCharges(organization, did, end string) error {
	_, err := m.db.Exec("INSERT INTO service_log (at, did, about, ended) SELECT ?, ?, ?, ? WHERE NOT EXISTS "+
		"(SELECT 1 FROM service_log WHERE about = ? AND did = ? AND ended = ? AND rowid > COALESCE("+
		"(SELECT MAX(rowid) FROM service_log WHERE about = ? AND did IN (?, ?) AND ended = ?), 0))",
		dbconn.Timestamp(m.now()), did, organization, end, organization, did, end, organization, DidSuspend, DidRestore, EndDone)
	if err != nil {
		return failed("log what was done at Stripe", err)
	}
	return nil
}

// isSuspended is whether the organization o of a statement is suspended. One that is being deleted, or is
// not there, is not.
const isSuspended = "COALESCE(o.suspended_at IS NOT NULL AND o.leaving_at IS NULL, 0)"

// Suspended is how it stands, ErrNotFound for one that isn't here.
func (m *Main) Suspended(organization string) (Suspension, error) {
	var s Suspension
	var at sql.NullTime
	err := m.db.QueryRow("SELECT suspended_at, suspended_why FROM organizations WHERE id = ? AND leaving_at IS NULL",
		organization).Scan(&at, &s.Why)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Suspension{}, noOrganization(organization)
	case err != nil:
		return Suspension{}, fmt.Errorf("whether organization %q is suspended: %w", organization, err)
	case !at.Valid:
		return Suspension{}, nil // the reason of an earlier time stays, and is nobody's now
	}
	s.At = at.Time.UTC()
	return s, nil
}

// ServiceLog is the lines of the deeds and of what was done at Stripe for them, the oldest first: of all, or
// of the organizations in about. No other line of the log is read for it, however long the log is, and none of
// these is left out: they grow by a few for each deed.
func (m *Main) ServiceLog(about ...string) ([]LogLine, error) {
	query := "SELECT rowid, at, person, agent, did, about, ended FROM service_log WHERE did IN (?, ?, ?, ?)"
	args := []any{DidSuspend, DidRestore, DidStopCharges, DidCharge}
	if len(about) > 0 {
		query += " AND about" + dbconn.InList
		args = append(args, dbconn.List(about))
	}
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (l LogLine, err error) {
		err = sc.Scan(&l.ID, &l.At, &l.By.Person, &l.By.Agent, &l.Did, &l.About, &l.End)
		l.At = l.At.UTC()
		return l, err
	}, query+" ORDER BY +rowid", args...)
	if err != nil {
		return nil, fmt.Errorf("read the log: %w", err)
	}
	return out, nil
}
