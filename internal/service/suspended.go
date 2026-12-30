package service

import (
	"errors"
	"time"
)

// An organization that is suspended, and the log of what is done to the service by whoever runs it. The
// server and the command beside it are two programs, so all that follows from a deed, at Stripe and by
// email, is noted here with it and done by the server.

// By is who did something: a person, by the id of their account, or an agent of theirs, by its id. The zero
// one is the command on the server.
type By struct{ Person, Agent string }

// Suspension says since when an organization is suspended, and what its customer is told of why. The zero one
// is that of an organization that is open.
type Suspension struct {
	At  time.Time
	Why string
}

// What a line of the log is about.
const (
	DidSuspend = "suspend"
	DidRestore = "restore"
	// DidStopCharges and DidCharge are what a deed has the server do at Stripe: "waits" once where it can't be
	// done yet, and "done" once it is.
	DidStopCharges = "stop charges"
	DidCharge      = "charge again"
)

// ErrLogStays is that a line of the log was to be changed or taken away.
var ErrLogStays = errors.New("the log is only added to")

// How something ended.
const (
	EndDone     = "done"
	EndAlready  = "already so"
	EndNotThere = "not there"
	EndRefused  = "refused"
	EndWaits    = "waits"
)

// LogLine is one line of the log. It has ids and no name, address or message; the reason that a customer is
// told stands with the organization. About is "" where what was asked for is not here.
type LogLine struct {
	At              time.Time
	By              By
	Did, About, End string
}

// Suspend has an organization take in nothing, send nothing and be charged nothing, with the reason that its
// owners are told. changed is false where it was suspended already: then the reason of before stays, and
// nobody is told again. One that isn't here, or is being deleted, is ErrNotFound. The deed, its line in the
// log and the note of the email are one write.
func (m *Main) Suspend(organization, why string, by By) (changed bool, err error) { panic("todo") }

// Restore opens it again, in the same way.
func (m *Main) Restore(organization string, by By) (changed bool, err error) { panic("todo") }

// Suspended is how it stands, ErrNotFound for one that isn't here.
func (m *Main) Suspended(organization string) (Suspension, error) { panic("todo") }

// ServiceLog is every line of the log, the oldest first.
func (m *Main) ServiceLog() ([]LogLine, error) { panic("todo") }
