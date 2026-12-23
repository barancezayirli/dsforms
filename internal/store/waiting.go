package store

import (
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// What comes over the limit of a month waits: it is kept for a month, and until it is let
// in nothing tells more of it than how many there are. This file decides that. It asks no
// plan: it is given an Allowance.

// Allowance is what holds at one moment: how many messages a month, how many held ones of a
// month can be read, and for how many days a held one is kept. The zero Allowance has room
// for nothing and loses nothing: a message waits, and a held one can't be read and is kept
// as long as an install keeps it.
type Allowance struct{}

// NoLimit is the Allowance of an install: nothing waits, nothing is hidden, nothing is
// counted, and a held message has no last day of its own.
func NoLimit() Allowance { panic("todo") }

// Allow is an Allowance with limits. now is the moment it holds at, whose month in UTC is
// the one that is counted. 0 is none, and so is less.
func Allow(now time.Time, messages, held, heldDays int) Allowance { panic("todo") }

// Outcome is where a message went.
type Outcome string

const (
	InInbox    Outcome = "in the inbox"
	Waits      Outcome = "waits"
	Held       Outcome = "held"
	HeldHidden Outcome = "held, and can't be read"
)

// Tally is how many messages and sign-ups of a month were let in, and how many held ones
// came within the allowance for them.
type Tally struct{ Accepted, Held int }

// Tally is that of a month, "2027-01". One without any has the zero Tally.
func (s *Store) Tally(month string) (Tally, error) { panic("todo") }

// TakeSubmission stores a message that passed the filter, in the inbox or among those that
// wait, and counts it in the same write.
func (s *Store) TakeSubmission(sub Submission, a Allowance) (Outcome, error) { panic("todo") }

// TakeHeldSubmission stores a message that the filter holds, as CreateHeldSubmission does,
// and until when it is kept. Above the allowance it is hidden, whatever is deleted later.
func (s *Store) TakeHeldSubmission(sub Submission, score, threshold int, signals []SpamSignal, a Allowance) (Outcome, error) {
	panic("todo")
}

// Joined is what became of a sign-up.
type Joined struct {
	Position int
	Already  bool // the address was on the list, or waits for it
	Waits    bool
}

// TakeEntry puts a sign-up on a waitlist as CreateEntry does. It counts like a message, and
// over the limit it has its position and waits.
func (s *Store) TakeEntry(e WaitlistEntry, a Allowance) (Joined, error) { panic("todo") }

// HoldByHand is MarkSpam with the days it is kept. One that somebody could read stays
// readable, takes nothing of the allowance, and stays counted.
func (s *Store) HoldByHand(id, actor string, a Allowance) (Submission, error) { panic("todo") }

// Released is what became of held messages that are no spam.
type Released struct {
	In      []Submission // in the inbox, the oldest first; one with Notified has nothing left to send
	Waiting int
}

// ReleaseHeld gives these held messages back in one write, the oldest first. One that was
// never counted counts now, or waits from now on when the month is full. An id that is not
// held is passed over.
func (s *Store) ReleaseHeld(ids []string, a Allowance) (Released, error) { panic("todo") }

// WaitingDay is how many wait for one form or waitlist that came on one day and are kept
// until one day. Both are the start of a day in UTC.
type WaitingDay struct {
	FormID, WaitlistID string // one of the two
	Came, Until        time.Time
	Count              int
}

// Waiting is how many wait, those that go first at the front. A waitlist belongs to no
// form, so its sign-ups are in it for AllForms alone.
func (s *Store) Waiting(forms access.FormScope) ([]WaitingDay, error) { panic("todo") }

// LetIn is what was let in, the oldest first, and with it all that still has to be sent.
type LetIn struct {
	Messages []Submission
	Entries  []WaitlistEntry
}

// ReleaseWaiting lets in what waits, the oldest first, messages and sign-ups together. Each
// counts in the month in which it began to wait: so a new month alone frees none, and more
// room frees as many as there is more. Each is answered once.
func (s *Store) ReleaseWaiting(a Allowance) (LetIn, error) { panic("todo") }

// DropWaiting deletes what has waited for more than a month, and says how many went.
func (s *Store) DropWaiting(now time.Time) (int, error) { panic("todo") }

// DropHeld deletes the held messages whose own last day is over, and says how many went.
// One without is PurgeHeldOlderThan's, and only such a one is.
func (s *Store) DropHeld(now time.Time) (int, error) { panic("todo") }
