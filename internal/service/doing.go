package service

// How the service is doing, and who may misuse it, by the numbers of each day (daily.go).

import (
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

// Numbers are those of a day or of a month, each day from midnight UTC.
type Numbers struct {
	SignUps            int // accounts that were confirmed
	OrganizationsInUse int // those that a message came to
	Messages, Held     int // Messages counts the held ones too
	FailedSteps        int
	FailedPayments     int // each on the day it failed, also one that was paid since
}

// Doing is how the service is doing today, in the last seven days (today and the six before) and this month.
type Doing struct {
	Day, Month                 string
	Today, LastDays, ThisMonth Numbers
}

const lastDays = 7

// numbersFrom are those of the days from first to last, both counted.
func (m *Main) numbersFrom(first, last string) (n Numbers, err error) {
	err = m.db.QueryRow("SELECT "+
		"COALESCE(SUM(CASE what WHEN ? THEN n END), 0), "+
		"COUNT(DISTINCT CASE WHEN what IN (?, ?) THEN organization_id END), "+
		"COALESCE(SUM(CASE WHEN what IN (?, ?) THEN n END), 0), "+
		"COALESCE(SUM(CASE what WHEN ? THEN n END), 0), "+
		"COALESCE(SUM(CASE what WHEN ? THEN n END), 0), "+
		"COALESCE(SUM(CASE what WHEN ? THEN n END), 0) "+
		"FROM daily WHERE day BETWEEN ? AND ?",
		daySignUp, dayAccepted, dayHeld, dayAccepted, dayHeld, dayHeld, dayFailedStep, dayFailedPayment, first, last).
		Scan(&n.SignUps, &n.OrganizationsInUse, &n.Messages, &n.Held, &n.FailedSteps, &n.FailedPayments)
	return n, err
}

// HowItIs is how the service is doing.
func (m *Main) HowItIs() (Doing, error) {
	now := m.now()
	d := Doing{Day: now.Format(time.DateOnly), Month: plan.Month(now)}
	var err error
	d.Today, err = m.numbersFrom(d.Day, d.Day)
	if err == nil {
		d.LastDays, err = m.numbersFrom(now.AddDate(0, 0, 1-lastDays).Format(time.DateOnly), d.Day)
	}
	if err == nil {
		d.ThisMonth, err = m.numbersFrom(d.Month+"-01", d.Day)
	}
	if err != nil {
		return Doing{}, fmt.Errorf("how the service is doing: %w", err)
	}
	return d, nil
}

const (
	// MisuseDays is how far back misuse is looked for, today with it.
	MisuseDays = 30
	// fewMessages is how many messages an organization has to have before the share of held ones says anything.
	// From half of them held on it is named.
	fewMessages = 10
	// manyForms is how many forms made within an hour are many.
	manyForms = 5
	// mostNamed bounds each list of those that may misuse the service.
	mostNamed = 20
)

// HeldMuch, Refused and MadeMany are one organization in the list of each.
type (
	HeldMuch struct {
		ID             string
		Messages, Held int
	}
	Refused struct {
		ID        string
		Addresses int // that a mail server would not take an email for
	}
	MadeMany struct {
		ID    string
		Forms int // the most within one hour
	}
)

// Misuse is who may misuse the service, each list with the most first.
type Misuse struct {
	MostHeld  []HeldMuch
	Refused   []Refused
	ManyForms []MadeMany
}

// MayMisuse looks at the last MisuseDays.
func (m *Main) MayMisuse() (is Misuse, err error) {
	now := m.now()
	since := now.AddDate(0, 0, 1-MisuseDays).Format(time.DateOnly)
	is.MostHeld, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (o HeldMuch, err error) { return o, sc.Scan(&o.ID, &o.Messages, &o.Held) },
		"SELECT organization_id, SUM(n) AS messages, SUM(CASE what WHEN ? THEN n ELSE 0 END) AS held FROM daily "+
			"WHERE day >= ? AND what IN (?, ?) AND "+notLeaving+" GROUP BY organization_id HAVING messages >= ? AND held * 2 >= messages "+
			"ORDER BY held * 1.0 / messages DESC, held DESC, organization_id LIMIT ?",
		dayHeld, since, dayAccepted, dayHeld, fewMessages, mostNamed)
	if err == nil {
		is.Refused, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (o Refused, err error) { return o, sc.Scan(&o.ID, &o.Addresses) },
			"SELECT organization_id, COUNT(DISTINCT mark) AS addresses FROM daily WHERE day >= ? AND what = ? AND "+notLeaving+" "+
				"GROUP BY organization_id ORDER BY addresses DESC, organization_id LIMIT ?", since, dayRefused, mostNamed)
	}
	if err == nil {
		// Each form with those of its organization that were made within the hour up to it.
		is.ManyForms, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (o MadeMany, err error) { return o, sc.Scan(&o.ID, &o.Forms) },
			"SELECT organization_id, MAX(within) AS forms FROM (SELECT organization_id, COUNT(*) OVER (PARTITION BY organization_id "+
				"ORDER BY unixepoch(added_at) RANGE BETWEEN 3599 PRECEDING AND CURRENT ROW) AS within FROM addresses "+
				"WHERE kind = ? AND added_at >= ? AND "+notLeaving+") GROUP BY organization_id HAVING forms >= ? ORDER BY forms DESC, organization_id LIMIT ?",
			AForm, dbconn.Timestamp(now.AddDate(0, 0, -MisuseDays)), manyForms, mostNamed)
	}
	if err != nil {
		return Misuse{}, fmt.Errorf("who may misuse the service: %w", err)
	}
	return is, nil
}
