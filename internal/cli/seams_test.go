package cli

import (
	"sync"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// What a disk does at one moment, to a connection of this program: a write that it does not
// take at the very end, and a file that it can't read.

// moments are asked of every database that this program has, by its path.
var moments struct {
	sync.Mutex
	commit func(path string) (refuse bool) // before each commit
	open   func(path string) error         // as each connection is opened
}

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn)
		conn.(sqlite.HookRegisterer).RegisterCommitHook(func() int32 {
			moments.Lock()
			defer moments.Unlock()
			if moments.commit != nil && moments.commit(path) {
				return 1
			}
			return 0
		})
		moments.Lock()
		defer moments.Unlock()
		if moments.open != nil {
			return moments.open(path)
		}
		return nil
	})
}

// refusesCommits has them refused while do runs.
func refusesCommits(refuse func(path string) bool, do func()) {
	set := func(refuse func(string) bool) {
		moments.Lock()
		defer moments.Unlock()
		moments.commit = refuse
	}
	set(refuse)
	defer set(nil)
	do()
}

// coded is an error as SQLite gives one, by its number.
type coded int

const cannotRead coded = 10 // SQLITE_IOERR

func (c coded) Error() string { return "disk I/O error" }
func (c coded) Code() int     { return int(c) }

// failsToOpen gives the error of a file that can't be read while do runs, where which says so.
func failsToOpen(which func(path string) bool, do func()) {
	set := func(open func(string) error) {
		moments.Lock()
		defer moments.Unlock()
		moments.open = open
	}
	set(func(path string) error {
		if which(path) {
			return cannotRead
		}
		return nil
	})
	defer set(nil)
	do()
}
