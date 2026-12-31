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
)

// The plan and the extras that an organization has at the moment that is bound to them, read
// in one statement. Where something was noted for later and its time has come, that counts,
// with nobody who wrote anything since. An organization o is read with its plan p.
//
// next_plan says which plan that is: "" the one the organization is on, "*" the one that is
// first then, and else its id.
const (
	// planNow is what follows "FROM organizations o". It takes the moment, as inNanos, twice. A
	// cancellation is over from midnight of its last day, also while Stripe has yet to hear of it:
	// a plan that was paid is left for the first one then.
	planNow = " LEFT JOIN subscriptions b ON b.organization_id = o.id AND b.next_at > 0 AND b.next_at <= ?" +
		" JOIN plans p ON p.id = CASE WHEN EXISTS (SELECT 1 FROM changes c JOIN subscriptions paid ON paid.organization_id = c.organization_id" +
		" WHERE c.organization_id = o.id AND paid.paid_plan = 1 AND " + endBegun + ")" +
		" THEN COALESCE((SELECT id FROM plans WHERE first = 1), o.plan)" +
		" WHEN b.next_plan IS NULL OR b.next_plan = '' THEN o.plan" +
		" WHEN b.next_plan = '*' THEN COALESCE((SELECT id FROM plans WHERE first = 1), o.plan) ELSE b.next_plan END"
	// extrasNow is every extra, each as its four numbers, in one list: those of the subscription,
	// or those noted for the 1st once that has come. It takes the moment, as a timestamp and then
	// as inNanos, and stands in a statement that has planNow. One that an owner stopped is over
	// from midnight of its last day, also while Stripe has yet to hear of the stop: the month of
	// such a choice begins here ten hours before its turn.
	extrasNow = "(SELECT json_group_array(json_array(x.forms, x.users, x.messages, x.emails)) FROM extras x WHERE x.id IN " +
		"(SELECT s.extra FROM subscription_extras s WHERE b.organization_id IS NULL AND s.organization_id = o.id AND (s.until IS NULL OR s.until > ?) " +
		"UNION ALL SELECT j.value FROM json_each(b.next_extras) j) AND NOT EXISTS (SELECT 1 FROM changes c WHERE c.organization_id = o.id " +
		"AND " + choiceBegun + " AND " + wishOf + " <> 'null' " + ofItsOwn +
		"AND NOT EXISTS (SELECT 1 FROM json_each(" + wishOf + ") w WHERE json_extract(w.value, '$.Product') = x.product)))"
	// ofItsOwn leaves out what is left of the mending of another subscription than the one that stands.
	ofItsOwn = "AND (c.subscription = '' OR c.subscription IN (SELECT subscription FROM subscriptions WHERE organization_id = c.organization_id)) "
	// choiceBegun says of a choice c that its month has begun here, ten hours before it turns at
	// Stripe. It takes the moment, as inNanos.
	choiceBegun = "c.kind IN ('" + ChangeMore + "', '" + ChangeLess + "', '" + ChangeKeep + "', '" + ChangeOwed + "', '" + ChangeRefused + "', '" + ChangeUnread + "') " +
		"AND c.turn - 36000000000000 <= ?"
	// endBegun is one by which nothing is paid from then on.
	endBegun = choiceBegun + " AND " + wishOf + " = '[]' " + ofItsOwn
	// wishOf is what a choice wants from the 1st on: what was noted before it, while the bank
	// waits and after its no, and what is wished beside a month that is put back.
	wishOf = "CASE WHEN c.kind = '" + ChangeBack + "' AND c.next_from > 0 THEN c.later " +
		"WHEN c.page <> '' OR c.kind IN ('" + ChangeRefused + "', '" + ChangeUnread + "') THEN c.before ELSE c.after END"
)

// inNanos is a moment as the table of subscriptions keeps it, 0 for none.
func inNanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func fromNanos(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

// soldAs is what the prices of a subscription are here: the plan, "" for none, and the extras.
// A product that isn't known is ErrNotSold, and no name or number of it is in the error.
func soldAs(tx *sql.Tx, prices []pay.Price) (planID string, extras []string, err error) {
	extras = []string{}
	plans := 0
	for _, one := range prices {
		if one.Sum.Amount < 0 {
			return "", nil, errors.New("a price has a sum below nothing")
		}
		if one.Product == "" {
			return "", nil, ErrNotSold
		}
		var id string
		err := tx.QueryRow("SELECT id FROM plans WHERE product = ?", one.Product).Scan(&id)
		if err == nil {
			planID, plans = id, plans+1
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", nil, err
		}
		err = tx.QueryRow("SELECT id FROM extras WHERE product = ?", one.Product).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return "", nil, ErrNotSold
		case err != nil:
			return "", nil, err
		case !slices.Contains(extras, id):
			extras = append(extras, id)
		}
	}
	if plans > 1 {
		return "", nil, errors.New("two plans are paid at once")
	}
	return planID, extras, nil
}

