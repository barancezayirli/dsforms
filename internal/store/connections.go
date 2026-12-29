package store

import "time"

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

// Connect saves a connection in the place of the one of its kind: address and key together, and
// one that holds.
func (s *Store) Connect(c Connection) error { panic("todo") }

// Connection is that of a kind, and false where there is none.
func (s *Store) Connection(kind StepKind) (c Connection, there bool, err error) { panic("todo") }

// Disconnect deletes the connection of a kind with its key. The steps stay.
func (s *Store) Disconnect(kind StepKind) error { panic("todo") }

// LoseConnection notes that the connection of a kind holds no more, where this is still its key.
// lost is false where another one is in its place, or none.
func (s *Store) LoseConnection(kind StepKind, key, why string, now time.Time) (lost bool, err error) {
	panic("todo")
}

// ConnectionHolds notes that a connection that was lost holds again, where this is still its key.
func (s *Store) ConnectionHolds(kind StepKind, key string) error { panic("todo") }

// TryMissed has every run of a kind that failed tried once more, as AgainRun does with one, all in
// one write, and says how many.
func (s *Store) TryMissed(kind StepKind) (n int, err error) { panic("todo") }
