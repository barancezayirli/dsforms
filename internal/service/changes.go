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
	// ChangeLate is one that came too late for its month, and only the emails about it are left.
	// Turn is the turn that was missed. Before is what was wanted from it on, Held what had begun,
	// and After what is noted for the next 1st, nil where nothing is.
	ChangeLate = "late"
	// ChangeOwed is what could not be noted at Stripe after a bigger plan came to nothing: After
	// is tried again at every look, until it is there or something else is chosen.
	ChangeOwed = "owed"
	// ChangeRefused is a bigger plan that the bank said no to: it is kept until an owner has
	// read that, and what was noted before is noted again meanwhile.
	ChangeRefused = "refused"
	// ChangeUnread is one that the bank said no to, with what was noted before it there again:
	// it only waits to be read.
	ChangeUnread = "unread"
	// ChangeDenied is one that Stripe refused at a look after the press: it only waits to be read.
	ChangeDenied = "denied"
	// ChangeBack is a change that was paid back and is being put back at Stripe: Prices is what
	// is to be there, and After what is noted for the 1st once it is.
	ChangeBack = "back"
	// ChangeHeld is one of which Stripe takes the former price only for the 1st: it is noted, and
	// nothing is chosen until then, which is Turn.
	ChangeHeld = "held"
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
	// Held are the prices that were paid when it was chosen, and CopiedAt when the copy was made
	// that the row comes from, zero where it was chosen here.
	Held     []pay.Price
	CopiedAt time.Time
	// Later is what is wished from the 1st NextFrom on, while the month before it is put back:
	// nil where all goes on. A zero NextFrom says that nothing is known of that yet.
	Later    []pay.Price
	NextFrom time.Time
	// Subscription is the one that was chosen for, "" where the row is of whichever stands.
	Subscription string
	// Asked is when it was chosen, for KeepPaidChange alone: without one it is that of the row of
	// the same key, and else now. ChangeAsked reads it.
	Asked time.Time
	// Left is what is kept of the choices of other subscriptions. It is read, and never kept.
	Left []PaidChange
}

// EndsAll says of a choice that waits that nothing is paid from the 1st on by it. It is for the
// kinds that are still to be asked of Stripe.
func (c PaidChange) EndsAll() bool {
	wish := c.After
	if c.Page != "" {
		wish = c.Before // while the bank waits
	}
	return wish != nil && len(wish) == 0
}

// mostChanges is how many of one organization are read: the one of the subscription that stands,
// and what is left of those before it.
const mostChanges = 20

// PaidChange is what is kept for an organization, and the zero one where there is nothing: that of
// the subscription that stands, where there is one, with what is left of the others in Left.
func (m *Main) PaidChange(organization string) (PaidChange, error) {
	all, err := dbconn.All(m.db, scanPaidChange,
		"SELECT key, kind, plan, prices, before, after, turn, page, until, held, copied_at, later, next_from, subscription FROM changes WHERE organization_id = ? "+
			"ORDER BY (subscription = '' OR subscription IN (SELECT s.subscription FROM subscriptions s WHERE s.organization_id = changes.organization_id)) DESC, subscription LIMIT ?",
		organization, mostChanges)
	if err != nil {
		return PaidChange{}, fmt.Errorf("read what is being changed: %w", err)
	}
	if len(all) == 0 {
		return PaidChange{}, nil
	}
	c := all[0]
	if len(all) > 1 {
		c.Left = all[1:]
	}
	return c, nil
}

func scanPaidChange(row dbconn.RowScanner) (c PaidChange, err error) {
	var prices, before, after string
	var held, later string
	var turn, until, copied, nextFrom int64
	if err := row.Scan(&c.Key, &c.Kind, &c.Plan, &prices, &before, &after, &turn, &c.Page, &until, &held, &copied, &later, &nextFrom, &c.Subscription); err != nil {
		return PaidChange{}, err
	}
	err = errors.Join(json.Unmarshal([]byte(prices), &c.Prices), json.Unmarshal([]byte(before), &c.Before), json.Unmarshal([]byte(after), &c.After), json.Unmarshal([]byte(held), &c.Held), json.Unmarshal([]byte(later), &c.Later))
	if err != nil {
		return PaidChange{}, err
	}
	c.Turn, c.Until, c.CopiedAt = fromNanos(turn), fromNanos(until), fromNanos(copied)
	c.NextFrom = fromNanos(nextFrom)
	return c, nil
}

