package service

// What the nightly look at what was paid keeps from one night to the next, in the tables
// paid_checks and paid_night. Both are in a copy, and what is kept of an organization goes
// with it.

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// PaidCheck is what is kept of one organization.
type PaidCheck struct {
	// Looked is when the last payment was made that it was asked about for, and Due says that
	// it is to be asked about in the next night all the same.
	Looked time.Time
	Due    bool
	// Differs is what was found to differ, "" for nothing, Month the end of the paid month that
	// it was found in, and Told whether whoever runs the service was told.
	Differs string
	Month   time.Time
	Told    bool
}

// mostPaidChecks bounds what one reading of them holds: there is one for each organization at
// most.
const mostPaidChecks = 100000

// PaidChecks are all that is kept, by organization. One that is being deleted is not among them.
func (m *Main) PaidChecks() (map[string]PaidCheck, error) {
	type row struct {
		organization string
		PaidCheck
	}
	all, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (r row, err error) {
		var looked, month int64
		err = sc.Scan(&r.organization, &looked, &r.Due, &r.Differs, &month, &r.Told)
		r.Looked, r.Month = fromNanos(looked), fromNanos(month)
		return r, err
	}, "SELECT c.organization_id, c.looked, c.due, c.differs, c.month, c.told FROM paid_checks c "+
		"JOIN organizations o ON o.id = c.organization_id AND o.leaving_at IS NULL LIMIT ?", mostPaidChecks)
	if err != nil {
		return nil, fmt.Errorf("what the nights found of what was paid: %w", err)
	}
	out := make(map[string]PaidCheck, len(all))
	for _, one := range all {
		out[one.organization] = one.PaidCheck
	}
	return out, nil
}

// KeepPaidCheck keeps this of an organization. Of one that is not there nothing is kept.
func (m *Main) KeepPaidCheck(organization string, c PaidCheck) error {
	_, err := m.db.Exec("INSERT INTO paid_checks (organization_id, looked, due, differs, month, told) "+
		"SELECT id, ?, ?, ?, ?, ? FROM organizations WHERE id = ? ON CONFLICT (organization_id) DO UPDATE SET "+
		"looked = excluded.looked, due = excluded.due, differs = excluded.differs, month = excluded.month, told = excluded.told",
		inNanos(c.Looked), c.Due, c.Differs, inNanos(c.Month), c.Told, organization)
	if err != nil {
		return fmt.Errorf("keep what a night found of what was paid: %w", err)
	}
	return nil
}

// paidDue has an organization be asked about in the next night.
func paidDue(tx *sql.Tx, organization string) error {
	_, err := tx.Exec("INSERT INTO paid_checks (organization_id, due) VALUES (?, 1) "+
		"ON CONFLICT (organization_id) DO UPDATE SET due = 1", organization)
	return err
}

// PaidNight is when the last night began in which each look at what was paid succeeded, and the
// zero time before the first.
func (m *Main) PaidNight() (time.Time, error) {
	var at int64
	err := m.db.QueryRow("SELECT whole FROM paid_night").Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("the last whole look at what was paid: %w", err)
	}
	return fromNanos(at), nil
}

// PaidNightDone notes that such a night began at a moment.
func (m *Main) PaidNightDone(at time.Time) error {
	if _, err := m.db.Exec("INSERT INTO paid_night (id, whole) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET whole = excluded.whole",
		inNanos(at)); err != nil {
		return fmt.Errorf("note a whole look at what was paid: %w", err)
	}
	return nil
}
