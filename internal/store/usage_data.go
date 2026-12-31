package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/weekly"
	"github.com/google/uuid"
)

// The usage data that an install sends once a week (internal/weekly), among the settings. A name that isn't there is off,
// or never was. An organization of the hosted service has none of it.
const (
	usageData    = "usage_data"         // "on", from the press that turned it on
	usageTurn    = "usage_data_turn"    // whose turn the last one was
	usageTried   = "usage_data_tried"   // when that was, as dbconn.Timestamp has it
	usageGoing   = "usage_data_going"   // the report of that turn, from before it goes until it is known what became of it
	usageSent    = "usage_data_sent"    // the last one before that, or it once it arrived, byte for byte
	usageSentAt  = "usage_data_sent_at" // when that one had its turn
	usageArrived = "usage_data_arrived" // "yes" where the last turn's arrived
)

var _ weekly.Data = (*Store)(nil)

// UsageData is how it stands.
func (s *Store) UsageData() (weekly.State, error) {
	is, err := usageIn(s.conn())
	if err != nil {
		return weekly.State{}, fmt.Errorf("the usage data: %w", err)
	}
	return is, nil
}

// usageNames are all the settings of it, for a statement that asks for them.
var usageNames = []any{usageData, usageTurn, usageTried, usageGoing, usageSent, usageSentAt, usageArrived}

const ofUsage = " FROM settings WHERE name IN (?, ?, ?, ?, ?, ?, ?)"

func usageIn(from interface {
	Query(query string, args ...any) (*sql.Rows, error)
}) (is weekly.State, err error) {
	rows, err := from.Query("SELECT name, value"+ofUsage, usageNames...)
	if err != nil {
		return weekly.State{}, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	kept := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return weekly.State{}, err
		}
		kept[name] = value
	}
	if err := rows.Err(); err != nil {
		return weekly.State{}, err
	}
	is = weekly.State{On: kept[usageData] == "on", Sent: kept[usageSent], SentAt: dbconn.TimeValue(kept[usageSentAt]),
		Tried: dbconn.TimeValue(kept[usageTried])}
	switch {
	case kept[usageGoing] != "": // it left, or may have, and is the last that did
		is.Sent, is.SentAt, is.Last = kept[usageGoing], is.Tried, weekly.Unknown
	case is.Tried.IsZero():
	case kept[usageArrived] == "yes":
		is.Last = weekly.Arrived
	default:
		is.Last = weekly.NotGone
	}
	return is, nil
}

// SendUsageData turns it on or off. What is on already stays as it is, with what was sent. Turned on, it begins anew.
func (s *Store) SendUsageData(on bool) error {
	return s.write("turn the usage data", func(tx *sql.Tx) error {
		if on {
			is, err := usageIn(tx)
			if err != nil || is.On {
				return err
			}
		}
		if _, err := tx.Exec("DELETE"+ofUsage, usageNames...); err != nil || !on {
			return err
		}
		return keepSetting(tx, usageData, "on")
	})
}

// endUsageData turns it off in the copy at path: what is put back sends nothing until somebody turns it on again.
func endUsageData(path string) error {
	return inStaged(path, func(db *sql.DB) error {
		_, err := db.Exec("DELETE"+ofUsage, usageNames...)
		return err
	})
}

