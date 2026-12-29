package handler

import (
	"log"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// How many files of freebies are taken at once, and the room that they take on the disk. The
// zero Uploads refuses none.
type Uploads struct {
	// Folder is where the database lies, beside which a file is put aside.
	Folder string
	// Rooms is the one count of what is being written on that disk, and Free is nil for
	// sqlfile.FreeRoom.
	Rooms *sqlfile.Rooms
	Free  func(dir string) (uint64, error)
	// Place counts one more upload of this organization, where there is a number of them.
	Place func() (done func(), ok bool)
}

const (
	noPlaceForAFile = "Other files are being uploaded just now, so this one was not saved. Try again in a moment."
	noRoomForAFile  = "There is not enough room on the disk for this file, so it was not saved. Try again later."
)

// take has a place and the room for the file of a post of length bytes, -1 for one that does not
// say. no is why it is not taken, and then nothing is held; else release gives both back.
func (u Uploads) take(length int64) (release func(), no string) {
	done := func() {}
	if u.Place != nil {
		placed, ok := u.Place()
		if !ok {
			return nil, noPlaceForAFile
		}
		done = placed
	}
	if u.Rooms == nil {
		return done, ""
	}
	most := int64(freebie.Most)
	if length >= 0 {
		most = min(length, most)
	}
	// Where the free room can't be read nothing is refused for it: the disk says so itself.
	room, short, err := u.Rooms.Take(u.Free, filepath.Join(u.Folder, "upload-"+uuid.NewString()), max(sqlfile.CopyTimes*most, 1))
	switch {
	case err != nil:
		log.Printf("freebie: an upload: %v", err)
		return done, ""
	case short > 0:
		done()
		return nil, noRoomForAFile
	}
	return func() {
		room()
		done()
	}, ""
}
