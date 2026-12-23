package service

import "time"

// LastRound is when the last nightly round that reached every organization was done, and the
// zero time before the first.
func (m *Main) LastRound() (time.Time, error) { panic("todo") }

// RoundDone notes that a round was done at a moment. One that comes late never makes it earlier.
func (m *Main) RoundDone(at time.Time) error { panic("todo") }

// Look is a note that what an organization may do was changed. It is made in the write that
// changes it.
type Look struct {
	Organization string
	Change       int64 // another one after each change
}

// ToLookAt is the organizations that were noted and not looked at since, the longest noted first.
func (m *Main) ToLookAt() ([]Look, error) { panic("todo") }

// LookedAt takes a note away. One of a later change stays.
func (m *Main) LookedAt(Look) error { panic("todo") }

// DueMail is a note that an organization has an email to a waitlist to send.
type DueMail struct {
	Organization string
	Due          time.Time
	Note         int64 // another one each time it is noted
}

// MailDue notes that an organization has an email to a waitlist to send at a moment. When it
// has one that is due earlier, that moment stays.
func (m *Main) MailDue(organization string, at time.Time) error { panic("todo") }

// MailToSend is the notes whose moment has come, the longest due first.
func (m *Main) MailToSend() ([]DueMail, error) { panic("todo") }

// MailSent takes a note away. When it was noted again since, it stays.
func (m *Main) MailSent(DueMail) error { panic("todo") }
