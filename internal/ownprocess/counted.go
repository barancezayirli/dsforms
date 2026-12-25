package ownprocess

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Counted runs a process of these tests, or what is left of this one, with a folder that is
// its own for what go test -cover counts there, and then puts that into the folder of the
// tests, so that it counts too. Go names what it writes by the time, so two processes that
// share a folder can take the same name, and one of them fails. into is "" where nothing is
// counted, and own then too.
func Counted(into string, run func(own string)) error {
	if into == "" {
		run("")
		return nil
	}
	own, err := os.MkdirTemp(filepath.Dir(into), "counted-") // beside it, so that a file can be moved
	if err != nil {
		return fmt.Errorf("a folder for what is counted: %w", err)
	}
	defer os.RemoveAll(own)
	run(own)
	files, err := os.ReadDir(own)
	for _, one := range files {
		// The names tell the build and the process, so another's of the same name is the same.
		err = errors.Join(err, os.Rename(filepath.Join(own, one.Name()), filepath.Join(into, one.Name())))
	}
	if err != nil {
		return fmt.Errorf("what is counted: %w", err)
	}
	return nil
}
