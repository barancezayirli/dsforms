//go:build windows

package sqlfile

import (
	"errors"
	"time"
)

// HoldForRestore always fails here: there is no lock on a folder to hold.
func HoldForRestore(string, time.Duration) (release func() error, err error) {
	return nil, errors.New("a folder can't be locked on this system")
}

// Restoring is always nil here, since no restore can hold a folder.
func Restoring(string) error { return nil }
