package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Putting an organization back from a copy of it (ORG-R19). Its database stays the file it
// is: one write takes every row out and puts those of the copy in, so that whoever has it
// open goes on, and reads the old or the new. No table, index or trigger of it is made or
// dropped, which would fail the next write of whoever has it open.

// restored are the tables that come from the copy, each after those it points to. What was
// counted stays counted: tally is not among them (TestEveryColumnOfACopyIsKnown).
var restored = []string{"forms", "submissions", "spam_signals", "filter_rules", "waitlists", "waitlist_entries", "broadcasts", "deliveries"}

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
// database of an organization does not have. It would be lost without a word.
func (r Restoring) Usable(path string) (err error) {
	ours, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return fmt.Errorf("%w: %w", sqlfile.ErrOwnDatabase, err)
	}
	defer func() {
		if closeErr := ours.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: %w", sqlfile.ErrOwnDatabase, closeErr))
		}
	}()
	ours.SetMaxOpenConns(1) // each has a memory of its own
	if err := migrateWork(ours); err != nil {
		return fmt.Errorf("making an empty database to compare with: %w: %w", sqlfile.ErrOwnDatabase, err)
	}
	if _, err := ours.Exec("ATTACH ? AS theirs", sqlfile.Address(path, "mode=rw")); err != nil {
		return fmt.Errorf("comparing its tables with ours: %w", err)
	}
	var more sql.NullString
	if err := ours.QueryRow(`
		WITH theirs AS (SELECT name FROM pragma_table_list
			WHERE schema = 'theirs' AND name NOT LIKE 'sqlite!_%' ESCAPE '!' AND name NOT LIKE 'submissions!_fts%' ESCAPE '!'
			AND name <> ?)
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
	Mark int32    // noted with the write, so that whether it was made can be asked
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

// Replace puts the forms, messages, waitlists, rules and settings of the database at path,
// which is ready for it, in the place of those here, in one write. The counts stay as they
// are. meanwhile is called with the turn to write taken and before anything is changed, with
// the forms and waitlists that are here and those that come.
func (r Restoring) Replace(path string, meanwhile func(here, comes []Named) (Replacement, error)) (Holds, error) {
	var holds Holds
	err := r.conn().Attached(sqlfile.Address(path, "mode=rw"), func(tx *sql.Tx) error {
		here, err := named(tx, "main")
		if err != nil {
			return err
		}
		comes, err := named(tx, "other")
		if err != nil {
			return err
		}
		r, err := meanwhile(here, comes)
		if err != nil {
			return err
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
		if _, err := stopTelling(tx, r.Stop...); err != nil {
			return err
		}
		if _, err := tx.Exec(fmt.Sprint("PRAGMA main.user_version = ", r.Mark)); err != nil {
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

func named(tx *sql.Tx, schema string) ([]Named, error) {
	out, err := collect(tx, func(sc dbconn.RowScanner) (n Named, err error) { return n, sc.Scan(&n.ID, &n.Waitlist) },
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
	list := "rowid, " + strings.TrimSpace(columns)
	_, err := tx.Exec("INSERT INTO main." + table + " (" + list + ") SELECT " + list + " FROM other." + table)
	return err
}
