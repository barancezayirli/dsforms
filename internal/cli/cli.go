// Package cli runs the commands: user, token and backup on an install, and plan and org
// where the hosted service is (hosted.go).
//
// A command reads only the settings it needs, never config.Load: one that
// refused to run without SECRET_KEY would be useless in the recovery it is for.
package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

const usage = `
Usage:
  formward                      start the server
  formward user <cmd> [args]    list, add, set-password, delete
  formward backup <cmd>         create
  formward token <cmd> [args]   list, create, revoke
`

// Run runs one command, args being the words after the program's name, and
// returns the exit code. It never ends the process.
func Run(args []string, out, errOut io.Writer) int {
	var name string
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	c := command{out: out, errOut: errOut}
	if dir := os.Getenv("HOSTED_DIR"); dir != "" {
		return c.hosted(dir, name, args)
	}
	switch name {
	case "user":
		return c.user(args)
	case "backup":
		return c.backup(args)
	case "token":
		return c.token(args)
	default:
		return c.unknown(name, usage)
	}
}

// unknown is the answer to a word that is no command. It never starts the server: a typo
// in a deploy script must be reported, not served.
func (c command) unknown(name, usage string) int {
	fmt.Fprintf(c.errOut, "Formward: unknown command %q\n%s", name, usage)
	return 1
}

// command is where one run of a command writes to.
type command struct{ out, errOut io.Writer }

// fail says why on the error output and returns the failing exit code.
func (c command) fail(format string, args ...any) int {
	fmt.Fprintf(c.errOut, format+"\n", args...)
	return 1
}

// OpenData opens the data file that was resolved, for the server and every
// command. Only a new one may be made.
func OpenData(file config.DataFile) (*store.Store, error) {
	open := store.Open
	if file.New {
		open = store.New
	}
	return open(file.Path)
}

// resolve is a variable only for the tests, which take the file away between
// looking for it and opening it, as a restore does.
var resolve = config.ResolveDBPath

// freeRoom is a variable only for the tests, which have a disk that is full.
var freeRoom = sqlfile.FreeRoom

// open opens the data file the server uses. ok is false when it was refused or
// could not be opened, which has been said.
func (c command) open() (s *store.Store, ok bool) {
	file, err := resolve()
	if err != nil {
		c.fail("Error: %v", err)
		return nil, false
	}
	s, err = OpenData(file)
	if err != nil {
		c.fail("Error opening database: %v", err)
		return nil, false
	}
	return s, true
}
