package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Putting an organization back from a copy of it (ORG-R19). Its database stays the file it
// is: one write takes every row out and puts those of the copy in, so that whoever has it
// open goes on, and reads the old or the new. No table, index or trigger of it is made or
// dropped, which would fail the next write of whoever has it open.

// restored are the tables that come from the copy, each after those it points to. What was
// counted stays counted: tally is not among them (TestEveryColumnOfACopyIsKnown).
var restored = []string{"forms", "form_fields", "steps", "freebies", "freebie_files", "submissions", "tags", "gifts", "gift_keys", "runs", "runs_taken_off", "connections", "spam_signals", "filter_rules", "waitlists", "waitlist_entries", "waitlist_left", "broadcasts", "deliveries", "settings"}

// ErrNewer says that a copy has something that this version does not know.
var ErrNewer = errors.New("it is of a newer version")

// Restoring is the database of an organization as backup.RestoreOrganization takes it.
type Restoring struct {
	*Store
	// Put makes the one write, of a copy that is ready for it (see Replace).
	Put func(path string) error
}

// BringUpToDate gives the copy at path all that an organization's database has in this version.
func (r Restoring) BringUpToDate(path string) error {
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return err
	}
	return errors.Join(migrateWork(db), db.Close())
}

// Usable refuses a copy, brought up to date, that has a table or a column that an empty
// database of an organization does not have, which would be lost without a word, or a value
// that is not one of its column, which a page would break on for good.
func (r Restoring) Usable(path string) error {
	return againstEmpty(path, migrateWork, func(ours *sql.DB) error {
		var more sql.NullString
		if err := ours.QueryRow(`
			WITH theirs AS (SELECT name FROM pragma_table_list
				WHERE schema = 'theirs' AND name NOT LIKE 'sqlite!_%' ESCAPE '!' AND name <> ?)
			SELECT group_concat(what, ', ') FROM (
				SELECT theirs.name AS what FROM theirs WHERE NOT EXISTS
					(SELECT 1 FROM pragma_table_list o WHERE o.schema = 'main' AND lower(o.name) = lower(theirs.name))
				UNION ALL
				SELECT theirs.name || '.' || c.name FROM theirs, pragma_table_info(theirs.name, 'theirs') c
					WHERE EXISTS (SELECT 1 FROM pragma_table_list o WHERE o.schema = 'main' AND lower(o.name) = lower(theirs.name))
					AND lower(c.name) NOT IN (SELECT lower(name) FROM pragma_table_info(theirs.name, 'main')))`, labelTable).Scan(&more); err != nil {
			return fmt.Errorf("comparing its tables with ours: %w", err)
		}
		if more.Valid {
			return fmt.Errorf("%w: it has %s", ErrNewer, more.String)
		}
		if err := soundValues(ours); err != nil {
			return err
		}
		return soundWork(ours)
	})
}

// states are the numbers that a column that says where something stands can have. The words
// of one are the schema's own, which refuses any other.
var states = map[string][]int{
	"forms.chosen_fields":           {0, 1},
	"form_fields.required":          {0, 1},
	"forms.steps_made":              {0, 1},
	"forms.had_messages":            {0, 1},
	"steps.is_on":                   {0, 1},
	"steps.on_for_tag":              {0, 1},
	"steps.waits":                   {0, 1},
	"runs.for_tag":                  {0, 1},
	"tags.by_agent":                 {0, 1},
	"gifts.on_page":                 {0, 1},
	"submissions.read":              {0, 1},
	"submissions.is_held":           {stateInbox, stateHeld, stateWaits},
	"submissions.notified":          {0, 1},
	"submissions.unread_text":       {0, 1},
	"submissions.chat_notice":       {0, chatOwed, chatTold},
	"waitlist_entries.confirm_owed": {0, 1},
}

