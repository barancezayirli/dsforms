package backup

import (
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// NoRoom says that the disk can't take a copy that is put back, on a page and as a command says
// it. short is how much is missing, 0 where it is not known.
func NoRoom(short int64) string {
	missing := "Free some disk space"
	if short > 0 {
		missing = "Free at least " + freebie.Over(short) + " of disk space"
	}
	return "There is not enough room on the disk to restore this copy: it takes three times its size, and " +
		freebie.Size(sqlfile.RoomToSpare) + " more for the messages that come meanwhile. " + missing + ", then try again."
}
