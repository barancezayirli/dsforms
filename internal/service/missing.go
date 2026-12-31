package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
)

// A payment that is missing: what was done about it, and which owner was told. Settle makes and
// forgets the row with how the organization stands, in the same write, so that a stop at any
// moment leaves what is to be done.

// Missing is what is kept of one, and the zero one where nothing is.
type Missing struct {
	Subscription string
	Since        time.Time
	Invoice      string // the open one, "" for a dispute
	Disputed     bool
	Confirm      bool      // the bank wants it confirmed
	Owed         pay.Money // what the open invoice is over
	Tried        string    // the card that the bank was last asked with
	Refused      pay.Card  // the one that it last said no to
	RefusedAt    time.Time // when it first did so, zero where no day is kept of that card
	Seventh      bool      // the try of the seventh day is done
	Ending       bool      // it is being ended for want of it
}

// WayKey stands for a way of paying among those that the bank was asked with: Stripe's id of it,
// and what it looks like where that isn't known.
func WayKey(method string, c pay.Card) string {
	if method != "" {
		return method
	}
	return c.Kind + "/" + c.Brand + "/" + c.Last4
}

// refusedOf is what refused_of holds of a moment since and a card. A day is read beside those
// alone that it was kept for, so that one left by an older build says nothing of another.
func refusedOf(since, kind, brand, last4 string) string {
	return since + " || '|' || " + kind + " || '/' || " + brand + " || '/' || " + last4
}

// keepMissing is the part of Settle that is about a payment that is missing. A new one, of
// another moment, begins anew. One that is being ended is kept until what is left is done.
func (m *Main) keepMissing(tx *sql.Tx, organization string, s pay.Standing) error {
	missing := (s.State == pay.Active || s.State == pay.Late) && !s.Failed.IsZero() && (s.Disputed || s.Invoice != "")
	if !missing {
		_, err := tx.Exec("DELETE FROM missing_payments WHERE organization_id = ? AND NOT (ending AND (? OR subscription <> ?))",
			organization, s.State == pay.Ended, s.Subscription)
		return err
	}
	// One of a moment that isn't kept is a payment that failed, on its day.
	var known bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM missing_payments WHERE organization_id = ? AND since = ?)",
		organization, inNanos(s.Failed)).Scan(&known); err != nil {
		return err
	}
	if !known {
		if err := m.addToDay(tx, s.Failed, dayFailedPayment, organization, 0, 1); err != nil {
			return err
		}
	}
	// What was refused counts as tried, and what waits to be confirmed. Where neither is known,
	// whatever card is there is tried at once.
	tried := ""
	switch {
	case s.RefusedMethod != "":
		tried = s.RefusedMethod
	case s.Refused.Kind != "" && s.Refused != s.Card: // another card is there already
		tried = WayKey("", s.Refused)
	case s.Refused.Kind != "" || s.Confirm:
		tried = WayKey(s.Method, s.Card)
	}
	// The day of the refusal is Stripe's. Of one card the earliest holds: a later try of it has a
	// later one, and after our own try Stripe's goes before the moment that we noted.
	at, of := int64(0), "''"
	of3 := []any{}
	if !s.RefusedAt.IsZero() && s.Refused.Kind != "" {
		at, of, of3 = inNanos(s.RefusedAt), refusedOf("?", "?", "?", "?"), []any{inNanos(s.Failed), s.Refused.Kind, s.Refused.Brand, s.Refused.Last4}
	}
	_, err := tx.Exec("INSERT INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, method, tried, "+
		"refused_kind, refused_brand, refused_last4, open_cents, open_currency, refused_at, refused_of) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, "+of+") ON CONFLICT (organization_id) DO UPDATE SET "+
		"subscription = excluded.subscription, invoice = excluded.invoice, disputed = excluded.disputed, confirm = excluded.confirm, "+
		"open_cents = excluded.open_cents, open_currency = excluded.open_currency, method = excluded.method, "+
		"tried = IIF(since = excluded.since, tried, excluded.tried), "+
		"refused_at = IIF(excluded.refused_of <> '' AND (excluded.refused_of <> refused_of OR excluded.refused_at < refused_at), excluded.refused_at, refused_at), "+
		"refused_of = IIF(excluded.refused_of <> '', excluded.refused_of, refused_of), "+
		"refused_kind = IIF(excluded.refused_kind <> '' OR since <> excluded.since, excluded.refused_kind, refused_kind), "+
		"refused_brand = IIF(excluded.refused_kind <> '' OR since <> excluded.since, excluded.refused_brand, refused_brand), "+
		"refused_last4 = IIF(excluded.refused_kind <> '' OR since <> excluded.since, excluded.refused_last4, refused_last4), "+
		"seventh = IIF(since = excluded.since, seventh, 0), ending = IIF(since = excluded.since, ending, 0), "+
		"due = IIF(since = excluded.since, due, 0), since = excluded.since",
		append([]any{organization, s.Subscription, inNanos(s.Failed), s.Invoice, s.Disputed, s.Confirm, WayKey(s.Method, s.Card), tried,
			s.Refused.Kind, s.Refused.Brand, s.Refused.Last4, s.Owed.Amount, s.Owed.Currency, at}, of3...)...)
	return err
}

