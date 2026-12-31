package service

// What brings the main database up to what schema.go says, at a start.

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// migrate brings the main database up to date, in the one write it is given. A later column
// goes into tables and into dbconn.Alter after them; a rule is changed where it stands.
func migrate(tx *sql.Tx) error {
	if err := access.MigrateShared(tx); err != nil {
		return err
	}
	// The same tables once more, under other names, for the agents that run the service (agents.go).
	if err := access.MigrateShared(dbconn.Renamed(tx, agentNames)); err != nil {
		return fmt.Errorf("make the tables of the agents that run the service: %w", err)
	}
	if _, err := tx.Exec(tables); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	var asked bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('changes') WHERE name = 'asked_at')").Scan(&asked); err != nil {
		return err
	}
	if err := dbconn.Alter(tx, []string{
		"ALTER TABLE addresses ADD COLUMN added_at DATETIME NOT NULL DEFAULT '1970-01-01 00:00:00'",
		"ALTER TABLE members ADD COLUMN used INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE organizations ADD COLUMN to_make INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE organizations ADD COLUMN leaving_at DATETIME",
		"ALTER TABLE plans ADD COLUMN product TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE plans ADD COLUMN price TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE plans ADD COLUMN cents INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN currency TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE plans ADD COLUMN place INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN on_sale INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE extras ADD COLUMN product TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE extras ADD COLUMN price TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE extras ADD COLUMN cents INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE extras ADD COLUMN currency TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE extras ADD COLUMN place INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE extras ADD COLUMN on_sale INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE exports ADD COLUMN mail INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE missing_payments ADD COLUMN refused_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE missing_payments ADD COLUMN refused_of TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE changes ADD COLUMN later TEXT NOT NULL DEFAULT 'null'",
		"ALTER TABLE changes ADD COLUMN next_from INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN subscription TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE changes ADD COLUMN chosen_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN tried INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN due INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN asked_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE second_subscriptions ADD COLUMN tried INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE second_subscriptions ADD COLUMN due INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN twenty INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN freebie INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN own_name INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE exceptions ADD COLUMN twenty INTEGER",
		"ALTER TABLE exceptions ADD COLUMN freebie INTEGER",
		"ALTER TABLE exceptions ADD COLUMN own_name INTEGER",
		"ALTER TABLE notice_addresses ADD COLUMN said_no DATETIME",
		"ALTER TABLE notice_addresses ADD COLUMN end_key TEXT",
		"ALTER TABLE notice_addresses ADD COLUMN asked_since_no INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE notice_addresses ADD COLUMN asked_at DATETIME",
		"ALTER TABLE organizations ADD COLUMN suspended_at DATETIME",
		"ALTER TABLE organizations ADD COLUMN suspended_why TEXT NOT NULL DEFAULT ''",
	}, nil); err != nil {
		return err
	}
	// A row from before the column was chosen when it was first kept.
	if !asked {
		if _, err := tx.Exec("UPDATE changes SET asked_at = chosen_at"); err != nil {
			return fmt.Errorf("note when what is changing was chosen: %w", err)
		}
	}
	if err := keyChanges(tx); err != nil {
		return fmt.Errorf("give each subscription its own change: %w", err)
	}
	if err := keyTerms(tx); err != nil {
		return fmt.Errorf("give each accepted version its own row: %w", err)
	}
	if err := numberEmails(tx); err != nil {
		return fmt.Errorf("give the plans their number of emails: %w", err)
	}
	if err := makeRules(tx); err != nil {
		return fmt.Errorf("make the rules: %w", err)
	}
	return nil
}

// makeRules gives the database the triggers of this version, and no other, and the indexes
// that keep a rule. What is there as this version makes it is left: every change of the
// schema makes every connection read the whole of it anew.
func makeRules(tx *sql.Tx) error {
	old, err := makeAsWritten(tx, "trigger", triggers)
	if err != nil {
		return err
	}
	for _, name := range old {
		if _, err := tx.Exec("DROP TRIGGER " + quoted(name)); err != nil {
			return err
		}
	}
	// An index that is none of these belongs to a table, and stays.
	_, err = makeAsWritten(tx, "index", indexes)
	return err
}

// makeAsWritten makes each of wanted, a trigger or an index (kind), that the database
// doesn't have with this text, and names those it has of the kind that none of wanted is.
func makeAsWritten(tx *sql.Tx, kind string, wanted []string) (others []string, err error) {
	has, err := definitionsOf(tx, kind)
	if err != nil {
		return nil, err
	}
	for _, makes := range wanted {
		words := strings.Fields(makes)
		name := words[slices.Index(words, strings.ToUpper(kind))+1]
		old, there := has[name]
		delete(has, name)
		if old.text == makes {
			continue
		}
		if there {
			if _, err := tx.Exec("DROP " + kind + " " + quoted(old.name)); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(makes); err != nil {
			return nil, err
		}
	}
	for _, one := range has {
		others = append(others, one.name)
	}
	return others, nil
}

// quoted is a name in quotes as SQL writes one: it is what the database says it is.
func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// definition is one thing of a schema: its name as it is stored, and the text it was made by.
type definition struct{ name, text string }

// definitionsOf is everything of a kind that was made by a text, by its name in small
// letters: SQLite takes a name in capitals for the same one. Its lower() folds what it
// does there, A to Z. Those of this version are written in small letters.
func definitionsOf(tx *sql.Tx, kind string) (map[string]definition, error) {
	rows, err := tx.Query("SELECT lower(name), name, sql FROM sqlite_master WHERE type = ? AND sql IS NOT NULL", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := map[string]definition{}
	for rows.Next() {
		var key string
		var one definition
		if err := rows.Scan(&key, &one.name, &one.text); err != nil {
			return nil, err
		}
		all[key] = one
	}
	return all, rows.Err()
}
