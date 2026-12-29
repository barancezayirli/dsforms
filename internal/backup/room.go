package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"syscall"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Disk is the disk that a copy is written on, where room is looked for first. The zero Disk is
// as the system has it.
type Disk struct {
	Free  func(dir string) (free uint64, err error) // nil asks the system
	Rooms *sqlfile.Rooms                            // what else is being written there; nil is nothing
}

// noRoom is that a disk has too little room for a copy. It counts as a full disk does.
type noRoom struct {
	short int64 // how many bytes are missing
}

func (noRoom) Error() string        { return "there is not enough room on the disk for a copy" }
func (noRoom) Is(target error) bool { return target == syscall.ENOSPC }

// OutOfRoom says whether a copy was not made for want of room: it was not begun, or the disk
// filled while it was written. short is how many bytes are missing, 0 where that is not known.
func OutOfRoom(err error) (short int64, out bool) {
	var none noRoom
	if errors.As(err, &none) {
		return none.short, true
	}
	var coded interface{ Code() int }
	full := errors.As(err, &coded) && coded.Code()&0xff == 13 // SQLITE_FULL
	return 0, full || errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// room takes what making a copy of db in the file path takes on the disk it is on: three times
// its size, beside what stays free for the messages. Without a disk the copy is begun as it is.
// Where the free room can't be read it is made too: the disk says itself.
func room(db *sql.DB, path string, on []Disk) (release func(), err error) {
	none := func() {}
	if len(on) == 0 {
		return none, nil
	}
	disk := on[0]
	if disk.Rooms == nil {
		disk.Rooms = &sqlfile.Rooms{}
	}
	size, err := dbconn.Size(db)
	if err != nil {
		return nil, fmt.Errorf("how large the data is: %w", err)
	}
	release, short, err := disk.Rooms.Take(disk.Free, path, sqlfile.CopyTimes*size)
	switch {
	case err != nil:
		log.Printf("export: %v", err)
		return none, nil
	case short > 0:
		return nil, noRoom{short}
	}
	return release, nil
}