// Missing is what is kept of a payment that is missing.
func (m *Main) Missing(organization string) (p Missing, err error) {
	var since, refusedAt int64
	err = m.db.QueryRow("SELECT subscription, since, invoice, disputed, confirm, tried, refused_kind, refused_brand, refused_last4, "+
		"IIF(refused_of = "+refusedOf("since", "refused_kind", "refused_brand", "refused_last4")+", refused_at, 0), seventh, ending, open_cents, open_currency "+
		"FROM missing_payments WHERE organization_id = ?", organization).Scan(&p.Subscription, &since, &p.Invoice, &p.Disputed, &p.Confirm,
		&p.Tried, &p.Refused.Kind, &p.Refused.Brand, &p.Refused.Last4, &refusedAt, &p.Seventh, &p.Ending,
		&p.Owed.Amount, &p.Owed.Currency)
	if errors.Is(err, sql.ErrNoRows) {
		return Missing{}, nil
	}
	if err != nil {
		return Missing{}, fmt.Errorf("read the payment that is missing: %w", err)
	}
	p.Since = fromNanos(since)
	if refusedAt != 0 {
		p.RefusedAt = fromNanos(refusedAt)
	}
	return p, nil
}

// mostMissing is how many are looked at in one turn. Those that are done come round no more,
// and those that are due longest come first.
const mostMissing = 1000

// notLeaving keeps out of a list what is being deleted: its row stays for the deletion alone.
const notLeaving = "organization_id NOT IN (SELECT id FROM organizations WHERE leaving_at IS NOT NULL)"

// MissingDue are the organizations with a payment that is missing and is to be looked at by now,
// and MissingAll every one with such a payment.
func (m *Main) MissingDue(now time.Time) ([]string, error) {
	return m.missingOf("SELECT organization_id FROM missing_payments WHERE due <= ? AND "+notLeaving+" ORDER BY due, organization_id LIMIT ?", inNanos(now), mostMissing)
}

// MissingAll is described with MissingDue. The night looks at each of them.
func (m *Main) MissingAll() ([]string, error) {
	return m.missingOf("SELECT organization_id FROM missing_payments WHERE "+notLeaving+" ORDER BY due, organization_id LIMIT ?", mostMissing)
}

func (m *Main) missingOf(query string, args ...any) ([]string, error) {
	ids, err := dbconn.All(m.db, dbconn.Text, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list the payments that are missing: %w", err)
	}
	return ids, nil
}

func (m *Main) setMissing(organization, set string, args ...any) error {
	if _, err := m.db.Exec("UPDATE missing_payments SET "+set+" WHERE organization_id = ?", append(args, organization)...); err != nil {
		return fmt.Errorf("note what was done about a payment that is missing: %w", err)
	}
	return nil
}

// MissingTried notes that the bank was asked with the card that is there, whether the try of the seventh day is
// done by it, and whether it said no, so that this is the card to name.
func (m *Main) MissingTried(organization string, card pay.Card, seventh, refused bool) error {
	// A day of its own, where none is kept of this card yet.
	first := "? AND refused_of <> " + refusedOf("since", "?", "?", "?")
	return m.setMissing(organization, "tried = IIF(method = '', ?, method), seventh = ?, refused_at = IIF("+first+", ?, refused_at), "+
		"refused_of = IIF("+first+", "+refusedOf("since", "?", "?", "?")+", refused_of), "+
		"refused_kind = IIF(?, ?, refused_kind), refused_brand = IIF(?, ?, refused_brand), refused_last4 = IIF(?, ?, refused_last4)",
		WayKey("", card), seventh,
		refused, card.Kind, card.Brand, card.Last4, inNanos(m.now()),
		refused, card.Kind, card.Brand, card.Last4, card.Kind, card.Brand, card.Last4,
		refused, card.Kind, refused, card.Brand, refused, card.Last4)
}

// MissingNext notes when it is to be looked at again.
func (m *Main) MissingNext(organization string, at time.Time) error {
	return m.setMissing(organization, "due = ?", inNanos(at))
}

// MissingEnding notes, before Stripe is asked, that it is being ended.
func (m *Main) MissingEnding(organization string) error {
	return m.setMissing(organization, "ending = 1, due = 0")
}