// soundValues refuses a database, attached to ours as theirs, with a value that is not one of
// the type that this version declares for its column, or a number of a state that there is
// none of. SQLite keeps such a value without a word.
func soundValues(ours *sql.DB) error {
	for _, table := range restored {
		columns, err := dbconn.All(ours, func(sc dbconn.RowScanner) (c [2]string, err error) { return c, sc.Scan(&c[0], &c[1]) },
			"SELECT name, upper(type) FROM pragma_table_info(?, 'main')", table)
		if err != nil {
			return fmt.Errorf("the columns of %s: %w: %w", table, sqlfile.ErrOwnDatabase, err)
		}
		var dates []string
		for _, c := range columns {
			name, of := `"`+c[0]+`"`, "integer"
			switch c[1] {
			case "DATETIME":
				dates = append(dates, name)
				continue
			case "TEXT":
				of = "text"
			case "BLOB":
				of = "blob"
			}
			wrong, args := "typeof("+name+") NOT IN ('"+of+"', 'null')", []any(nil)
			if values, ok := states[table+"."+c[0]]; ok {
				wrong += " OR " + name + " NOT" + dbconn.InList
				args = []any{dbconn.List(values)}
			}
			var found int
			if err := ours.QueryRow("SELECT EXISTS (SELECT 1 FROM theirs."+table+" WHERE "+wrong+")", args...).Scan(&found); err != nil {
				return fmt.Errorf("the values of %s.%s: %w", table, c[0], err)
			}
			if found != 0 {
				return fmt.Errorf("%w: in %s.%s", sqlfile.ErrWrongValue, table, c[0])
			}
		}
		if err := soundDates(ours, table, dates); err != nil {
			return err
		}
	}
	return nil
}

