package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/barancezayirli/formward/internal/sender"
)

// Telling is a text of whoever runs the service to the owners of all organizations, or of those
// on one plan.
type Telling struct {
	Subject, Text string
	Plan          string // the id of a plan; "" is all

	// Unreached, where set, gets how many of them the mail server refused for good.
	Unreached *int
}

// Tell notes whom a text is to be sent to, for the service that runs to send it, and says how many
// they are. already says that the same text was noted before: whoever has it doesn't get it again.
func (m *Main) Tell(t Telling) (people int, already bool, err error) {
	sum := sha256.Sum256([]byte(t.Subject + "\x00" + t.Text))
	id := announcementID(NewText, hex.EncodeToString(sum[:]))
	err = m.write(func(tx *sql.Tx) error {
		who, args := everyOwner, []any(nil)
		if t.Plan != "" {
			var is bool
			if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM plans WHERE id = ?)", t.Plan).Scan(&is); err != nil {
				return err
			}
			if !is {
				return fmt.Errorf("there is no plan %q", t.Plan)
			}
			who, args = who+" AND o.plan = ?", []any{t.Plan}
		}
		var err error
		if already, err = addAnnouncement(tx, id, NewText, t.Subject, t.Text); err != nil {
			return err
		}
		if err := addressTo(tx, id, who, args...); err != nil {
			return err
		}
		if t.Unreached != nil {
			err := tx.QueryRow("SELECT count(*) FROM announced_to WHERE announcement = ? AND sent = 0 AND tries >= ?", id, sender.SendTries).Scan(t.Unreached)
			if err != nil {
				return err
			}
		}
		return tx.QueryRow("SELECT count(*) FROM ("+who+")", args...).Scan(&people)
	})
	if err != nil {
		return 0, false, failed("tell the owners", err)
	}
	return people, already, nil
}
