package cli

import (
	"sync"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// The moments of a command that runs in this process, seen from inside: a file that can't be read,
// a write that the disk does not take at the very end, and somebody else who does something right
// then. Each is asked with the path of the database, and may open others itself.
type moments struct {
	open   func(path string) error         // as each connection is opened
	row    func(path, table string)        // before each row that is put in or taken out
	commit func(path string) (refuse bool) // before each commit
}

var watching struct {
	sync.Mutex
	moments
}

func (m moments) during(do func()) {
	set := func(m moments) {
		watching.Lock()
		defer watching.Unlock()
		watching.moments = m
	}
	set(m)
	defer set(moments{})
	do()
}

func init() {
	is := func() moments {
		watching.Lock()
		defer watching.Unlock()
		return watching.moments
	}
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn)
		hooks := conn.(sqlite.HookRegisterer)
		hooks.RegisterCommitHook(func() int32 {
			if commit := is().commit; commit != nil && commit(path) {
				return 1
			}
			return 0
		})
		if is().row != nil { // each row of every other test would ask
			hooks.RegisterPreUpdateHook(func(d sqlite.SQLitePreUpdateData) {
				const changes = 23 // SQLITE_UPDATE
				if row := is().row; row != nil && d.Op != changes {
					row(path, d.TableName)
				}
			})
		}
		if open := is().open; open != nil {
			return open(path)
		}
		return nil
	})
}

// refusesCommits has them refused while do runs.
func refusesCommits(refuse func(path string) bool, do func()) { moments{commit: refuse}.during(do) }

// coded is an error as SQLite gives one, by its number.
type coded int

const (
	cannotRead coded = 10 // SQLITE_IOERR
	heldUp     coded = 15 // SQLITE_PROTOCOL: another was in the way for ten seconds
)

func (c coded) Error() string {
	return map[coded]string{cannotRead: "disk I/O error", heldUp: "locking protocol"}[c]
}
func (c coded) Code() int { return int(c) }

// failsToOpen gives an error of SQLite while do runs, where which says so.
func failsToOpen(with coded, which func(path string) bool, do func()) {
	moments{open: func(path string) error {
		if which(path) {
			return with
		}
		return nil
	}}.during(do)
}
