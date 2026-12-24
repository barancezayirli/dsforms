package dbconn

import "errors"

// Busy says that something was not done because another write had the database,
// so that it is worth asking again.
func Busy(err error) bool {
	if errors.Is(err, errBusy) { // the turn in the queue that did not come
		return true
	}
	var coded interface{ Code() int }
	if !errors.As(err, &coded) {
		return false
	}
	// SQLITE_BUSY, and SQLITE_PROTOCOL: another held the log for the ten seconds in
	// which SQLite tries to begin to read.
	kind := coded.Code() & 0xff
	return kind == 5 || kind == 15
}