// Sold says how much of these prices is of what is or was sold here: some of them, and all. A
// subscription without any of that isn't ours, and one with a part of it can't be taken over.
func (m *Main) Sold(prices []pay.Price) (some, all bool, err error) {
	products, nameless := []string{}, false
	for _, one := range prices {
		switch {
		case one.Product == "":
			nameless = true
		case !slices.Contains(products, one.Product):
			products = append(products, one.Product)
		}
	}
	var known int
	if err := m.db.QueryRow("SELECT COUNT(*) FROM json_each(?) j WHERE EXISTS (SELECT 1 FROM plans WHERE product = j.value) "+
		"OR EXISTS (SELECT 1 FROM extras WHERE product = j.value)", dbconn.List(products)).Scan(&known); err != nil {
		return false, false, fmt.Errorf("what of these prices is sold here: %w", err)
	}
	return known > 0, known > 0 && known == len(products) && !nameless, nil
}

// canStand refuses what no look at Stripe gives.
func canStand(s pay.Standing) error {
	switch s.State {
	case pay.Active, pay.Late:
		if len(s.Prices) == 0 {
			return errors.New("something is paid with nothing in it")
		}
	case pay.NotBegun, pay.Ended:
	case pay.Unsure:
		return errors.New("nothing is known of how it stands")
	default:
		return errors.New("there is no such state")
	}
	if s.Subscription == "" || s.Asked.IsZero() {
		return errors.New("it isn't said which subscription, or when it was asked")
	}
	return nil
}

// Settle writes how the subscription of an organization stands, in one write: its plan, its
// extras and what comes next. It holds from the next question on, and the organization is to be
// looked at where its limits are others now. What is noted for later begins by the clock, with
// nobody writing anything.
//
// One that was asked for earlier than what is kept changes nothing: of two answers of Stripe
// the later asked one counts, whichever came first. One that is kept from a clock that was
// ahead gives way.
//
// One that is being deleted is ErrNotFound: nothing is written of it any more.
//
// Without a plan that is paid the organization is on the first one, also where whoever made it
// has another there. But a plan that was never paid, which was given by hand, stays.
//
// What can't be is refused, and nothing changes: a State that is Unsure, a product that isn't
// known here (ErrNotSold), two plans, or something that is paid with nothing in it.
func (m *Main) Settle(organization string, s pay.Standing) error {
	err := canStand(s)
	if err == nil {
		var moved planStep
		err = m.write(func(tx *sql.Tx) (err error) {
			moved, err = m.settle(tx, organization, s)
			return err
		})
		if err == nil {
			m.stepped(moved.step, moved.number, moved.plan)
		}
	}
	if err != nil {
		// Without the organization: a part of its id could pass for something else.
		return fmt.Errorf("settle how an organization stands: %w", err)
	}
	return nil
}

