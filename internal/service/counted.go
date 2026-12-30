package service

// What the main database keeps so that the steps of use can be counted (counted_accounts and
// counted_organizations of schema.go). Each step is noted as taken in the write that takes it,
// whether or not anybody is told (Main.Stepped), so that none is told later or twice. A step is of
// an account, known by a number that says nothing of it; those of an organization are of whoever
// made it.

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// UseStep is a step of use.
type UseStep int

// The steps of use.
const (
	StepSignedUp UseStep = iota
	StepFirstForm
	StepFirstMessage
	StepPlanStarted
	StepPlanChanged
	StepPlanEnded
)

// Counted is what is known of whoever makes an account, as the count of use needs it.
type Counted struct {
	Number  string // that of the visit from which they signed up, "" for none
	Refused bool   // nothing of the account is ever to be told
}

// keepCounted keeps what is known of a new account, in the write that makes it. as has one or
// none. A number that another account has already is left out: the account gets its own.
func keepCounted(tx *sql.Tx, userID string, as []Counted) error {
	for _, one := range as {
		if _, err := tx.Exec("INSERT INTO counted_accounts (user_id, number, refused) VALUES (?1, "+
			"CASE WHEN EXISTS (SELECT 1 FROM counted_accounts WHERE number = ?2 AND number <> '') THEN '' ELSE ?2 END, ?3)",
			userID, one.Number, one.Refused); err != nil {
			return err
		}
	}
	return nil
}

// KeepCounted keeps what is known of whoever has just signed up, while that isn't over.
func (m *Main) KeepCounted(userID string, c Counted) error {
	_, err := m.db.Exec("UPDATE counted_accounts SET refused = ?3, number = "+
		"CASE WHEN EXISTS (SELECT 1 FROM counted_accounts WHERE number = ?2 AND number <> '') THEN '' ELSE ?2 END "+
		"WHERE user_id = ?1 AND signed_up = 0", userID, c.Number, c.Refused)
	if err != nil {
		return fmt.Errorf("keep what is counted of a sign-up: %w", err)
	}
	return nil
}

// numberOf is the number by which the steps of an account are told: the one it has, or one made
// by chance, which it keeps. It is "" for one that is not to be counted, and for one that is no more.
func numberOf(tx *sql.Tx, userID string) (number string, err error) {
	var refused bool
	err = tx.QueryRow("SELECT COALESCE(c.refused, 0), COALESCE(c.number, '') FROM users u "+
		"LEFT JOIN counted_accounts c ON c.user_id = u.id WHERE u.id = ?", userID).Scan(&refused, &number)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && refused:
		return "", nil
	case err != nil || number != "":
		return number, err
	}
	number = rand.Text()
	// An account without a row is from before, so its sign-up is over.
	_, err = tx.Exec("INSERT INTO counted_accounts (user_id, number, signed_up) VALUES (?, ?, 1) "+
		"ON CONFLICT (user_id) DO UPDATE SET number = excluded.number", userID, number)
	return number, err
}

// signedUp notes that the sign-up of an account is over, and gives the number to tell it by: ""
// where it was noted before, or there is nothing to tell.
func signedUp(tx *sql.Tx, userID string) (number string, err error) {
	res, err := tx.Exec("UPDATE counted_accounts SET signed_up = 1 WHERE user_id = ? AND signed_up = 0", userID)
	if n, err := dbconn.Changed(res, err); err != nil || n == 0 {
		return "", err
	}
	return numberOf(tx, userID)
}

// makersNumber is numberOf whoever made an organization.
func makersNumber(tx *sql.Tx, organization string) (string, error) {
	var maker string
	if err := tx.QueryRow("SELECT made_by FROM organizations WHERE id = ?", organization).Scan(&maker); err != nil {
		return "", err
	}
	return numberOf(tx, maker)
}

// stepped tells a step, where there is somebody it is of and somebody to tell.
func (m *Main) stepped(step UseStep, number, plan string) {
	if number != "" && m.Stepped != nil {
		m.Stepped(step, number, plan)
	}
}

