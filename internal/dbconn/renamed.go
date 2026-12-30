package dbconn

// Two sets of rows of one shape can stand in one file, each in tables of its own: the statements that were
// written for the one are given the other's names on their way, so there is one set of them.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
)

// OpenFileRenamed is OpenFile for a second pool of a file, whose statements are put by names before SQLite
// reads them. Only the text of a statement is: what is sent beside it stays. Its writes stand in the queue of
// beside, the pool that OpenFile made of the same file.
func OpenFileRenamed(path string, names *strings.Replacer, beside *sql.DB) (*sql.DB, error) {
	first := Queued(beside).pool
	if first == nil {
		return nil, errors.New("open database: the pool it stands beside has no queue")
	}
	db, pool, err := OpenFile(path)
	if err != nil {
		return nil, err
	}
	pool.of = first.queue()
	pool.names.Store(names)
	return db, nil
}

// Renamed is q with its statements put by names, for a migration that runs inside another's write.
func Renamed(q ExecQuerier, names *strings.Replacer) ExecQuerier { return renamedBy{q, names} }

type renamedBy struct {
	q     ExecQuerier
	names *strings.Replacer
}

func (r renamedBy) Exec(query string, args ...any) (sql.Result, error) {
	return r.q.Exec(r.names.Replace(query), args...)
}

func (r renamedBy) QueryRow(query string, args ...any) *sql.Row {
	return r.q.QueryRow(r.names.Replace(query), args...)
}

// renamed is a statement as this pool sends it.
func (g *Guarded) renamed(query string) string {
	if g.pool == nil {
		return query
	}
	if names := g.pool.names.Load(); names != nil {
		return names.Replace(query)
	}
	return query
}

func (g *Guarded) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	statement, err := g.driverConn.PrepareContext(ctx, g.renamed(query))
	return statement, why(err)
}