// KeepPaidChange keeps one in the place of what was there for its subscription. What is kept of
// other subscriptions stays. A row without a subscription is of whichever stands, and gives way to
// one that names it, as that one does to it.
func (m *Main) KeepPaidChange(organization string, c PaidChange) error {
	kept := make([]string, 0, 5)
	for _, one := range [][]pay.Price{c.Prices, c.Before, c.After, c.Held, c.Later} {
		text, err := json.Marshal(one)
		if err != nil {
			return fmt.Errorf("keep what is being changed: %w", err)
		}
		kept = append(kept, string(text))
	}
	err := m.write(func(tx *sql.Tx) error {
		// One that is written again stays as old as it is, and one of the same kind keeps its gap.
		var kind string
		var chosen, tried, due, asked int64
		switch err := tx.QueryRow("SELECT kind, chosen_at, tried, due, "+askedAt+" FROM changes WHERE organization_id = ? AND key = ? LIMIT 1", organization, c.Key).
			Scan(&kind, &chosen, &tried, &due, &asked); {
		case errors.Is(err, sql.ErrNoRows):
			chosen = inNanos(m.now())
			asked = chosen
		case err != nil:
			return err
		case kind != c.Kind:
			tried, due = 0, 0
		}
		if !c.Asked.IsZero() {
			asked = inNanos(c.Asked)
		}
		others := "DELETE FROM changes WHERE organization_id = ? AND subscription = ''"
		args := []any{organization}
		if c.Subscription == "" {
			others = "DELETE FROM changes WHERE organization_id = ? AND subscription IN (SELECT subscription FROM subscriptions WHERE organization_id = ?)"
			args = append(args, organization)
		}
		if _, err := tx.Exec(others, args...); err != nil {
			return err
		}
		res, err := tx.Exec("INSERT OR REPLACE INTO changes (organization_id, key, kind, plan, prices, before, after, turn, page, until, held, copied_at, later, next_from, subscription, chosen_at, tried, due, asked_at) "+
			"SELECT id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM organizations WHERE id = ? AND leaving_at IS NULL",
			c.Key, c.Kind, c.Plan, kept[0], kept[1], kept[2], inNanos(c.Turn), c.Page, inNanos(c.Until), kept[3], inNanos(c.CopiedAt), kept[4], inNanos(c.NextFrom), c.Subscription, chosen, tried, due, asked, organization)
		return dbconn.Reached(res, err, noOrganization(organization))
	})
	if err != nil {
		return fmt.Errorf("keep what is being changed: %w", err)
	}
	return nil
}

