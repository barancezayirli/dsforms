package dbconn

import "database/sql"

// DB is the pool of one data file, for whoever writes to it: a write waits for its turn
// before it takes a connection. So one connection at most is a writer's, however many
// wait, and the others are there for whoever reads.
type DB struct{ *sql.DB }

// Queued is a pool that OpenFile made, with its one queue. Any other pool has none, and is
// used as it is: a database with no file has one connection alone.
func Queued(db *sql.DB) *DB { return &DB{db} }
