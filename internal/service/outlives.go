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

// Second is a subscription that an organization paid for beside another one. Without an
// Organization it is one that paid for an organization that was deleted: PaidBack then says that
// nothing is left to do at Stripe, where nothing is paid back by itself.
type Second struct {
	Subscription, Customer, Organization string
	At                                   time.Time // when it was noted first
	// Tried is how often it couldn't be finished, and Due when it is asked of Stripe again.
	Tried          int
	Due            time.Time
	PaidBack, Told bool
	Back           pay.Money // what came back, where PaidBack
	// Owed is what is to be back of each invoice, nil while that isn't worked out.
	Owed map[string]pay.Money
}

// NoteSecond keeps that one is to be ended, before anything is done. Noted again it stays as it
// is, with what was done of it: only what is owed of it is taken where none was kept yet, so that
// it is worked out once. One that is noted for nobody takes the place of a note for an
// organization: that one's subscription pays for nobody now, and it is begun anew.
func (m *Main) NoteSecond(s Second) error {
	owed := ""
	if s.Owed != nil {
		text, err := json.Marshal(s.Owed)
		if err != nil {
			return fmt.Errorf("note a second subscription: %w", err)
		}
		owed = string(text)
	}
	_, err := m.db.Exec("INSERT INTO second_subscriptions (subscription, customer, organization, noted_at, owed) "+
		"VALUES (?, ?, ?, ?, ?) ON CONFLICT (subscription) DO UPDATE SET owed = excluded.owed, "+
		"organization = CASE WHEN excluded.organization = '' THEN '' ELSE organization END, "+
		"paid_back = CASE WHEN excluded.organization = '' THEN 0 ELSE paid_back END, "+
		"told = CASE WHEN excluded.organization = '' THEN 0 ELSE told END, "+
		"back_cents = CASE WHEN excluded.organization = '' THEN 0 ELSE back_cents END, "+
		"back_currency = CASE WHEN excluded.organization = '' THEN '' ELSE back_currency END "+
		"WHERE second_subscriptions.organization != '' AND (excluded.organization = '' OR second_subscriptions.owed = '')",
		s.Subscription, s.Customer, s.Organization, dbconn.Timestamp(m.now()), owed)
	if err != nil {
		return fmt.Errorf("note a second subscription: %w", err)
	}
	return nil
}

// Seconds are those that aren't both paid back and told of, the longest noted first.
func (m *Main) Seconds() ([]Second, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (s Second, err error) {
		var owed string
		var due int64
		err = sc.Scan(&s.Subscription, &s.Customer, &s.Organization, &s.At, &s.PaidBack, &s.Told, &s.Back.Amount, &s.Back.Currency, &owed, &s.Tried, &due)
		s.Due = fromNanos(due)
		if err == nil && owed != "" {
			err = json.Unmarshal([]byte(owed), &s.Owed)
		}
		return s, err
	}, "SELECT subscription, customer, organization, noted_at, paid_back, told, back_cents, back_currency, owed, tried, due FROM second_subscriptions "+
		"WHERE paid_back = 0 OR told = 0 ORDER BY noted_at, rowid LIMIT ?", mostNews)
	if err != nil {
		return nil, fmt.Errorf("list the second subscriptions: %w", err)
	}
	return out, nil
}

// PutOffSecond notes that nothing more could be done for one, which is due again at due.
func (m *Main) PutOffSecond(subscription string, due time.Time) error {
	return m.ofSecond("UPDATE second_subscriptions SET tried = tried + 1, due = ? WHERE subscription = ? AND paid_back = 0", inNanos(due), subscription)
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

// Warnings are all the troubles that were told of and aren't over, each with since when.
func (m *Main) Warnings() (map[string]time.Time, error) {
	type warning struct {
		trouble string
		at      time.Time
	}
	all, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (w warning, err error) {
		return w, sc.Scan(&w.trouble, &w.at)
	}, "SELECT trouble, told_at FROM stripe_warnings LIMIT ?", mostWarnings)
	if err != nil {
		return nil, fmt.Errorf("list the troubles with Stripe that were told of: %w", err)
	}
	out := make(map[string]time.Time, len(all))
	for _, one := range all {
		out[one.trouble] = one.at
	}
	return out, nil
}

// WarningsFrom are the notes that begin with prefix, the oldest first.
func (m *Main) WarningsFrom(prefix string) ([]string, error) {
	out, err := dbconn.All(m.db, dbconn.Text, "SELECT trouble FROM stripe_warnings WHERE substr(trouble, 1, length(?)) = ? ORDER BY told_at, trouble LIMIT ?",
		prefix, prefix, mostWarnings)
	if err != nil {
		return nil, fmt.Errorf("list what is owed of the troubles with Stripe: %w", err)
	}
	return out, nil
}

// mostWarnings bounds what one reading of them holds: there is one for each kind of trouble, and
// one for each organization that is unknown.
const mostWarnings = 10000

// OwedByHand begins the note of an email that whoever runs the service is still to have. Such a
// note stays until the email is sent, however old.
const OwedByHand = "owed by hand/"

// notesKept is how long a note of a warning, or of who was told of a payment, is kept.
const notesKept = 400 * 24 * time.Hour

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

// ClaimNote notes name where nobody has it: it isn't noted, or was noted at staleBefore or earlier, or
// farther ahead than a right clock names. One write asks and takes, so of all who ask at once, also from
// another program on the same file, one has it. WarningOver gives it up.
func (m *Main) ClaimNote(name string, staleBefore time.Time) (bool, error) {
	now, far := dbconn.Moment(m.now())
	res, err := m.db.Exec("INSERT INTO stripe_warnings (trouble, told_at) VALUES (?, ?) ON CONFLICT (trouble) DO UPDATE SET told_at = excluded.told_at "+
		"WHERE stripe_warnings.told_at <= ? OR stripe_warnings.told_at > ?", name, now, dbconn.Timestamp(staleBefore), far)
	var changed int64
	if err == nil {
		changed, err = res.RowsAffected()
	}
	if err != nil {
		return false, fmt.Errorf("claim a note: %w", err)
	}
	return changed > 0, nil
}
