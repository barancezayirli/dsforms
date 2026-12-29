package handler

import (
	"errors"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// OwedStore is what sending an owed confirmation reads and notes.
type OwedStore interface {
	OwedEntries(after int) (ids []string, last int, err error)
	ClaimEntry(id string, now time.Time, tried int) (store.WaitlistEntry, bool, error)
	GetWaitlist(id string) (store.Waitlist, error)
	LeaveKey(waitlistID, email string) (string, error)
	EntrySent(id string) error
	UnclaimEntry(id string) error
	EntryFailed(id string) (int, error)
}

// Confirmations sends what sign-ups are owed. Site is where the link to leave leads.
type Confirmations struct {
	Store OwedStore
	Mail  ConfirmationMailer // nil where there is no mail server
	Work  *underway.Work
	Site  string
}

// Send sends the confirmation that one sign-up is owed, unless somebody else has it. tried is
// how often it may have failed before.
func (c Confirmations) Send(id string, now time.Time, tried int, count *Count) error {
	entry, mine, err := c.Store.ClaimEntry(id, now, tried)
	if err != nil || !mine {
		return err
	}
	list, err := c.Store.GetWaitlist(entry.WaitlistID)
	if err != nil {
		return errors.Join(err, c.Store.UnclaimEntry(entry.ID))
	}
	if c.Mail == nil || list.ConfirmSubject == "" {
		return c.Store.EntrySent(entry.ID)
	}
	done := c.Work.Begin("email")
	defer done()
	key, err := c.Store.LeaveKey(list.ID, entry.Email)
	if errors.Is(err, store.ErrNotFound) {
		return c.Store.EntrySent(entry.ID) // they left
	}
	if err != nil {
		// Without its link it is not sent: it goes later.
		return errors.Join(err, c.Store.UnclaimEntry(entry.ID))
	}
	err = safe.Error(func() error {
		return Confirm(c.Mail, list, entry.Email, sender.NameTyped(entry.Data), entry.Position,
			letter.LeaveAt(c.Site, list.ID, key))
	})
	var broke *safe.Panic
	if errors.As(err, &broke) {
		log.Printf("panic in the confirmation of sign-up %s: %s\n%s", entry.ID, broke.Words(true), broke.Stack)
	}
	return Answered(c.Work, "email", count, err,
		func() error {
			return HeldBack(err, Waiting{Entry: true, ID: entry.ID, Tried: tried, Came: entry.CreatedAt}, func() error { return c.Store.UnclaimEntry(entry.ID) })
		},
		func() error { return c.Store.EntrySent(entry.ID) },
		func() (int, error) { return c.Store.EntryFailed(entry.ID) })
}

// All sends all that are owed, a piece at a time, until stopped says so. It is how an install
// sends them: it has one data file.
func (c Confirmations) All(stopped func() bool) {
	for after := 0; ; {
		ids, last, err := c.Store.OwedEntries(after)
		if err != nil {
			log.Printf("confirmations that are owed: %v", err)
			return
		}
		if len(ids) == 0 {
			return
		}
		for _, id := range ids {
			if stopped() {
				return
			}
			if err := c.Send(id, time.Now(), store.SendTries, nil); err != nil {
				log.Printf("the confirmation of sign-up %s: %s", id, c.Work.Cleaned(err))
			}
		}
		after = last
	}
}
