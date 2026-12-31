package service

// A no holds for a whole mailbox, and what a mailbox is only sender.Mailbox says. So the database
// is given it as mailbox(), and compares and counts by it: no spelling has to be read out of a
// row for that, and no error of such a read can hold an address.

import (
	"database/sql/driver"

	"github.com/barancezayirli/formward/internal/sender"
	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("mailbox", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, ok := args[0].(string)
		if !ok {
			return args[0], nil
		}
		return sender.Mailbox(text), nil
	})
}

// saidNoInMailbox is SQL that picks the rows of the organization ?1 that said no, of the mailbox
// of the address ?2.
const saidNoInMailbox = " organization_id = ?1 AND said_no IS NOT NULL AND mailbox(email) = mailbox(?2)"
