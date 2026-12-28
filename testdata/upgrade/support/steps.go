package support

import "strings"

// Statements that change what happens after a submit in a data file, as no program of ours does.
// The columns that said so before phase 4 are read by nobody but the update: a test that sets
// those has set nothing (ACT-R4).

const (
	// NoEmail takes the email off every form, and NoChat the chat or webhook.
	NoEmail = "DELETE FROM steps WHERE kind = 'email'"
	NoChat  = "DELETE FROM steps WHERE kind IN ('slack', 'discord', 'webhook')"
)

// EmailTo has each form that where finds send its one email to address, and ChatTo tell url of
// each message, as a step of that kind. where is a condition on forms, and "" is every form.
func EmailTo(where, address string) string { return only(NoEmail, where, "1", "email", address) }

func ChatTo(where, kind, url string) string { return only(NoChat, where, "2", kind, url) }

func only(none, where, place, kind, target string) string {
	if where == "" {
		where = "1"
	}
	return none + " AND form_id IN (SELECT id FROM forms WHERE " + where + "); " +
		"INSERT INTO steps (id, form_id, place, kind, is_on, target) SELECT 'zz-" + kind + "-' || id, id, " + place + ", '" + kind + "', 1, '" +
		strings.ReplaceAll(target, "'", "''") + "' FROM forms WHERE " + where
}
