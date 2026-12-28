package store

import "time"

// Who leaves a waitlist by the link in their emails, and who comes back (ACT-R20, ACT-R21).

// JoinedBy is who puts an address on a waitlist.
type JoinedBy int

const (
	// ThePerson typed the address on the website, or somebody did in their place.
	ThePerson JoinedBy = iota
	// AStep is a step of a form, which never brings back who left.
	AStep
)

// LeaveKey is the key of the link by which this person of a waitlist leaves it. The first call
// makes it, right before the first email to them. ErrNotFound says that they get no email: they
// left, or are not on the list.
func (s *Store) LeaveKey(waitlistID, email string) (string, error) { panic("todo") }

// Leave takes whoever has this link off the emails of a waitlist, and with them every other
// spelling of their address in capitals. Doing it again changes nothing and is no error.
// ErrNotFound says that nobody on this waitlist has the link.
func (s *Store) Leave(waitlistID, key string, now time.Time) error { panic("todo") }

// JoinAgain puts whoever has this link back in their old place. ErrNotFound as with Leave.
func (s *Store) JoinAgain(waitlistID, key string) error { panic("todo") }

// Left says whether the person of an address left this waitlist and has not come back, also
// where the owner removed them since.
func (s *Store) Left(waitlistID, email string) (bool, error) { panic("todo") }