// MissingGone notes, before Stripe is asked, that a plan is being ended of which the month went
// back: what was paid for it after since goes back too, whatever stops in between.
func (m *Main) MissingGone(organization, subscription string, since time.Time) error {
	if _, err := m.db.Exec("INSERT INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, tried, "+
		"refused_kind, refused_brand, refused_last4, ending) VALUES (?, ?, ?, '', 0, 0, '', '', '', '', 1) "+
		"ON CONFLICT (organization_id) DO UPDATE SET subscription = excluded.subscription, since = excluded.since, ending = 1, due = 0",
		organization, subscription, inNanos(since)); err != nil {
		return fmt.Errorf("note that a plan whose month went back is being ended: %w", err)
	}
	return nil
}

// MissingOver forgets it: nothing is left to do.
func (m *Main) MissingOver(organization string) error {
	if _, err := m.db.Exec("DELETE FROM missing_payments WHERE organization_id = ?", organization); err != nil {
		return fmt.Errorf("forget a payment that was missing: %w", err)
	}
	return nil
}

// PaymentEmail is the email to one owner about one payment that failed.
type PaymentEmail struct {
	Organization string
	Since        time.Time
	User         string
}

func (e PaymentEmail) row() ownerEmail {
	return ownerEmail{table: "payment_emails", where: " WHERE organization_id = ? AND since = ? AND user_id = ?", key: []any{e.Organization, inNanos(e.Since), e.User}}
}

// NotePayment notes that these owners are to be told of a payment that is missing since a
// moment. It is noted once: whoever becomes an owner later has no email of it.
func (m *Main) NotePayment(organization string, since time.Time, owners []string) error {
	var noted bool
	err := m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM payment_emails WHERE organization_id = ? AND since = ?)", organization, inNanos(since)).Scan(&noted)
	if err == nil && !noted {
		_, err = m.db.Exec("INSERT OR IGNORE INTO payment_emails (organization_id, since, user_id) SELECT ?, ?, value FROM json_each(?) "+
			"WHERE EXISTS (SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL) "+
			"AND NOT EXISTS (SELECT 1 FROM payment_emails WHERE organization_id = ? AND since = ?)",
			organization, inNanos(since), dbconn.List(owners), organization, organization, inNanos(since))
	}
	if err != nil {
		return fmt.Errorf("note a payment that failed for organization %q: %w", organization, err)
	}
	return nil
}

// PaymentsDue is what of an organization is still to be sent, of those that failed no more than
// tried times and that nobody has claimed.
func (m *Main) PaymentsDue(organization string, tried int) ([]PaymentEmail, error) {
	at, far := dbconn.Moment(m.now())
	out, err := dbconn.All(m.db, func(row dbconn.RowScanner) (e PaymentEmail, err error) {
		var since int64
		err = row.Scan(&e.Organization, &since, &e.User)
		e.Since = fromNanos(since)
		return e, err
	}, "SELECT organization_id, since, user_id FROM payment_emails WHERE organization_id = ? AND settled = 0"+
		" AND tries <= ? AND "+dbconn.Unclaimed("claimed_until")+" ORDER BY since, user_id LIMIT ?",
		organization, tried, at, far, dueLimits)
	if err != nil {
		return nil, fmt.Errorf("list the emails of payments: %w", err)
	}
	return out, nil
}

// PaymentsOwed are the organizations of which an email of a payment is still to be sent.
func (m *Main) PaymentsOwed(tried int) ([]string, error) {
	at, far := dbconn.Moment(m.now())
	ids, err := dbconn.All(m.db, dbconn.Text, "SELECT DISTINCT organization_id FROM payment_emails WHERE settled = 0 AND tries <= ? AND "+
		dbconn.Unclaimed("claimed_until")+" ORDER BY organization_id LIMIT ?", tried, at, far, mostMissing)
	if err != nil {
		return nil, fmt.Errorf("list who is to be told of a payment: %w", err)
	}
	return ids, nil
}

// ClaimPayment, SettlePayment, PaymentSent, UnclaimPayment and PaymentFailed are those of a
// limit, for the email of a payment.
func (m *Main) ClaimPayment(e PaymentEmail, until time.Time, tried int) (bool, error) {
	mine, err := m.claimEmail(e.row(), until, tried)
	if err != nil {
		return false, fmt.Errorf("claim the email of a payment: %w", err)
	}
	return mine, nil
}

func (m *Main) setPayment(e PaymentEmail, set string) error {
	if err := m.setEmail(e.row(), set); err != nil {
		return fmt.Errorf("note what became of the email of a payment: %w", err)
	}
	return nil
}

func (m *Main) SettlePayment(e PaymentEmail) error  { return m.setPayment(e, settledEmail) }
func (m *Main) PaymentSent(e PaymentEmail) error    { return m.setPayment(e, sentEmail) }
func (m *Main) UnclaimPayment(e PaymentEmail) error { return m.setPayment(e, unclaimedEmail) }

func (m *Main) PaymentFailed(e PaymentEmail) (givenUp int, err error) {
	if givenUp, err = m.emailFailed(e.row()); err != nil {
		return 0, fmt.Errorf("count a failed email of a payment: %w", err)
	}
	return givenUp, nil
}