// settle is Settle within its write. moved is what of the paid plan changed with it.
func (m *Main) settle(tx *sql.Tx, organization string, s pay.Standing) (moved planStep, err error) {
	var asked int64
	var paidPlan bool
	var had string
	var sold string
	var stood pay.State
	err = tx.QueryRow("SELECT COALESCE(b.asked, 0), COALESCE(b.paid_plan, 0), IIF(b.paid_plan, o.plan, ''), COALESCE(b.prices, 'null'), COALESCE(b.state, 0) FROM organizations o "+
		"LEFT JOIN subscriptions b ON b.organization_id = o.id WHERE o.id = ? AND o.leaving_at IS NULL", organization).Scan(&asked, &paidPlan, &had, &sold, &stood)
	if errors.Is(err, sql.ErrNoRows) {
		return moved, noOrganization(organization)
	}
	if err != nil {
		return moved, err
	}
	if s.Asked.UnixNano() < asked && asked <= m.now().UnixNano() {
		return moved, nil
	}

	var prices, next []pay.Price
	if s.State == pay.Active || s.State == pay.Late {
		prices, next = s.Prices, s.Next
	}
	planID, extras, err := soldAs(tx, prices)
	if err != nil {
		return moved, err
	}
	// What counts from NextAt on. Where the plan goes and no other comes, it is the first one.
	nextAt, nextPlan, nextExtras := int64(0), "", []string{}
	if !s.NextAt.IsZero() && (s.State == pay.Active || s.State == pay.Late) {
		nextAt = inNanos(s.NextAt)
		if nextPlan, nextExtras, err = soldAs(tx, next); err != nil {
			return moved, err
		}
		if nextPlan == "" && planID != "" {
			nextPlan = "*"
		}
	}
	// A plan that was paid and is no more is left for the first one.
	falls := planID == "" && (paidPlan || s.GoneBack)

	kept := make([]string, 0, 3)
	for _, one := range []any{s.Prices, s.Next, nextExtras} {
		text, err := json.Marshal(one)
		if err != nil {
			return moved, err
		}
		kept = append(kept, string(text))
	}
	if _, err := tx.Exec("INSERT INTO subscriptions (organization_id, customer, subscription, state, prices, next, next_at, next_plan, "+
		"next_extras, paid_until, failed, card_kind, card_brand, card_last4, asked, paid_plan, falls) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (organization_id) DO UPDATE SET "+
		// One that has ended says who paid for it, which is not who pays now where another was
		// kept since.
		"customer = IIF(? AND customer <> '', customer, excluded.customer), subscription = excluded.subscription, state = excluded.state, prices = excluded.prices, "+
		"next = excluded.next, next_at = excluded.next_at, next_plan = excluded.next_plan, next_extras = excluded.next_extras, "+
		"paid_until = excluded.paid_until, failed = excluded.failed, card_kind = excluded.card_kind, "+
		"card_brand = excluded.card_brand, card_last4 = excluded.card_last4, asked = excluded.asked, "+
		"paid_plan = excluded.paid_plan, falls = excluded.falls",
		organization, s.Customer, s.Subscription, s.State, kept[0], kept[1], nextAt, nextPlan, kept[2], inNanos(s.PaidUntil),
		inNanos(s.Failed), s.Card.Kind, s.Card.Brand, s.Card.Last4, inNanos(s.Asked), planID != "", falls, s.State == pay.Ended); err != nil {
		return moved, err
	}
	// Whoever has other prices than before, as news can have it, is asked about in the next
	// night, though no list of Stripe's may show anything then (paid_checks.go). So is one whose
	// month was missing and is not any more: its bill may have been given up, and nothing paid.
	if kept[0] != sold || stood == pay.Late && s.State != pay.Late {
		if err := paidDue(tx, organization); err != nil {
			return moved, err
		}
	}
	if err := keepMonth(tx, organization, s); err != nil {
		return moved, err
	}
	if err := m.keepMissing(tx, organization, s); err != nil {
		return moved, err
	}
	// What is paid is taken over here, so the way to the payment page is over.
	if s.State == pay.Active || s.State == pay.Late {
		if _, err := tx.Exec("DELETE FROM checkouts WHERE organization_id = ?", organization); err != nil {
			return moved, err
		}
	}
	// Written only where it is another: the triggers that note who is to be looked at go by
	// what is named, not by what changes.
	switch {
	case planID != "":
		_, err = tx.Exec("UPDATE organizations SET plan = ? WHERE id = ? AND plan <> ?", planID, organization, planID)
	case falls:
		_, err = tx.Exec("UPDATE organizations SET plan = (SELECT id FROM plans WHERE first = 1) "+
			"WHERE id = ? AND plan <> (SELECT id FROM plans WHERE first = 1)", organization)
	}
	if err != nil {
		return moved, err
	}
	// The one write that may put whoever has another free organization on the first plan.
	if _, err := tx.Exec("UPDATE subscriptions SET falls = 0 WHERE organization_id = ? AND falls = 1", organization); err != nil {
		return moved, err
	}
	if _, err := tx.Exec("DELETE FROM subscription_extras WHERE organization_id = ? AND NOT (extra"+dbconn.InList+")",
		organization, dbconn.List(extras)); err != nil {
		return moved, err
	}
	if _, err = tx.Exec("INSERT INTO subscription_extras (organization_id, extra) SELECT ?, value FROM json_each(?) WHERE true "+
		"ON CONFLICT (organization_id, extra) DO NOTHING", organization, dbconn.List(extras)); err != nil {
		return moved, err
	}
	return planMoved(tx, organization, had, planID)
}

