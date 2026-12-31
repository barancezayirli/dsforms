package service

// A no holds for a whole mailbox, and what a mailbox is only the sender package says. So the
// database is given it as two functions, and compares and counts by them: no spelling has to be
// read out of a row for that, and no error of such a read can hold an address.
//
//	heldbox()  sender.CountedBox: by it a no and its count hold. It takes all domains beyond ASCII
//	           for one, as their many spellings can't be told from another domain here.
//	mailbox()  sender.Mailbox: by it a yes ends a no. Never by the other, or somebody could take
//	           back the no of another person.

import (
	"database/sql/driver"

	"github.com/barancezayirli/formward/internal/sender"
	"modernc.org/sqlite"
)

func init() {
	for name, box := range map[string]func(string) string{"heldbox": sender.CountedBox, "mailbox": sender.Mailbox} {
		sqlite.MustRegisterDeterministicScalarFunction(name, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			text, ok := args[0].(string)
			if !ok {
				return args[0], nil
			}
			return box(text), nil
		})
	}
}

// SQL that picks the rows of the organization ?1 that said no: those that hold the address ?2, and
// those that a yes of it ends.
const (
	noesThatHold = " organization_id = ?1 AND said_no IS NOT NULL AND heldbox(email) = heldbox(?2)"
	noesThatEnd  = " organization_id = ?1 AND said_no IS NOT NULL AND mailbox(email) = mailbox(?2)"
)
