package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
)

// The kinds of a change of what is paid.
const (
	ChangeMore = "more" // a bigger plan at once, which is paid for
	ChangeLess = "less" // a smaller one from the next 1st
	ChangeKeep = "keep" // what was noted for the plan is taken back
	// ChangeLate is one that came too late for its month and is noted for the next one: Turn is the
	// turn that was missed, and only the emails about it are left.
	ChangeLate = "late"
	// ChangeOwed is what could not be noted at Stripe after a bigger plan came to nothing: After
	// is tried again at every look, until it is there or something else is chosen.
	ChangeOwed = "owed"
	// ChangeRefused is a bigger plan that the bank said no to: it is kept until an owner has
	// read that, and what was noted before is noted again meanwhile.
	ChangeRefused = "refused"
)

// PaidChange is what an owner chose to change and isn't finished. It is kept before Stripe is
// asked, so that every look can finish what is left after a stop or a lost answer.
type PaidChange struct {
	Key  string // of ours, with which Stripe is asked
	Kind string
	Plan string // the id of the plan that was chosen, "" for ChangeKeep
	// Prices are those that hold once a ChangeMore is paid.
	Prices []pay.Price
	// Before is what was noted for the 1st until then, and After what is noted once the change is
	// there: nil where nothing is, and empty where nothing is paid from the 1st on.
	Before, After []pay.Price
	Turn          time.Time // until when the month was paid when it was chosen
	// Page is where the bank has the owner confirm the payment, "" where it doesn't wait for
	// that, and Until how long it can be.
	Page  string
	Until time.Time
}

// PaidChange is what is kept for an organization, and the zero one where there is nothing.
func (m *Main) PaidChange(organization string) (c PaidChange, err error) {
	var prices, before, after string
	var turn, until int64
	err = m.db.QueryRow("SELECT key, kind, plan, prices, before, after, turn, page, until FROM changes WHERE organization_id = ?", organization).
		Scan(&c.Key, &c.Kind, &c.Plan, &prices, &before, &after, &turn, &c.Page, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return PaidChange{}, nil
	}
	if err == nil {
		err = errors.Join(json.Unmarshal([]byte(prices), &c.Prices), json.Unmarshal([]byte(before), &c.Before), json.Unmarshal([]byte(after), &c.After))
	}
	if err != nil {
		return PaidChange{}, fmt.Errorf("read what is being changed: %w", err)
	}
	c.Turn, c.Until = fromNanos(turn), fromNanos(until)
	return c, nil
}

// KeepPaidChange keeps one in the place of what was there.
func (m *Main) KeepPaidChange(organization string, c PaidChange) error {
	kept := make([]string, 0, 3)
	for _, one := range [][]pay.Price{c.Prices, c.Before, c.After} {
		text, err := json.Marshal(one)
		if err != nil {
			return fmt.Errorf("keep what is being changed: %w", err)
		}
		kept = append(kept, string(text))
	}
	res, err := m.db.Exec("INSERT OR REPLACE INTO changes (organization_id, key, kind, plan, prices, before, after, turn, page, until) "+
		"SELECT id, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM organizations WHERE id = ?",
		c.Key, c.Kind, c.Plan, kept[0], kept[1], kept[2], inNanos(c.Turn), c.Page, inNanos(c.Until), organization)
	if err := dbconn.Reached(res, err, noOrganization(organization)); err != nil {
		return fmt.Errorf("keep what is being changed: %w", err)
	}
	return nil
}

// PaidChangeOver forgets the one with this key. Another one that is there by now stays.
func (m *Main) PaidChangeOver(organization, key string) error {
	if _, err := m.db.Exec("DELETE FROM changes WHERE organization_id = ? AND key = ?", organization, key); err != nil {
		return fmt.Errorf("forget what was being changed: %w", err)
	}
	return nil
}

// ChangesDue are the organizations with a change that is to be finished at now: those that don't
// wait for the bank, and those where its time for that is over.
func (m *Main) ChangesDue(now time.Time) ([]string, error) {
	ids, err := dbconn.All(m.db, dbconn.Text,
		"SELECT organization_id FROM changes WHERE page = '' OR until < ? ORDER BY organization_id LIMIT ?", inNanos(now), mostNews)
	if err != nil {
		return nil, fmt.Errorf("list what is being changed: %w", err)
	}
	return ids, nil
}

// Extras is every extra, also those that aren't sold any more.
func (m *Main) Extras() ([]Extra, error) {
	out, err := dbconn.All(m.db, scanExtra, "SELECT "+extraColumns+" FROM extras x ORDER BY x.place, x.cents, x.id LIMIT ?", mostSold)
	if err != nil {
		return nil, fmt.Errorf("list the extras: %w", err)
	}
	return out, nil
}

// ThenInForce is what an organization may use at a moment with this plan and these extras, with
// its exception where that holds then.
func (m *Main) ThenInForce(organization, planID string, extraIDs []string, at time.Time) (plan.InForce, error) {
	plans, err := m.Plans()
	if err != nil {
		return plan.InForce{}, err
	}
	i := slices.IndexFunc(plans, func(p Plan) bool { return p.ID == planID })
	if i < 0 {
		return plan.InForce{}, fmt.Errorf("what would be in force: there is no plan %q", planID)
	}
	all, err := m.Extras()
	if err != nil {
		return plan.InForce{}, err
	}
	var extras []plan.Extra
	for _, one := range all {
		if slices.Contains(extraIDs, one.ID) {
			extras = append(extras, one.Extra)
		}
	}
	var kept keptException
	var exception plan.Exception
	err = m.db.QueryRow("SELECT "+exceptionColumns+" FROM exceptions e WHERE e.organization_id = ?", organization).Scan(kept.into()...)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return plan.InForce{}, fmt.Errorf("what would be in force: %w", err)
	default:
		if exception, err = kept.exception(organization); err != nil {
			return plan.InForce{}, err
		}
	}
	return plan.Effective(plans[i].Plan, extras, exception, at), nil
}