// Standing is what was settled last, with the id, product and sum of each price. It is the zero
// one, but for a Customer that is known, where nothing was ever paid. A cancellation that Stripe
// hasn't heard of ends it all the same, from the midnight at which its month begins here.
func (m *Main) Standing(organization string) (pay.Standing, error) {
	return m.standingBy(m.db.QueryRow, organization)
}

// standingBy is Standing for whoever has a connection already, and asks on that one.
func (m *Main) standingBy(ask func(string, ...any) *sql.Row, organization string) (pay.Standing, error) {
	var s pay.Standing
	var prices, next string
	var nextAt, paidUntil, failed, asked int64
	err := ask("SELECT COALESCE(b.customer, ''), COALESCE(b.subscription, ''), COALESCE(b.state, 0), "+
		"COALESCE(b.prices, 'null'), COALESCE(b.next, 'null'), COALESCE(b.next_at, 0), COALESCE(b.paid_until, 0), "+
		"COALESCE(b.failed, 0), COALESCE(b.card_kind, ''), COALESCE(b.card_brand, ''), COALESCE(b.card_last4, ''), "+
		"COALESCE(b.asked, 0), COALESCE(p.disputed, 0), COALESCE(p.confirm, 0), COALESCE(p.invoice, ''), "+pausedOf+" FROM organizations o "+
		"LEFT JOIN subscriptions b ON b.organization_id = o.id "+
		"LEFT JOIN missing_payments p ON p.organization_id = o.id AND p.since = b.failed WHERE o.id = ?",
		organization).Scan(&s.Customer, &s.Subscription, &s.State, &prices, &next, &nextAt, &paidUntil, &failed,
		&s.Card.Kind, &s.Card.Brand, &s.Card.Last4, &asked, &s.Disputed, &s.Confirm, &s.Invoice, &s.Paused)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		err = noOrganization(organization)
	case err == nil:
		err = errors.Join(json.Unmarshal([]byte(prices), &s.Prices), json.Unmarshal([]byte(next), &s.Next))
	}
	if err != nil {
		return pay.Standing{}, fmt.Errorf("how organization %q stands: %w", organization, err)
	}
	s.Paused = s.Paused && s.State != pay.Ended
	s.NextAt, s.PaidUntil, s.Failed, s.Asked = fromNanos(nextAt), fromNanos(paidUntil), fromNanos(failed), fromNanos(asked)
	// What was chosen last, where Stripe may not have heard of it yet.
	var wish string
	var turn int64
	var begun bool
	// A row by which nothing waits to be asked of Stripe is no choice: what Stripe has counts then.
	err = ask("SELECT "+wishOf+", c.turn, "+choiceBegun+" FROM changes c WHERE c.organization_id = ? "+
		"AND c.kind NOT IN (?, ?, ?, ?) AND NOT (c.kind = ? AND c.next_from = 0) "+ofItsOwn,
		inNanos(m.now()), organization, ChangeDenied, ChangeUnread, ChangeHeld, ChangeLate, ChangeBack).Scan(&wish, &turn, &begun)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return pay.Standing{}, fmt.Errorf("how organization %q stands: %w", organization, err)
	case wish != "[]":
		s.Chosen = pay.ChoseToGoOn
	default:
		s.Chosen = pay.ChoseToEnd
		if begun && (s.State == pay.Active || s.State == pay.Late) {
			s.Next, s.NextAt = []pay.Price{}, pay.MonthBegins(fromNanos(turn))
		}
	}
	return s, nil
}

// KeepCustomer keeps who an organization is at Stripe, before it has paid anything: without it
// nobody could be asked about before Stripe tells something. How it stands stays as it is.
func (m *Main) KeepCustomer(organization, customer string) error {
	res, err := m.db.Exec("INSERT INTO subscriptions (organization_id, customer) SELECT id, ? FROM organizations WHERE id = ? AND leaving_at IS NULL "+
		"ON CONFLICT (organization_id) DO UPDATE SET customer = excluded.customer", customer, organization)
	if err := dbconn.Reached(res, err, noOrganization(organization)); err != nil {
		return fmt.Errorf("keep who an organization is at Stripe: %w", err)
	}
	return nil
}
