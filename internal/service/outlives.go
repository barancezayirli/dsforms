package service

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
)

// What has to outlive a stop, and a restore too: a second subscription that is being ended and
// paid back, in the table second_subscriptions, and which troubles with Stripe whoever runs the
// service was told of, in stripe_warnings. Neither is news of Stripe, and both are in a copy.

// Second is a subscription that an organization paid for beside another one.
type Second struct {
	Subscription, Customer, Organization string
	Since                                time.Time // when another one began to be paid for the same days
	At                                   time.Time // when it was noted first
	PaidBack, Told                       bool
	Back                                 pay.Money // what came back, where PaidBack
	// Owed is what is to be back of each invoice, nil while that isn't worked out.
	Owed map[string]pay.Money
}

// NoteSecond keeps that one is to be ended, before anything is done. Noted again it stays as it
// is, with what was done of it: only what is owed of it is taken where none was kept yet, so that
// it is worked out once.
func (m *Main) NoteSecond(s Second) error {
	owed := ""
	if s.Owed != nil {
		text, err := json.Marshal(s.Owed)
		if err != nil {
			return fmt.Errorf("note a second subscription: %w", err)
		}
		owed = string(text)
	}
	_, err := m.db.Exec("INSERT INTO second_subscriptions (subscription, customer, organization, since, noted_at, owed) "+
		"VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (subscription) DO UPDATE SET owed = excluded.owed WHERE second_subscriptions.owed = ''",
		s.Subscription, s.Customer, s.Organization, inNanos(s.Since), dbconn.Timestamp(m.now()), owed)
	if err != nil {
		return fmt.Errorf("note a second subscription: %w", err)
	}
	return nil
}

// Seconds are those that aren't both paid back and told of, the longest noted first.
func (m *Main) Seconds() ([]Second, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (s Second, err error) {
		var since int64
		var owed string
		err = sc.Scan(&s.Subscription, &s.Customer, &s.Organization, &since, &s.At, &s.PaidBack, &s.Told, &s.Back.Amount, &s.Back.Currency, &owed)
		if err == nil && owed != "" {
			err = json.Unmarshal([]byte(owed), &s.Owed)
		}
		s.Since = fromNanos(since)
		return s, err
	}, "SELECT subscription, customer, organization, since, noted_at, paid_back, told, back_cents, back_currency, owed FROM second_subscriptions "+
		"WHERE paid_back = 0 OR told = 0 ORDER BY noted_at, rowid LIMIT ?", mostNews)
	if err != nil {
		return nil, fmt.Errorf("list the second subscriptions: %w", err)
	}
	return out, nil
}

// SecondPaidBack says that it is ended and nothing is left to give back, and what came back in all:
// the email says it, also where that goes out later.
func (m *Main) SecondPaidBack(subscription string, back pay.Money) error {
	return m.ofSecond("UPDATE second_subscriptions SET paid_back = 1, back_cents = ?, back_currency = ? WHERE subscription = ?",
		back.Amount, back.Currency, subscription)
}

// SecondTold says that whoever runs the service knows of it.
func (m *Main) SecondTold(subscription string) error {
	return m.ofSecond("UPDATE second_subscriptions SET told = 1 WHERE subscription = ?", subscription)
}

// NoSecond takes the note back: the other one is gone, and this one stands.
func (m *Main) NoSecond(subscription string) error {
	return m.ofSecond("DELETE FROM second_subscriptions WHERE subscription = ?", subscription)
}

func (m *Main) ofSecond(query string, args ...any) error {
	if _, err := m.db.Exec(query, args...); err != nil {
		return fmt.Errorf("write what was done of a second subscription: %w", err)
	}
	return nil
}

// Warned says whether whoever runs the service was told of a trouble that isn't over.
func (m *Main) Warned(trouble string) (bool, error) {
	var warned bool
	if err := m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM stripe_warnings WHERE trouble = ?)", trouble).Scan(&warned); err != nil {
		return false, fmt.Errorf("whether a trouble with Stripe was told of: %w", err)
	}
	return warned, nil
}

// NoteWarned says that they were told, and WarningOver that the trouble is over.
func (m *Main) NoteWarned(trouble string) error {
	if _, err := m.db.Exec("INSERT INTO stripe_warnings (trouble, told_at) VALUES (?, ?) ON CONFLICT (trouble) DO NOTHING",
		trouble, dbconn.Timestamp(m.now())); err != nil {
		return fmt.Errorf("note that a trouble with Stripe was told of: %w", err)
	}
	return nil
}

// WarningOver says that the trouble is over, so that it is told of when it comes back.
func (m *Main) WarningOver(trouble string) error {
	if _, err := m.db.Exec("DELETE FROM stripe_warnings WHERE trouble = ?", trouble); err != nil {
		return fmt.Errorf("note that a trouble with Stripe is over: %w", err)
	}
	return nil
}
