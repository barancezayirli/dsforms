package dbconn

import "errors"

// Busy says that something was not done because another write had the database,
// so that it is worth asking again.
func Busy(err error) bool {
	if errors.Is(err, errBusy) { // the turn in the queue that did not come
		return true
	}
	var coded interface{ Code() int }
	return errors.As(err, &coded) && coded.Code()&0xff == 5 // SQLITE_BUSY
}
