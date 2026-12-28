package service

// What a database from before has in a shape that no ALTER gives it: the table is made anew with
// the rows it had. migrate (schema.go) calls each of these.

import (
	"database/sql"
	"strconv"
)

// keyChanges makes anew a table of changes that has one row for an organization, with the rows it
// had: there is one for each subscription now. It does nothing to one that is so already.
func keyChanges(tx *sql.Tx) error {
	var keys int
	if err := tx.QueryRow("SELECT COUNT(*) FROM pragma_table_info('changes') WHERE pk > 0").Scan(&keys); err != nil {
		return err
	}
	if keys != 1 {
		return nil
	}
	const columns = "organization_id, key, kind, plan, prices, before, after, turn, page, until, copied_at, held, later, next_from, subscription"
	for _, statement := range []string{
		"ALTER TABLE changes RENAME TO changes_before",
		tables,
		"INSERT INTO changes (" + columns + ") SELECT " + columns + " FROM changes_before",
		"DROP TABLE changes_before",
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

// givenEmails is how many emails a month a plan from before gets, that had emails of either
// kind.
const givenEmails = 1000

// numberEmails puts one number of emails a month in the place of the two switches that plans
// and exceptions of phase 2 have. An exception that named a switch gets the number by what was
// left to the organization with it, and one that named none keeps the plan's. It does nothing
// to a database that has no switches.
func numberEmails(tx *sql.Tx) error {
	var switches bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('plans') WHERE name = 'notices')").Scan(&switches); err != nil {
		return err
	}
	if !switches {
		return nil
	}
	given := strconv.Itoa(givenEmails)
	for _, statement := range []string{
		"ALTER TABLE plans ADD COLUMN emails INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE exceptions ADD COLUMN emails INTEGER",
		"UPDATE plans SET emails = " + given + " WHERE notices OR waitlist_mail",
		"UPDATE exceptions SET emails = (SELECT CASE WHEN COALESCE(exceptions.notices, p.notices) " +
			"OR COALESCE(exceptions.waitlist_mail, p.waitlist_mail) THEN " + given + " ELSE 0 END " +
			"FROM organizations o JOIN plans p ON p.id = o.plan WHERE o.id = exceptions.organization_id) " +
			"WHERE notices IS NOT NULL OR waitlist_mail IS NOT NULL",
		// It names the switches. makeRules makes it anew.
		"DROP TRIGGER IF EXISTS plans_to_look_at",
		"ALTER TABLE plans DROP COLUMN notices",
		"ALTER TABLE plans DROP COLUMN waitlist_mail",
		"ALTER TABLE exceptions DROP COLUMN notices",
		"ALTER TABLE exceptions DROP COLUMN waitlist_mail",
		// Which emails there are to tell of is checked by the table, so it is made anew with
		// the rows it had.
		"ALTER TABLE limit_emails RENAME TO limit_emails_before",
		tables,
		"INSERT INTO limit_emails SELECT * FROM limit_emails_before",
		"DROP TABLE limit_emails_before",
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}
