package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/weekly"
)

// The usage data that an install sends once a week (internal/weekly), among the settings. A name that isn't there is off,
// or never was. An organization of the hosted service has none of it.
const (
	usageData   = "usage_data"         // "on", from the press that turned it on
	usageSent   = "usage_data_sent"    // the last report that was taken, byte for byte
	usageSentAt = "usage_data_sent_at" // when that was, as dbconn.Timestamp has it
	usageTried  = "usage_data_tried"   // when the last one went on its way
	usageFailed = "usage_data_failed"  // "yes" where that one was not taken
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
var usageNames = []any{usageData, usageSent, usageSentAt, usageTried, usageFailed}

const ofUsage = " FROM settings WHERE name IN (?, ?, ?, ?, ?)"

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
	return weekly.State{On: kept[usageData] == "on", Sent: kept[usageSent], SentAt: dbconn.TimeValue(kept[usageSentAt]),
		Tried: dbconn.TimeValue(kept[usageTried]), Failed: kept[usageFailed] == "yes"}, nil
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
func endUsageData(path string) (err error) {
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	_, err = db.Exec("DELETE"+ofUsage, usageNames...)
	return err
}

// TakeWeekly is weekly.Data's: of all programs on this data one has the turn.
func (s *Store) TakeWeekly(now time.Time) (mine bool, err error) {
	err = s.write("take the turn of the usage data", func(tx *sql.Tx) error {
		is, err := usageIn(tx)
		if err != nil || !is.Due(now) {
			return err
		}
		mine = true
		return keepSetting(tx, usageTried, dbconn.Timestamp(now))
	})
	return mine && err == nil, err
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

// KeepWeekly is weekly.Data's.
func (s *Store) KeepWeekly(body string, at time.Time) error {
	return s.whileOn("keep the usage data that was sent", map[string]string{usageSent: body, usageSentAt: dbconn.Timestamp(at), usageFailed: ""})
}

// FailWeekly is weekly.Data's.
func (s *Store) FailWeekly() error {
	return s.whileOn("note that the usage data was not taken", map[string]string{usageFailed: "yes"})
}

// whileOn keeps these settings in one write, which is left out where it was turned off meanwhile.
func (s *Store) whileOn(what string, keep map[string]string) error {
	return s.write(what, func(tx *sql.Tx) error {
		is, err := usageIn(tx)
		if err != nil || !is.On {
			return err
		}
		for name, value := range keep {
			if err := keepSetting(tx, name, value); err != nil {
				return err
			}
		}
		return nil
	})
}