// AddMadeAddress is AddAddress for a form that is about to be made, and says whether the
// organization had one before anything was counted of it: then no form of it is its first.
// That is judged once, in the write of the first address, so that forms that are made at one
// moment don't take each other for one from before.
func (m *Main) AddMadeAddress(organization, id string) (had bool, err error) {
	err = m.addAddress(organization, AForm, id, func(tx *sql.Tx) error {
		res, err := tx.Exec("INSERT OR IGNORE INTO counted_organizations (organization_id, first_form) "+
			"SELECT ?1, EXISTS (SELECT 1 FROM addresses WHERE organization_id = ?1 AND kind = 'form' AND id <> ?2)",
			organization, id)
		if n, err := dbconn.Changed(res, err); err != nil || n == 0 {
			return err
		}
		return tx.QueryRow("SELECT first_form FROM counted_organizations WHERE organization_id = ?", organization).Scan(&had)
	})
	return had, err
}

// FirstFormMade takes the step of the first form, where it is not taken yet.
func (m *Main) FirstFormMade(organization string) error {
	return m.first(organization, StepFirstForm,
		"INSERT INTO counted_organizations (organization_id, first_form) SELECT id, 1 FROM organizations WHERE id = ? AND leaving_at IS NULL "+
			"ON CONFLICT (organization_id) DO UPDATE SET first_form = 1 WHERE first_form = 0")
}

// FirstMessage says whether the step of the first message is taken, and whether anything is
// noted of the organization at all. Where nothing is, it is from before.
func (m *Main) FirstMessage(organization string) (taken, noted bool, err error) {
	err = m.db.QueryRow("SELECT first_message FROM counted_organizations WHERE organization_id = ?", organization).Scan(&taken)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, false, nil
	case err != nil:
		return false, false, fmt.Errorf("whether a first message is noted: %w", err)
	}
	return taken, true, nil
}

// HadMessages notes that an organization had messages before anything was counted, so that
// none of it is told as its first.
func (m *Main) HadMessages(organization string) error {
	_, err := m.db.Exec("INSERT INTO counted_organizations (organization_id, first_form, first_message) "+
		"SELECT id, 1, 1 FROM organizations WHERE id = ? AND leaving_at IS NULL ON CONFLICT (organization_id) DO UPDATE SET first_message = 1", organization)
	if err != nil {
		return fmt.Errorf("note that there were messages: %w", err)
	}
	return nil
}

// FirstMessageCame takes the step of the first message, where it is not taken yet. There was a
// form for it, so no form that follows is the first either.
func (m *Main) FirstMessageCame(organization string) error {
	return m.first(organization, StepFirstMessage,
		"INSERT INTO counted_organizations (organization_id, first_form, first_message) SELECT id, 1, 1 FROM organizations WHERE id = ? AND leaving_at IS NULL "+
			"ON CONFLICT (organization_id) DO UPDATE SET first_message = 1 WHERE first_message = 0")
}

// first takes a step that an organization takes once, by the statement that notes it: it changes
// nothing where it was noted before.
func (m *Main) first(organization string, step UseStep, statement string) error {
	var number string
	err := m.write(func(tx *sql.Tx) error {
		res, err := tx.Exec(statement, organization)
		if n, err := dbconn.Changed(res, err); err != nil || n == 0 {
			return err
		}
		number, err = makersNumber(tx, organization)
		return err
	})
	if err != nil {
		return failed("note a first step", err)
	}
	m.stepped(step, number, "")
	return nil
}

// planStep is what of a paid plan is to be told, of whom and by which name. Its zero one is nothing.
type planStep struct {
	step         UseStep
	number, plan string
}

// planMoved is the step from one paid plan to another, "" for none, as an organization takes it.
func planMoved(tx *sql.Tx, organization, from, to string) (s planStep, err error) {
	named := to
	switch {
	case from == to:
		return planStep{}, nil
	case from == "":
		s.step = StepPlanStarted
	case to == "":
		s.step, named = StepPlanEnded, from
	default:
		s.step = StepPlanChanged
	}
	if err := tx.QueryRow("SELECT name FROM plans WHERE id = ?", named).Scan(&s.plan); err != nil {
		return planStep{}, err
	}
	s.number, err = makersNumber(tx, organization)
	return s, err
}
