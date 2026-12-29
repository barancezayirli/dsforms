package service

import (
	"database/sql"
	"errors"
	"math"
	"slices"
	"sync"

	"github.com/barancezayirli/formward/internal/safe"
)

// The notes of steps and of emails are written together. Every message makes some, and a write
// each would have the queue for the database as long as the rush, with whatever else writes at
// its end. So those that come while one write of notes waits for its turn, or is under way, go
// in the next one: one transaction, however many they are.
//
// Nothing here goes on by itself. Whoever asks first does the writing, and hands it to the first
// of those who came meanwhile. Each hears of its own note, once it is kept.

// notesTogether is the notes that wait to be written. Its zero value is ready.
type notesTogether struct {
	mu      sync.Mutex // never held while anything is written or waited for
	waiting []*asked
	writing bool // somebody writes, or has been told to
}

// asked is what one caller asks to be written.
type asked struct {
	notes  []func(tx *sql.Tx) error
	failed []error // of each note, why it is not written, once over is true
	over   bool
	wake   chan struct{} // told when over, or when it is this caller's turn to write
}

// errBroke is what a caller hears of a note, or of a write, that panicked. It has none of the
// panic's words, which can be what somebody typed: its callers log what they hear.
var errBroke = errors.New("the write of a note broke")

// whole is safe.Error for what is written here: the panic is said where it is caught, by its
// type and where it was.
func whole(do func() error) (err error) {
	err = errBroke // which stays where do never returns
	safe.Do("a note in the main database", func() { err = do() }, true)
	return err
}

// writeNotes writes these notes, with those of whoever else waits, and returns once they are
// kept, with why each is not.
func (m *Main) writeNotes(notes ...func(tx *sql.Tx) error) []error {
	mine := &asked{notes: notes, failed: make([]error, len(notes)), wake: make(chan struct{}, 1)}
	t := &m.notes
	t.mu.Lock()
	t.waiting = append(t.waiting, mine)
	first := !t.writing
	t.writing = true
	t.mu.Unlock()
	if !first {
		<-mine.wake
		if mine.over {
			return mine.failed
		}
	}
	m.writeWaiting(mine)
	return mine.failed
}

// writeWaiting writes all that waits, mine among it, tells each whose it was, and leaves what
// came after that to the first of them. A write that fails as a whole, as one does that got no
// turn, is tried once more, and then each in it is told. Where neither try got a turn, those
// are in it who waited before the second began.
func (m *Main) writeWaiting(mine *asked) {
	t := &m.notes
	var all []*asked
	take := func(most int) { // what is not taken goes in the next write
		if all != nil {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		most = min(most, len(t.waiting))
		all, t.waiting = t.waiting[:most:most], t.waiting[most:]
	}
	write := func() error {
		return whole(func() error {
			return m.write(func(tx *sql.Tx) error {
				take(math.MaxInt) // only now, so that whoever came while this waited for its turn is in it
				return each(tx, all)
			})
		})
	}
	err := write()
	there := 0 // who waited before the second try began
	if err != nil {
		t.mu.Lock()
		there = len(t.waiting)
		t.mu.Unlock()
		err = write()
	}
	// No turn was given: whoever came during the second try has had none of their own.
	take(there)
	for _, one := range all {
		if err != nil { // none of them is written
			one.failed = slices.Repeat([]error{err}, len(one.notes))
		}
		one.over = true
		if one != mine {
			one.wake <- struct{}{}
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.waiting) == 0 {
		t.writing = false
		return
	}
	t.waiting[0].wake <- struct{}{}
}

// each does the notes of all of these in tx. One that fails or breaks keeps no other from
// being written or told. But SQLite answers some failures, a full disk for one, by undoing
// the whole transaction, and what came after would be written outside of any: the savepoint
// is gone with it, and then no further note is done.
func each(tx *sql.Tx, all []*asked) error {
	if _, err := tx.Exec("SAVEPOINT notes"); err != nil {
		return err
	}
	for _, one := range all {
		for i, note := range one.notes {
			one.failed[i] = whole(func() error { return note(tx) })
			if one.failed[i] == nil {
				continue
			}
			if _, err := tx.Exec("RELEASE notes; SAVEPOINT notes"); err != nil {
				return errors.Join(one.failed[i], err)
			}
		}
	}
	return nil
}
