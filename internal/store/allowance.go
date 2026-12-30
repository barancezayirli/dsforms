package store

import (
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Allowance is what holds at one moment: how many messages a month, how many held ones of a
// month can be read, and for how many days a held one is kept. The zero Allowance has room
// for nothing and loses nothing: a message waits, and a held one can't be read and is kept
// as long as an install keeps it.
type Allowance struct {
	now                      time.Time // zero is the moment it is used
	messages, held, heldDays int
	dated                    bool // a held one gets a last day of its own, heldDays on
	unlimited                bool
	noFreebie                bool // set by WithoutFreebie
	// around is what Around set, nil for nothing. A pointer, so that two can be compared.
	around *func() (over func())
	asking *bool // Asking
}

// Asking has ReleaseWaiting only say in found whether somebody waits who has room: it lets
// nobody in, and nothing is written.
func (a Allowance) Asking(found *bool) Allowance {
	a.asking = found
	return a
}

// Freebie says whether what is let in by it gets what its form gives. An Allowance that could
// not be read says yes: nothing is let in by it.
func (a Allowance) Freebie() bool { return !a.noFreebie }

// Around has ReleaseWaiting call begins where there is somebody to let in, before that is
// written, and what begins gives once it is, or is not.
func (a Allowance) Around(begins func() (over func())) Allowance {
	a.around = &begins
	return a
}

// Unread says that what is allowed could not be read: this is the zero Allowance.
func (a Allowance) Unread() bool {
	a.noFreebie = false
	return a == Allowance{}
}

// NoLimit is the Allowance of an install: nothing waits, nothing is hidden, nothing is
// counted, and a held message has no last day of its own.
func NoLimit() Allowance { return Allowance{unlimited: true} }

// Allow is an Allowance with limits. now is the moment it holds at, whose month in UTC is
// the one that is counted. 0 is none, and so is less.
func Allow(now time.Time, messages, held, heldDays int) Allowance {
	return Allowance{now: now, messages: max(messages, 0), held: max(held, 0), heldDays: max(heldDays, 0), dated: true}
}

// heldUntil is the last moment of one that is held at heldAt, "" for one without.
func (a Allowance) heldUntil(heldAt time.Time) string {
	if !a.dated {
		return ""
	}
	return dbconn.Timestamp(heldAt.UTC().AddDate(0, 0, a.heldDays))
}

// admit takes a place of month for one, when there is one, and counts it. It is the only
// thing that decides by an Allowance whether there is room. q is the write that stores
// what is counted, so that nobody else takes the place between the two.
func (a Allowance) admit(q dbconn.ExecQuerier, month string, one Tally) (bool, error) {
	ok, err := a.room(q, month, one)
	if err != nil || !ok || a.unlimited {
		return ok, err
	}
	return true, count(q, month, one)
}

// room says whether month has a place for one, and takes none.
func (a Allowance) room(q dbconn.ExecQuerier, month string, one Tally) (bool, error) {
	if a.unlimited {
		return true, nil
	}
	used, err := tallyOf(q, month)
	if err != nil {
		return false, err
	}
	full := (one.Accepted > 0 && used.Accepted >= a.messages) || (one.Held > 0 && used.Held >= a.held)
	return !full, nil
}

// count adds to the tally of a month. Nothing takes from it.
func count(q dbconn.ExecQuerier, month string, more Tally) error {
	_, err := q.Exec(`INSERT INTO tally (month, accepted, held) VALUES (?, ?, ?)
		ON CONFLICT (month) DO UPDATE SET accepted = accepted + excluded.accepted, held = held + excluded.held`,
		month, more.Accepted, more.Held)
	if err != nil {
		return fmt.Errorf("count in %s: %w", month, err)
	}
	return nil
}
