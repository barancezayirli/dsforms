package service

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/roles"
)

var (
	// ErrOtherName is that what was typed isn't the name of the organization.
	ErrOtherName = errors.New("that is not the name of the organization")
	// ErrPaidFor is that something is paid that goes on by itself: it has to be cancelled first.
	ErrPaidFor = errors.New("the organization pays for something that goes on")
)

// Deleted is an organization that is being deleted, with who it is at Stripe and what it pays
// there, "" where that is nothing.
type Deleted struct{ ID, Customer, Subscription string }

// mostDeleting is how many that are being deleted are listed at once. What is left comes in the
// next round.
const mostDeleting = 1000

// atTheFirstStep is what goes of an organization as soon as it is being deleted: all that leads
// to it, or that would still have something done for it. In this order: what goes with a member
// is noted again for a while, and an exception that ends is noted to be looked at.
var atTheFirstStep = []string{
	"DELETE FROM members WHERE organization_id = ?",
	"DELETE FROM invites WHERE organization_id = ?",
	"DELETE FROM api_tokens WHERE organization_id = ?",
	"DELETE FROM oauth_auth_codes WHERE organization_id = ?",
	"DELETE FROM oauth_grants WHERE organization_id = ?",
	"DELETE FROM leavers WHERE organization_id = ?",
	"DELETE FROM former_emails WHERE organization_id = ?",
	"DELETE FROM notice_addresses WHERE organization_id = ?",
	"DELETE FROM addresses WHERE organization_id = ?",
	"DELETE FROM limit_emails WHERE organization_id = ?",
	"DELETE FROM payment_emails WHERE organization_id = ?",
	// A change that waits would be asked of Stripe yet. What is noted there ends with the
	// subscription.
	"DELETE FROM changes WHERE organization_id = ?",
	"DELETE FROM mail_due WHERE organization_id = ?",
	"DELETE FROM steps_due WHERE organization_id = ?",
	"DELETE FROM exceptions WHERE organization_id = ?",
	"DELETE FROM daily WHERE organization_id = ?",
	"DELETE FROM to_look_at WHERE organization_id = ?",
	"UPDATE deletions_asked SET reason = '' WHERE about = ?",
}

// DeleteOrganization is the first step of deleting an organization, in one write: from then on
// nobody finds it by anything they have, and nobody joins it or adds anything to it. by has to be
// an owner of it at that moment (ErrMayNot, also where there is none such), what is paid has to
// have an end unless it is suspended (ErrPaidFor), and typed has to be its name (ErrOtherName), asked in that order. What
// it still holds goes with OrganizationGone. It is nobody's free organization any more.
//
// typed is the name where the letters are the same: blanks at its ends and how many stand
// between two words don't matter, as nobody sees them on a page.
func (m *Main) DeleteOrganization(id, typed, by string) error {
	var moved planStep
	err := m.write(func(tx *sql.Tx) error {
		// Asked first: who may not delete is told nothing else. Of one that isn't there nobody may.
		asks, _, err := whoIs(tx, id, by)
		if err != nil {
			return err
		}
		if !asks.Can(roles.DeleteOrganization) {
			return ErrMayNot
		}
		name, err := m.mayBeDeleted(tx, id)
		if errors.Is(err, sql.ErrNoRows) { // one that is being deleted has its members still
			return ErrMayNot
		}
		if err != nil {
			return err
		}
		if strings.Join(strings.Fields(typed), " ") != strings.Join(strings.Fields(name), " ") {
			return ErrOtherName
		}
		moved, err = m.removeOrganization(tx, id)
		return err
	})
	if err != nil {
		return failed("delete organization", err)
	}
	m.stepped(moved.step, moved.number, moved.plan)
	return nil
}

// mayBeDeleted says whether an organization that is there may be deleted now, by whoever may delete it, and
// gives its name: ErrPaidFor while what is paid goes on, and sql.ErrNoRows where there is none to delete.
func (m *Main) mayBeDeleted(tx *sql.Tx, id string) (name string, err error) {
	var suspended bool
	if err := tx.QueryRow("SELECT name, suspended_at IS NOT NULL FROM organizations WHERE id = ? AND leaving_at IS NULL", id).Scan(&name, &suspended); err != nil {
		return "", err
	}
	stands, err := m.standingBy(tx.QueryRow, id)
	if err != nil {
		return "", err
	}
	// Of a suspended one the deletion ends what is paid: nobody can cancel it before.
	if stands.GoesOn() && !suspended {
		return name, ErrPaidFor
	}
	return name, nil
}

// removeOrganization is the first step itself, in the write it is given, for whoever may delete it: an owner,
// or whoever runs the service (asked.go). moved is the end of a plan that was paid and is there yet, to be
// told once the write is done: nothing is settled of one that is being deleted.
func (m *Main) removeOrganization(tx *sql.Tx, id string) (moved planStep, err error) {
	var had string
	if err := tx.QueryRow("SELECT COALESCE((SELECT o.plan FROM organizations o JOIN subscriptions b ON b.organization_id = o.id "+
		"WHERE o.id = ? AND b.paid_plan = 1), '')", id).Scan(&had); err != nil {
		return moved, err
	}
	if moved, err = planMoved(tx, id, had, ""); err != nil {
		return moved, err
	}
	// First, so that nothing that goes with a member finds it any more.
	if _, err := tx.Exec("UPDATE organizations SET leaving_at = ? WHERE id = ?", dbconn.Timestamp(m.now()), id); err != nil {
		return moved, err
	}
	// From here on what Stripe has for it may be ended for being nobody's.
	if err := noteDeleted(tx, id, m.now()); err != nil {
		return moved, err
	}
	for _, statement := range atTheFirstStep {
		if _, err := tx.Exec(statement, id); err != nil {
			return moved, err
		}
	}
	return moved, nil
}

// BeingDeleted are those whose first step is done and whose last one is not.
func (m *Main) BeingDeleted() ([]Deleted, error) {
	ids, err := dbconn.All(m.db, dbconn.Text,
		"SELECT id FROM organizations WHERE leaving_at IS NOT NULL ORDER BY leaving_at, id LIMIT ?", mostDeleting)
	if err != nil {
		return nil, fmt.Errorf("list what is being deleted: %w", err)
	}
	all := make([]Deleted, 0, len(ids))
	for _, id := range ids {
		stands, err := m.Standing(id)
		if errors.Is(err, ErrNotFound) {
			continue // it went meanwhile
		}
		if err != nil {
			return nil, fmt.Errorf("list what is being deleted: %w", err)
		}
		all = append(all, Deleted{ID: id, Customer: stands.Customer, Subscription: stands.Subscription})
	}
	return all, nil
}

// OrganizationGone is the last step: every row of an organization that is being deleted goes, in
// one write. One that nobody deletes stays, and one that is gone already is no error.
func (m *Main) OrganizationGone(id string) error {
	err := m.write(func(tx *sql.Tx) error {
		res, err := tx.Exec("DELETE FROM organizations WHERE id = ? AND leaving_at IS NOT NULL", id)
		if n, err := dbconn.Changed(res, err); err != nil || n == 0 {
			return err
		}
		// What Stripe told names it too, and has nothing to have looked at any more.
		if _, err = tx.Exec("DELETE FROM stripe_news WHERE organization = ?", id); err != nil {
			return err
		}
		// A note of money that is still to be given back, or to be told of, stays.
		_, err = tx.Exec("DELETE FROM second_subscriptions WHERE organization = ? AND paid_back = 1 AND told = 1", id)
		return err
	})
	if err != nil {
		return failed("delete the rows of an organization", err)
	}
	return nil
}