// RefusalRead notes that an owner was told that the bank refused the change with this key.
// Where noted says that what was noted before it is there again the change is over, and else
// before stays to be noted. A newer choice is never touched: it has another key, or is of
// another kind by now.
func (m *Main) RefusalRead(organization, key string, before []pay.Price, noted bool) error {
	const its = " WHERE organization_id = ? AND key = ? AND kind = ?"
	query, args := "DELETE FROM changes"+its, []any{organization, key, ChangeRefused}
	if !noted {
		text, err := json.Marshal(before)
		if err != nil {
			return fmt.Errorf("note that a refusal was read: %w", err)
		}
		query, args = "UPDATE changes SET kind = ?, after = ?, tried = 0, due = 0"+its, append([]any{ChangeOwed, string(text)}, args...)
	}
	if _, err := m.db.Exec(query, args...); err != nil {
		return fmt.Errorf("note that a refusal was read: %w", err)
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

// askedAt is when a row was chosen: a row without that was chosen when it was first kept.
const askedAt = "CASE asked_at WHEN 0 THEN chosen_at ELSE asked_at END"

// ChangeAsked is when the one with this key was chosen: it stays once Stripe has answered. Zero
// where there is none such.
func (m *Main) ChangeAsked(organization, key string) (time.Time, error) {
	var at int64
	err := m.db.QueryRow("SELECT "+askedAt+" FROM changes WHERE organization_id = ? AND key = ? LIMIT 1", organization, key).Scan(&at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, fmt.Errorf("read when a change was chosen: %w", err)
	}
	return fromNanos(at), nil
}

// ChangeTried is when the one with this key was first kept, how often it couldn't be finished
// since it is of its kind, and when it is due again. Zero where there is none such.
func (m *Main) ChangeTried(organization, key string) (chosen time.Time, tried int, due time.Time, err error) {
	var at, next int64
	err = m.db.QueryRow("SELECT chosen_at, tried, due FROM changes WHERE organization_id = ? AND key = ? LIMIT 1", organization, key).Scan(&at, &tried, &next)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return time.Time{}, 0, time.Time{}, nil
	case err != nil:
		return time.Time{}, 0, time.Time{}, fmt.Errorf("read how often a change was tried: %w", err)
	}
	return fromNanos(at), tried, fromNanos(next), nil
}

// PutOffChange notes that the one with this key couldn't be finished, and is due again at due.
func (m *Main) PutOffChange(organization, key string, due time.Time) error {
	if _, err := m.db.Exec("UPDATE changes SET tried = tried + 1, due = ? WHERE organization_id = ? AND key = ?", inNanos(due), organization, key); err != nil {
		return fmt.Errorf("put off a change: %w", err)
	}
	return nil
}

// ChangeAnswered notes that the request of this one is not under way at Stripe any more: what
// ChangeTried says of when it was chosen is nothing from here on.
func (m *Main) ChangeAnswered(organization, key string) error {
	if _, err := m.db.Exec("UPDATE changes SET chosen_at = 0 WHERE organization_id = ? AND key = ?", organization, key); err != nil {
		return fmt.Errorf("note that a change was answered: %w", err)
	}
	return nil
}

// ChangesDue are the organizations with a change that is to be finished at now: those that don't
// wait for the bank, and those where its time for that is over.
func (m *Main) ChangesDue(now time.Time) ([]string, error) {
	ids, err := dbconn.All(m.db, dbconn.Text,
		"SELECT organization_id FROM changes WHERE (page = '' OR until < ?) AND kind NOT IN (?, ?) AND (kind <> ? OR turn <= ?) AND due <= ? "+
			"UNION SELECT w.organization_id FROM watched_purchases w JOIN organizations o ON o.id = w.organization_id AND o.leaving_at IS NULL "+
			"WHERE w.due <= ? ORDER BY organization_id LIMIT ?",
		inNanos(now), ChangeUnread, ChangeDenied, ChangeHeld, inNanos(now), inNanos(now), inNanos(now), mostNews)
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

// StoppedExtras are the products of the extras that an owner stopped. A stop holds whatever is
// chosen for the plan meanwhile, also where all of it was to end and is kept after all.
func (m *Main) StoppedExtras(organization string) (products []string, err error) {
	var kept string
	err = m.db.QueryRow("SELECT s.products FROM stopped_extras s JOIN subscriptions b "+
		"ON b.organization_id = s.organization_id AND b.subscription = s.subscription WHERE s.organization_id = ?", organization).Scan(&kept)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(kept), &products)
	}
	if err != nil {
		return nil, fmt.Errorf("read which extras were stopped: %w", err)
	}
	return products, nil
}

// KeepStoppedExtras keeps them in the place of what was there, for an organization that pays.
func (m *Main) KeepStoppedExtras(organization string, products []string) error {
	text, err := json.Marshal(append([]string{}, products...))
	if err != nil {
		return fmt.Errorf("keep which extras were stopped: %w", err)
	}
	if _, err := m.db.Exec("INSERT OR REPLACE INTO stopped_extras (organization_id, subscription, products) "+
		"SELECT organization_id, subscription, ? FROM subscriptions WHERE organization_id = ?", string(text), organization); err != nil {
		return fmt.Errorf("keep which extras were stopped: %w", err)
	}
	return nil
}