// soundDates refuses a value of a date column that is neither empty nor a date as the driver
// reads one, which is what every page then does.
func soundDates(ours *sql.DB, table string, columns []string) (err error) {
	if len(columns) == 0 {
		return nil
	}
	rows, err := ours.Query("SELECT " + strings.Join(columns, ", ") + " FROM theirs." + table)
	if err != nil {
		return fmt.Errorf("the dates of %s: %w", table, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	values := make([]any, len(columns))
	into := make([]any, len(columns))
	for i := range values {
		into[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(into...); err != nil {
			return fmt.Errorf("the dates of %s: %w", table, err)
		}
		for i, v := range values {
			if _, date := v.(time.Time); !date && v != nil && v != "" {
				return fmt.Errorf("%w: in %s.%s", sqlfile.ErrWrongValue, table, strings.Trim(columns[i], `"`))
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("the dates of %s: %w", table, err)
	}
	return nil
}

// CopyFrom has the copy at path owe nothing, and then puts it in.
func (r Restoring) CopyFrom(path string) error {
	if err := owesNothing(path); err != nil {
		return fmt.Errorf("%w: ending what waits to be sent in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	return r.Put(path)
}

// owesNothing notes, in the database at path, which is not the one in service, that nothing
// that was still to be sent is sent: a copy does not know what went out since. What waits or
// is held keeps that it was not told of, and is told of when somebody lets it in, as ever.
func owesNothing(path string) (err error) {
	if err := endWaitingEmails(path); err != nil {
		return err
	}
	if err := endWaitingRuns(path); err != nil {
		return err
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	for _, one := range []struct {
		query string
		args  []any
	}{
		{"UPDATE submissions SET send_tries = 0, sending_until = '', chat_tries = 0, chat_until = '', " +
			"notified = CASE WHEN is_held = ? THEN 1 ELSE notified END, " +
			"chat_notice = CASE WHEN chat_notice <> ? THEN chat_notice WHEN is_held = ? THEN ? ELSE 0 END",
			[]any{stateInbox, chatOwed, stateInbox, chatTold}},
		{"UPDATE waitlist_entries SET confirm_owed = 0, send_tries = 0, sending_until = ''", nil},
		// What came in before is news to nobody.
		{"UPDATE forms SET came_in = ''", nil},
		{"UPDATE waitlists SET came_in = ''", nil},
	} {
		if _, err := db.Exec(one.query, one.args...); err != nil {
			return fmt.Errorf("owe nothing: %w", err)
		}
	}
	return nil
}

// Named is a form or a waitlist by its id.
type Named struct {
	ID       string
	Waitlist bool
}

// Replacement is what else the write of Replace does.
type Replacement struct {
	Stop []string // addresses that no form sends to from then on
	// Known are the addresses that are somebody's: where it is not nil, no form sends to
	// any other one from then on.
	Known  []string
	Off    *int    // where not nil, is given how many forms send no email now for the two
	Mark   int32   // noted with the write, so that whether it was made can be asked
	Months []Month // counts of months that the database has not, as where it is new
}

// Month is what was counted in one month.
type Month struct {
	Month string
	Tally
}

// Holds is what there is after a Replace. Messages is those that are in or held.
type Holds struct{ Forms, Messages int }

// Mark is what the last Replace noted, and 0 before the first.
func (r Restoring) Mark() (mark int32, err error) {
	if err := r.conn().QueryRow("PRAGMA user_version").Scan(&mark); err != nil {
		return 0, fmt.Errorf("the mark of the last restore: %w", err)
	}
	return mark, nil
}

// Named are the forms and waitlists that are there.
func (r Restoring) Named() (all []Named, err error) {
	return named(r.conn(), "main")
}

// Replace puts the forms, messages, waitlists, rules and settings of the database at path,
// which is ready for it, in the place of those here, in one write. The counts stay as they
// are, but for those of Replacement.Months.
//
// before is called with the turn to write taken and before anything is changed. meanwhile is
// called once every row is in, and before the write ends, with the forms and waitlists that
// were here and those that came: what it takes and holds, it holds for that end alone.
func (r Restoring) Replace(path string, before func() error, meanwhile func(here, comes []Named) (Replacement, error)) (Holds, error) {
	var holds Holds
	err := r.conn().Attached(sqlfile.Address(path, "mode=rw"), func(tx *sql.Tx) error {
		if err := before(); err != nil {
			return err
		}
		here, err := named(tx, "main")
		if err != nil {
			return err
		}
		comes, err := named(tx, "other")
		if err != nil {
			return err
		}
		if err := carryLeaving(tx); err != nil {
			return fmt.Errorf("carry over who left: %w", err)
		}
		for i := len(restored) - 1; i >= 0; i-- {
			if _, err := tx.Exec("DELETE FROM main." + restored[i]); err != nil {
				return fmt.Errorf("take out %s: %w", restored[i], err)
			}
		}
		for _, table := range restored {
			if err := putIn(tx, table); err != nil {
				return fmt.Errorf("put in %s: %w", table, err)
			}
		}
		also, err := meanwhile(here, comes)
		if err != nil {
			return err
		}
		if err := alsoDo(tx, also); err != nil {
			return err
		}
		return tx.QueryRow("SELECT (SELECT COUNT(*) FROM main.forms), (SELECT COUNT(*) FROM main.submissions WHERE "+arrived+")").
			Scan(&holds.Forms, &holds.Messages)
	})
	if err != nil {
		return Holds{}, fmt.Errorf("replace: %w", err)
	}
	return holds, nil
}

// Also is a write of its own of what Replacement says, where nobody reads the database yet:
// one made for a lost one, before it is given its place.
func (r Restoring) Also(also Replacement) error {
	return dbconn.Write(r.conn(), "replace", func(tx *sql.Tx) error {
		if err := alsoDo(tx, also); err != nil {
			return fmt.Errorf("replace: %w", err)
		}
		return nil
	})
}

func alsoDo(tx *sql.Tx, also Replacement) error {
	stopped, err := stopSending(tx, func(address string) bool {
		f := Form{EmailTo: address}
		return writesTo(f, also.Stop) || also.Known != nil && mailbox(address) != "" && !writesTo(f, also.Known)
	})
	if err != nil {
		return err
	}
	if also.Off != nil {
		*also.Off = len(stopped)
	}
	for _, m := range also.Months {
		if _, err := tx.Exec("INSERT INTO main.tally (month, accepted, held) VALUES (?, ?, ?)", m.Month, m.Accepted, m.Held); err != nil {
			return fmt.Errorf("put in the counts of %s: %w", m.Month, err)
		}
	}
	_, err = tx.Exec(fmt.Sprint("PRAGMA main.user_version = ", also.Mark))
	return err
}

func named(q dbconn.Querier, schema string) ([]Named, error) {
	out, err := dbconn.All(q, func(sc dbconn.RowScanner) (n Named, err error) { return n, sc.Scan(&n.ID, &n.Waitlist) },
		"SELECT id, 0 FROM "+schema+".forms UNION ALL SELECT id, 1 FROM "+schema+".waitlists ORDER BY 1")
	if err != nil {
		return nil, fmt.Errorf("list the forms and waitlists: %w", err)
	}
	return out, nil
}

// putIn copies every row of a table from the other database, with the numbers of the rows:
// the positions of a waitlist go by them.
func putIn(tx *sql.Tx, table string) error {
	// The names are those of this version's columns, which the copy has all of.
	var columns string
	if err := tx.QueryRow(`SELECT group_concat('"' || name || '"', ', ') FROM pragma_table_info(?, 'main') WHERE NOT (pk = 1 AND upper(type) = 'INTEGER')`,
		table).Scan(&columns); err != nil {
		return err
	}
	list := "rowid, " + columns
	_, err := tx.Exec("INSERT INTO main." + table + " (" + list + ") SELECT " + list + " FROM other." + table)
	return err
}
