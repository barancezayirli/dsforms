package store

import (
	"errors"
	"io"
	"time"
)

// What a form gives to whoever fills it in, and who got it (T41 of phase 4).

// Freebie is what a form gives: a file, or a link where Link is not "".
type Freebie struct {
	ID            string // stays when it is replaced; one that is given after a removed one has another
	FormID        string
	Link          string
	Name          string // of the file as it is downloaded, or what the page calls the link
	Size          int64  // of the file
	Subject, Text string // of its email
	Since         time.Time
}

// Gift is who got a freebie, one for each message that was let in.
type Gift struct {
	SubmissionID string
	FormID       string
	FreebieID    string // of the one that was given, which may be removed since
	Name, Email  string // of the visitor, "" where the message has none
	Key          string // 128 bits by chance, which open the page with it
	OnPage       bool   // the visitor was led to that page
	Until        time.Time
}

// GiftFor is how long a key works.
const GiftFor = 30 * 24 * time.Hour

// Of a file that is not kept.
var (
	ErrNoFile       = errors.New("no file was sent")
	ErrFileEmpty    = errors.New("the file is empty")
	ErrFileTooLarge = errors.New("the file is too large")
)

// Freebie is what a form gives. Returns ErrNotFound if it gives nothing, or there is no such form.
func (s *Store) Freebie(form string) (Freebie, error) { panic("todo") }

// SaveFreebie has the form FormID give what f says, in one write: a link, or the file that is read
// to its end first. While it is read nobody waits. A nil file keeps the one there is, and is
// ErrNoFile where there is none. ID and Size are not taken from f. After an error everything is as
// it was. Returns ErrNotFound if there is no such form.
func (s *Store) SaveFreebie(f Freebie, file io.Reader) error { panic("todo") }

// RemoveFreebie has a form give nothing. Who got it stays. Returns ErrNotFound if it gives nothing.
func (s *Store) RemoveFreebie(form string) error { panic("todo") }

// FreebieFile writes the file of f into into, piece by piece. Between two of them it holds up
// nobody, so that the file can be replaced or removed meanwhile, and then the rest is an error.
func (s *Store) FreebieFile(f Freebie, into io.Writer) error { panic("todo") }

// Gift is who got a freebie of a form with this key, whether it still works or not. Returns
// ErrNotFound if nobody of that form has it.
func (s *Store) Gift(form, key string) (Gift, error) { panic("todo") }

// GiftOf is what one message got. Returns ErrNotFound if it got nothing.
func (s *Store) GiftOf(submission string) (Gift, error) { panic("todo") }

// WithoutFreebie is an Allowance of a plan that has no freebie: what is let in by it gets none.
func (a Allowance) WithoutFreebie() Allowance { panic("todo") }
