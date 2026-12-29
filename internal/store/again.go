package store

import (
	"database/sql"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What becomes of a message that is taken, and that a filled-in ready-made form which is sent
// twice is one message.

// Outcome is where a message went.
type Outcome string

const (
	InInbox    Outcome = "in the inbox"
	Waits      Outcome = "waits"
	Held       Outcome = "held"
	HeldHidden Outcome = "held, and can't be read"
	// Again is a filled-in form that came before: nothing was stored or counted.
	Again Outcome = "taken before"
)

// triedAgainWithin is how long after a message another try of the same filled-in form is
// known for one. It bounds what is looked through at every such post to the messages of that time.
const triedAgainWithin = 24 * time.Hour

// tookBefore says whether these words of this filled-in form are stored already, wherever
// they are now. It is asked within the write that would store them: of two tries at once, the
// second finds the first.
func tookBefore(tx *sql.Tx, sub Submission, raw string, now time.Time) (bool, error) {
	if sub.SentKey == "" {
		return false, nil
	}
	var before bool
	err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM submissions INDEXED BY idx_submissions_created_at "+
		"WHERE created_at >= ? AND form_id = ? AND sent_key = ? AND data = ?)",
		dbconn.Timestamp(now.Add(-triedAgainWithin)), sub.FormID, sub.SentKey, raw).Scan(&before)
	return before, err
}
