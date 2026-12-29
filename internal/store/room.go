package store

import (
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// NoRoom says that the disk can't take a copy that is put back, on a page and as a command says
// it. short is how much is missing, 0 where it is not known.
func NoRoom(short int64) string {
	return "There is not enough room on the disk to restore this copy: it takes three times its size, and " +
		spared() + ". " + missing(short) + ", then try again."
}

// NoRoomToCopy says that the disk of the folder where can't take a copy of the data, the same
// way.
func NoRoomToCopy(where string, short int64) string {
	return "There is not enough room in " + where + " for a copy: it takes three times the size of the data, and " +
		spared() + ". " + missing(short) + " there, then try again."
}

func spared() string {
	return freebie.Size(sqlfile.RoomToSpare) + " more for the messages that come meanwhile"
}

func missing(short int64) string {
	if short > 0 {
		return "Free at least " + freebie.Over(short) + " of disk space"
	}
	return "Free some disk space"
}
