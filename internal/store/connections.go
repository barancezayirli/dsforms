package store

import (
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Connection is another program that steps work with, one for each kind of step. Whoever has it
// has its key: no page, no line of the log, no file that is taken along and no tool gives it.
type Connection struct {
	Kind     StepKind
	Address  string
	Key      string
	KeyUntil time.Time // as the key says of itself; zero where it says nothing
	Since    time.Time
	LostAt   time.Time // zero while it holds
	LostWhy  string
}

// Connect saves a connection in the place of the one of its kind: address and key together,
// and one that holds.
func (s *Store) Connect(c Connection) error {
	_, err := s.conn().Exec("INSERT INTO connections (kind, address, api_key, key_until, since) VALUES (?, ?, ?, ?, ?) "+
		"ON CONFLICT(kind) DO UPDATE SET address = excluded.address, api_key = excluded.api_key, "+
		"key_until = excluded.key_until, since = excluded.since, lost_at = '', lost_why = ''",
		c.Kind, c.Address, c.Key, stamp(c.KeyUntil), stamp(c.Since))
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	return nil
}

// Connection is that of a kind, and false where there is none.
func (s *Store) Connection(kind StepKind) (c Connection, there bool, err error) {
	err = s.conn().QueryRow("SELECT kind, address, api_key, key_until, since, lost_at, lost_why FROM connections WHERE kind = ?", kind).
		Scan((*text)(&c.Kind), (*text)(&c.Address), (*text)(&c.Key), (*when)(&c.KeyUntil), (*when)(&c.Since), (*when)(&c.LostAt), (*text)(&c.LostWhy))
	switch {
	case errors.Is(err, ErrNotFound):
		return Connection{}, false, nil
	case err != nil:
		return Connection{}, false, fmt.Errorf("connection: %w", err)
	}
	return c, true, nil
}

// Disconnect deletes the connection of a kind with its key. The steps stay.
func (s *Store) Disconnect(kind StepKind) error {
	if _, err := s.conn().Exec("DELETE FROM connections WHERE kind = ?", kind); err != nil {
		return fmt.Errorf("disconnect: %w", err)
	}
	return nil
}

// LoseConnection notes that the connection of a kind holds no more, where this is still its
// key. lost is false where another one is in its place, or none.
func (s *Store) LoseConnection(kind StepKind, key, why string, now time.Time) (lost bool, err error) {
	// The first no says since when, and why.
	n, err := dbconn.Changed(s.conn().Exec("UPDATE connections SET lost_why = CASE WHEN lost_at = '' THEN ? ELSE lost_why END, "+
		"lost_at = CASE WHEN lost_at = '' THEN ? ELSE lost_at END WHERE kind = ? AND api_key = ?",
		why, dbconn.Timestamp(now), kind, key))
	if err != nil {
		return false, fmt.Errorf("lose connection: %w", err)
	}
	return n > 0, nil
}

// ConnectionHolds notes that a connection that was lost holds again, where this is still its key.
func (s *Store) ConnectionHolds(kind StepKind, key string) error {
	if _, err := s.conn().Exec("UPDATE connections SET lost_at = '', lost_why = '' WHERE kind = ? AND api_key = ?", kind, key); err != nil {
		return fmt.Errorf("connection holds: %w", err)
	}
	return nil
}

// TryMissed has every run of a kind that failed tried once more, as AgainRun does with one, all
// in one write, and says how many.
func (s *Store) TryMissed(kind StepKind) (n int, err error) {
	if n, err = s.again("kind = ?", kind); err != nil {
		return 0, fmt.Errorf("try what was missed: %w", err)
	}
	return n, nil
}

// Missed is how many runs TryMissed would have tried.
func (s *Store) Missed(kind StepKind) (n int, err error) {
	err = s.conn().QueryRow("SELECT COUNT(*) FROM runs WHERE kind = ? AND "+canBeAgain, kind, stateInbox).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("missed: %w", err)
	}
	return n, nil
}

// FormsWithStep are the names of the forms that have a step of a kind, the oldest form first.
func (s *Store) FormsWithStep(kind StepKind) ([]string, error) {
	names, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (name string, err error) {
		return name, row.Scan((*text)(&name))
	}, "SELECT f.name FROM forms f WHERE EXISTS (SELECT 1 FROM steps WHERE form_id = f.id AND kind = ?) ORDER BY f.created_at, f.rowid", kind)
	if err != nil {
		return nil, fmt.Errorf("forms with a step: %w", err)
	}
	return names, nil
}

// Connected is a connection as a file that is taken along says it: that there is one, and
// whether it has an address and a key, neither of which is read.
type Connected struct {
	Kind         StepKind
	Address, Key bool
	Since        time.Time
}

// Connections is every connection of the data file.
func (w *Whole) Connections() ([]Connected, error) {
	out, err := dbconn.All(w.tx, func(row dbconn.RowScanner) (c Connected, err error) {
		return c, row.Scan((*text)(&c.Kind), &c.Address, &c.Key, (*when)(&c.Since))
	}, "SELECT kind, address <> '', api_key <> '', since FROM connections ORDER BY kind")
	if err != nil {
		return nil, fmt.Errorf("connections: %w", err)
	}
	return out, nil
}
