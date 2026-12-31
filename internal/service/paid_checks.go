package service

// What the nightly look at what was paid keeps from one night to the next, in the tables
// paid_checks and paid_night. Both are in a copy, and what is kept of an organization goes
// with it.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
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
	// Owed is what is still to be told whatever comes after it, as of a month that is over, "" for
	// nothing. Of several each follows "; ".
	Owed string
	// Months are the last months, as settle keeps them (Had). KeepPaidCheck leaves them.
	Months string
}

// MonthHad is what an organization had at the last moment of the month that ends at Until, and Then
// what was to hold after it. Of is the id of the subscription that it had it by: it is only read.
type MonthHad struct {
	Of           string
	Until        time.Time
	Prices, Then []pay.Price
}

// mostMonths is how many of them are kept of one: what is paid is judged within days.
const mostMonths = 4

// Had are the months that are kept, the oldest first.
func (c PaidCheck) Had() (all []MonthHad, err error) {
	if c.Months == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(c.Months), &all); err != nil {
		return nil, fmt.Errorf("what was there in the last months: %w", err)
	}
	return all, nil
}

// keepMonth keeps what there is in the month that s has, for the time once it is over. It is written
// anew with whatever s says until then, and stays as it was once the month has moved on, or the
// subscription has ended.
func keepMonth(tx *sql.Tx, organization string, s pay.Standing) error {
	if s.State != pay.Active && s.State != pay.Late || s.PaidUntil.IsZero() {
		return nil
	}
	var c PaidCheck
	err := tx.QueryRow("SELECT months FROM paid_checks WHERE organization_id = ?", organization).Scan(&c.Months)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	all, err := c.Had()
	if err != nil {
		return err
	}
	is := MonthHad{Of: s.Subscription, Until: s.PaidUntil.UTC(), Prices: s.At(pay.LastMoment(s.PaidUntil)).Prices, Then: s.At(s.PaidUntil).Prices}
	at := slices.IndexFunc(all, func(one MonthHad) bool { return one.Of == is.Of && one.Until.Equal(is.Until) })
	// In the hours in which the next month has begun here and not at Stripe, s has the prices of that one.
	if s.NextAt.After(pay.LastMoment(s.PaidUntil)) && !s.Asked.Before(s.NextAt) {
		if at < 0 {
			return nil
		}
		is.Prices = all[at].Prices
	}
	if at < 0 {
		all = append(all, is)
	} else {
		all[at] = is
	}
	text, err := json.Marshal(all[max(len(all)-mostMonths, 0):])
	if err != nil || string(text) == c.Months {
		return err
	}
	_, err = tx.Exec("INSERT INTO paid_checks (organization_id, months) VALUES (?, ?) "+
		"ON CONFLICT (organization_id) DO UPDATE SET months = excluded.months", organization, string(text))
	return err
}

// mostPaidChecks bounds what one reading of them holds: there is one for each organization at
// most.
const mostPaidChecks = 100000

// PaidChecks are what is kept, by organization: of all, or of those in about. One that is being
// deleted is not among them.
func (m *Main) PaidChecks(about ...string) (map[string]PaidCheck, error) {
	type row struct {
		organization string
		PaidCheck
	}
	query, args := "SELECT c.organization_id, c.looked, c.due, c.differs, c.month, c.told, c.owed, c.months FROM paid_checks c "+
		"JOIN organizations o ON o.id = c.organization_id AND o.leaving_at IS NULL", []any{}
	if len(about) > 0 {
		query += " WHERE c.organization_id" + dbconn.InList
		args = append(args, dbconn.List(about))
	}
	all, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (r row, err error) {
		var looked, month int64
		err = sc.Scan(&r.organization, &looked, &r.Due, &r.Differs, &month, &r.Told, &r.Owed, &r.Months)
		r.Looked, r.Month = fromNanos(looked), fromNanos(month)
		return r, err
	}, query+" LIMIT ?", append(args, mostPaidChecks)...)
	if err != nil {
		return nil, fmt.Errorf("what the nights found of what was paid: %w", err)
	}
	out := make(map[string]PaidCheck, len(all))
	for _, one := range all {
		out[one.organization] = one.PaidCheck
	}
	return out, nil
}

// KeepPaidCheck keeps this of an organization, but for its Months, which are settle's. Of one that is
// not there nothing is kept.
func (m *Main) KeepPaidCheck(organization string, c PaidCheck) error {
	_, err := m.db.Exec("INSERT INTO paid_checks (organization_id, looked, due, differs, month, told, owed) "+
		"SELECT id, ?, ?, ?, ?, ?, ? FROM organizations WHERE id = ? ON CONFLICT (organization_id) DO UPDATE SET "+
		"looked = excluded.looked, due = excluded.due, differs = excluded.differs, month = excluded.month, told = excluded.told, owed = excluded.owed",
		inNanos(c.Looked), c.Due, c.Differs, inNanos(c.Month), c.Told, c.Owed, organization)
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
