// Package cli runs the commands: user, token and backup.
package cli

import "io"

// Run runs one command, args being the words after the program's name, and
// returns the exit code. It never ends the process.
func Run(args []string, out, errOut io.Writer) int {
	panic("todo")
}