// TakeWeekly is weekly.Data's: of all programs on this data one has the turn.
func (s *Store) TakeWeekly(now time.Time) (turn string, err error) {
	err = s.write("take the turn of the usage data", func(tx *sql.Tx) error {
		turn = ""
		is, err := usageIn(tx)
		if err != nil || !is.Due(now) {
			return err
		}
		// One of which nobody knows whether it arrived is from here on the last that may have left.
		if is.Last == weekly.Unknown {
			if err := keepSent(tx, is); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("DELETE FROM settings WHERE name IN (?, ?)", usageGoing, usageArrived); err != nil {
			return err
		}
		turn = uuid.NewString()
		if err := keepSetting(tx, usageTurn, turn); err != nil {
			return err
		}
		return keepSetting(tx, usageTried, dbconn.Timestamp(now))
	})
	if err != nil {
		return "", err
	}
	return turn, nil
}

// keepSent keeps the report that is.Sent is, as the last one that left.
func keepSent(tx *sql.Tx, is weekly.State) error {
	if err := keepSetting(tx, usageSent, is.Sent); err != nil {
		return err
	}
	return keepSetting(tx, usageSentAt, dbconn.Timestamp(is.SentAt))
}

// stands says whether it is still on and turn is the last one, and how it stands then.
func stands(tx *sql.Tx, turn string) (is weekly.State, still bool, err error) {
	var has bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM settings WHERE name = ? AND value = ?)", usageTurn, turn).Scan(&has); err != nil || !has {
		return weekly.State{}, false, err
	}
	is, err = usageIn(tx)
	return is, err == nil && is.On, err
}

// InUse is weekly.Data's.
func (s *Store) InUse() (weekly.Report, error) {
	var r weekly.Report
	on := make([]bool, 8)
	of := []weekly.Feature{weekly.Waitlists, weekly.Freebies, weekly.Fields, weekly.Tags, weekly.Rules, weekly.Chats, weekly.Webhooks, weekly.Twenty}
	// A step that is on is one that no person has still to turn on. One for a tag says so in on_for_tag.
	const stepOn = "EXISTS (SELECT 1 FROM steps WHERE waits = 0 AND (is_on = 1 OR on_for_tag = 1) AND kind IN "
	err := s.conn().QueryRow("SELECT (SELECT COUNT(*) FROM forms), (SELECT COUNT(*) FROM submissions WHERE is_held = 0), "+
		"EXISTS (SELECT 1 FROM waitlists), "+
		"EXISTS (SELECT 1 FROM freebies WHERE link <> '' OR file <> ''), "+
		"EXISTS (SELECT 1 FROM forms WHERE chosen_fields = 1), "+
		"EXISTS (SELECT 1 FROM tags), "+
		"EXISTS (SELECT 1 FROM filter_rules), "+
		stepOn+"(?, ?)), "+
		stepOn+"(?)), "+
		"EXISTS (SELECT 1 FROM connections WHERE kind = ? AND lost_at = '')",
		StepSlack, StepDiscord, StepWebhook, StepTwenty).
		Scan(&r.Forms, &r.Messages, &on[0], &on[1], &on[2], &on[3], &on[4], &on[5], &on[6], &on[7])
	if err != nil {
		return weekly.Report{}, fmt.Errorf("count what is in use: %w", err)
	}
	for i, one := range of {
		if on[i] {
			r.Features = append(r.Features, one)
		}
	}
	return r, nil
}

// GoesWeekly is weekly.Data's.
func (s *Store) GoesWeekly(turn, body string) (goes bool, err error) {
	err = s.write("keep the usage data that goes", func(tx *sql.Tx) error {
		_, still, err := stands(tx, turn)
		goes = still
		if !still {
			return err
		}
		return keepSetting(tx, usageGoing, body)
	})
	return goes && err == nil, err
}

// KeepWeekly is weekly.Data's.
func (s *Store) KeepWeekly(turn string) error {
	return s.write("note that the usage data arrived", func(tx *sql.Tx) error {
		is, still, err := stands(tx, turn)
		if !still || is.Last != weekly.Unknown {
			return err
		}
		if err := keepSent(tx, is); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM settings WHERE name = ?", usageGoing); err != nil {
			return err
		}
		return keepSetting(tx, usageArrived, "yes")
	})
}

// FailWeekly is weekly.Data's.
func (s *Store) FailWeekly(turn string) error {
	return s.write("note that the usage data never left", func(tx *sql.Tx) error {
		_, still, err := stands(tx, turn)
		if !still {
			return err
		}
		_, err = tx.Exec("DELETE FROM settings WHERE name = ?", usageGoing)
		return err
	})
}
